package doctor

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/Phoenix7290/agy-mobile-gateway/backend-go/internal/config"
	"github.com/Phoenix7290/agy-mobile-gateway/backend-go/internal/memory"
	"github.com/Phoenix7290/agy-mobile-gateway/backend-go/internal/runner"
)

const DefaultGatewayKitSource = "https://github.com/AetherCore-Works/agy-mobile/tree/main/plugins/agy-gateway-kit"

var versionPattern = regexp.MustCompile(`\d+\.\d+\.\d+`)

// Recommendation represents an actionable onboarding card shown in the PWA Doctor modal.
type Recommendation struct {
	ID          string `json:"id"`
	Title       string `json:"title"`
	Description string `json:"description"`
	Action      string `json:"action"` // "connect_ai_memory" | "install_gateway_kit" | "connect_toolhub_mcp"
	DefaultURL  string `json:"default_url,omitempty"`
	SidecarCmd  string `json:"sidecar_cmd,omitempty"`
	Priority    string `json:"priority"` // "recommended" | "optional"
}

// Report captures the diagnostic snapshot of the active host and Gateway integrations.
type Report struct {
	CheckedAt              string           `json:"checked_at"`
	HostName               string           `json:"host_name"`
	HostOS                 string           `json:"host_os"`
	HostOnline             bool             `json:"host_online"`
	AGYInstalled           bool             `json:"agy_installed"`
	AGYVersion             string           `json:"agy_version,omitempty"`
	MCPServers             []string         `json:"mcp_servers"`
	InstalledPlugins       []string         `json:"installed_plugins"`
	AIMemoryMCPConfigured  bool             `json:"ai_memory_mcp_configured"`
	AIMemoryReachable      bool             `json:"ai_memory_reachable"`
	ExternalAIMemoryActive bool             `json:"external_ai_memory_active"`
	FallbackMemoryActive   bool             `json:"fallback_memory_active"`
	FallbackMemoryNotes    int              `json:"fallback_memory_notes"`
	ToolHubEnabled         bool             `json:"toolhub_enabled"`
	ToolHubMCPConfigured   bool             `json:"toolhub_mcp_configured"`
	GatewayKitInstalled    bool             `json:"gateway_kit_installed"`
	OllamaModelsCount      int              `json:"ollama_models_count"`
	WhisperConfigured      bool             `json:"whisper_configured"`
	Recommendations        []Recommendation `json:"recommendations"`
}

// ActionRequest triggers a 1-click onboarding action on the active host.
type ActionRequest struct {
	Action string `json:"action"`
	URL    string `json:"url,omitempty"`
	Source string `json:"source,omitempty"`
}

// ActionResult returns command output from a Host Doctor onboarding action.
type ActionResult struct {
	OK      bool   `json:"ok"`
	Action  string `json:"action"`
	Command string `json:"command"`
	Output  string `json:"output"`
}

// Service runs host capability diagnostics and 1-click onboarding actions.
type Service struct {
	cfg      config.GatewaySettings
	runner   runner.Runner
	memStore *memory.Store
	client   *http.Client

	mu        sync.Mutex
	cached    *Report
	cachedExp time.Time
	cachedKey string
}

// NewService constructs a Host Doctor service.
func NewService(cfg config.GatewaySettings, r runner.Runner, memStore *memory.Store) *Service {
	return &Service{
		cfg:      cfg,
		runner:   r,
		memStore: memStore,
		client:   &http.Client{Timeout: 1800 * time.Millisecond},
	}
}

// InvalidateCache clears the cached diagnostic report (e.g. after switching hosts).
func (s *Service) InvalidateCache() {
	if s == nil {
		return
	}
	s.mu.Lock()
	s.cached = nil
	s.cachedExp = time.Time{}
	s.cachedKey = ""
	s.mu.Unlock()
}

// IsExternalAIMemoryActive returns whether the latest diagnosis detected an active external ai-memory.
func (s *Service) IsExternalAIMemoryActive(ctx context.Context) bool {
	if s == nil {
		return false
	}
	rep := s.Diagnose(ctx, false)
	return rep.ExternalAIMemoryActive
}

