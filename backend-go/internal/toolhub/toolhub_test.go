package toolhub

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	_ "modernc.org/sqlite"
)

func openTestSQLite(t *testing.T) *sql.DB {
	t.Helper()
	dbPath := filepath.Join(t.TempDir(), "toolhub_test.db")
	db, err := sql.Open("sqlite", dbPath)
	if err != nil {
		t.Fatalf("sql.Open: %v", err)
	}
	t.Cleanup(func() { _ = db.Close() })
	return db
}

func TestVaultEncryptDecryptAndRedact(t *testing.T) {
	disabled := NewVault("")
	if disabled.Enabled() {
		t.Fatalf("expected empty master key to disable vault")
	}
	if _, _, err := disabled.Encrypt("secret"); err == nil {
		t.Fatalf("expected error when vault disabled")
	}

	vault := NewVault("unit-test-master-key-123456")
	if !vault.Enabled() {
		t.Fatalf("expected vault enabled")
	}
	ct, nonce, err := vault.Encrypt("super_secret_token_999")
	if err != nil {
		t.Fatalf("Encrypt: %v", err)
	}
	plain, err := vault.Decrypt(ct, nonce)
	if err != nil || plain != "super_secret_token_999" {
		t.Fatalf("Decrypt got %q err=%v", plain, err)
	}

	redacted := RedactSecrets("Bearer super_secret_token_999 failed", []string{"super_secret_token_999"})
	if strings.Contains(redacted, "super_secret_token_999") || !strings.Contains(redacted, "<REDACTED>") {
		t.Fatalf("expected secret redacted, got %q", redacted)
	}
}

func TestSSRFValidator(t *testing.T) {
	v := NewSSRFValidator([]string{"192.168.100.0/24"})
	if err := v.ValidateURL("http://169.254.169.254/latest/meta-data"); err == nil {
		t.Fatalf("expected cloud metadata IP to be blocked")
	}
	if err := v.ValidateURL("http://127.0.0.1:8080/health"); err == nil {
		t.Fatalf("expected loopback outside allowlist to be blocked")
	}
	if err := v.ValidateURL("file:///etc/passwd"); err == nil {
		t.Fatalf("expected file:// scheme to be blocked")
	}
	if err := v.ValidateURL("http://192.168.100.50:8088/api/health"); err != nil {
		t.Fatalf("expected allowlisted LAN IP to pass, got %v", err)
	}
}

func TestImportOpenAPIJSON(t *testing.T) {
	spec := `{
		"openapi": "3.0.3",
		"info": {"title": "Demo Service", "description": "Sample API"},
		"servers": [{"url": "https://api.example.org"}],
		"paths": {
			"/items/{id}": {
				"get": {
					"operationId": "getItem",
					"summary": "Fetch item",
					"parameters": [{"name": "expand", "in": "query"}]
				},
				"post": {
					"summary": "Update item",
					"requestBody": {"content": {"application/json": {"schema": {"type": "object"}}}}
				}
			}
		}
	}`
	m, err := ImportOpenAPIJSON("", "", []byte(spec))
	if err != nil {
		t.Fatalf("ImportOpenAPIJSON: %v", err)
	}
	if m.Name != "demo_service" || len(m.Tools) != 2 {
		t.Fatalf("unexpected imported manual: %+v", m)
	}
	if m.Tools[0].Name != "get_item" || len(m.Tools[0].QueryParams) != 1 || m.Tools[0].QueryParams[0] != "expand" {
		t.Fatalf("unexpected first tool: %+v", m.Tools[0])
	}
}

