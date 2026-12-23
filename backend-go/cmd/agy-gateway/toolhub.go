package main

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"

	"github.com/Phoenix7290/agy-mobile-gateway/backend-go/internal/automation"
	"github.com/Phoenix7290/agy-mobile-gateway/backend-go/internal/config"
	"github.com/Phoenix7290/agy-mobile-gateway/backend-go/internal/db"
	"github.com/Phoenix7290/agy-mobile-gateway/backend-go/internal/doctor"
	"github.com/Phoenix7290/agy-mobile-gateway/backend-go/internal/jobs"
	"github.com/Phoenix7290/agy-mobile-gateway/backend-go/internal/memory"
	"github.com/Phoenix7290/agy-mobile-gateway/backend-go/internal/toolhub"
)

func initToolHub(cfg config.GatewaySettings, store *db.GatewayDB, mgr *jobs.Manager, notifier *automation.Notifier, memStore *memory.Store, docSvc *doctor.Service) *toolhub.Hub {
	if !cfg.ToolHubEnabled || store == nil || store.RawDB() == nil {
		return nil
	}
	var extFn func(context.Context) bool
	if docSvc != nil {
		extFn = docSvc.IsExternalAIMemoryActive
	}
	hub, err := toolhub.NewHub(store.RawDB(), toolhub.HubConfig{
		ManualsDir:             cfg.ToolHubManualsDir,
		LANAllowlist:           cfg.ToolHubLANAllowlist,
		MasterKey:              cfg.GatewayMasterKey,
		MemoryStore:            memStore,
		ExternalAIMemoryActive: extFn,
		ApprovalTimeout: func() int {
			if v, ok := store.GetSettingInt("hitl_approval_timeout_sec"); ok && v > 0 {
				return v
			}
			if cfg.HitlApprovalTimeoutSec > 0 {
				return cfg.HitlApprovalTimeoutSec
			}
			return 120
		},
		OnApprovalNeeded: func(p toolhub.PendingApproval) {
			if notifier == nil {
				return
			}
			notifier.Dispatch(context.Background(), automation.AlertInput{
				Source:   "toolhub",
				Severity: "warning",
				Title:    "Tool Hub aguarda aprovação",
				Message:  fmt.Sprintf("%s %s (%s)", p.Method, p.ToolName, p.ManualName),
				Priority: "high",
			})
		},
	})
	if err != nil {
		return nil
	}
	if mgr != nil {
		mgr.SetToolHub(hub)
	}
	return hub
}

