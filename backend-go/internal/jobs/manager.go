package jobs

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"path"
	"strings"
	"sync"
	"time"

	"github.com/Phoenix7290/agy-mobile-gateway/backend-go/internal/config"
	"github.com/Phoenix7290/agy-mobile-gateway/backend-go/internal/db"
	"github.com/Phoenix7290/agy-mobile-gateway/backend-go/internal/events"
	"github.com/Phoenix7290/agy-mobile-gateway/backend-go/internal/memory"
	"github.com/Phoenix7290/agy-mobile-gateway/backend-go/internal/runner"
	"github.com/Phoenix7290/agy-mobile-gateway/backend-go/internal/toolhub"
	"github.com/google/uuid"
)

// PermissionModes maps UI modes to AGY CLI permission flags.
var PermissionModes = map[string][]string{
	"readonly":   {"--mode", "plan"},
	"copilot":    {"--mode", "accept-edits"},
	"auto":       {"--mode", "auto"},
	"autonomous": {"--dangerously-skip-permissions"},
}

// CreateRequest mirrors JobCreateRequest in FastAPI main.py.
type CreateRequest struct {
	Prompt         string   `json:"prompt"`
	ConversationID *string  `json:"conversation_id"`
	Model          *string  `json:"model"`
	PermissionMode *string  `json:"permission_mode"`
	Effort         *string  `json:"effort,omitempty"`
	Sandbox        bool     `json:"sandbox,omitempty"`
	AdditionalDirs []string `json:"additional_dirs,omitempty"`
	AttachedFiles  []string `json:"attached_files"`
	SlashCommand   *string  `json:"slash_command,omitempty"`
}

type agyRunOptions struct {
	userPrompt     string
	selectedModel  string
	permMode       string
	effort         string
	sandbox        bool
	additionalDirs []string
	attachedFiles  []string
	inputRecorded  bool
}

func normalizeEffort(raw *string) string {
	if raw == nil {
		return ""
	}
	switch strings.ToLower(strings.TrimSpace(*raw)) {
	case "low", "medium", "high", "xhigh", "max":
		return strings.ToLower(strings.TrimSpace(*raw))
	default:
		return ""
	}
}

func sanitizeAdditionalDirs(dirs []string) []string {
	if len(dirs) == 0 {
		return nil
	}
	out := make([]string, 0, len(dirs))
	seen := make(map[string]bool, len(dirs))
	for _, raw := range dirs {
		clean := strings.TrimSpace(raw)
		if clean == "" || strings.ContainsAny(clean, "\x00\r\n") || seen[clean] {
			continue
		}
		seen[clean] = true
		out = append(out, clean)
		if len(out) >= 8 {
			break
		}
	}
	return out
}

// JobFinishNotice describes a completed or failed background job for active alerts.
type JobFinishNotice struct {
	JobID          string
	ConversationID string
	Engine         string
	Model          string
	Status         string // "completed" | "error"
	Summary        string
	Elapsed        time.Duration
}

type jobRunMeta struct {
	startedAt         time.Time
	engine            string
	model             string
	slashCmd          string
	prompt            string
	telemetryRecorded bool
}

// Manager coordinates async job execution, cancellation, and SSE broadcast signals.
type Manager struct {
	cfg          config.GatewaySettings
	store        *db.GatewayDB
	runner       runner.Runner
	bus          *events.Bus
	toolhub      *toolhub.Hub
	memStore     *memory.Store
	extMemActive func(context.Context) bool

	// Deprecated: prefer SetEventBus with OnJobCompleted/OnJobFailed subscribers.
	OnJobFinish func(JobFinishNotice)

	mu           sync.Mutex
	cancels      map[string]context.CancelFunc
	notifiers    map[string]chan struct{}
	meta         map[string]jobRunMeta
	interactions map[string]map[string]chan RespondRequest
}

// NewManager creates a Manager wired to config, SQLite store, and execution runner.
func NewManager(cfg config.GatewaySettings, store *db.GatewayDB, r runner.Runner) *Manager {
	return &Manager{
		cfg:          cfg,
		store:        store,
		runner:       r,
		cancels:      map[string]context.CancelFunc{},
		notifiers:    map[string]chan struct{}{},
		meta:         map[string]jobRunMeta{},
		interactions: map[string]map[string]chan RespondRequest{},
	}
}

// SetEventBus attaches the Core Event Bus so job/outbox lifecycle events are published without coupling channels into Manager.
func (m *Manager) SetEventBus(bus *events.Bus) {
	m.mu.Lock()
	m.bus = bus
	m.mu.Unlock()
}

// SetToolHub attaches the optional Central Tool Hub for Ollama function calling.
func (m *Manager) SetToolHub(h *toolhub.Hub) {
	m.mu.Lock()
	m.toolhub = h
	m.mu.Unlock()
}

// SetMemoryFallback attaches the zero-setup SQLite FTS5 fallback memory store and overlap-deferral probe.
func (m *Manager) SetMemoryFallback(ms *memory.Store, extActive func(context.Context) bool) {
	m.mu.Lock()
	m.memStore = ms
	m.extMemActive = extActive
	m.mu.Unlock()
}

func (m *Manager) notifyChannel(jobID string) chan struct{} {
	m.mu.Lock()
	defer m.mu.Unlock()
	ch, ok := m.notifiers[jobID]
	if !ok {
		ch = make(chan struct{})
		m.notifiers[jobID] = ch
	}
	return ch
}

