package main

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/Phoenix7290/agy-mobile-gateway/backend-go/internal/auth"
	"github.com/Phoenix7290/agy-mobile-gateway/backend-go/internal/automation"
	"github.com/Phoenix7290/agy-mobile-gateway/backend-go/internal/config"
	"github.com/Phoenix7290/agy-mobile-gateway/backend-go/internal/db"
	"github.com/Phoenix7290/agy-mobile-gateway/backend-go/internal/jobs"
	"github.com/Phoenix7290/agy-mobile-gateway/backend-go/internal/runner"
)

func newProtectedTestHandler(t *testing.T, extraEnv map[string]string) http.Handler {
	t.Helper()
	tmpDir := t.TempDir()
	t.Setenv("GATEWAY_MODE", "standalone")
	t.Setenv("ENABLE_WOL", "false")
	t.Setenv("DATA_DIR", tmpDir)
	t.Setenv("GATEWAY_AUTH_TOKEN", "test-gateway-token-999")
	t.Setenv("WEBHOOK_SECRET", "")
	t.Setenv("WHATSAPP_WEBHOOK_SECRET", "")
	t.Setenv("TELEGRAM_WEBHOOK_SECRET", "")
	for k, v := range extraEnv {
		t.Setenv(k, v)
	}
	cfg := config.Load()
	store, err := db.Open(tmpDir + "/gateway.db")
	if err != nil {
		t.Fatalf("db.Open: %v", err)
	}
	t.Cleanup(func() { _ = store.Close() })
	r := runner.Create(cfg)
	mgr := jobs.NewManager(cfg, store, r)
	wd := &watchdogState{}
	notifier := automation.NewNotifier(store)
	sched := automation.NewScheduler(cfg, store, r, mgr, notifier)
	return buildProtectedHandler(cfg, store, r, mgr, wd, notifier, sched)
}

func TestSecurity_WebhooksFailClosedWhenSecretEmpty(t *testing.T) {
	handler := newProtectedTestHandler(t, map[string]string{
		"ENABLE_WEBHOOKS":           "true",
		"ENABLE_WHATSAPP_BOT":       "true",
		"ENABLE_DISCORD_BOT":        "true",
		"ENABLE_TELEGRAM_BOT":       "true",
		"TELEGRAM_MODE":             "webhook",
		"WHATSAPP_ALLOWED_NUMBERS":  "5500999990000",
		"DISCORD_ALLOWED_USER_IDS":  "111111111111111111",
		"TELEGRAM_ALLOWED_CHAT_IDS": "777888",
	})

	cases := []struct {
		name string
		path string
		body string
	}{
		{"whatsapp_empty_secret", "/api/bot/whatsapp/webhook", `{"data":{"key":{"remoteJid":"5500999990000@s.whatsapp.net","fromMe":false},"message":{"conversation":"oi"}}}`},
		{"discord_empty_secret", "/api/bot/discord/dm", `{"user_id":"111111111111111111","is_dm":true,"prompt":"oi"}`},
		{"telegram_empty_secret", "/api/bot/telegram/webhook", `{"update_id":1,"message":{"message_id":1,"chat":{"id":777888,"type":"private"},"from":{"id":777888},"text":"oi"}}`},
		{"webhook_prompt_empty_secret", "/api/webhook/prompt", `{"prompt":"oi"}`},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			rec := httptest.NewRecorder()
			req := httptest.NewRequest(http.MethodPost, tc.path, strings.NewReader(tc.body))
			req.Header.Set("Content-Type", "application/json")
			handler.ServeHTTP(rec, req)
			if rec.Code != http.StatusUnauthorized {
				t.Fatalf("%s: expected 401 fail-closed when secret empty, got %d body=%s", tc.name, rec.Code, rec.Body.String())
			}
		})
	}
}

func TestSecurity_WhatsAppRejectsQueryParamSecret(t *testing.T) {
	handler := newProtectedTestHandler(t, map[string]string{
		"ENABLE_WHATSAPP_BOT":      "true",
		"WHATSAPP_WEBHOOK_SECRET":  "super-wa-secret",
		"WHATSAPP_ALLOWED_NUMBERS": "5500999990000",
	})
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/api/bot/whatsapp/webhook?secret=super-wa-secret", strings.NewReader(`{}`))
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("expected query-string secret to be rejected (401), got %d", rec.Code)
	}
}

