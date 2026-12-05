package toolhub

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"io"
	"net/url"
	"os"
	"regexp"
	"strings"
)

var (
	placeholderPattern = regexp.MustCompile(`\$\{(SECRET:)?([A-Za-z_][A-Za-z0-9_]*)\}`)
	ErrVaultDisabled   = errors.New("GATEWAY_MASTER_KEY não configurada; cofre de segredos indisponível")

	blockedEnvTokens = []string{
		"GATEWAY_", "WEBHOOK_", "AUTH_", "MASTER_KEY", "TELEGRAM_", "WHATSAPP_",
		"DISCORD_", "COCKPIT_", "SSH_", "TTYD_", "SECRET", "TOKEN", "KEY",
		"PASS", "PWD", "COOKIE", "CREDENTIAL", "PRIVATE", "AWS_", "GOOGLE_",
		"OPENAI_", "ANTHROPIC_", "GEMINI_", "GITHUB_", "GH_", "DATABASE_", "DB_",
	}
)

// IsSafeToolHubEnvVar reports whether an environment variable name is permitted for
// non-secret Tool Hub template expansion. Only TOOLHUB_ENV_* and safe *_BASE_URL
// variables are allowed; internal gateway secrets and credentials are always blocked.
func IsSafeToolHubEnvVar(name string) bool {
	upper := strings.ToUpper(strings.TrimSpace(name))
	if upper == "" {
		return false
	}
	for _, blocked := range blockedEnvTokens {
		if strings.Contains(upper, blocked) {
			return false
		}
	}
	return strings.HasPrefix(upper, "TOOLHUB_ENV_") || strings.HasSuffix(upper, "_BASE_URL")
}

// SafeEnvLookup resolves only explicitly allowlisted non-secret environment variables
// for Tool Hub templates, preventing exfiltration of internal process secrets.
func SafeEnvLookup(name string) (string, bool) {
	if !IsSafeToolHubEnvVar(name) {
		return "", false
	}
	return os.LookupEnv(name)
}

// VaultKeyWarning returns a non-empty warning message when a configured master key
// has weak length (<32 characters).
func VaultKeyWarning(masterKey string) string {
	trimmed := strings.TrimSpace(masterKey)
	if trimmed != "" && len(trimmed) < 32 {
		return "GATEWAY_MASTER_KEY curta (<32 caracteres); use pelo menos 32 bytes aleatórios de alta entropia"
	}
	return ""
}

// Vault provides AES-256-GCM encryption for stored Tool Hub secrets.
type Vault struct {
	key []byte
}

// NewVault derives a 256-bit AES key from masterKey when non-empty.
func NewVault(masterKey string) *Vault {
	trimmed := strings.TrimSpace(masterKey)
	if trimmed == "" {
		return &Vault{}
	}
	sum := sha256.Sum256([]byte(trimmed))
	return &Vault{key: sum[:]}
}

// Enabled reports whether the AES-GCM vault has a configured master key.
func (v *Vault) Enabled() bool {
	return v != nil && len(v.key) == 32
}

// Encrypt encrypts plaintext using AES-256-GCM and returns base64 ciphertext and nonce.
func (v *Vault) Encrypt(plaintext string) (ciphertextB64, nonceB64 string, err error) {
	if !v.Enabled() {
		return "", "", ErrVaultDisabled
	}
	block, err := aes.NewCipher(v.key)
	if err != nil {
		return "", "", err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return "", "", err
	}
	nonce := make([]byte, gcm.NonceSize())
	if _, err := io.ReadFull(rand.Reader, nonce); err != nil {
		return "", "", err
	}
	sealed := gcm.Seal(nil, nonce, []byte(plaintext), nil)
	return base64.StdEncoding.EncodeToString(sealed), base64.StdEncoding.EncodeToString(nonce), nil
}

// Decrypt decrypts base64 ciphertext and nonce back to plaintext.
func (v *Vault) Decrypt(ciphertextB64, nonceB64 string) (string, error) {
	if !v.Enabled() {
		return "", ErrVaultDisabled
	}
	rawCT, err := base64.StdEncoding.DecodeString(ciphertextB64)
	if err != nil {
		return "", err
	}
	nonce, err := base64.StdEncoding.DecodeString(nonceB64)
	if err != nil {
		return "", err
	}
	block, err := aes.NewCipher(v.key)
	if err != nil {
		return "", err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return "", err
	}
	plain, err := gcm.Open(nil, nonce, rawCT, nil)
	if err != nil {
		return "", err
	}
	return string(plain), nil
}

// ResolvePlaceholders expands ${ENV_VAR} and ${SECRET:key} in input, returning resolved string,
// all resolved secret values (for redaction), and any missing variable names.
func ResolvePlaceholders(
	input string,
	envLookup func(string) (string, bool),
	secretLookup func(string) (string, bool),
) (resolved string, secrets []string, missing []string) {
	if input == "" {
		return "", nil, nil
	}
	seenMissing := map[string]bool{}
	out := placeholderPattern.ReplaceAllStringFunc(input, func(match string) string {
		parts := placeholderPattern.FindStringSubmatch(match)
		if len(parts) < 3 {
			return match
		}
		isSecret := parts[1] == "SECRET:"
		name := parts[2]
		if isSecret {
			if secretLookup != nil {
				if val, ok := secretLookup(name); ok && val != "" {
					secrets = append(secrets, val)
					return val
				}
			}
			if !seenMissing["SECRET:"+name] {
				seenMissing["SECRET:"+name] = true
				missing = append(missing, "SECRET:"+name)
			}
			return ""
		}
		if envLookup != nil {
			if val, ok := envLookup(name); ok && strings.TrimSpace(val) != "" {
				secrets = append(secrets, val)
				return val
			}
		}
		if secretLookup != nil {
			if val, ok := secretLookup(name); ok && val != "" {
				secrets = append(secrets, val)
				return val
			}
		}
		if !seenMissing[name] {
			seenMissing[name] = true
			missing = append(missing, name)
		}
		return ""
	})
	return out, secrets, missing
}

// RedactSecrets replaces any resolved secret values (>=4 chars) and their common
// URL/Base64 encodings in text with <REDACTED>.
func RedactSecrets(text string, secrets []string) string {
	if text == "" || len(secrets) == 0 {
		return text
	}
	out := text
	for _, s := range secrets {
		if len(s) < 4 {
			continue
		}
		variants := []string{
			s,
			url.QueryEscape(s),
			url.PathEscape(s),
			base64.StdEncoding.EncodeToString([]byte(s)),
			base64.RawStdEncoding.EncodeToString([]byte(s)),
		}
		for _, v := range variants {
			if len(v) >= 4 {
				out = strings.ReplaceAll(out, v, "<REDACTED>")
			}
		}
	}
	return out
}