// WaitSignal returns the current broadcast channel for jobID; when closed, new events or completion occurred.
func (m *Manager) WaitSignal(jobID string) <-chan struct{} {
	return m.notifyChannel(jobID)
}

func (m *Manager) broadcast(jobID string) {
	m.mu.Lock()
	if ch, ok := m.notifiers[jobID]; ok {
		close(ch)
		m.notifiers[jobID] = make(chan struct{})
	}
	m.mu.Unlock()
}

func (m *Manager) emitEvent(jobID, eventType string, payload map[string]any) {
	_, _ = m.store.AppendJobEvent(jobID, eventType, payload)
	m.broadcast(jobID)
}

// RouteAutoModel picks a local Ollama model for light prompts or Cloud Hydrogen for coding/complex prompts.
func (m *Manager) RouteAutoModel(ctx context.Context, prompt string, attached []string) string {
	pLow := strings.ToLower(strings.TrimSpace(prompt))
	if len(attached) > 0 || strings.HasPrefix(pLow, "/") || len([]rune(prompt)) > 350 {
		return "gemini-4-hydrogen-high"
	}

	heavyKeywords := []string{
		"crie", "edite", "alter", "refator", "bug", "erro", "implement", "docker",
		"git ", "python", "svelte", "typescript", "bash", "arquivo", "ssh", "sql",
		"api", "nginx", "cloudflare", "compose", "systemd", "código", "codigo",
	}
	for _, kw := range heavyKeywords {
		if strings.Contains(pLow, kw) {
			return "gemini-4-hydrogen-high"
		}
	}

	if enabled, _ := m.cfg.Mods["ollama"].(bool); enabled {
		localModels := m.runner.ListOllamaModels(ctx)
		ids := map[string]bool{}
		for _, lm := range localModels {
			ids[lm.ID] = true
		}
		for _, pref := range []string{"ollama:qwen3:8b", "ollama:llama3.2:latest", "ollama:qwen3:14b"} {
			if ids[pref] {
				return pref
			}
		}
		if len(localModels) > 0 {
			return localModels[0].ID
		}
	}
	return "gemini-4-hydrogen-high"
}

// buildSystemContext builds learned Aegys rules and mobile Inbox/Outbox instructions cleanly without repeating the user's prompt.
func (m *Manager) buildSystemContext(userPrompt string, attachedFiles []string, inlineIncluded map[string]bool) string {
	trimmed := strings.TrimSpace(userPrompt)
	if strings.HasPrefix(trimmed, "/") && len(attachedFiles) == 0 {
		return ""
	}

	var suffix strings.Builder
	if m.store != nil {
		if rules, err := m.store.ListEnabledAegysRules(6); err == nil && len(rules) > 0 {
			suffix.WriteString("[Preferências e Regras Aprendidas (Aegys):")
			totalLen := 0
			for _, rule := range rules {
				item := " - " + strings.TrimSpace(rule.Content)
				if totalLen+len(item) > 700 {
					break
				}
				suffix.WriteString("\n" + item)
				totalLen += len(item)
			}
			suffix.WriteString("]\n")
		}
	}
	m.mu.Lock()
	ms := m.memStore
	extFn := m.extMemActive
	m.mu.Unlock()
	if ms != nil && (extFn == nil || !memory.ShouldDefer(extFn(context.Background()))) {
		if memBlock := ms.BuildSystemContext("", 900); memBlock != "" {
			suffix.WriteString(memBlock + "\n")
		}
	}
	if len(attachedFiles) > 0 {
		var diskOnly []string
		var inlined []string
		for _, f := range attachedFiles {
			if inlineIncluded != nil && inlineIncluded[f] {
				inlined = append(inlined, f)
			} else {
				diskOnly = append(diskOnly, f)
			}
		}
		if len(diskOnly) > 0 {
			fmt.Fprintf(
				&suffix,
				"[Arquivos anexados pelo usuário em %s: %s. Inspecione-os usando read_file conforme necessário.]\n",
				m.cfg.Dirs.InboxDir,
				strings.Join(diskOnly, ", "),
			)
		}
		if len(inlined) > 0 {
			fmt.Fprintf(
				&suffix,
				"[Anexos enviados no prompt multimodal e também salvos em %s: %s.]\n",
				m.cfg.Dirs.InboxDir,
				strings.Join(inlined, ", "),
			)
		}
	}
	if m.cfg.Dirs.OutboxDir != "" {
		fmt.Fprintf(
			&suffix,
			"[Contexto AGY Mobile Outbox: Diretório para download no celular: %s. Sempre que o usuário pedir para baixar, exportar, enviar para o outbox ou disponibilizar qualquer arquivo/relatório/zip/script para o celular, salve ou copie o arquivo final obrigatoriamente dentro de %s e cite o nome exato do arquivo na resposta.]\n",
			m.cfg.Dirs.OutboxDir,
			m.cfg.Dirs.OutboxDir,
		)
	}
	return strings.TrimSpace(suffix.String())
}

// buildAgentPrompt appends learned Aegys rules and mobile Inbox/Outbox context to non-slash prompts so the user's prompt stays first for CLI title/preview extraction.
func (m *Manager) buildAgentPrompt(userPrompt string, attachedFiles []string) string {
	trimmed := strings.TrimSpace(userPrompt)
	if strings.HasPrefix(trimmed, "/") && len(attachedFiles) == 0 {
		return trimmed
	}
	ctxBlock := m.buildSystemContext(trimmed, attachedFiles, nil)
	if ctxBlock == "" {
		return trimmed
	}
	if trimmed == "" {
		return ctxBlock
	}
	return trimmed + "\n\n" + ctxBlock
}

