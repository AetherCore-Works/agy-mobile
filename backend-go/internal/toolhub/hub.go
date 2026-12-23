package toolhub

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/Phoenix7290/agy-mobile-gateway/backend-go/internal/memory"
	"github.com/google/uuid"
)

const maxResponseBytes = 16 * 1024

var pathParamPattern = regexp.MustCompile(`\{([A-Za-z_][A-Za-z0-9_]*)\}`)

// HubConfig configures the central Tool Hub runtime.
type HubConfig struct {
	ManualsDir             string
	LANAllowlist           []string
	MasterKey              string
	ApprovalTimeout        func() int
	OnApprovalNeeded       func(PendingApproval)
	MemoryStore            *memory.Store
	ExternalAIMemoryActive func(context.Context) bool
}

type approvalWaiter struct {
	entry PendingApproval
	ch    chan approvalDecision
}

type approvalDecision struct {
	approved bool
	actor    string
}

// Hub coordinates UTCP manuals, encrypted secrets, SSRF guardrails, HITL approvals, and audit logs.
type Hub struct {
	store           *Store
	vault           *Vault
	ssrf            *SSRFValidator
	httpClient      *http.Client
	manualsDir      string
	lanAllowlist    []string
	approvalTimeout func() int
	onNotify        func(PendingApproval)
	memStore        *memory.Store
	extMemActive    func(context.Context) bool

	mu      sync.Mutex
	pending map[string]*approvalWaiter
}

// NewHub initializes a Tool Hub backed by sqlDB.
func NewHub(sqlDB *sql.DB, cfg HubConfig) (*Hub, error) {
	store, err := NewStore(sqlDB)
	if err != nil {
		return nil, err
	}
	ssrf := NewSSRFValidator(cfg.LANAllowlist)
	return &Hub{
		store:           store,
		vault:           NewVault(cfg.MasterKey),
		ssrf:            ssrf,
		httpClient:      ssrf.SafeHTTPClient(20 * time.Second),
		manualsDir:      strings.TrimSpace(cfg.ManualsDir),
		lanAllowlist:    append([]string(nil), cfg.LANAllowlist...),
		approvalTimeout: cfg.ApprovalTimeout,
		onNotify:        cfg.OnApprovalNeeded,
		memStore:        cfg.MemoryStore,
		extMemActive:    cfg.ExternalAIMemoryActive,
		pending:         map[string]*approvalWaiter{},
	}, nil
}

// Store exposes the underlying SQLite store.
func (h *Hub) Store() *Store { return h.store }

// Vault exposes the AES-256-GCM vault.
func (h *Hub) Vault() *Vault { return h.vault }

// SetHTTPClient overrides the HTTP client (primarily for testing).
func (h *Hub) SetHTTPClient(c *http.Client) {
	if c != nil {
		h.httpClient = c
	}
}

func (h *Hub) lookupSecret(key string) (string, bool) {
	if h.vault == nil || !h.vault.Enabled() {
		return "", false
	}
	ct, nonce, ok := h.store.GetSecretCipher(key)
	if !ok {
		return "", false
	}
	plain, err := h.vault.Decrypt(ct, nonce)
	if err != nil {
		return "", false
	}
	return plain, true
}

func (h *Hub) inspectManualConfig(m Manual) (configured bool, missing []string) {
	seen := map[string]bool{}
	collect := func(s string) {
		if s == "" {
			return
		}
		_, _, miss := ResolvePlaceholders(s, SafeEnvLookup, h.lookupSecret)
		for _, k := range miss {
			if !seen[k] {
				seen[k] = true
				missing = append(missing, k)
			}
		}
	}
	collect(m.BaseURL)
	collect(m.Auth.Token)
	collect(m.Auth.Value)
	for _, v := range m.Headers {
		collect(v)
	}
	return len(missing) == 0, missing
}

