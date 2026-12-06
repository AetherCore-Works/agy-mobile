package jobs

import (
	"bufio"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
	"unicode/utf8"

	"github.com/Phoenix7290/agy-mobile-gateway/backend-go/internal/runner"
	"github.com/google/uuid"
)

var (
	ErrJobNotFound         = errors.New("job not found")
	ErrInteractionNotFound = errors.New("pending interaction not found or already resolved")
)

// RespondRequest delivers a user answer from the PWA or bot back to a paused ACP turn.
type RespondRequest struct {
	RequestID string         `json:"request_id"`
	Action    string         `json:"action,omitempty"`
	Content   map[string]any `json:"content,omitempty"`
	OptionID  string         `json:"option_id,omitempty"`
}

// QuestionOption represents one selectable choice in an elicitation question.
type QuestionOption struct {
	Const string `json:"const"`
	Title string `json:"title"`
}

// QuestionItem represents a parsed question from an ACP elicitation/create payload.
type QuestionItem struct {
	Key           string           `json:"key"`
	OtherKey      string           `json:"other_key,omitempty"`
	Title         string           `json:"title"`
	IsMultiSelect bool             `json:"is_multi_select"`
	Options       []QuestionOption `json:"options"`
	AllowOther    bool             `json:"allow_other"`
}

// PermissionOption represents one approval option from ACP session/request_permission.
type PermissionOption struct {
	OptionID string `json:"option_id"`
	Name     string `json:"name"`
	Kind     string `json:"kind"`
	Scope    string `json:"scope,omitempty"`
}

// ApprovalDiffHunk represents a structured file diff preview in an approval_needed card.
type ApprovalDiffHunk struct {
	Path    string `json:"path"`
	OldText string `json:"old_text,omitempty"`
	NewText string `json:"new_text,omitempty"`
	Unified string `json:"unified,omitempty"`
}

type acpCapabilities struct {
	ImagePrompt           bool
	EmbeddedContext       bool
	Fork                  bool
	List                  bool
	Load                  bool
	Close                 bool
	AdditionalDirectories bool
	SystemPromptAppend    bool
}

type acpConfigOption struct {
	ID      string `json:"id"`
	Options []struct {
		Value string `json:"value"`
		Name  string `json:"name"`
	} `json:"options"`
}

type acpSessionResult struct {
	SessionID     string            `json:"sessionId"`
	ConfigOptions []acpConfigOption `json:"configOptions"`
}

func parseACPCapabilities(raw json.RawMessage) acpCapabilities {
	var parsed struct {
		AgentCapabilities struct {
			PromptCapabilities struct {
				Image           bool `json:"image"`
				EmbeddedContext bool `json:"embeddedContext"`
			} `json:"promptCapabilities"`
			SessionCapabilities struct {
				Fork                  json.RawMessage `json:"fork"`
				List                  json.RawMessage `json:"list"`
				Load                  json.RawMessage `json:"load"`
				Close                 json.RawMessage `json:"close"`
				AdditionalDirectories json.RawMessage `json:"additionalDirectories"`
			} `json:"sessionCapabilities"`
			SessionCapabilitiesSnake struct {
				Fork                  json.RawMessage `json:"fork"`
				List                  json.RawMessage `json:"list"`
				Load                  json.RawMessage `json:"load"`
				Close                 json.RawMessage `json:"close"`
				AdditionalDirectories json.RawMessage `json:"additionalDirectories"`
			} `json:"session_capabilities"`
			Meta struct {
				Antigravity struct {
					SystemPrompt struct {
						Append bool `json:"append"`
					} `json:"systemPrompt"`
				} `json:"antigravity"`
			} `json:"_meta"`
		} `json:"agentCapabilities"`
	}
	if len(raw) == 0 || json.Unmarshal(raw, &parsed) != nil {
		return acpCapabilities{}
	}
	sc := parsed.AgentCapabilities.SessionCapabilities
	scs := parsed.AgentCapabilities.SessionCapabilitiesSnake
	hasCap := func(a, b json.RawMessage) bool {
		return (len(a) > 0 && string(a) != "null") || (len(b) > 0 && string(b) != "null")
	}
	return acpCapabilities{
		ImagePrompt:           parsed.AgentCapabilities.PromptCapabilities.Image,
		EmbeddedContext:       parsed.AgentCapabilities.PromptCapabilities.EmbeddedContext,
		Fork:                  hasCap(sc.Fork, scs.Fork),
		List:                  hasCap(sc.List, scs.List),
		Load:                  hasCap(sc.Load, scs.Load),
		Close:                 hasCap(sc.Close, scs.Close),
		AdditionalDirectories: hasCap(sc.AdditionalDirectories, scs.AdditionalDirectories),
		SystemPromptAppend:    parsed.AgentCapabilities.Meta.Antigravity.SystemPrompt.Append,
	}
}