func extractSlashCommand(req CreateRequest, userPrompt string) string {
	if req.SlashCommand != nil {
		sc := strings.ToLower(strings.TrimSpace(*req.SlashCommand))
		if sc != "" {
			if !strings.HasPrefix(sc, "/") {
				sc = "/" + sc
			}
			return strings.Fields(sc)[0]
		}
	}
	trimmed := strings.TrimSpace(userPrompt)
	if strings.HasPrefix(trimmed, "/") {
		fields := strings.Fields(trimmed)
		if len(fields) > 0 && len(fields[0]) > 1 && len(fields[0]) <= 34 {
			return strings.ToLower(fields[0])
		}
	}
	return ""
}

// DetectUserCorrection identifies natural-language follow-up corrections so the evolution loop learns from mistakes.
func DetectUserCorrection(userPrompt string) bool {
	low := strings.ToLower(strings.TrimSpace(userPrompt))
	if low == "" || strings.HasPrefix(low, "/") || len([]rune(low)) > 260 {
		return false
	}
	cues := []string{
		"não era isso", "nao era isso",
		"não é isso", "nao e isso",
		"você errou", "voce errou", "errou",
		"está errado", "esta errado", "tá errado", "ta errado",
		"corrija", "corrigir", "tente de novo", "tenta de novo",
		"refaça", "refaca", "fez errado", "entendeu errado",
		"não faça assim", "nao faca assim",
		"wrong", "that's wrong", "fix that", "try again", "not what i asked",
	}
	for _, cue := range cues {
		if strings.Contains(low, cue) {
			return true
		}
	}
	return false
}

func (m *Manager) recordJobOutcome(jobID, convID, status, errMsg string, tools []string) {
	m.mu.Lock()
	meta, ok := m.meta[jobID]
	if ok {
		if meta.telemetryRecorded {
			m.mu.Unlock()
			return
		}
		meta.telemetryRecorded = true
		m.meta[jobID] = meta
	}
	m.mu.Unlock()

	if !ok {
		return
	}
	var durationMs int64
	if !meta.startedAt.IsZero() {
		durationMs = time.Since(meta.startedAt).Milliseconds()
	}
	kind := "job_ok"
	if status == "error" {
		kind = "job_error"
	}
	_ = m.store.RecordTelemetryEvent(db.TelemetryEvent{
		Kind:          kind,
		ConvID:        convID,
		JobID:         jobID,
		SlashCommand:  meta.slashCmd,
		PromptPreview: meta.prompt,
		Model:         meta.model,
		Engine:        meta.engine,
		ExecutedTools: tools,
		ErrorMessage:  errMsg,
		DurationMs:    durationMs,
	})
}

func (m *Manager) snapshotOutbox(ctx context.Context) map[string]float64 {
	snap := map[string]float64{}
	files, err := m.runner.ListOutbox(ctx)
	if err != nil {
		return snap
	}
	for _, f := range files {
		snap[f.Name] = f.Mtime
	}
	return snap
}

func (m *Manager) detectNewOutboxFiles(ctx context.Context, before map[string]float64) []string {
	files, err := m.runner.ListOutbox(ctx)
	if err != nil {
		return nil
	}
	var added []string
	for _, f := range files {
		prevMtime, existed := before[f.Name]
		if !existed || f.Mtime > prevMtime+0.001 {
			added = append(added, f.Name)
		}
	}
	return added
}

func extractAttachmentBasenames(files []string) []string {
	if len(files) == 0 {
		return nil
	}
	seen := make(map[string]bool, len(files))
	names := make([]string, 0, len(files))
	for _, raw := range files {
		norm := strings.ReplaceAll(strings.TrimSpace(raw), "\\", "/")
		base := strings.TrimSpace(path.Base(norm))
		if base == "" || base == "." || base == "/" || seen[base] {
			continue
		}
		seen[base] = true
		names = append(names, base)
	}
	return names
}

func (m *Manager) recordInputAttachmentsOnce(recorded *bool, convID, jobID, snippet string, files []string) {
	if m == nil || m.store == nil || len(files) == 0 || strings.TrimSpace(convID) == "" {
		return
	}
	if recorded != nil && *recorded {
		return
	}
	names := extractAttachmentBasenames(files)
	if len(names) == 0 {
		return
	}
	_ = m.store.RecordConversationInputAttachments(convID, jobID, snippet, names)
	if recorded != nil {
		*recorded = true
	}
}

func (m *Manager) collectAndRecordOutbox(ctx context.Context, convID, jobID, snippet string, before map[string]float64) []string {
	newOutbox := m.detectNewOutboxFiles(ctx, before)
	if len(newOutbox) > 0 && strings.TrimSpace(convID) != "" {
		_ = m.store.RecordConversationArtifacts(convID, jobID, snippet, newOutbox)
	}
	if len(newOutbox) > 0 {
		m.mu.Lock()
		bus := m.bus
		m.mu.Unlock()
		if bus != nil {
			for _, fname := range newOutbox {
				bus.PublishOutboxFileCreated(ctx, events.OutboxFileEvent{
					Filename:       fname,
					Filenames:      append([]string(nil), newOutbox...),
					JobID:          jobID,
					ConversationID: convID,
					Snippet:        snippet,
				})
			}
		}
	}
	return newOutbox
}