func TestSecurity_WebhookPromptRejectsInvalidPermissionMode(t *testing.T) {
	handler := newProtectedTestHandler(t, map[string]string{
		"ENABLE_WEBHOOKS": "true",
		"WEBHOOK_SECRET":  "wh-secret-ok",
	})
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/api/webhook/prompt", strings.NewReader(`{"prompt":"hello","permission_mode":"root_godmode"}`))
	req.Header.Set("Authorization", "Bearer wh-secret-ok")
	req.Header.Set("Content-Type", "application/json")
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for invalid permission_mode, got %d body=%s", rec.Code, rec.Body.String())
	}
}

func TestSecurity_LoginRateLimitLockout(t *testing.T) {
	handler := newProtectedTestHandler(t, nil)
	for i := 1; i <= 5; i++ {
		rec := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodPost, "/api/auth/login", strings.NewReader(`{"pin":"0000"}`))
		req.RemoteAddr = "198.51.100.42:54321"
		handler.ServeHTTP(rec, req)
		if rec.Code != http.StatusUnauthorized {
			t.Fatalf("attempt %d: expected 401, got %d", i, rec.Code)
		}
	}
	lockedRec := httptest.NewRecorder()
	lockedReq := httptest.NewRequest(http.MethodPost, "/api/auth/login", strings.NewReader(`{"token":"test-gateway-token-999"}`))
	lockedReq.RemoteAddr = "198.51.100.42:54321"
	handler.ServeHTTP(lockedRec, lockedReq)
	if lockedRec.Code != http.StatusTooManyRequests {
		t.Fatalf("expected 429 lockout after 5 failures, got %d", lockedRec.Code)
	}
	if lockedRec.Header().Get("Retry-After") == "" {
		t.Fatal("expected Retry-After header on 429 lockout")
	}
}

func TestSecurity_TerminalWSOriginValidationAndAuth(t *testing.T) {
	handler := newProtectedTestHandler(t, map[string]string{
		"TTYD_WS_URL": "ws://127.0.0.1:7681/terminal/ws",
	})

	// 1. Unauthenticated access must return 401
	unauthRec := httptest.NewRecorder()
	unauthReq := httptest.NewRequest(http.MethodGet, "http://gateway.local:8088/terminal/ws", nil)
	handler.ServeHTTP(unauthRec, unauthReq)
	if unauthRec.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 for unauthenticated /terminal/ws, got %d", unauthRec.Code)
	}

	// 2. Authenticated cross-origin WebSocket upgrade must return 403 (anti-CSWSH)
	cswshRec := httptest.NewRecorder()
	cswshReq := httptest.NewRequest(http.MethodGet, "http://gateway.local:8088/terminal/ws", nil)
	cswshReq.Header.Set("Authorization", "Bearer test-gateway-token-999")
	cswshReq.Header.Set("Origin", "https://evil.attacker.example")
	handler.ServeHTTP(cswshRec, cswshReq)
	if cswshRec.Code != http.StatusForbidden {
		t.Fatalf("expected 403 for cross-origin /terminal/ws, got %d", cswshRec.Code)
	}
}

func TestSecurity_GlobalHeadersAndUntrustedForwardedProto(t *testing.T) {
	handler := newProtectedTestHandler(t, nil)

	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/api/health", nil)
	req.RemoteAddr = "203.0.113.10:12345"
	req.Header.Set("X-Forwarded-Proto", "https")
	handler.ServeHTTP(rec, req)

	if rec.Header().Get("X-Content-Type-Options") != "nosniff" {
		t.Fatalf("missing X-Content-Type-Options: nosniff")
	}
	if rec.Header().Get("X-Frame-Options") != "DENY" {
		t.Fatalf("missing X-Frame-Options: DENY")
	}
	if rec.Header().Get("Cache-Control") != "no-store" {
		t.Fatalf("missing Cache-Control: no-store on /api/*")
	}
	if !strings.Contains(rec.Header().Get("Content-Security-Policy"), "default-src 'self'") {
		t.Fatalf("missing strict CSP header: %q", rec.Header().Get("Content-Security-Policy"))
	}

	// Untrusted public IP must not spoof Secure cookie via X-Forwarded-Proto
	loginRec := httptest.NewRecorder()
	loginReq := httptest.NewRequest(http.MethodPost, "/api/auth/login", strings.NewReader(`{"token":"test-gateway-token-999"}`))
	loginReq.RemoteAddr = "203.0.113.10:12345"
	loginReq.Header.Set("X-Forwarded-Proto", "https")
	handler.ServeHTTP(loginRec, loginReq)
	for _, c := range loginRec.Result().Cookies() {
		if c.Name == "agy_session" && c.Secure {
			t.Fatal("untrusted public client should not spoof X-Forwarded-Proto=https")
		}
	}
	_ = auth.ClientIP(loginReq)
}