// ListAllManuals merges SQLite manuals with optional read-only disk manuals from ManualsDir.
func (h *Hub) ListAllManuals() ([]StoredManual, error) {
	dbList, err := h.store.ListManuals()
	if err != nil {
		return nil, err
	}
	seenNames := map[string]bool{}
	for i := range dbList {
		seenNames[dbList[i].Name] = true
		cfgOK, miss := h.inspectManualConfig(dbList[i].Manual)
		dbList[i].Configured = cfgOK
		dbList[i].MissingEnv = miss
	}

	if h.manualsDir != "" {
		entries, err := os.ReadDir(h.manualsDir)
		if err == nil {
			for _, ent := range entries {
				if ent.IsDir() || !strings.HasSuffix(strings.ToLower(ent.Name()), ".json") {
					continue
				}
				raw, err := os.ReadFile(filepath.Join(h.manualsDir, ent.Name()))
				if err != nil {
					continue
				}
				var m Manual
				if err := json.Unmarshal(raw, &m); err != nil || strings.TrimSpace(m.Name) == "" {
					continue
				}
				if seenNames[m.Name] {
					continue
				}
				seenNames[m.Name] = true
				cfgOK, miss := h.inspectManualConfig(m)
				dbList = append(dbList, StoredManual{
					ID:          "file:" + m.Name,
					Name:        m.Name,
					Description: m.Description,
					Enabled:     true,
					Source:      "file",
					Manual:      m,
					Configured:  cfgOK,
					MissingEnv:  miss,
					ToolCount:   len(m.Tools),
				})
			}
		}
	}

	sort.Slice(dbList, func(i, j int) bool {
		return dbList[i].Name < dbList[j].Name
	})
	return dbList, nil
}

// EnabledToolCount returns the total number of tools in enabled manuals.
func (h *Hub) EnabledToolCount() int {
	manuals, err := h.ListAllManuals()
	if err != nil {
		return 0
	}
	total := 0
	for _, sm := range manuals {
		if sm.Enabled {
			total += len(sm.Manual.Tools)
		}
	}
	return total
}

// Summary returns high-level status for UI and MCP onboarding.
func (h *Hub) Summary() (HubSummary, error) {
	manuals, err := h.ListAllManuals()
	if err != nil {
		return HubSummary{}, err
	}
	toolCount := 0
	for _, sm := range manuals {
		if sm.Enabled {
			toolCount += len(sm.Manual.Tools)
		}
	}
	mcpServers, _ := h.store.ListMCPServers()
	h.mu.Lock()
	pendingCount := len(h.pending)
	h.mu.Unlock()

	return HubSummary{
		Enabled:          true,
		ManualCount:      len(manuals),
		ToolCount:        toolCount,
		MCPServerCount:   len(mcpServers),
		PendingApprovals: pendingCount,
		VaultEnabled:     h.vault != nil && h.vault.Enabled(),
		LANAllowlist:     append([]string(nil), h.lanAllowlist...),
		MCPEndpointPath:  "/mcp",
	}, nil
}

// SearchTools implements Stage-1 progressive discovery (compact tool metadata).
func (h *Hub) SearchTools(query, manualFilter string, limit int) ([]ToolSearchResult, error) {
	manuals, err := h.ListAllManuals()
	if err != nil {
		return nil, err
	}
	if limit <= 0 || limit > 100 {
		limit = 30
	}
	qLow := strings.ToLower(strings.TrimSpace(query))
	mLow := strings.ToLower(strings.TrimSpace(manualFilter))

	var out []ToolSearchResult
	for _, sm := range manuals {
		if !sm.Enabled {
			continue
		}
		if mLow != "" && strings.ToLower(sm.Name) != mLow {
			continue
		}
		for _, t := range sm.Manual.Tools {
			if qLow != "" {
				hay := strings.ToLower(t.Name + " " + t.Description + " " + sm.Name + " " + t.Path)
				if !strings.Contains(hay, qLow) {
					continue
				}
			}
			out = append(out, ToolSearchResult{
				Name:             t.Name,
				Manual:           sm.Name,
				Method:           strings.ToUpper(t.Method),
				Path:             t.Path,
				Description:      t.Description,
				RequiresApproval: ToolRequiresApproval(t),
				AdminOnly:        t.AdminOnly,
				Configured:       sm.Configured,
			})
			if len(out) >= limit {
				return out, nil
			}
		}
	}
	return out, nil
}

func (h *Hub) findTool(toolName string) (*StoredManual, *ToolDef, error) {
	manuals, err := h.ListAllManuals()
	if err != nil {
		return nil, nil, err
	}
	target := strings.TrimSpace(toolName)
	for i := range manuals {
		if !manuals[i].Enabled {
			continue
		}
		for j := range manuals[i].Manual.Tools {
			if manuals[i].Manual.Tools[j].Name == target {
				return &manuals[i], &manuals[i].Manual.Tools[j], nil
			}
		}
	}
	return nil, nil, fmt.Errorf("tool %q não encontrada ou desativada", target)
}