// StartJob validates/persists a new job and launches its background execution goroutine.
func (m *Manager) StartJob(ctx context.Context, req CreateRequest) (map[string]any, error) {
	userPrompt := strings.TrimSpace(req.Prompt)
	if userPrompt == "" && len(req.AttachedFiles) > 0 {
		userPrompt = "Analise os arquivos anexados."
	}
	agentPrompt := m.buildAgentPrompt(userPrompt, req.AttachedFiles)

	requestedModel := "gemini-4-hydrogen-high"
	if req.Model != nil && strings.TrimSpace(*req.Model) != "" {
		requestedModel = strings.TrimSpace(*req.Model)
	}
	selectedModel := requestedModel
	if requestedModel == "auto" {
		selectedModel = m.RouteAutoModel(ctx, userPrompt, req.AttachedFiles)
	}

	permMode := "copilot"
	if req.PermissionMode != nil {
		if _, ok := PermissionModes[*req.PermissionMode]; ok {
			permMode = *req.PermissionMode
		}
	}

	engine := "agy"
	if strings.HasPrefix(selectedModel, "ollama:") {
		engine = "ollama"
	}

	var convID *string
	if req.ConversationID != nil && strings.TrimSpace(*req.ConversationID) != "" {
		c := strings.TrimSpace(*req.ConversationID)
		convID = &c
	}
	if engine == "ollama" && (convID == nil || !strings.HasPrefix(*convID, "local-")) {
		newID := "local-" + strings.ReplaceAll(uuid.NewString(), "-", "")[:10]
		convID = &newID
	}

	jobID := strings.ReplaceAll(uuid.NewString(), "-", "")[:12]
	if _, err := m.store.CreateJob(jobID, convID, engine, selectedModel, permMode, userPrompt); err != nil {
		return nil, err
	}
	inputRecorded := false
	if convID != nil && *convID != "" && len(req.AttachedFiles) > 0 {
		m.recordInputAttachmentsOnce(&inputRecorded, *convID, jobID, userPrompt, req.AttachedFiles)
	}

	slashCmd := extractSlashCommand(req, userPrompt)
	if slashCmd != "" {
		cid := ""
		if convID != nil {
			cid = *convID
		}
		_ = m.store.RecordTelemetryEvent(db.TelemetryEvent{
			Kind:          "slash_used",
			ConvID:        cid,
			JobID:         jobID,
			SlashCommand:  slashCmd,
			PromptPreview: userPrompt,
			Model:         selectedModel,
			Engine:        engine,
		})
	}
	if convID != nil && DetectUserCorrection(userPrompt) {
		if prevJob, err := m.store.FindPreviousJobInConversation(*convID, jobID); err == nil && prevJob != nil {
			_ = m.store.RecordTelemetryEvent(db.TelemetryEvent{
				Kind:           "user_correction",
				ConvID:         *convID,
				JobID:          prevJob.ID,
				Model:          prevJob.Model,
				Engine:         prevJob.Engine,
				PromptPreview:  prevJob.Prompt,
				CorrectionNote: userPrompt,
			})
		}
	}

	jobCtx, cancel := context.WithCancel(context.Background())
	m.mu.Lock()
	m.cancels[jobID] = cancel
	if _, ok := m.notifiers[jobID]; !ok {
		m.notifiers[jobID] = make(chan struct{})
	}
	m.meta[jobID] = jobRunMeta{
		startedAt: time.Now(),
		engine:    engine,
		model:     selectedModel,
		slashCmd:  slashCmd,
		prompt:    userPrompt,
	}
	m.mu.Unlock()

	if engine == "ollama" {
		go m.runOllamaJob(jobCtx, jobID, *convID, userPrompt, agentPrompt, selectedModel)
	} else if m.cfg.Mode == "ide-bridge" {
		go m.runIDEBridgeJob(jobCtx, jobID, convID, agentPrompt, selectedModel, permMode)
	} else {
		go m.runAGYJobDispatch(jobCtx, jobID, convID, agyRunOptions{
			userPrompt:     userPrompt,
			selectedModel:  selectedModel,
			permMode:       permMode,
			effort:         normalizeEffort(req.Effort),
			sandbox:        req.Sandbox,
			additionalDirs: sanitizeAdditionalDirs(req.AdditionalDirs),
			attachedFiles:  req.AttachedFiles,
			inputRecorded:  inputRecorded,
		})
	}

	return map[string]any{
		"job_id":          jobID,
		"conversation_id": convID,
		"engine":          engine,
		"model":           selectedModel,
		"status":          "running",
	}, nil
}

// CancelJob terminates a running job's subprocess and context.
func (m *Manager) CancelJob(jobID string) string {
	m.mu.Lock()
	cancel, ok := m.cancels[jobID]
	m.mu.Unlock()
	if ok {
		cancel()
		return "cancelling"
	}
	return "not_running"
}

func (m *Manager) cleanupJob(jobID string) {
	m.mu.Lock()
	if cancel, ok := m.cancels[jobID]; ok {
		cancel()
		delete(m.cancels, jobID)
	}
	delete(m.meta, jobID)
	delete(m.interactions, jobID)
	m.mu.Unlock()
	m.broadcast(jobID)
}

func ollamaToolDefinitions() []map[string]any {
	defs := toolhub.MCPMetaToolDefinitions()
	out := make([]map[string]any, 0, len(defs))
	for _, d := range defs {
		out = append(out, map[string]any{
			"type": "function",
			"function": map[string]any{
				"name":        d["name"],
				"description": d["description"],
				"parameters":  d["inputSchema"],
			},
		})
	}
	return out
}