func resolveAllowedAttachmentPath(rawPath, cacheDir, inboxDir string) string {
	base := filepath.Base(strings.TrimSpace(rawPath))
	if base == "" || base == "." || base == ".." || strings.ContainsAny(base, `/\`) {
		return ""
	}
	candidates := []string{}
	if strings.TrimSpace(cacheDir) != "" {
		candidates = append(candidates, filepath.Join(filepath.Clean(cacheDir), "uploads", base))
	}
	if strings.TrimSpace(inboxDir) != "" {
		candidates = append(candidates, filepath.Join(filepath.Clean(inboxDir), base))
	}
	for _, cand := range candidates {
		info, err := os.Stat(cand)
		if err == nil && info.Mode().IsRegular() && info.Size() > 0 {
			return cand
		}
	}
	return ""
}

func buildACPPromptBlocks(userPrompt string, attachedFiles []string, cacheDir, inboxDir string, caps acpCapabilities) ([]map[string]any, map[string]bool) {
	blocks := []map[string]any{
		{
			"type": "text",
			"text": userPrompt,
		},
	}
	inlineIncluded := map[string]bool{}
	if len(attachedFiles) == 0 || (!caps.ImagePrompt && !caps.EmbeddedContext) {
		return blocks, inlineIncluded
	}

	imageExts := map[string]string{
		".png":  "image/png",
		".jpg":  "image/jpeg",
		".jpeg": "image/jpeg",
		".webp": "image/webp",
		".gif":  "image/gif",
	}
	textExts := map[string]string{
		".txt":    "text/plain",
		".md":     "text/markdown",
		".json":   "application/json",
		".yaml":   "application/yaml",
		".yml":    "application/yaml",
		".log":    "text/plain",
		".csv":    "text/csv",
		".go":     "text/x-go",
		".ts":     "text/typescript",
		".tsx":    "text/typescript",
		".js":     "text/javascript",
		".jsx":    "text/javascript",
		".py":     "text/x-python",
		".sh":     "text/x-shellscript",
		".toml":   "application/toml",
		".sql":    "application/sql",
		".html":   "text/html",
		".css":    "text/css",
		".xml":    "application/xml",
		".svelte": "text/plain",
	}

	const maxImageBytes = 5 << 20
	const maxTextBytes = 32 << 10

	for _, orig := range attachedFiles {
		localPath := resolveAllowedAttachmentPath(orig, cacheDir, inboxDir)
		if localPath == "" {
			continue
		}
		info, err := os.Stat(localPath)
		if err != nil {
			continue
		}
		ext := strings.ToLower(filepath.Ext(localPath))
		if imgMime, isImg := imageExts[ext]; isImg && caps.ImagePrompt {
			if info.Size() <= maxImageBytes {
				if raw, err := os.ReadFile(localPath); err == nil {
					if m := mime.TypeByExtension(ext); m != "" {
						imgMime = strings.Split(m, ";")[0]
					}
					blocks = append(blocks, map[string]any{
						"type":     "image",
						"data":     base64.StdEncoding.EncodeToString(raw),
						"mimeType": imgMime,
					})
					inlineIncluded[orig] = true
				}
			}
			continue
		}
		if txtMime, isTxt := textExts[ext]; isTxt && caps.EmbeddedContext {
			if info.Size() <= maxTextBytes {
				if raw, err := os.ReadFile(localPath); err == nil && utf8.Valid(raw) {
					blocks = append(blocks, map[string]any{
						"type": "resource",
						"resource": map[string]any{
							"uri":      "file://" + filepath.ToSlash(orig),
							"mimeType": txtMime,
							"text":     string(raw),
						},
					})
					inlineIncluded[orig] = true
				}
			}
		}
	}
	return blocks, inlineIncluded
}

func resolveThoughtLevelValue(requested string, configOptions []acpConfigOption) string {
	req := strings.ToLower(strings.TrimSpace(requested))
	if req == "" {
		return ""
	}
	var allowed []string
	for _, opt := range configOptions {
		if opt.ID == "thought_level" {
			for _, item := range opt.Options {
				allowed = append(allowed, strings.ToLower(strings.TrimSpace(item.Value)))
			}
		}
	}
	if len(allowed) == 0 {
		if req == "max" {
			return "xhigh"
		}
		return req
	}
	for _, a := range allowed {
		if a == req {
			return req
		}
	}
	if req == "max" {
		for _, a := range allowed {
			if a == "xhigh" {
				return "xhigh"
			}
		}
		for _, a := range allowed {
			if a == "high" {
				return "high"
			}
		}
	}
	return ""
}

// RespondToJob routes an interactive response (question answer or HITL decision) to a running job.
func (m *Manager) RespondToJob(jobID string, req RespondRequest) error {
	reqID := strings.TrimSpace(req.RequestID)
	if reqID == "" {
		return ErrInteractionNotFound
	}
	job, err := m.store.GetJob(jobID)
	if err != nil || job == nil {
		return ErrJobNotFound
	}

	m.mu.Lock()
	jobMap := m.interactions[jobID]
	ch, ok := jobMap[reqID]
	if ok {
		delete(jobMap, reqID)
	}
	m.mu.Unlock()
	if !ok {
		return ErrInteractionNotFound
	}

	select {
	case ch <- req:
	default:
	}
	return nil
}

func (m *Manager) registerInteraction(jobID, reqID string) chan RespondRequest {
	ch := make(chan RespondRequest, 1)
	m.mu.Lock()
	if m.interactions == nil {
		m.interactions = map[string]map[string]chan RespondRequest{}
	}
	if m.interactions[jobID] == nil {
		m.interactions[jobID] = map[string]chan RespondRequest{}
	}
	m.interactions[jobID][reqID] = ch
	m.mu.Unlock()
	return ch
}

func (m *Manager) unregisterInteraction(jobID, reqID string) {
	m.mu.Lock()
	if m.interactions != nil && m.interactions[jobID] != nil {
		delete(m.interactions[jobID], reqID)
	}
	m.mu.Unlock()
}

func (m *Manager) resolveHITLTimeoutSec() int {
	if m != nil && m.store != nil {
		if v, ok := m.store.GetSettingInt("hitl_approval_timeout_sec"); ok {
			if v < 0 {
				return 0
			}
			return v
		}
	}
	if m != nil && m.cfg.HitlApprovalTimeoutSec > 0 {
		return m.cfg.HitlApprovalTimeoutSec
	}
	return 0
}

// selectFailClosedOptionID picks a safe deny/reject option when HITL times out (never auto-approves).
func selectFailClosedOptionID(opts []PermissionOption) string {
	for _, o := range opts {
		if o.Scope == "reject" || o.Scope == "deny" {
			idLow := strings.ToLower(o.OptionID)
			if strings.Contains(idLow, "once") {
				return o.OptionID
			}
		}
	}
	for _, o := range opts {
		if o.Scope == "reject" || o.Scope == "deny" {
			return o.OptionID
		}
	}
	return ""
}

type acpRPCMessage struct {
	JSONRPC string          `json:"jsonrpc,omitempty"`
	ID      json.RawMessage `json:"id,omitempty"`
	Method  string          `json:"method,omitempty"`
	Params  json.RawMessage `json:"params,omitempty"`
	Result  json.RawMessage `json:"result,omitempty"`
	Error   *acpRPCError    `json:"error,omitempty"`
}

type acpRPCError struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
}

type acpClient struct {
	stdin   io.WriteCloser
	writeMu sync.Mutex
	nextID  atomic.Int64

	rpcMu      sync.Mutex
	pendingRPC map[string]chan acpRPCMessage
}

func newACPClient(stdin io.WriteCloser) *acpClient {
	return &acpClient{
		stdin:      stdin,
		pendingRPC: map[string]chan acpRPCMessage{},
	}
}

func normalizeRPCID(raw json.RawMessage) string {
	trimmed := strings.TrimSpace(string(raw))
	if trimmed == "" || trimmed == "null" {
		return ""
	}
	var s string
	if json.Unmarshal(raw, &s) == nil {
		return s
	}
	return trimmed
}

func (c *acpClient) writeJSON(v any) error {
	payload, err := json.Marshal(v)
	if err != nil {
		return err
	}
	c.writeMu.Lock()
	defer c.writeMu.Unlock()
	_, err = c.stdin.Write(append(payload, '\n'))
	return err
}

func (c *acpClient) call(ctx context.Context, method string, params any) (json.RawMessage, error) {
	idNum := c.nextID.Add(1)
	idKey := strconv.FormatInt(idNum, 10)
	ch := make(chan acpRPCMessage, 1)

	c.rpcMu.Lock()
	c.pendingRPC[idKey] = ch
	c.rpcMu.Unlock()

	defer func() {
		c.rpcMu.Lock()
		delete(c.pendingRPC, idKey)
		c.rpcMu.Unlock()
	}()

	err := c.writeJSON(map[string]any{
		"jsonrpc": "2.0",
		"id":      idNum,
		"method":  method,
		"params":  params,
	})
	if err != nil {
		return nil, err
	}

	select {
	case resp, ok := <-ch:
		if !ok {
			return nil, errors.New("acp connection closed")
		}
		if resp.Error != nil {
			return nil, fmt.Errorf("%s (code %d)", resp.Error.Message, resp.Error.Code)
		}
		return resp.Result, nil
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

func (c *acpClient) notify(method string, params any) {
	_ = c.writeJSON(map[string]any{
		"jsonrpc": "2.0",
		"method":  method,
		"params":  params,
	})
}

func (c *acpClient) replyResult(rawID json.RawMessage, result any) {
	_ = c.writeJSON(map[string]any{
		"jsonrpc": "2.0",
		"id":      rawID,
		"result":  result,
	})
}

func (c *acpClient) replyError(rawID json.RawMessage, code int, msg string) {
	_ = c.writeJSON(map[string]any{
		"jsonrpc": "2.0",
		"id":      rawID,
		"error": map[string]any{
			"code":    code,
			"message": msg,
		},
	})
}

func (c *acpClient) deliverResponse(msg acpRPCMessage) {
	key := normalizeRPCID(msg.ID)
	if key == "" {
		return
	}
	c.rpcMu.Lock()
	ch, ok := c.pendingRPC[key]
	if ok {
		delete(c.pendingRPC, key)
	}
	c.rpcMu.Unlock()
	if ok {
		ch <- msg
		close(ch)
	}
}

func (c *acpClient) closeAllPending() {
	c.rpcMu.Lock()
	for k, ch := range c.pendingRPC {
		delete(c.pendingRPC, k)
		close(ch)
	}
	c.rpcMu.Unlock()
}

func (m *Manager) runAGYJobDispatch(ctx context.Context, jobID string, convID *string, opts agyRunOptions) {
	if ir, ok := m.runner.(runner.InteractiveRunner); ok && !strings.HasPrefix(strings.TrimSpace(opts.userPrompt), "/usage") {
		if m.runAGYACPJob(ctx, ir, jobID, convID, opts) {
			return
		}
	}
	m.runAGYJob(ctx, jobID, convID, opts)
}

// runAGYACPJob executes the prompt via bidirectional `agy acp` JSON-RPC.
// Returns false only if `agy acp` is unavailable before any prompt executes (allowing `-p` fallback).
func (m *Manager) runAGYACPJob(ctx context.Context, ir runner.InteractiveRunner, jobID string, convID *string, opts agyRunOptions) bool {
	selectedModel := opts.selectedModel
	permMode := opts.permMode
	args := []string{"agy", "acp"}
	if permMode == "autonomous" {
		args = append(args, "--dangerously-skip-permissions")
	}
	if opts.sandbox {
		args = append(args, "--sandbox")
	}

	cmd, stdin, stdout, stderr, err := ir.StartInteractiveAGYProcess(ctx, args)
	if err != nil {
		return false
	}

	client := newACPClient(stdin)
	beforeOutbox := m.snapshotOutbox(ctx)

	currentConvID := ""
	if convID != nil {
		currentConvID = *convID
	}

	var stateMu sync.Mutex
	var respBuilder strings.Builder
	emittedAny := false
	executedTools := []string{}
	seenTools := map[string]bool{}
	toolTimeline := []ToolTimelineEntry{}
	toolStarts := map[string]time.Time{}

	var reqWG sync.WaitGroup
	readDone := make(chan struct{})

	var stderrMu sync.Mutex
	var stderrBuf strings.Builder
	go func() {
		_, _ = io.Copy(&lockedWriter{mu: &stderrMu, w: &stderrBuf}, io.LimitReader(stderr, 8192))
	}()

	go func() {
		defer close(readDone)
		defer client.closeAllPending()
		scanner := bufio.NewScanner(stdout)
		scanner.Buffer(make([]byte, 64*1024), 8*1024*1024)
		for scanner.Scan() {
			line := strings.TrimSpace(scanner.Text())
			if line == "" {
				continue
			}
			var msg acpRPCMessage
			if json.Unmarshal([]byte(line), &msg) != nil {
				continue
			}
			if msg.Method != "" && len(msg.ID) > 0 && string(msg.ID) != "null" {
				reqWG.Add(1)
				go func(req acpRPCMessage) {
					defer reqWG.Done()
					m.handleACPServerRequest(ctx, client, jobID, req)
				}(msg)
				continue
			}
			if msg.Method == "session/update" {
				m.handleACPUpdate(jobID, msg.Params, &stateMu, &respBuilder, &emittedAny, &executedTools, seenTools, &toolTimeline, toolStarts)
				continue
			}
			if len(msg.ID) > 0 && msg.Method == "" {
				client.deliverResponse(msg)
			}
		}
	}()

	initCtx, initCancel := context.WithTimeout(ctx, 20*time.Second)
	initRaw, initErr := client.call(initCtx, "initialize", map[string]any{
		"protocolVersion": 1,
		"clientCapabilities": map[string]any{
			"elicitation": map[string]any{
				"form": map[string]any{},
				"url":  map[string]any{},
			},
		},
		"clientInfo": map[string]any{
			"name":    "agy-mobile-gateway",
			"version": "1.0.0",
		},
	})
	initCancel()
	if initErr != nil {
		_ = stdin.Close()
		if cmd.Process != nil {
			_ = cmd.Process.Kill()
		}
		<-readDone
		_ = cmd.Wait()
		if ctx.Err() == nil {
			return false
		}
		defer m.cleanupJob(jobID)
		m.failJob(jobID, currentConvID, ctx, initErr.Error())
		return true
	}

	defer m.cleanupJob(jobID)

	caps := parseACPCapabilities(initRaw)
	promptBlocks, inlineAttached := buildACPPromptBlocks(opts.userPrompt, opts.attachedFiles, m.cfg.Dirs.CacheDir, m.cfg.Dirs.InboxDir, caps)
	sysAppend := m.buildSystemContext(opts.userPrompt, opts.attachedFiles, inlineAttached)
	if !caps.SystemPromptAppend {
		promptBlocks[0]["text"] = m.buildAgentPrompt(opts.userPrompt, opts.attachedFiles)
	}

	cwd := ir.AGYWorkingDir(ctx)
	sessionParams := map[string]any{
		"cwd":        cwd,
		"mcpServers": []any{},
	}
	if caps.AdditionalDirectories && len(opts.additionalDirs) > 0 {
		sessionParams["additionalDirectories"] = opts.additionalDirs
	}
	if caps.SystemPromptAppend && sysAppend != "" {
		sessionParams["_meta"] = map[string]any{
			"antigravity": map[string]any{
				"systemPrompt": map[string]any{
					"append": sysAppend,
				},
			},
		}
	}

	var sessParsed acpSessionResult
	if currentConvID != "" {
		sessionParams["sessionId"] = currentConvID
		sessRaw, sessErr := client.call(ctx, "session/resume", sessionParams)
		if sessErr != nil {
			_ = stdin.Close()
			<-readDone
			_ = cmd.Wait()
			m.failJob(jobID, currentConvID, ctx, sessErr.Error())
			return true
		}
		_ = json.Unmarshal(sessRaw, &sessParsed)
	} else {
		sessRaw, sessErr := client.call(ctx, "session/new", sessionParams)
		if sessErr != nil {
			_ = stdin.Close()
			<-readDone
			_ = cmd.Wait()
			m.failJob(jobID, currentConvID, ctx, sessErr.Error())
			return true
		}
		if json.Unmarshal(sessRaw, &sessParsed) == nil && sessParsed.SessionID != "" {
			currentConvID = sessParsed.SessionID
			_ = m.store.UpdateJob(jobID, &currentConvID, nil, nil)
			m.recordInputAttachmentsOnce(&opts.inputRecorded, currentConvID, jobID, opts.userPrompt, opts.attachedFiles)
		}
	}

	m.emitEvent(jobID, "init", map[string]any{
		"type":            "init",
		"conversation_id": nullableStr(currentConvID),
		"model":           selectedModel,
	})

	if selectedModel != "" {
		if _, err := client.call(ctx, "session/set_model", map[string]any{
			"sessionId": currentConvID,
			"modelId":   selectedModel,
		}); err != nil {
			_ = stdin.Close()
			<-readDone
			_ = cmd.Wait()
			m.failJob(jobID, currentConvID, ctx, err.Error())
			return true
		}
	}

	if acpMode := mapPermModeToACP(permMode); acpMode != "" {
		_, _ = client.call(ctx, "session/set_mode", map[string]any{
			"sessionId": currentConvID,
			"modeId":    acpMode,
		})
	}

	if targetThought := resolveThoughtLevelValue(opts.effort, sessParsed.ConfigOptions); targetThought != "" {
		_, _ = client.call(ctx, "session/set_config_option", map[string]any{
			"sessionId": currentConvID,
			"configId":  "thought_level",
			"value":     targetThought,
		})
	}

	cancelWatchDone := make(chan struct{})
	go func() {
		select {
		case <-ctx.Done():
			if currentConvID != "" {
				client.notify("session/cancel", map[string]any{"sessionId": currentConvID})
			}
			_ = stdin.Close()
		case <-cancelWatchDone:
		}
	}()

	_, promptErr := client.call(ctx, "session/prompt", map[string]any{
		"sessionId": currentConvID,
		"prompt":    promptBlocks,
	})
	close(cancelWatchDone)
	reqWG.Wait()
	if caps.Close && currentConvID != "" && ctx.Err() == nil {
		closeCtx, closeCancel := context.WithTimeout(context.Background(), 2*time.Second)
		_, _ = client.call(closeCtx, "session/close", map[string]any{"sessionId": currentConvID})
		closeCancel()
	}
	_ = stdin.Close()
	<-readDone
	waitErr := cmd.Wait()

	if errors.Is(ctx.Err(), context.Canceled) {
		m.failJob(jobID, currentConvID, ctx, "Execução cancelada pelo usuário.")
		return true
	}

	stateMu.Lock()
	finalResp := strings.TrimSpace(respBuilder.String())
	hasEmitted := emittedAny
	toolsSnapshot := append([]string{}, executedTools...)
	timelineSnapshot := append([]ToolTimelineEntry{}, toolTimeline...)
	stateMu.Unlock()

	if promptErr != nil {
		msg := promptErr.Error()
		stderrMu.Lock()
		se := strings.TrimSpace(stderrBuf.String())
		stderrMu.Unlock()
		if se != "" && !strings.Contains(msg, se) {
			msg = se
		}
		m.failJob(jobID, currentConvID, ctx, msg)
		return true
	}
	if waitErr != nil && !hasEmitted {
		stderrMu.Lock()
		se := strings.TrimSpace(stderrBuf.String())
		stderrMu.Unlock()
		if se == "" {
			se = fmt.Sprintf("Processo saiu com erro (%v)", waitErr)
		}
		m.failJob(jobID, currentConvID, ctx, se)
		return true
	}

	if !hasEmitted {
		summary := formatToolsSummary(toolsSnapshot)
		m.emitEvent(jobID, "delta", map[string]any{"type": "delta", "text": summary})
		finalResp = summary
	}

	snippet := truncateStr(finalResp, 320)
	newOutbox := m.collectAndRecordOutbox(ctx, currentConvID, jobID, snippet, beforeOutbox)
	m.emitEvent(jobID, "done", map[string]any{
		"type":            "done",
		"conversation_id": nullableStr(currentConvID),
		"status":          "SUCCESS",
		"executed_tools":  toolsSnapshot,
		"tool_timeline":   timelineSnapshot,
		"response":        finalResp,
		"outbox_files":    newOutbox,
	})
	doneStatus := "completed"
	_ = m.store.UpdateJob(jobID, strPtrOrNil(currentConvID), &doneStatus, nil)

	m.recordJobOutcome(jobID, currentConvID, "completed", "", toolsSnapshot)
	m.notifyJobResult(jobID, currentConvID, "completed", "AGY Concluído", fmt.Sprintf("Sessão finalizada (%s).", selectedModel), newOutbox, false)
	return true
}

func mapPermModeToACP(permMode string) string {
	switch permMode {
	case "readonly":
		return "plan"
	case "copilot":
		return "accept-edits"
	case "auto", "autonomous":
		return "auto"
	default:
		return ""
	}
}

func validateACPSessionID(convID string) (string, error) {
	clean := strings.TrimSpace(convID)
	if clean == "" || clean == "." || clean == ".." || strings.ContainsAny(clean, "/\\ \t\r\n") {
		return "", fmt.Errorf("invalid conversation ID")
	}
	return clean, nil
}

func (m *Manager) openControlACPClient(ctx context.Context) (runner.InteractiveRunner, *exec.Cmd, *acpClient, io.WriteCloser, <-chan struct{}, acpCapabilities, error) {
	ir, ok := m.runner.(runner.InteractiveRunner)
	if !ok {
		return nil, nil, nil, nil, nil, acpCapabilities{}, fmt.Errorf("runner ativo não suporta protocolo ACP")
	}
	cmd, stdin, stdout, stderr, err := ir.StartInteractiveAGYProcess(ctx, []string{"agy", "acp"})
	if err != nil {
		return nil, nil, nil, nil, nil, acpCapabilities{}, err
	}
	client := newACPClient(stdin)
	readDone := make(chan struct{})
	go func() {
		_, _ = io.Copy(io.Discard, io.LimitReader(stderr, 8192))
	}()
	go func() {
		defer close(readDone)
		defer client.closeAllPending()
		scanner := bufio.NewScanner(stdout)
		scanner.Buffer(make([]byte, 64*1024), 4*1024*1024)
		for scanner.Scan() {
			line := strings.TrimSpace(scanner.Text())
			if line == "" {
				continue
			}
			var msg acpRPCMessage
			if json.Unmarshal([]byte(line), &msg) != nil {
				continue
			}
			if len(msg.ID) > 0 && msg.Method == "" {
				client.deliverResponse(msg)
			}
		}
	}()

	initCtx, initCancel := context.WithTimeout(ctx, 15*time.Second)
	initRaw, initErr := client.call(initCtx, "initialize", map[string]any{
		"protocolVersion":    1,
		"clientCapabilities": map[string]any{},
		"clientInfo": map[string]any{
			"name":    "agy-mobile-gateway",
			"version": "1.0.0",
		},
	})
	initCancel()
	if initErr != nil {
		_ = stdin.Close()
		if cmd.Process != nil {
			_ = cmd.Process.Kill()
		}
		<-readDone
		_ = cmd.Wait()
		return nil, nil, nil, nil, nil, acpCapabilities{}, initErr
	}
	return ir, cmd, client, stdin, readDone, parseACPCapabilities(initRaw), nil
}

// ForkAGYConversation branches an existing AGY conversation using ACP `session/fork`.
func (m *Manager) ForkAGYConversation(ctx context.Context, sourceConvID string, additionalDirs []string) (string, error) {
	cleanID, err := validateACPSessionID(sourceConvID)
	if err != nil {
		return "", err
	}
	cctx, cancel := context.WithTimeout(ctx, 25*time.Second)
	defer cancel()

	ir, cmd, client, stdin, readDone, caps, err := m.openControlACPClient(cctx)
	if err != nil {
		return "", err
	}
	defer func() {
		_ = stdin.Close()
		<-readDone
		_ = cmd.Wait()
	}()

	if !caps.Fork {
		return "", fmt.Errorf("servidor AGY ACP no host não suporta session/fork (requer agy >= 1.5.23)")
	}
	params := map[string]any{
		"sessionId":  cleanID,
		"cwd":        ir.AGYWorkingDir(cctx),
		"mcpServers": []any{},
	}
	cleanDirs := sanitizeAdditionalDirs(additionalDirs)
	if caps.AdditionalDirectories && len(cleanDirs) > 0 {
		params["additionalDirectories"] = cleanDirs
	}
	forkRaw, forkErr := client.call(cctx, "session/fork", params)
	if forkErr != nil {
		return "", forkErr
	}
	var forkRes struct {
		SessionID string `json:"sessionId"`
	}
	if err := json.Unmarshal(forkRaw, &forkRes); err != nil || strings.TrimSpace(forkRes.SessionID) == "" {
		return "", fmt.Errorf("session/fork não retornou sessionId válido")
	}
	if caps.Close {
		closeCtx, closeCancel := context.WithTimeout(context.Background(), 2*time.Second)
		_, _ = client.call(closeCtx, "session/close", map[string]any{"sessionId": forkRes.SessionID})
		closeCancel()
	}
	return forkRes.SessionID, nil
}

// ListAGYSessionsACP fetches active/saved AGY conversations using ACP `session/list`.
func (m *Manager) ListAGYSessionsACP(ctx context.Context) ([]runner.ConversationSummary, error) {
	cctx, cancel := context.WithTimeout(ctx, 12*time.Second)
	defer cancel()

	_, cmd, client, stdin, readDone, caps, err := m.openControlACPClient(cctx)
	if err != nil {
		return nil, err
	}
	defer func() {
		_ = stdin.Close()
		<-readDone
		_ = cmd.Wait()
	}()

	if !caps.List {
		return []runner.ConversationSummary{}, nil
	}
	raw, err := client.call(cctx, "session/list", map[string]any{})
	if err != nil {
		return nil, err
	}
	var parsed struct {
		Sessions []struct {
			SessionID string `json:"sessionId"`
			Cwd       string `json:"cwd"`
			Title     string `json:"title"`
			UpdatedAt string `json:"updatedAt"`
		} `json:"sessions"`
	}
	if err := json.Unmarshal(raw, &parsed); err != nil {
		return nil, err
	}
	out := make([]runner.ConversationSummary, 0, len(parsed.Sessions))
	for _, s := range parsed.Sessions {
		if strings.TrimSpace(s.SessionID) == "" {
			continue
		}
		title := strings.TrimSpace(s.Title)
		if title == "" {
			title = "Sessão AGY"
		}
		out = append(out, runner.ConversationSummary{
			ID:        s.SessionID,
			Title:     title,
			UpdatedAt: s.UpdatedAt,
			Engine:    "agy",
		})
	}
	return out, nil
}

func (m *Manager) handleACPUpdate(
	jobID string,
	rawParams json.RawMessage,
	mu *sync.Mutex,
	respBuilder *strings.Builder,
	emittedAny *bool,
	executedTools *[]string,
	seenTools map[string]bool,
	toolTimeline *[]ToolTimelineEntry,
	toolStarts map[string]time.Time,
) {
	var envelope struct {
		Update map[string]any `json:"update"`
	}
	if json.Unmarshal(rawParams, &envelope) != nil || envelope.Update == nil {
		return
	}
	upd := envelope.Update
	kind, _ := upd["sessionUpdate"].(string)

	switch kind {
	case "agent_message_chunk":
		content, _ := upd["content"].(map[string]any)
		text, _ := content["text"].(string)
		if text == "" {
			return
		}
		mu.Lock()
		*emittedAny = true
		respBuilder.WriteString(text)
		mu.Unlock()
		m.emitEvent(jobID, "delta", map[string]any{"type": "delta", "text": text})

	case "tool_call", "tool_call_update":
		toolName, _ := upd["name"].(string)
		if toolName == "" {
			toolName, _ = upd["title"].(string)
		}
		if toolName == "" {
			toolName = "tool"
		}
		rawStatus, _ := upd["status"].(string)
		toolState := mapACPToolState(rawStatus)
		preview := extractACPToolPreview(upd)

		mu.Lock()
		if toolState == "ACTIVE" && !seenTools[toolName] {
			seenTools[toolName] = true
			*executedTools = append(*executedTools, toolName)
		}
		recordToolTimelineStep(toolTimeline, toolStarts, toolName, truncateStr(preview, 80), toolState)
		mu.Unlock()

		m.emitEvent(jobID, "tool", map[string]any{
			"type":    "tool",
			"name":    toolName,
			"state":   toolState,
			"preview": truncateStr(preview, 80),
		})
	}
}

func mapACPToolState(rawStatus string) string {
	switch strings.ToLower(strings.TrimSpace(rawStatus)) {
	case "completed":
		return "DONE"
	case "failed", "error", "cancelled", "canceled":
		return "ERROR"
	default:
		return "ACTIVE"
	}
}

func extractACPToolPreview(upd map[string]any) string {
	for _, field := range []string{"rawInput", "args"} {
		if m, ok := upd[field].(map[string]any); ok {
			for _, key := range []string{"CommandLine", "command", "cmd", "Path", "path", "TargetFile", "file", "Query", "query", "URL", "url"} {
				if val, ok := m[key].(string); ok && strings.TrimSpace(val) != "" {
					return strings.TrimSpace(val)
				}
			}
		}
	}
	if title, ok := upd["title"].(string); ok {
		return strings.TrimSpace(title)
	}
	return ""
}

func (m *Manager) handleACPServerRequest(ctx context.Context, client *acpClient, jobID string, req acpRPCMessage) {
	reqID := strings.ReplaceAll(uuid.NewString(), "-", "")[:12]

	switch req.Method {
	case "elicitation/create":
		var params map[string]any
		_ = json.Unmarshal(req.Params, &params)
		msgText, _ := params["message"].(string)
		questions := parseElicitationQuestions(params)
		if len(questions) == 0 {
			client.replyResult(req.ID, map[string]any{"action": "decline"})
			return
		}

		ch := m.registerInteraction(jobID, reqID)
		defer m.unregisterInteraction(jobID, reqID)

		m.emitEvent(jobID, "question_needed", map[string]any{
			"type":       "question_needed",
			"request_id": reqID,
			"message":    msgText,
			"questions":  questions,
		})
		m.publishInteractionNeeded(ctx, jobID, "", "question", "AGY aguarda resposta", msgText)

		select {
		case reply := <-ch:
			if strings.EqualFold(strings.TrimSpace(reply.Action), "accept") && len(reply.Content) > 0 {
				client.replyResult(req.ID, map[string]any{
					"action":  "accept",
					"content": reply.Content,
				})
			} else {
				client.replyResult(req.ID, map[string]any{"action": "decline"})
			}
		case <-ctx.Done():
			client.replyResult(req.ID, map[string]any{"action": "cancel"})
		}

		m.emitEvent(jobID, "question_resolved", map[string]any{
			"type":       "question_resolved",
			"request_id": reqID,
		})

	case "session/request_permission":
		var params struct {
			ToolCall map[string]any `json:"toolCall"`
			Options  []struct {
				OptionID string `json:"optionId"`
				Name     string `json:"name"`
				Kind     string `json:"kind"`
			} `json:"options"`
		}
		_ = json.Unmarshal(req.Params, &params)
		toolName, _ := params.ToolCall["name"].(string)
		if toolName == "" {
			toolName = "permissão"
		}
		cmdPreview := extractACPToolPreview(params.ToolCall)
		diffs := extractACPPermissionDiffs(params.ToolCall)
		opts := make([]PermissionOption, 0, len(params.Options))
		for _, o := range params.Options {
			opts = append(opts, PermissionOption{
				OptionID: o.OptionID,
				Name:     o.Name,
				Kind:     o.Kind,
				Scope:    classifyPermissionScope(o.Kind, o.OptionID),
			})
		}

		ch := m.registerInteraction(jobID, reqID)
		defer m.unregisterInteraction(jobID, reqID)

		timeoutSec := m.resolveHITLTimeoutSec()
		evPayload := map[string]any{
			"type":       "approval_needed",
			"request_id": reqID,
			"tool":       toolName,
			"command":    cmdPreview,
			"options":    opts,
		}
		if timeoutSec > 0 {
			evPayload["timeout_sec"] = timeoutSec
			evPayload["expires_at"] = time.Now().UTC().Add(time.Duration(timeoutSec) * time.Second).Format(time.RFC3339)
		}
		if len(diffs) > 0 {
			evPayload["diffs"] = diffs
		}
		m.emitEvent(jobID, "approval_needed", evPayload)
		m.publishInteractionNeeded(ctx, jobID, "", "approval", "AGY aguarda aprovação", fmt.Sprintf("%s: %s", toolName, truncateStr(cmdPreview, 120)))

		var timer *time.Timer
		var timerCh <-chan time.Time
		if timeoutSec > 0 {
			timer = time.NewTimer(time.Duration(timeoutSec) * time.Second)
			defer timer.Stop()
			timerCh = timer.C
		}

		timedOut := false
		select {
		case reply := <-ch:
			if strings.TrimSpace(reply.OptionID) != "" {
				client.replyResult(req.ID, map[string]any{
					"outcome": map[string]any{
						"outcome":  "selected",
						"optionId": reply.OptionID,
					},
				})
			} else {
				client.replyResult(req.ID, map[string]any{
					"outcome": map[string]any{"outcome": "cancelled"},
				})
			}
		case <-timerCh:
			timedOut = true
			if denyID := selectFailClosedOptionID(opts); denyID != "" {
				client.replyResult(req.ID, map[string]any{
					"outcome": map[string]any{
						"outcome":  "selected",
						"optionId": denyID,
					},
				})
			} else {
				client.replyResult(req.ID, map[string]any{
					"outcome": map[string]any{"outcome": "cancelled"},
				})
			}
		case <-ctx.Done():
			client.replyResult(req.ID, map[string]any{
				"outcome": map[string]any{"outcome": "cancelled"},
			})
		}

		resolvedPayload := map[string]any{
			"type":       "approval_resolved",
			"request_id": reqID,
		}
		if timedOut {
			resolvedPayload["timed_out"] = true
			resolvedPayload["reason"] = "timeout"
		}
		m.emitEvent(jobID, "approval_resolved", resolvedPayload)

	default:
		client.replyError(req.ID, -32601, fmt.Sprintf("unsupported client method: %s", req.Method))
	}
}

func parseElicitationQuestions(params map[string]any) []QuestionItem {
	schema, _ := params["requestedSchema"].(map[string]any)
	props, _ := schema["properties"].(map[string]any)
	if len(props) == 0 {
		return nil
	}

	keys := make([]string, 0, len(props))
	for k := range props {
		if strings.HasSuffix(k, "_other") {
			continue
		}
		keys = append(keys, k)
	}
	sort.Slice(keys, func(i, j int) bool {
		ni, erri := strconv.Atoi(strings.TrimPrefix(keys[i], "q"))
		nj, errj := strconv.Atoi(strings.TrimPrefix(keys[j], "q"))
		if erri == nil && errj == nil {
			return ni < nj
		}
		return keys[i] < keys[j]
	})

	out := make([]QuestionItem, 0, len(keys))
	for _, key := range keys {
		prop, _ := props[key].(map[string]any)
		if prop == nil {
			continue
		}
		title, _ := prop["title"].(string)
		if title == "" {
			title = key
		}
		propType, _ := prop["type"].(string)
		isMulti := propType == "array"

		var rawOpts []any
		if isMulti {
			if items, ok := prop["items"].(map[string]any); ok {
				rawOpts, _ = items["anyOf"].([]any)
				if len(rawOpts) == 0 {
					rawOpts, _ = items["oneOf"].([]any)
				}
			}
		} else {
			rawOpts, _ = prop["oneOf"].([]any)
			if len(rawOpts) == 0 {
				rawOpts, _ = prop["anyOf"].([]any)
			}
		}

		options := make([]QuestionOption, 0, len(rawOpts))
		for _, ro := range rawOpts {
			om, _ := ro.(map[string]any)
			if om == nil {
				continue
			}
			cVal, _ := om["const"].(string)
			oTitle, _ := om["title"].(string)
			if cVal == "" && oTitle == "" {
				continue
			}
			if oTitle == "" {
				oTitle = cVal
			}
			options = append(options, QuestionOption{Const: cVal, Title: oTitle})
		}

		otherKey := key + "_other"
		_, hasOther := props[otherKey]

		item := QuestionItem{
			Key:           key,
			Title:         title,
			IsMultiSelect: isMulti,
			Options:       options,
			AllowOther:    hasOther,
		}
		if hasOther {
			item.OtherKey = otherKey
		}
		out = append(out, item)
	}
	return out
}

type lockedWriter struct {
	mu *sync.Mutex
	w  io.Writer
}

func (lw *lockedWriter) Write(p []byte) (int, error) {
	lw.mu.Lock()
	defer lw.mu.Unlock()
	return lw.w.Write(p)
}

func classifyPermissionScope(kind, optionID string) string {
	k := strings.ToLower(strings.TrimSpace(kind))
	id := strings.ToLower(strings.TrimSpace(optionID))
	if strings.Contains(k, "reject") || id == "deny" || id == "reject" {
		return "reject"
	}
	if strings.Contains(k, "always") || strings.Contains(k, "session") || strings.Contains(id, "session") || strings.Contains(id, "always") {
		return "session"
	}
	if strings.Contains(k, "once") || k == "allow" || strings.Contains(id, "once") || id == "allow" {
		return "once"
	}
	return "once"
}

func extractACPPermissionDiffs(toolCall map[string]any) []ApprovalDiffHunk {
	if len(toolCall) == 0 {
		return nil
	}
	var out []ApprovalDiffHunk
	const maxDiffLines = 160

	if items, ok := toolCall["content"].([]any); ok {
		for _, raw := range items {
			m, ok := raw.(map[string]any)
			if !ok {
				continue
			}
			t, _ := m["type"].(string)
			if t != "diff" {
				continue
			}
			path, _ := m["path"].(string)
			oldText := firstNonEmptyString(m, "oldText", "old_text")
			newText := firstNonEmptyString(m, "newText", "new_text")
			if path == "" && oldText == "" && newText == "" {
				continue
			}
			out = append(out, ApprovalDiffHunk{
				Path:    path,
				OldText: oldText,
				NewText: newText,
				Unified: buildUnifiedDiff(oldText, newText, maxDiffLines),
			})
		}
	}
	if len(out) > 0 {
		return out
	}

	for _, field := range []string{"rawInput", "args"} {
		inp, ok := toolCall[field].(map[string]any)
		if !ok {
			continue
		}
		path := firstNonEmptyString(inp, "Path", "TargetFile", "path", "file")
		if edits, ok := inp["Edits"].([]any); ok && len(edits) > 0 {
			for _, eraw := range edits {
				em, ok := eraw.(map[string]any)
				if !ok {
					continue
				}
				oldText := firstNonEmptyString(em, "Target", "oldText", "old_text")
				newText := firstNonEmptyString(em, "Replacement", "newText", "new_text")
				if oldText == "" && newText == "" {
					continue
				}
				out = append(out, ApprovalDiffHunk{
					Path:    path,
					OldText: oldText,
					NewText: newText,
					Unified: buildUnifiedDiff(oldText, newText, maxDiffLines),
				})
			}
		} else if target, hasTarget := inp["Target"].(string); hasTarget {
			repl, _ := inp["Replacement"].(string)
			out = append(out, ApprovalDiffHunk{
				Path:    path,
				OldText: target,
				NewText: repl,
				Unified: buildUnifiedDiff(target, repl, maxDiffLines),
			})
		} else if content, hasContent := inp["Content"].(string); hasContent && path != "" {
			out = append(out, ApprovalDiffHunk{
				Path:    path,
				NewText: content,
				Unified: buildUnifiedDiff("", content, maxDiffLines),
			})
		}
		if len(out) > 0 {
			return out
		}
	}
	return nil
}

func firstNonEmptyString(m map[string]any, keys ...string) string {
	for _, k := range keys {
		if v, ok := m[k].(string); ok && v != "" {
			return v
		}
	}
	return ""
}

func splitLinesNormalized(s string) []string {
	if s == "" {
		return nil
	}
	s = strings.ReplaceAll(s, "\r\n", "\n")
	lines := strings.Split(s, "\n")
	if len(lines) > 0 && lines[len(lines)-1] == "" {
		lines = lines[:len(lines)-1]
	}
	return lines
}

type diffOp struct {
	kind rune // ' ', '-', '+'
	text string
}

func buildUnifiedDiff(oldText, newText string, maxLines int) string {
	if maxLines <= 0 {
		maxLines = 160
	}
	oldLines := splitLinesNormalized(oldText)
	newLines := splitLinesNormalized(newText)
	if len(oldLines) == 0 && len(newLines) == 0 {
		return ""
	}

	var ops []diffOp
	if len(oldLines)*len(newLines) <= 40000 {
		n, m := len(oldLines), len(newLines)
		dp := make([][]int, n+1)
		for i := range dp {
			dp[i] = make([]int, m+1)
		}
		for i := n - 1; i >= 0; i-- {
			for j := m - 1; j >= 0; j-- {
				if oldLines[i] == newLines[j] {
					dp[i][j] = dp[i+1][j+1] + 1
				} else if dp[i+1][j] >= dp[i][j+1] {
					dp[i][j] = dp[i+1][j]
				} else {
					dp[i][j] = dp[i][j+1]
				}
			}
		}
		i, j := 0, 0
		for i < n && j < m {
			if oldLines[i] == newLines[j] {
				ops = append(ops, diffOp{kind: ' ', text: oldLines[i]})
				i++
				j++
			} else if dp[i+1][j] >= dp[i][j+1] {
				ops = append(ops, diffOp{kind: '-', text: oldLines[i]})
				i++
			} else {
				ops = append(ops, diffOp{kind: '+', text: newLines[j]})
				j++
			}
		}
		for i < n {
			ops = append(ops, diffOp{kind: '-', text: oldLines[i]})
			i++
		}
		for j < m {
			ops = append(ops, diffOp{kind: '+', text: newLines[j]})
			j++
		}
	} else {
		for _, l := range oldLines {
			ops = append(ops, diffOp{kind: '-', text: l})
		}
		for _, l := range newLines {
			ops = append(ops, diffOp{kind: '+', text: l})
		}
	}

	const ctxRadius = 3
	include := make([]bool, len(ops))
	hasChange := false
	for idx, op := range ops {
		if op.kind != ' ' {
			hasChange = true
			start := idx - ctxRadius
			if start < 0 {
				start = 0
			}
			end := idx + ctxRadius
			if end >= len(ops) {
				end = len(ops) - 1
			}
			for k := start; k <= end; k++ {
				include[k] = true
			}
		}
	}
	if !hasChange {
		return ""
	}

	var out []string
	oldLineNo, newLineNo := 1, 1
	inHunk := false
	hunkStartIdx := 0
	hunkOldStart, hunkNewStart := 1, 1
	hunkOldCount, hunkNewCount := 0, 0

	flushHunk := func(endIdx int) {
		if !inHunk {
			return
		}
		out = append(out, fmt.Sprintf("@@ -%d,%d +%d,%d @@", hunkOldStart, hunkOldCount, hunkNewStart, hunkNewCount))
		for k := hunkStartIdx; k < endIdx; k++ {
			if include[k] {
				out = append(out, string(ops[k].kind)+ops[k].text)
			}
		}
		inHunk = false
	}

	for idx, op := range ops {
		if include[idx] {
			if !inHunk {
				inHunk = true
				hunkStartIdx = idx
				hunkOldStart = oldLineNo
				hunkNewStart = newLineNo
				hunkOldCount = 0
				hunkNewCount = 0
			}
			switch op.kind {
			case ' ':
				hunkOldCount++
				hunkNewCount++
			case '-':
				hunkOldCount++
			case '+':
				hunkNewCount++
			}
		} else if inHunk {
			flushHunk(idx)
		}
		switch op.kind {
		case ' ':
			oldLineNo++
			newLineNo++
		case '-':
			oldLineNo++
		case '+':
			newLineNo++
		}
	}
	flushHunk(len(ops))

	if len(out) > maxLines {
		out = append(out[:maxLines], fmt.Sprintf("... (+%d linhas truncadas)", len(out)-maxLines))
	}
	return strings.Join(out, "\n")
}