// DescribeTool implements Stage-2 progressive inspection (full schema & parameters).
func (h *Hub) DescribeTool(toolName string) (*ToolDetail, error) {
	sm, td, err := h.findTool(toolName)
	if err != nil {
		return nil, err
	}
	return &ToolDetail{
		Name:             td.Name,
		Manual:           sm.Name,
		BaseURL:          sm.Manual.BaseURL,
		Method:           strings.ToUpper(td.Method),
		Path:             td.Path,
		Description:      td.Description,
		QueryParams:      td.QueryParams,
		BodySchema:       td.BodySchema,
		RequiresApproval: ToolRequiresApproval(*td),
		AdminOnly:        td.AdminOnly,
		Configured:       sm.Configured,
		MissingEnv:       sm.MissingEnv,
	}, nil
}

// ListPendingApprovals returns all waiting mutating tool calls.
func (h *Hub) ListPendingApprovals() []PendingApproval {
	h.mu.Lock()
	defer h.mu.Unlock()
	out := make([]PendingApproval, 0, len(h.pending))
	for _, w := range h.pending {
		out = append(out, w.entry)
	}
	sort.Slice(out, func(i, j int) bool {
		return out[i].CreatedAt < out[j].CreatedAt
	})
	return out
}

// RespondApproval resolves a pending HITL approval by ID.
func (h *Hub) RespondApproval(id string, approved bool, actor string) error {
	h.mu.Lock()
	w, ok := h.pending[strings.TrimSpace(id)]
	h.mu.Unlock()
	if !ok {
		return fmt.Errorf("aprovação %q não encontrada ou já expirada", id)
	}
	select {
	case w.ch <- approvalDecision{approved: approved, actor: actor}:
	default:
	}
	return nil
}

func (h *Hub) waitApproval(ctx context.Context, entry *PendingApproval) (approved bool, actor string, timedOut bool) {
	timeoutSec := 120
	if h.approvalTimeout != nil {
		if v := h.approvalTimeout(); v >= 0 {
			timeoutSec = v
		}
	}
	if timeoutSec <= 0 {
		timeoutSec = 120
	}
	entry.TimeoutSec = timeoutSec
	entry.ExpiresAt = time.Now().UTC().Add(time.Duration(timeoutSec) * time.Second).Format(time.RFC3339)

	w := &approvalWaiter{
		entry: *entry,
		ch:    make(chan approvalDecision, 1),
	}
	h.mu.Lock()
	h.pending[entry.ID] = w
	h.mu.Unlock()

	defer func() {
		h.mu.Lock()
		delete(h.pending, entry.ID)
		h.mu.Unlock()
	}()

	if h.onNotify != nil {
		go h.onNotify(*entry)
	}

	timer := time.NewTimer(time.Duration(timeoutSec) * time.Second)
	defer timer.Stop()

	select {
	case dec := <-w.ch:
		return dec.approved, dec.actor, false
	case <-timer.C:
		return false, "", true
	case <-ctx.Done():
		return false, "", false
	}
}