func (m *Manager) runOllamaJob(ctx context.Context, jobID, convID, userPrompt, agentPrompt, selectedModel string) {
	defer m.cleanupJob(jobID)

	ollamaModel := strings.TrimPrefix(selectedModel, "ollama:")
	title := runner.ExtractConversationTitle(userPrompt, "Conversa Local", 60)
	_ = m.store.EnsureLocalConversation(convID, title, selectedModel)
	prior, _ := m.store.GetLocalMessages(convID)
	_ = m.store.AppendLocalMessage(convID, "user", userPrompt)

	m.emitEvent(jobID, "init", map[string]any{"type": "init", "conversation_id": convID, "model": selectedModel})

	msgs := make([]map[string]any, 0, len(prior)+2)
	m.mu.Lock()
	ms := m.memStore
	m.mu.Unlock()
	if ms != nil {
		if memBlock := ms.BuildSystemContext("", 900); memBlock != "" {
			msgs = append(msgs, map[string]any{"role": "system", "content": memBlock})
		}
	}
	for _, p := range prior {
		msgs = append(msgs, map[string]any{"role": p.Role, "content": p.Content})
	}
	msgs = append(msgs, map[string]any{"role": "user", "content": agentPrompt})

	m.mu.Lock()
	hub := m.toolhub
	m.mu.Unlock()
	useTools := hub != nil && hub.EnabledToolCount() > 0

	var accumulated strings.Builder
	var executedTools []string
	seenTools := map[string]bool{}

	type ollamaToolCall struct {
		Function struct {
			Name      string         `json:"name"`
			Arguments map[string]any `json:"arguments"`
		} `json:"function"`
	}

	const maxToolRounds = 4
	for round := 0; round <= maxToolRounds; round++ {
		reqBody := map[string]any{
			"model":    ollamaModel,
			"messages": msgs,
			"stream":   true,
		}
		if useTools {
			reqBody["tools"] = ollamaToolDefinitions()
		}
		payload, _ := json.Marshal(reqBody)

		stream, closeFn, err := m.runner.OpenOllamaChat(ctx, payload)
		if err != nil {
			if useTools && round == 0 && strings.Contains(strings.ToLower(err.Error()), "does not support tools") {
				useTools = false
				continue
			}
			m.failJob(jobID, convID, ctx, err.Error())
			return
		}

		var roundText strings.Builder
		var roundToolCalls []ollamaToolCall
		var streamErr string
		scanner := bufio.NewScanner(stream)
		scanner.Buffer(make([]byte, 64*1024), 4*1024*1024)

		for scanner.Scan() {
			line := strings.TrimSpace(scanner.Text())
			if line == "" {
				continue
			}
			var chunk struct {
				Error   string `json:"error"`
				Done    bool   `json:"done"`
				Message struct {
					Content   string           `json:"content"`
					ToolCalls []ollamaToolCall `json:"tool_calls"`
				} `json:"message"`
			}
			if json.Unmarshal([]byte(line), &chunk) != nil {
				continue
			}
			if chunk.Error != "" {
				streamErr = chunk.Error
				break
			}
			if chunk.Message.Content != "" {
				roundText.WriteString(chunk.Message.Content)
				accumulated.WriteString(chunk.Message.Content)
				m.emitEvent(jobID, "delta", map[string]any{"type": "delta", "text": chunk.Message.Content})
			}
			if len(chunk.Message.ToolCalls) > 0 {
				roundToolCalls = append(roundToolCalls, chunk.Message.ToolCalls...)
			}
			if chunk.Done {
				break
			}
		}
		scanErr := scanner.Err()
		_ = closeFn()

		if streamErr != "" {
			if useTools && round == 0 && strings.Contains(strings.ToLower(streamErr), "does not support tools") {
				useTools = false
				continue
			}
			m.failJob(jobID, convID, ctx, streamErr)
			return
		}
		if errors.Is(ctx.Err(), context.Canceled) {
			m.failJob(jobID, convID, ctx, "Execução cancelada pelo usuário.")
			return
		}
		if scanErr != nil && accumulated.Len() == 0 {
			m.failJob(jobID, convID, ctx, scanErr.Error())
			return
		}

		if len(roundToolCalls) == 0 || !useTools || round == maxToolRounds {
			break
		}

		msgs = append(msgs, map[string]any{
			"role":       "assistant",
			"content":    roundText.String(),
			"tool_calls": roundToolCalls,
		})
		for _, tc := range roundToolCalls {
			tName := strings.TrimSpace(tc.Function.Name)
			if tName == "" {
				continue
			}
			if !seenTools[tName] {
				seenTools[tName] = true
				executedTools = append(executedTools, tName)
			}
			m.emitEvent(jobID, "tool", map[string]any{
				"type":    "tool",
				"name":    tName,
				"state":   "ACTIVE",
				"preview": truncateStr(fmt.Sprintf("%v", tc.Function.Arguments), 80),
			})
			resultText, _ := hub.ExecuteMetaToolContext(ctx, tName, tc.Function.Arguments, "ollama")
			m.emitEvent(jobID, "tool", map[string]any{
				"type":    "tool",
				"name":    tName,
				"state":   "COMPLETED",
				"preview": truncateStr(resultText, 80),
			})
			msgs = append(msgs, map[string]any{
				"role":    "tool",
				"content": resultText,
			})
		}
	}

	accStr := accumulated.String()
	if accStr != "" {
		_ = m.store.AppendLocalMessage(convID, "assistant", accStr)
	}
	if executedTools == nil {
		executedTools = []string{}
	}
	doneStatus := "completed"
	_ = m.store.UpdateJob(jobID, &convID, &doneStatus, nil)
	m.emitEvent(jobID, "done", map[string]any{
		"type":            "done",
		"conversation_id": convID,
		"status":          "SUCCESS",
		"executed_tools":  executedTools,
	})
	preview := accStr
	if len([]rune(preview)) > 200 {
		preview = string([]rune(preview)[:200])
	}
	if preview == "" {
		preview = "Tarefa finalizada."
	}
	m.recordJobOutcome(jobID, convID, "completed", "", nil)
	m.notifyJobResult(jobID, convID, "completed", "AGY (Local) Concluído", preview, nil, false)
}