// Diagnose inspects the active host, agy CLI, MCP servers, plugins, and optional services.
func (s *Service) Diagnose(ctx context.Context, forceRefresh bool) Report {
	target := s.runner.ActiveTarget()
	cacheKey := target.ID + "|" + target.Host + "|" + s.cfg.Mode

	if !forceRefresh {
		s.mu.Lock()
		if s.cached != nil && s.cachedKey == cacheKey && time.Now().Before(s.cachedExp) {
			cp := *s.cached
			s.mu.Unlock()
			return cp
		}
		s.mu.Unlock()
	}

	online := s.runner.CheckOnline(ctx, 3*time.Second)
	hostName := s.runner.HostName(ctx)
	hostOS := s.runner.ActiveOS(ctx)

	rep := Report{
		CheckedAt:           time.Now().UTC().Format(time.RFC3339),
		HostName:            hostName,
		HostOS:              hostOS,
		HostOnline:          online,
		MCPServers:          []string{},
		InstalledPlugins:    []string{},
		ToolHubEnabled:      s.cfg.ToolHubEnabled,
		WhisperConfigured:   strings.TrimSpace(s.cfg.WhisperURL) != "",
		FallbackMemoryNotes: s.memStore.CountNotes(),
	}

	if online {
		if verOut, err := s.runAGY(ctx, 8*time.Second, "--version"); err == nil {
			rep.AGYInstalled = true
			if m := versionPattern.FindString(verOut); m != "" {
				rep.AGYVersion = m
			} else {
				rep.AGYVersion = strings.TrimSpace(verOut)
			}
		}

		discoveredAIMemoryURL := ""
		if mcpOut, err := s.runAGY(ctx, 8*time.Second, "mcp", "list"); err == nil {
			rep.MCPServers = parseMCPList(mcpOut)
			discoveredAIMemoryURL = extractAIMemoryMCPURL(mcpOut)
			for _, name := range rep.MCPServers {
				low := strings.ToLower(name)
				if strings.Contains(low, "ai-memory") || strings.Contains(low, "aimemory") {
					rep.AIMemoryMCPConfigured = true
				}
				if strings.Contains(low, "toolhub") || strings.Contains(low, "agy-toolhub") {
					rep.ToolHubMCPConfigured = true
				}
			}
		}

		if plugOut, err := s.runAGY(ctx, 8*time.Second, "plugin", "list"); err == nil {
			rep.InstalledPlugins = parsePluginList(plugOut)
			for _, name := range rep.InstalledPlugins {
				if strings.Contains(strings.ToLower(name), "agy-gateway-kit") {
					rep.GatewayKitInstalled = true
				}
			}
		}
		rep.AIMemoryReachable = s.probeAIMemory(ctx, discoveredAIMemoryURL)
	} else {
		rep.AIMemoryReachable = s.probeAIMemory(ctx, "")
	}

	rep.ExternalAIMemoryActive = rep.AIMemoryMCPConfigured || rep.AIMemoryReachable
	rep.FallbackMemoryActive = !memory.ShouldDefer(rep.ExternalAIMemoryActive)

	if enabled, _ := s.cfg.Mods["ollama"].(bool); enabled {
		rep.OllamaModelsCount = len(s.runner.ListOllamaModels(ctx))
	}

	rep.Recommendations = buildRecommendations(s.cfg, rep)

	s.mu.Lock()
	cp := rep
	s.cached = &cp
	s.cachedExp = time.Now().Add(15 * time.Second)
	s.cachedKey = cacheKey
	s.mu.Unlock()

	return rep
}

func (s *Service) probeAIMemory(ctx context.Context, discoveredURL string) bool {
	base := strings.TrimSpace(s.cfg.AIMemoryURL)
	if base == "" {
		base = strings.TrimSpace(discoveredURL)
	}
	if base == "" {
		if enabled, _ := s.cfg.Mods["ai_memory"].(bool); !enabled {
			return false
		}
		base = "http://127.0.0.1:49374"
	}
	base = strings.TrimSuffix(base, "/mcp")
	base = strings.TrimRight(base, "/")
	for _, path := range []string{"/health", "/"} {
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, base+path, nil)
		if err != nil {
			continue
		}
		resp, err := s.client.Do(req)
		if err == nil {
			_ = resp.Body.Close()
			if resp.StatusCode < 500 {
				return true
			}
		}
	}
	return false
}

