package toolhub

import (
	"context"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"strings"
	"time"
)

var (
	alwaysBlockedCIDRs = mustParseCIDRs([]string{
		"0.0.0.0/8",
		"169.254.0.0/16", // Cloud metadata / link-local
		"100.64.0.0/10",  // CGNAT
		"fe80::/10",      // IPv6 link-local
		"::/128",
	})
	privateOrLoopbackCIDRs = mustParseCIDRs([]string{
		"127.0.0.0/8",
		"10.0.0.0/8",
		"172.16.0.0/12",
		"192.168.0.0/16",
		"::1/128",
		"fc00::/7",
	})
)

func mustParseCIDRs(items []string) []*net.IPNet {
	out := make([]*net.IPNet, 0, len(items))
	for _, item := range items {
		_, ipNet, err := net.ParseCIDR(item)
		if err == nil {
			out = append(out, ipNet)
		}
	}
	return out
}

// SSRFValidator guards outbound HTTP requests against metadata, loopback, and unauthorized LAN targets.
type SSRFValidator struct {
	allowCIDRs []*net.IPNet
	allowHosts map[string]bool
}

// NewSSRFValidator builds a validator from an optional allowlist of CIDRs, IPs, or hostnames.
func NewSSRFValidator(allowlist []string) *SSRFValidator {
	v := &SSRFValidator{
		allowHosts: map[string]bool{},
	}
	for _, raw := range allowlist {
		entry := strings.TrimSpace(strings.ToLower(raw))
		if entry == "" {
			continue
		}
		if _, ipNet, err := net.ParseCIDR(entry); err == nil {
			v.allowCIDRs = append(v.allowCIDRs, ipNet)
			continue
		}
		if ip := net.ParseIP(entry); ip != nil {
			bits := 32
			if ip.To4() == nil {
				bits = 128
			}
			v.allowCIDRs = append(v.allowCIDRs, &net.IPNet{IP: ip, Mask: net.CIDRMask(bits, bits)})
			continue
		}
		v.allowHosts[entry] = true
	}
	return v
}

// ValidateURL checks scheme, host, and resolved IP addresses before making an outbound request.
func (v *SSRFValidator) ValidateURL(rawURL string) error {
	u, err := url.Parse(strings.TrimSpace(rawURL))
	if err != nil {
		return fmt.Errorf("URL inválida: %w", err)
	}
	scheme := strings.ToLower(u.Scheme)
	if scheme != "http" && scheme != "https" {
		return fmt.Errorf("esquema %q bloqueado (apenas http/https permitidos)", u.Scheme)
	}
	host := strings.ToLower(strings.TrimSpace(u.Hostname()))
	if host == "" {
		return fmt.Errorf("host vazio na URL")
	}

	if ip := net.ParseIP(host); ip != nil {
		return v.checkIP(ip, host)
	}

	if host == "localhost" && !v.allowHosts["localhost"] && !v.isIPAllowed(net.ParseIP("127.0.0.1")) {
		return fmt.Errorf("SSRF bloqueado: host localhost não está na TOOLHUB_LAN_ALLOWLIST")
	}

	ips, err := net.LookupIP(host)
	if err != nil {
		// Allow DNS failure to fail naturally during dial if hostname isn't local-blocked.
		return nil
	}
	for _, ip := range ips {
		if v.allowHosts[host] {
			for _, blocked := range alwaysBlockedCIDRs {
				if blocked.Contains(ip) {
					return fmt.Errorf("SSRF bloqueado: endereço reservado/metadata %s (%s)", ip.String(), host)
				}
			}
			continue
		}
		if err := v.checkIP(ip, host); err != nil {
			return err
		}
	}
	return nil
}

func (v *SSRFValidator) checkIP(ip net.IP, host string) error {
	for _, blocked := range alwaysBlockedCIDRs {
		if blocked.Contains(ip) {
			return fmt.Errorf("SSRF bloqueado: endereço reservado/metadata %s (%s)", ip.String(), host)
		}
	}
	if v.isIPAllowed(ip) {
		return nil
	}
	for _, priv := range privateOrLoopbackCIDRs {
		if priv.Contains(ip) {
			return fmt.Errorf("SSRF bloqueado: IP privado/loopback %s (%s) fora da TOOLHUB_LAN_ALLOWLIST", ip.String(), host)
		}
	}
	return nil
}

func (v *SSRFValidator) isIPAllowed(ip net.IP) bool {
	if ip == nil || v == nil {
		return false
	}
	for _, cidr := range v.allowCIDRs {
		if cidr.Contains(ip) {
			return true
		}
	}
	return false
}

// SafeHTTPClient returns an HTTP client whose DialContext re-validates resolved IPs against SSRF.
func (v *SSRFValidator) SafeHTTPClient(timeout time.Duration) *http.Client {
	if timeout <= 0 {
		timeout = 15 * time.Second
	}
	dialer := &net.Dialer{Timeout: 8 * time.Second}
	transport := &http.Transport{
		DialContext: func(ctx context.Context, network, addr string) (net.Conn, error) {
			host, port, err := net.SplitHostPort(addr)
			if err != nil {
				return nil, err
			}
			ips, err := net.DefaultResolver.LookupIP(ctx, "ip", host)
			if err != nil {
				return nil, err
			}
			var chosen net.IP
			for _, ip := range ips {
				if err := v.checkIP(ip, host); err != nil {
					return nil, err
				}
				if chosen == nil {
					chosen = ip
				}
			}
			if chosen == nil {
				return nil, fmt.Errorf("nenhum IP resolvido para %s", host)
			}
			return dialer.DialContext(ctx, network, net.JoinHostPort(chosen.String(), port))
		},
	}
	return &http.Client{
		Timeout:   timeout,
		Transport: transport,
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if len(via) >= 5 {
				return fmt.Errorf("muitos redirecionamentos HTTP")
			}
			if err := v.ValidateURL(req.URL.String()); err != nil {
				return err
			}
			// Prevent credential leakage across cross-host redirects (custom headers such as X-API-Key).
			if len(via) > 0 && !strings.EqualFold(req.URL.Host, via[0].URL.Host) {
				for k := range req.Header {
					lk := strings.ToLower(k)
					if lk == "authorization" || lk == "cookie" || lk == "proxy-authorization" ||
						strings.Contains(lk, "key") || strings.Contains(lk, "token") || strings.Contains(lk, "auth") || strings.Contains(lk, "secret") {
						req.Header.Del(k)
					}
				}
			}
			return nil
		},
	}
}