func TestHubCallHITLTimeoutAndMCPServer(t *testing.T) {
	const testSecret = "secret_api_value_42"
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer "+testSecret {
			w.WriteHeader(http.StatusUnauthorized)
			_, _ = w.Write([]byte("unauthorized"))
			return
		}
		if r.Method == http.MethodPost {
			w.WriteHeader(http.StatusCreated)
			_, _ = w.Write([]byte(`{"created":true,"echo_token":"` + testSecret + `"}`))
			return
		}
		_, _ = w.Write([]byte(`{"status":"ok","item":"` + r.URL.Path + `"}`))
	}))
	defer srv.Close()

	sqlDB := openTestSQLite(t)
	hub, err := NewHub(sqlDB, HubConfig{
		LANAllowlist: []string{"127.0.0.1/32"},
		MasterKey:    "test-master-key-for-toolhub",
		ApprovalTimeout: func() int {
			return 1
		},
	})
	if err != nil {
		t.Fatalf("NewHub: %v", err)
	}

	ct, nonce, err := hub.Vault().Encrypt(testSecret)
	if err != nil {
		t.Fatalf("Encrypt: %v", err)
	}
	if err := hub.Store().PutSecret("DEMO_TOKEN", ct, nonce); err != nil {
		t.Fatalf("PutSecret: %v", err)
	}

	_, err = hub.Store().UpsertManual("", Manual{
		Name:        "demo",
		Description: "Demo API",
		BaseURL:     srv.URL,
		Auth:        AuthConfig{Type: "bearer", Token: "${SECRET:DEMO_TOKEN}"},
		Tools: []ToolDef{
			{Name: "demo_get", Description: "Read item", Method: "GET", Path: "/items/{id}"},
			{Name: "demo_create", Description: "Create item", Method: "POST", Path: "/items"},
		},
	}, true, "ui")
	if err != nil {
		t.Fatalf("UpsertManual: %v", err)
	}

	// 1. Safe GET auto-approved
	res, err := hub.CallTool(context.Background(), CallRequest{
		ToolName: "demo_get",
		Args:     map[string]any{"id": "123"},
		Actor:    "test",
		Source:   "rest",
	})
	if err != nil || res.HTTPStatus != 200 || !strings.Contains(res.Body, "/items/123") {
		t.Fatalf("demo_get failed: res=%+v err=%v", res, err)
	}

	// 2. Mutating POST times out fail-closed when unapproved and reports actual timeout
	if _, err := hub.CallTool(context.Background(), CallRequest{
		ToolName: "demo_create",
		Args:     map[string]any{"name": "alpha"},
		Actor:    "test",
		Source:   "mcp",
	}); err == nil || !strings.Contains(err.Error(), "fail-closed") || !strings.Contains(err.Error(), "1s") {
		t.Fatalf("expected fail-closed 1s timeout error, got %v", err)
	}

	// 3. Mutating POST succeeds when approved & redacts secret in body
	doneCh := make(chan *CallResult, 1)
	errCh := make(chan error, 1)
	go func() {
		r, e := hub.CallTool(context.Background(), CallRequest{
			ToolName: "demo_create",
			Args:     map[string]any{"name": "beta"},
			Actor:    "test",
			Source:   "mcp",
		})
		doneCh <- r
		errCh <- e
	}()

	var pendingID string
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		list := hub.ListPendingApprovals()
		if len(list) == 1 {
			pendingID = list[0].ID
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	if pendingID == "" {
		t.Fatalf("expected pending approval to appear")
	}
	if err := hub.RespondApproval(pendingID, true, "admin"); err != nil {
		t.Fatalf("RespondApproval: %v", err)
	}
	postRes := <-doneCh
	postErr := <-errCh
	if postErr != nil || postRes.HTTPStatus != 201 {
		t.Fatalf("approved POST failed: res=%+v err=%v", postRes, postErr)
	}
	if strings.Contains(postRes.Body, testSecret) || !strings.Contains(postRes.Body, "<REDACTED>") {
		t.Fatalf("expected secret redacted from response body, got %q", postRes.Body)
	}

	// 4. MCP Streamable HTTP tools/list returns 3 meta-tools and tools/call works
	listReq := httptest.NewRequest(http.MethodPost, "/mcp", bytes.NewBufferString(`{"jsonrpc":"2.0","id":1,"method":"tools/list"}`))
	listRec := httptest.NewRecorder()
	hub.ServeHTTP(listRec, listReq)
	if listRec.Code != http.StatusOK || !strings.Contains(listRec.Body.String(), "hub_search") || !strings.Contains(listRec.Body.String(), "hub_call") {
		t.Fatalf("unexpected MCP tools/list response: %d %s", listRec.Code, listRec.Body.String())
	}

	callPayload, _ := json.Marshal(map[string]any{
		"jsonrpc": "2.0",
		"id":      2,
		"method":  "tools/call",
		"params": map[string]any{
			"name":      "hub_search",
			"arguments": map[string]any{"query": "demo"},
		},
	})
	callReq := httptest.NewRequest(http.MethodPost, "/mcp", bytes.NewReader(callPayload))
	callRec := httptest.NewRecorder()
	hub.ServeHTTP(callRec, callReq)
	if callRec.Code != http.StatusOK || !strings.Contains(callRec.Body.String(), "demo_get") {
		t.Fatalf("unexpected MCP hub_search response: %d %s", callRec.Code, callRec.Body.String())
	}

	audits, err := hub.Store().ListAudit(10)
	if err != nil || len(audits) < 3 {
		t.Fatalf("expected at least 3 audit entries, got %d err=%v", len(audits), err)
	}
}