func (m *Manager) runAGYJob(ctx context.Context, jobID string, convID *string, opts agyRunOptions) {
	defer m.cleanupJob(jobID)

	beforeOutbox := m.snapshotOutbox(ctx)
	prompt := m.buildAgentPrompt(opts.userPrompt, opts.attachedFiles)
	selectedModel := opts.selectedModel
	permMode := opts.permMode

	permFlags := PermissionModes[permMode]
	if len(permFlags) == 0 {
		permFlags = PermissionModes["copilot"]
	}
	args := []string{"agy", "-p", prompt, "--output-format", "stream-json"}
	args = append(args, permFlags...)
	if opts.sandbox {
		args = append(args, "--sandbox")
	}
	if opts.effort != "" {
		args = append(args, "--effort", opts.effort)
	}
	for _, dir := range opts.additionalDirs {
		args = append(args, "--add-dir", dir)
	}
	if convID != nil && *convID != "" {
		args = append(args, "--conversation", *convID)
	}
	if selectedModel != "" {
		args = append(args, "--model", selectedModel)
	}

	cmd, stdout, stderr, err := m.runner.StartAGYProcess(ctx, args)
	if err != nil {
		m.failJob(jobID, "", ctx, err.Error())
		return
	}

	currentConvID := ""
	if convID != nil {
		currentConvID = *convID
	}
	emittedAny := false
	executedTools := []string{}
	seenTools := map[string]bool{}
	toolTimeline := []ToolTimelineEntry{}
	toolStarts := map[string]time.Time{}
	var respPreview strings.Builder
	var lastOutbox []string

	scanner := bufio.NewScanner(stdout)
	scanner.Buffer(make([]byte, 64*1024), 8*1024*1024)

	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" {
			continue
		}
		var raw map[string]any
		if json.Unmarshal([]byte(line), &raw) != nil {
			continue
		}
		evType, _ := raw["event"].(string)

		switch evType {
		case "init":
			if cid, ok := raw["conversation_id"].(string); ok && cid != "" {
				currentConvID = cid
				_ = m.store.UpdateJob(jobID, &currentConvID, nil, nil)
				m.recordInputAttachmentsOnce(&opts.inputRecorded, currentConvID, jobID, opts.userPrompt, opts.attachedFiles)
			}
			m.emitEvent(jobID, "init", map[string]any{
				"type":            "init",
				"conversation_id": nullableStr(currentConvID),
				"model":           selectedModel,
			})

		case "step_update":
			step, _ := raw["step_update"].(map[string]any)
			stepType, _ := step["step_type"].(string)
			if stepType == "tool" {
				toolName, _ := step["tool_name"].(string)
				if toolName == "" {
					toolName = "tool"
				}
				toolState, _ := step["state"].(string)
				if toolState == "" {
					toolState = "ACTIVE"
				}
				cmdPreview := extractToolPreview(step)
				if toolState == "ACTIVE" && !seenTools[toolName] {
					seenTools[toolName] = true
					executedTools = append(executedTools, toolName)
				}
				recordToolTimelineStep(&toolTimeline, toolStarts, toolName, truncateStr(cmdPreview, 80), toolState)
				m.emitEvent(jobID, "tool", map[string]any{
					"type":    "tool",
					"name":    toolName,
					"state":   toolState,
					"preview": truncateStr(cmdPreview, 80),
				})
				if toolName == "ask_permission" || toolName == "ask_custom_permission" || toolState == "WAITING" {
					m.emitEvent(jobID, "approval_needed", map[string]any{
						"type":    "approval_needed",
						"tool":    toolName,
						"command": cmdPreview,
					})
				}
			} else if stepType == "agent_response" {
				if delta, ok := step["text_delta"].(string); ok && delta != "" {
					emittedAny = true
					if respPreview.Len() < 320 {
						respPreview.WriteString(delta)
					}
					m.emitEvent(jobID, "delta", map[string]any{"type": "delta", "text": delta})
				}
			}

		case "command_result":
			cmdObj, _ := raw["command"].(map[string]any)
			cmdName, _ := cmdObj["name"].(string)
			cmdData, _ := cmdObj["data"].(map[string]any)
			if cmdName == "usage" && cmdData != nil {
				mdTable := formatUsageTable(cmdData)
				emittedAny = true
				m.emitEvent(jobID, "delta", map[string]any{"type": "delta", "text": mdTable})
			} else if cmdName == "compact" {
				emittedAny = true
				m.emitEvent(jobID, "delta", map[string]any{
					"type": "delta",
					"text": "**Contexto compactado (`/compact`) com sucesso.** O histórico foi resumido para economizar tokens.",
				})
			}

		case "result":
			res, _ := raw["result"].(map[string]any)
			if cid, ok := res["conversation_id"].(string); ok && cid != "" {
				currentConvID = cid
			}
			finalResp, _ := res["response"].(string)
			finalResp = strings.TrimSpace(finalResp)
			if !emittedAny {
				if finalResp != "" {
					emittedAny = true
					if respPreview.Len() == 0 {
						respPreview.WriteString(finalResp)
					}
					m.emitEvent(jobID, "delta", map[string]any{"type": "delta", "text": finalResp})
				} else {
					emittedAny = true
					m.emitEvent(jobID, "delta", map[string]any{"type": "delta", "text": formatToolsSummary(executedTools)})
				}
			}
			resStatus, _ := res["status"].(string)
			if resStatus == "" {
				resStatus = "SUCCESS"
			}
			snippet := finalResp
			if snippet == "" {
				snippet = respPreview.String()
			}
			newOutbox := m.collectAndRecordOutbox(ctx, currentConvID, jobID, snippet, beforeOutbox)
			lastOutbox = newOutbox
			m.emitEvent(jobID, "done", map[string]any{
				"type":            "done",
				"conversation_id": nullableStr(currentConvID),
				"status":          resStatus,
				"executed_tools":  executedTools,
				"tool_timeline":   toolTimeline,
				"response":        finalResp,
				"outbox_files":    newOutbox,
			})
			doneStatus := "completed"
			_ = m.store.UpdateJob(jobID, strPtrOrNil(currentConvID), &doneStatus, nil)
		}
	}

	stderrBytes, _ := io.ReadAll(io.LimitReader(stderr, 4096))
	waitErr := cmd.Wait()

	if errors.Is(ctx.Err(), context.Canceled) {
		m.failJob(jobID, currentConvID, ctx, "Execução cancelada pelo usuário.")
		return
	}

	jobRecord, _ := m.store.GetJob(jobID)
	if waitErr != nil && !emittedAny {
		errMsg := strings.TrimSpace(string(stderrBytes))
		if errMsg == "" {
			errMsg = fmt.Sprintf("Processo saiu com erro (%v)", waitErr)
		}
		m.failJob(jobID, currentConvID, ctx, errMsg)
		return
	}
	if !emittedAny {
		summary := formatToolsSummary(executedTools)
		m.emitEvent(jobID, "delta", map[string]any{"type": "delta", "text": summary})
		newOutbox := m.collectAndRecordOutbox(ctx, currentConvID, jobID, summary, beforeOutbox)
		lastOutbox = newOutbox
		m.emitEvent(jobID, "done", map[string]any{
			"type":            "done",
			"conversation_id": nullableStr(currentConvID),
			"status":          "SUCCESS",
			"executed_tools":  executedTools,
			"tool_timeline":   toolTimeline,
			"outbox_files":    newOutbox,
		})
		doneStatus := "completed"
		_ = m.store.UpdateJob(jobID, strPtrOrNil(currentConvID), &doneStatus, nil)
	} else if jobRecord != nil && jobRecord.Status == "running" {
		newOutbox := m.collectAndRecordOutbox(ctx, currentConvID, jobID, respPreview.String(), beforeOutbox)
		lastOutbox = newOutbox
		m.emitEvent(jobID, "done", map[string]any{
			"type":            "done",
			"conversation_id": nullableStr(currentConvID),
			"status":          "SUCCESS",
			"executed_tools":  executedTools,
			"tool_timeline":   toolTimeline,
			"outbox_files":    newOutbox,
		})
		doneStatus := "completed"
		_ = m.store.UpdateJob(jobID, strPtrOrNil(currentConvID), &doneStatus, nil)
	}

	m.recordJobOutcome(jobID, currentConvID, "completed", "", executedTools)
	m.notifyJobResult(jobID, currentConvID, "completed", "AGY Concluído", fmt.Sprintf("Sessão finalizada (%s).", selectedModel), lastOutbox, false)
}