func (s *Service) runAGY(ctx context.Context, timeout time.Duration, args ...string) (string, error) {
	cctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	cmd, stdout, stderr, err := s.runner.StartAGYProcess(cctx, args)
	if err != nil {
		return "", err
	}
	var outBuf, errBuf bytes.Buffer
	done := make(chan struct{}, 2)
	go func() { _, _ = io.Copy(&outBuf, stdout); done <- struct{}{} }()
	go func() { _, _ = io.Copy(&errBuf, stderr); done <- struct{}{} }()
	<-done
	<-done
	waitErr := cmd.Wait()
	combined := strings.TrimSpace(outBuf.String())
	if combined == "" {
		combined = strings.TrimSpace(errBuf.String())
	}
	if waitErr != nil {
		return combined, fmt.Errorf("%w: %s", waitErr, combined)
	}
	return combined, nil
}

// RunAction executes a 1-click onboarding command on the active host.
func (s *Service) RunAction(ctx context.Context, req ActionRequest) (*ActionResult, error) {
	action := strings.TrimSpace(req.Action)
	switch action {
	case "connect_ai_memory":
		targetURL := strings.TrimSpace(req.URL)
		if targetURL == "" {
			targetURL = strings.TrimSpace(s.cfg.AIMemoryURL)
		}
		if targetURL == "" {
			targetURL = "http://127.0.0.1:49374/mcp"
		}
		if err := validateHTTPURL(targetURL); err != nil {
			return nil, err
		}
		out, err := s.runAGY(ctx, 20*time.Second, "mcp", "add", "--type", "http", "ai-memory", targetURL)
		if err != nil {
			return &ActionResult{OK: false, Action: action, Command: "agy mcp add --type http ai-memory " + targetURL, Output: out}, err
		}
		s.InvalidateCache()
		return &ActionResult{OK: true, Action: action, Command: "agy mcp add --type http ai-memory " + targetURL, Output: out}, nil

	case "connect_toolhub_mcp":
		targetURL := strings.TrimSpace(req.URL)
		if targetURL == "" {
			targetURL = "http://127.0.0.1:" + s.cfg.Port + "/mcp"
		}
		if err := validateHTTPURL(targetURL); err != nil {
			return nil, err
		}
		out, err := s.runAGY(ctx, 20*time.Second, "mcp", "add", "--type", "http", "agy-toolhub", targetURL)
		if err != nil {
			return &ActionResult{OK: false, Action: action, Command: "agy mcp add --type http agy-toolhub " + targetURL, Output: out}, err
		}
		s.InvalidateCache()
		return &ActionResult{OK: true, Action: action, Command: "agy mcp add --type http agy-toolhub " + targetURL, Output: out}, nil

	case "install_gateway_kit":
		src := strings.TrimSpace(req.Source)
		if src == "" {
			src = DefaultGatewayKitSource
		}
		if strings.ContainsAny(src, "\x00\r\n;&|`$") {
			return nil, fmt.Errorf("origem de plugin inválida")
		}
		out, err := s.runAGY(ctx, 45*time.Second, "plugin", "install", src)
		if err != nil {
			return &ActionResult{OK: false, Action: action, Command: "agy plugin install " + src, Output: out}, err
		}
		s.InvalidateCache()
		return &ActionResult{OK: true, Action: action, Command: "agy plugin install " + src, Output: out}, nil

	default:
		return nil, fmt.Errorf("ação do Host Doctor desconhecida: %q", action)
	}
}

func validateHTTPURL(raw string) error {
	u, err := url.Parse(raw)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return fmt.Errorf("URL inválida (esperado http:// ou https://): %q", raw)
	}
	return nil
}