func registerToolHubRoutes(mux *http.ServeMux, hub *toolhub.Hub) {
	if hub == nil {
		return
	}

	mux.HandleFunc("GET /api/toolhub/summary", func(w http.ResponseWriter, _ *http.Request) {
		summary, err := hub.Summary()
		if err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]string{"detail": err.Error()})
			return
		}
		writeJSON(w, http.StatusOK, summary)
	})

	mux.HandleFunc("GET /api/toolhub/manuals", func(w http.ResponseWriter, _ *http.Request) {
		items, err := hub.ListAllManuals()
		if err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]string{"detail": err.Error()})
			return
		}
		if items == nil {
			items = []toolhub.StoredManual{}
		}
		writeJSON(w, http.StatusOK, items)
	})

	mux.HandleFunc("POST /api/toolhub/manuals", func(w http.ResponseWriter, req *http.Request) {
		var body struct {
			ID      string         `json:"id"`
			Enabled *bool          `json:"enabled"`
			Source  string         `json:"source"`
			Manual  toolhub.Manual `json:"manual"`
		}
		if err := json.NewDecoder(io.LimitReader(req.Body, 1<<20)).Decode(&body); err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]string{"detail": "JSON inválido"})
			return
		}
		enabled := true
		if body.Enabled != nil {
			enabled = *body.Enabled
		}
		saved, err := hub.Store().UpsertManual(body.ID, body.Manual, enabled, body.Source)
		if err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]string{"detail": err.Error()})
			return
		}
		writeJSON(w, http.StatusOK, saved)
	})

	mux.HandleFunc("PUT /api/toolhub/manuals/{id}", func(w http.ResponseWriter, req *http.Request) {
		id := strings.TrimSpace(req.PathValue("id"))
		var body struct {
			Enabled *bool          `json:"enabled"`
			Source  string         `json:"source"`
			Manual  toolhub.Manual `json:"manual"`
		}
		if err := json.NewDecoder(io.LimitReader(req.Body, 1<<20)).Decode(&body); err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]string{"detail": "JSON inválido"})
			return
		}
		enabled := true
		if body.Enabled != nil {
			enabled = *body.Enabled
		}
		saved, err := hub.Store().UpsertManual(id, body.Manual, enabled, body.Source)
		if err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]string{"detail": err.Error()})
			return
		}
		writeJSON(w, http.StatusOK, saved)
	})

	mux.HandleFunc("DELETE /api/toolhub/manuals/{id}", func(w http.ResponseWriter, req *http.Request) {
		id := strings.TrimSpace(req.PathValue("id"))
		if err := hub.Store().DeleteManual(id); err != nil {
			if errors.Is(err, sql.ErrNoRows) {
				writeJSON(w, http.StatusNotFound, map[string]string{"detail": "Manual não encontrado"})
				return
			}
			writeJSON(w, http.StatusInternalServerError, map[string]string{"detail": err.Error()})
			return
		}
		writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
	})

	mux.HandleFunc("POST /api/toolhub/import-openapi", func(w http.ResponseWriter, req *http.Request) {
		var body struct {
			Name    string `json:"name"`
			BaseURL string `json:"base_url"`
			Spec    string `json:"spec"`
		}
		if err := json.NewDecoder(io.LimitReader(req.Body, 2<<20)).Decode(&body); err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]string{"detail": "JSON inválido"})
			return
		}
		manual, err := toolhub.ImportOpenAPIJSON(body.Name, body.BaseURL, []byte(body.Spec))
		if err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]string{"detail": err.Error()})
			return
		}
		saved, err := hub.Store().UpsertManual("", *manual, true, "openapi")
		if err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]string{"detail": err.Error()})
			return
		}
		writeJSON(w, http.StatusOK, saved)
	})

	mux.HandleFunc("GET /api/toolhub/templates", func(w http.ResponseWriter, _ *http.Request) {
		writeJSON(w, http.StatusOK, toolhub.ListTemplates())
	})

	mux.HandleFunc("POST /api/toolhub/templates/{name}/install", func(w http.ResponseWriter, req *http.Request) {
		name := strings.TrimSpace(req.PathValue("name"))
		tpl, ok := toolhub.GetTemplate(name)
		if !ok {
			writeJSON(w, http.StatusNotFound, map[string]string{"detail": "Template não encontrado"})
			return
		}
		var body struct {
			BaseURL string `json:"base_url"`
		}
		_ = json.NewDecoder(io.LimitReader(req.Body, 64<<10)).Decode(&body)
		if strings.TrimSpace(body.BaseURL) != "" {
			tpl.BaseURL = strings.TrimSpace(body.BaseURL)
		}
		saved, err := hub.Store().UpsertManual("", *tpl, true, "template")
		if err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]string{"detail": err.Error()})
			return
		}
		writeJSON(w, http.StatusOK, saved)
	})

	mux.HandleFunc("GET /api/toolhub/tools", func(w http.ResponseWriter, req *http.Request) {
		q := req.URL.Query().Get("q")
		manual := req.URL.Query().Get("manual")
		limit, _ := strconv.Atoi(req.URL.Query().Get("limit"))
		items, err := hub.SearchTools(q, manual, limit)
		if err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]string{"detail": err.Error()})
			return
		}
		if items == nil {
			items = []toolhub.ToolSearchResult{}
		}
		writeJSON(w, http.StatusOK, items)
	})

	mux.HandleFunc("POST /api/toolhub/tools/{name}/call", func(w http.ResponseWriter, req *http.Request) {
		toolName := strings.TrimSpace(req.PathValue("name"))
		var body struct {
			Args        map[string]any `json:"args"`
			Actor       string         `json:"actor"`
			Source      string         `json:"source"`
			PreApproved bool           `json:"pre_approved"`
		}
		if err := json.NewDecoder(io.LimitReader(req.Body, 512<<10)).Decode(&body); err != nil && !errors.Is(err, io.EOF) {
			writeJSON(w, http.StatusBadRequest, map[string]string{"detail": "JSON inválido"})
			return
		}
		source := strings.TrimSpace(body.Source)
		if source == "" {
			source = "rest"
		}
		actor := strings.TrimSpace(body.Actor)
		if actor == "" {
			actor = "gateway"
		}
		// Only allow pre_approved bypass for direct interactive PWA UI calls, never automated/federated callers.
		allowPreApproved := body.PreApproved && strings.EqualFold(source, "ui") && strings.EqualFold(actor, "pwa")
		res, err := hub.CallTool(req.Context(), toolhub.CallRequest{
			ToolName:    toolName,
			Args:        body.Args,
			Actor:       actor,
			Source:      source,
			IsAdmin:     true,
			PreApproved: allowPreApproved,
		})
		if err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]string{"detail": err.Error()})
			return
		}
		writeJSON(w, http.StatusOK, res)
	})

	mux.HandleFunc("GET /api/toolhub/secrets", func(w http.ResponseWriter, _ *http.Request) {
		items, err := hub.Store().ListSecretKeys()
		if err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]string{"detail": err.Error()})
			return
		}
		if items == nil {
			items = []toolhub.SecretMeta{}
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"vault_enabled": hub.Vault().Enabled(),
			"keys":          items,
		})
	})

	mux.HandleFunc("PUT /api/toolhub/secrets/{key}", func(w http.ResponseWriter, req *http.Request) {
		key := strings.TrimSpace(req.PathValue("key"))
		var body struct {
			Value string `json:"value"`
		}
		if err := json.NewDecoder(io.LimitReader(req.Body, 64<<10)).Decode(&body); err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]string{"detail": "JSON inválido"})
			return
		}
		ct, nonce, err := hub.Vault().Encrypt(body.Value)
		if err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]string{"detail": err.Error()})
			return
		}
		if err := hub.Store().PutSecret(key, ct, nonce); err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]string{"detail": err.Error()})
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"ok": true, "key_name": key})
	})

	mux.HandleFunc("DELETE /api/toolhub/secrets/{key}", func(w http.ResponseWriter, req *http.Request) {
		key := strings.TrimSpace(req.PathValue("key"))
		if err := hub.Store().DeleteSecret(key); err != nil {
			if errors.Is(err, sql.ErrNoRows) {
				writeJSON(w, http.StatusNotFound, map[string]string{"detail": "Chave não encontrada"})
				return
			}
			writeJSON(w, http.StatusInternalServerError, map[string]string{"detail": err.Error()})
			return
		}
		writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
	})

	mux.HandleFunc("GET /api/toolhub/mcp-servers", func(w http.ResponseWriter, _ *http.Request) {
		items, err := hub.Store().ListMCPServers()
		if err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]string{"detail": err.Error()})
			return
		}
		if items == nil {
			items = []toolhub.MCPServerEntry{}
		}
		writeJSON(w, http.StatusOK, items)
	})

	mux.HandleFunc("POST /api/toolhub/mcp-servers", func(w http.ResponseWriter, req *http.Request) {
		var entry toolhub.MCPServerEntry
		if err := json.NewDecoder(io.LimitReader(req.Body, 256<<10)).Decode(&entry); err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]string{"detail": "JSON inválido"})
			return
		}
		saved, err := hub.Store().UpsertMCPServer(entry)
		if err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]string{"detail": err.Error()})
			return
		}
		writeJSON(w, http.StatusOK, saved)
	})

	mux.HandleFunc("DELETE /api/toolhub/mcp-servers/{id}", func(w http.ResponseWriter, req *http.Request) {
		id := strings.TrimSpace(req.PathValue("id"))
		if err := hub.Store().DeleteMCPServer(id); err != nil {
			if errors.Is(err, sql.ErrNoRows) {
				writeJSON(w, http.StatusNotFound, map[string]string{"detail": "Servidor MCP não encontrado"})
				return
			}
			writeJSON(w, http.StatusInternalServerError, map[string]string{"detail": err.Error()})
			return
		}
		writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
	})

	mux.HandleFunc("GET /api/toolhub/approvals", func(w http.ResponseWriter, _ *http.Request) {
		items := hub.ListPendingApprovals()
		if items == nil {
			items = []toolhub.PendingApproval{}
		}
		writeJSON(w, http.StatusOK, items)
	})

	mux.HandleFunc("POST /api/toolhub/approvals/{id}/respond", func(w http.ResponseWriter, req *http.Request) {
		id := strings.TrimSpace(req.PathValue("id"))
		var body struct {
			Approved bool   `json:"approved"`
			Actor    string `json:"actor"`
		}
		if err := json.NewDecoder(io.LimitReader(req.Body, 16<<10)).Decode(&body); err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]string{"detail": "JSON inválido"})
			return
		}
		actor := strings.TrimSpace(body.Actor)
		if actor == "" {
			actor = "pwa-operator"
		}
		if err := hub.RespondApproval(id, body.Approved, actor); err != nil {
			writeJSON(w, http.StatusNotFound, map[string]string{"detail": err.Error()})
			return
		}
		writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
	})

	mux.HandleFunc("GET /api/toolhub/audit", func(w http.ResponseWriter, req *http.Request) {
		limit, _ := strconv.Atoi(req.URL.Query().Get("limit"))
		items, err := hub.Store().ListAudit(limit)
		if err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]string{"detail": err.Error()})
			return
		}
		if items == nil {
			items = []toolhub.AuditEntry{}
		}
		writeJSON(w, http.StatusOK, items)
	})

	// MCP Streamable HTTP (2025-03-26) endpoint protected by Gateway auth middleware
	mux.Handle("/mcp", hub)
}