// ToolTimelineEntry represents a structured tool execution step for the chat timeline UI.
type ToolTimelineEntry struct {
	Name       string `json:"name"`
	Preview    string `json:"preview,omitempty"`
	State      string `json:"state"`
	DurationMs int64  `json:"duration_ms,omitempty"`
}

func recordToolTimelineStep(timeline *[]ToolTimelineEntry, starts map[string]time.Time, name, preview, state string) {
	if timeline == nil {
		return
	}
	if strings.EqualFold(state, "ACTIVE") {
		if _, ok := starts[name]; !ok {
			starts[name] = time.Now()
		}
		for i := len(*timeline) - 1; i >= 0; i-- {
			if (*timeline)[i].Name == name && strings.EqualFold((*timeline)[i].State, "ACTIVE") {
				if preview != "" {
					(*timeline)[i].Preview = preview
				}
				return
			}
		}
		*timeline = append(*timeline, ToolTimelineEntry{
			Name:    name,
			Preview: preview,
			State:   "ACTIVE",
		})
		return
	}

	var durMs int64
	if started, ok := starts[name]; ok {
		durMs = time.Since(started).Milliseconds()
		delete(starts, name)
	}
	for i := len(*timeline) - 1; i >= 0; i-- {
		if (*timeline)[i].Name == name && strings.EqualFold((*timeline)[i].State, "ACTIVE") {
			(*timeline)[i].State = state
			(*timeline)[i].DurationMs = durMs
			if preview != "" {
				(*timeline)[i].Preview = preview
			}
			return
		}
	}
	*timeline = append(*timeline, ToolTimelineEntry{
		Name:       name,
		Preview:    preview,
		State:      state,
		DurationMs: durMs,
	})
}