func buildRecommendations(cfg config.GatewaySettings, rep Report) []Recommendation {
	var recs []Recommendation
	if !rep.ExternalAIMemoryActive {
		defURL := strings.TrimSpace(cfg.AIMemoryURL)
		if defURL == "" {
			defURL = "http://127.0.0.1:49374/mcp"
		}
		recs = append(recs, Recommendation{
			ID:          "ai-memory",
			Title:       "Recomendado: Memória Persistente (ai-memory)",
			Description: "Nenhum servidor ai-memory detectado neste host. Conecte um servidor existente com 1 clique ou suba o sidecar oficial do Gateway. Enquanto isso, a memória leve SQLite FTS5 está ativa como fallback.",
			Action:      "connect_ai_memory",
			DefaultURL:  defURL,
			SidecarCmd:  "docker compose --profile memory up -d",
			Priority:    "recommended",
		})
	}
	if rep.AGYInstalled && !rep.GatewayKitInstalled {
		recs = append(recs, Recommendation{
			ID:          "gateway-kit",
			Title:       "Instalar Agent Plugin oficial (agy-gateway-kit)",
			Description: "Adiciona regras sanitizadas de Outbox, grounding e skills reutilizáveis ao AGY CLI deste host em 1 clique.",
			Action:      "install_gateway_kit",
			Priority:    "recommended",
		})
	}
	if cfg.ToolHubEnabled && rep.AGYInstalled && !rep.ToolHubMCPConfigured {
		recs = append(recs, Recommendation{
			ID:          "toolhub-mcp",
			Title:       "Conectar Tool Hub (/mcp) ao AGY CLI",
			Description: "Registra o endpoint MCP Streamable HTTP do Gateway no AGY para uso direto das tools UTCP/OpenAPI.",
			Action:      "connect_toolhub_mcp",
			DefaultURL:  "http://127.0.0.1:" + cfg.Port + "/mcp",
			Priority:    "optional",
		})
	}
	return recs
}

func extractAIMemoryMCPURL(raw string) string {
	for _, line := range strings.Split(raw, "\n") {
		trim := strings.TrimSpace(line)
		if trim == "" || strings.HasPrefix(trim, "No MCP") || strings.HasPrefix(trim, "Configured") || strings.HasPrefix(trim, "---") {
			continue
		}
		trim = strings.TrimLeft(trim, "-•* ")
		fields := strings.Fields(trim)
		if len(fields) < 2 {
			continue
		}
		name := strings.ToLower(strings.TrimRight(fields[0], ":"))
		if name == "" || name == "name" {
			continue
		}
		if !strings.Contains(name, "ai-memory") && !strings.Contains(name, "aimemory") {
			continue
		}
		for _, field := range fields[1:] {
			lowField := strings.ToLower(field)
			if strings.HasPrefix(lowField, "http://") || strings.HasPrefix(lowField, "https://") {
				if validateHTTPURL(field) == nil {
					return field
				}
			}
		}
	}
	return ""
}

func parseMCPList(raw string) []string {
	var out []string
	seen := map[string]bool{}
	for _, line := range strings.Split(raw, "\n") {
		trim := strings.TrimSpace(line)
		if trim == "" || strings.HasPrefix(trim, "No MCP") || strings.HasPrefix(trim, "Configured") || strings.HasPrefix(trim, "---") {
			continue
		}
		trim = strings.TrimLeft(trim, "-•* ")
		fields := strings.Fields(trim)
		if len(fields) == 0 {
			continue
		}
		name := strings.TrimRight(fields[0], ":")
		if name == "" || strings.EqualFold(name, "NAME") {
			continue
		}
		if !seen[name] {
			seen[name] = true
			out = append(out, name)
		}
	}
	return out
}

func parsePluginList(raw string) []string {
	var out []string
	seen := map[string]bool{}
	for _, line := range strings.Split(raw, "\n") {
		trim := strings.TrimSpace(line)
		if trim == "" || strings.HasPrefix(trim, "No plugins") || strings.HasPrefix(trim, "Installed") || strings.HasPrefix(trim, "---") {
			continue
		}
		trim = strings.TrimLeft(trim, "-•* ")
		fields := strings.Fields(trim)
		if len(fields) == 0 {
			continue
		}
		name := strings.TrimRight(fields[0], ":@")
		if name == "" || strings.EqualFold(name, "NAME") {
			continue
		}
		if !seen[name] {
			seen[name] = true
			out = append(out, name)
		}
	}
	return out
}