// CallTool executes an HTTP tool with RBAC, SSRF protection, optional HITL approval, secret redaction, and audit logging.
func (h *Hub) CallTool(ctx context.Context, req CallRequest) (*CallResult, error) {
	start := time.Now()
	actor := strings.TrimSpace(req.Actor)
	if actor == "" {
		actor = "anonymous"
	}
	source := strings.TrimSpace(req.Source)
	if source == "" {
		source = "rest"
	}

	sm, td, err := h.findTool(req.ToolName)
	if err != nil {
		h.store.RecordAudit(AuditEntry{
			ToolName: req.ToolName,
			Actor:    actor,
			Source:   source,
			Status:   "error",
			ErrorMsg: err.Error(),
		})
		return nil, err
	}

	if td.AdminOnly && !req.IsAdmin {
		err := fmt.Errorf("permissão negada: tool %q requer privilégio admin", td.Name)
		h.store.RecordAudit(AuditEntry{
			ToolName:   td.Name,
			ManualName: sm.Name,
			Method:     strings.ToUpper(td.Method),
			Actor:      actor,
			Source:     source,
			Status:     "denied",
			ErrorMsg:   err.Error(),
		})
		return nil, err
	}

	var secrets []string
	var missing []string
	baseURL, s0, m0 := ResolvePlaceholders(sm.Manual.BaseURL, SafeEnvLookup, h.lookupSecret)
	secrets = append(secrets, s0...)
	missing = append(missing, m0...)
	authToken, s1, m1 := ResolvePlaceholders(sm.Manual.Auth.Token, SafeEnvLookup, h.lookupSecret)
	secrets = append(secrets, s1...)
	missing = append(missing, m1...)
	authValue, s2, m2 := ResolvePlaceholders(sm.Manual.Auth.Value, SafeEnvLookup, h.lookupSecret)
	secrets = append(secrets, s2...)
	missing = append(missing, m2...)

	resolvedHeaders := map[string]string{}
	for hk, hv := range sm.Manual.Headers {
		rv, sh, mh := ResolvePlaceholders(hv, SafeEnvLookup, h.lookupSecret)
		secrets = append(secrets, sh...)
		missing = append(missing, mh...)
		resolvedHeaders[hk] = rv
	}

	if len(missing) > 0 {
		err := fmt.Errorf("variáveis/segredos ausentes para manual %q: %s", sm.Name, strings.Join(missing, ", "))
		h.store.RecordAudit(AuditEntry{
			ToolName:   td.Name,
			ManualName: sm.Name,
			Method:     strings.ToUpper(td.Method),
			Actor:      actor,
			Source:     source,
			Status:     "error",
			ErrorMsg:   err.Error(),
		})
		return nil, err
	}

	args := req.Args
	if args == nil {
		args = map[string]any{}
	}
	consumed := map[string]bool{}
	resolvedPath, err := substitutePathParams(td.Path, args, consumed)
	if err != nil {
		h.store.RecordAudit(AuditEntry{
			ToolName:   td.Name,
			ManualName: sm.Name,
			Method:     strings.ToUpper(td.Method),
			Actor:      actor,
			Source:     source,
			Status:     "error",
			ErrorMsg:   err.Error(),
		})
		return nil, err
	}

	fullURL := strings.TrimRight(baseURL, "/") + "/" + strings.TrimLeft(resolvedPath, "/")
	u, err := url.Parse(fullURL)
	if err != nil {
		return nil, fmt.Errorf("URL inválida: %w", err)
	}
	q := u.Query()
	for _, qp := range td.QueryParams {
		if val, exists := args[qp]; exists && val != nil {
			s := strings.TrimSpace(fmt.Sprint(val))
			if s != "" {
				q.Set(qp, s)
			}
			consumed[qp] = true
		}
	}
	u.RawQuery = q.Encode()
	targetURL := u.String()
	redactedTargetURL := RedactSecrets(targetURL, secrets)
	method := strings.ToUpper(strings.TrimSpace(td.Method))
	if method == "" {
		method = http.MethodGet
	}

	if err := h.ssrf.ValidateURL(targetURL); err != nil {
		h.store.RecordAudit(AuditEntry{
			ToolName:   td.Name,
			ManualName: sm.Name,
			Method:     method,
			TargetURL:  redactedTargetURL,
			Actor:      actor,
			Source:     source,
			Status:     "blocked",
			ErrorMsg:   RedactSecrets(err.Error(), secrets),
		})
		return nil, err
	}

	approvedBy := ""
	if ToolRequiresApproval(*td) && !req.PreApproved {
		entry := PendingApproval{
			ID:         "apr-" + strings.ReplaceAll(uuid.NewString(), "-", "")[:10],
			ToolName:   td.Name,
			ManualName: sm.Name,
			Method:     method,
			TargetURL:  redactedTargetURL,
			Actor:      actor,
			Source:     source,
			Args:       args,
			CreatedAt:  utcNow(),
		}
		ok, approver, timedOut := h.waitApproval(ctx, &entry)
		if !ok {
			status := "denied"
			msg := "execução recusada pelo operador (HITL)"
			if timedOut {
				status = "timeout"
				msg = fmt.Sprintf("aprovação HITL expirou após %ds (fail-closed)", entry.TimeoutSec)
			}
			h.store.RecordAudit(AuditEntry{
				ToolName:   td.Name,
				ManualName: sm.Name,
				Method:     method,
				TargetURL:  redactedTargetURL,
				Actor:      actor,
				Source:     source,
				Status:     status,
				DurationMs: time.Since(start).Milliseconds(),
				ErrorMsg:   msg,
			})
			return nil, fmt.Errorf("%s", msg)
		}
		approvedBy = approver
	} else if req.PreApproved {
		approvedBy = actor
	}

	var bodyReader io.Reader
	hasJSONBody := false
	if method == http.MethodPost || method == http.MethodPut || method == http.MethodPatch {
		var payload any
		if rawBody, exists := args["body"]; exists {
			payload = rawBody
		} else {
			rest := map[string]any{}
			for k, v := range args {
				if !consumed[k] {
					rest[k] = v
				}
			}
			if len(rest) > 0 {
				payload = rest
			}
		}
		if payload != nil {
			raw, err := json.Marshal(payload)
			if err != nil {
				return nil, err
			}
			bodyReader = bytes.NewReader(raw)
			hasJSONBody = true
		}
	}

	httpReq, err := http.NewRequestWithContext(ctx, method, targetURL, bodyReader)
	if err != nil {
		return nil, err
	}
	if hasJSONBody {
		httpReq.Header.Set("Content-Type", "application/json")
	}
	for hk, hv := range resolvedHeaders {
		httpReq.Header.Set(hk, hv)
	}
	switch strings.ToLower(strings.TrimSpace(sm.Manual.Auth.Type)) {
	case "bearer":
		if authToken != "" {
			httpReq.Header.Set("Authorization", "Bearer "+authToken)
		}
	case "header", "api_key":
		hdr := strings.TrimSpace(sm.Manual.Auth.Header)
		val := authValue
		if val == "" {
			val = authToken
		}
		if hdr != "" && val != "" {
			httpReq.Header.Set(hdr, val)
		}
	}

	resp, err := h.httpClient.Do(httpReq)
	durMs := time.Since(start).Milliseconds()
	if err != nil {
		safeErr := RedactSecrets(err.Error(), secrets)
		h.store.RecordAudit(AuditEntry{
			ToolName:   td.Name,
			ManualName: sm.Name,
			Method:     method,
			TargetURL:  redactedTargetURL,
			Actor:      actor,
			Source:     source,
			Status:     "error",
			DurationMs: durMs,
			ApprovedBy: approvedBy,
			ErrorMsg:   safeErr,
		})
		return nil, fmt.Errorf("falha HTTP em %s: %s", td.Name, safeErr)
	}
	defer resp.Body.Close()

	limited, _ := io.ReadAll(io.LimitReader(resp.Body, maxResponseBytes+1))
	truncated := len(limited) > maxResponseBytes
	if truncated {
		limited = limited[:maxResponseBytes]
	}
	safeBody := RedactSecrets(string(limited), secrets)
	status := "ok"
	errMsg := ""
	if resp.StatusCode >= 400 {
		status = "error"
		errMsg = fmt.Sprintf("HTTP %d", resp.StatusCode)
	}

	h.store.RecordAudit(AuditEntry{
		ToolName:   td.Name,
		ManualName: sm.Name,
		Method:     method,
		TargetURL:  redactedTargetURL,
		Actor:      actor,
		Source:     source,
		Status:     status,
		HTTPStatus: resp.StatusCode,
		DurationMs: durMs,
		ApprovedBy: approvedBy,
		ErrorMsg:   errMsg,
	})

	return &CallResult{
		ToolName:   td.Name,
		ManualName: sm.Name,
		Method:     method,
		TargetURL:  redactedTargetURL,
		HTTPStatus: resp.StatusCode,
		DurationMs: durMs,
		Body:       safeBody,
		Truncated:  truncated,
	}, nil
}

func substitutePathParams(pathTemplate string, args map[string]any, consumed map[string]bool) (string, error) {
	var missing []string
	resolved := pathParamPattern.ReplaceAllStringFunc(pathTemplate, func(match string) string {
		parts := pathParamPattern.FindStringSubmatch(match)
		if len(parts) < 2 {
			return match
		}
		key := parts[1]
		val, ok := args[key]
		if !ok || val == nil || strings.TrimSpace(fmt.Sprint(val)) == "" {
			missing = append(missing, key)
			return match
		}
		consumed[key] = true
		return url.PathEscape(strings.TrimSpace(fmt.Sprint(val)))
	})
	if len(missing) > 0 {
		return "", fmt.Errorf("parâmetro(s) de path obrigatório(s) ausente(s): %s", strings.Join(missing, ", "))
	}
	return resolved, nil
}