// IsQuotaExceededError reports whether an agent error message indicates a 429 / quota / rate-limit exhaustion.
func IsQuotaExceededError(msg string) bool {
	lower := strings.ToLower(strings.TrimSpace(msg))
	if lower == "" {
		return false
	}
	for _, needle := range []string{
		"429",
		"resource_exhausted",
		"quota exceeded",
		"rate limit",
		"weekly limit",
		"5-hour",
	} {
		if strings.Contains(lower, needle) {
			return true
		}
	}
	return false
}

func (m *Manager) failJob(jobID, convID string, ctx context.Context, msg string) {
	canceled := errors.Is(ctx.Err(), context.Canceled)
	if canceled {
		msg = "Execução cancelada pelo usuário."
	}
	quotaExceeded := !canceled && IsQuotaExceededError(msg)
	errStatus := "error"
	_ = m.store.UpdateJob(jobID, strPtrOrNil(convID), &errStatus, &msg)
	payload := map[string]any{"type": "error", "error": msg}
	if quotaExceeded {
		payload["error_code"] = "quota_exceeded"
	}
	m.emitEvent(jobID, "error", payload)
	if !canceled {
		m.recordJobOutcome(jobID, convID, "error", msg, nil)
		title := "AGY Erro"
		if quotaExceeded {
			title = "AGY Cota Atingida"
		}
		m.notifyJobResult(jobID, convID, "error", title, msg, nil, quotaExceeded)
	}
}

func (m *Manager) publishInteractionNeeded(ctx context.Context, jobID, convID, kind, title, message string) {
	m.mu.Lock()
	bus := m.bus
	m.mu.Unlock()
	if bus == nil {
		return
	}
	bus.PublishInteractionNeeded(ctx, events.InteractionEvent{
		JobID:          jobID,
		ConversationID: convID,
		Kind:           kind,
		Title:          title,
		Message:        message,
	})
}

func (m *Manager) notifyJobResult(jobID, convID, status, title, summary string, outboxFiles []string, quotaExceeded bool) {
	m.mu.Lock()
	meta, ok := m.meta[jobID]
	delete(m.meta, jobID)
	bus := m.bus
	cb := m.OnJobFinish
	m.mu.Unlock()

	var elapsed time.Duration
	if ok && !meta.startedAt.IsZero() {
		elapsed = time.Since(meta.startedAt)
	}

	if bus != nil {
		ev := events.JobEvent{
			JobID:          jobID,
			ConversationID: convID,
			Engine:         meta.engine,
			Model:          meta.model,
			Status:         status,
			Title:          title,
			Summary:        summary,
			QuotaExceeded:  quotaExceeded,
			OutboxFiles:    append([]string(nil), outboxFiles...),
			Elapsed:        elapsed,
		}
		if status == "error" {
			ev.Error = summary
			bus.PublishJobFailed(context.Background(), ev)
		} else {
			bus.PublishJobCompleted(context.Background(), ev)
		}
	}

	if cb != nil {
		go cb(JobFinishNotice{
			JobID:          jobID,
			ConversationID: convID,
			Engine:         meta.engine,
			Model:          meta.model,
			Status:         status,
			Summary:        summary,
			Elapsed:        elapsed,
		})
	}
}

func extractToolPreview(step map[string]any) string {
	info, _ := step["tool_info"].(map[string]any)
	params, _ := info["parameters"].(map[string]any)
	for _, key := range []string{"CommandLine", "Path", "query"} {
		if v, ok := params[key].(string); ok && v != "" {
			return v
		}
	}
	return ""
}

func formatUsageTable(cmdData map[string]any) string {
	lines := []string{
		"### Cota de Modelos AGY\n",
		"| Grupo | Janela | Restante | Reset |",
		"| :--- | :--- | :--- | :--- |",
	}
	groups, _ := cmdData["groups"].([]any)
	for _, gRaw := range groups {
		grp, _ := gRaw.(map[string]any)
		gName, _ := grp["name"].(string)
		if gName == "" {
			gName = "-"
		}
		buckets, _ := grp["buckets"].([]any)
		for _, bRaw := range buckets {
			b, _ := bRaw.(map[string]any)
			rem, _ := b["remaining_fraction"].(float64)
			pct := math.Round(rem * 100)
			win, _ := b["window"].(string)
			if win == "" {
				win = "-"
			}
			rst, _ := b["reset_time"].(string)
			rst = strings.ReplaceAll(strings.ReplaceAll(rst, "T", " "), "Z", " UTC")
			lines = append(lines, fmt.Sprintf("| %s | %s | **%.0f%%** | `%s` |", gName, win, pct, rst))
		}
	}
	return strings.Join(lines, "\n")
}

func formatToolsSummary(tools []string) string {
	if len(tools) == 0 {
		return "*Instrução concluída com sucesso no host.*"
	}
	var b strings.Builder
	b.WriteString("*Instruções executadas no host com sucesso.*\n\n**Ações executadas:**\n")
	for _, t := range tools {
		b.WriteString("- `" + t + "`\n")
	}
	return strings.TrimRight(b.String(), "\n")
}

func truncateStr(s string, maxLen int) string {
	runes := []rune(s)
	if len(runes) <= maxLen {
		return s
	}
	return string(runes[:maxLen])
}

func strPtrOrNil(s string) *string {
	if s == "" {
		return nil
	}
	return &s
}

func nullableStr(s string) any {
	if s == "" {
		return nil
	}
	return s
}
