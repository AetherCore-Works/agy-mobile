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
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
	"unicode/utf8"

	"github.com/Phoenix7290/agy-mobile-gateway/backend-go/internal/db"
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
	Const       string `json:"const"`
	Title       string `json:"title"`
	Recommended bool   `json:"recommended,omitempty"`
}

// QuestionItem represents a parsed question from an ACP elicitation/create payload.
type QuestionItem struct {
	Key           string           `json:"key"`
	OtherKey      string           `json:"other_key,omitempty"`
	Title         string           `json:"title"`
	IsMultiSelect bool             `json:"is_multi_select"`
	IsFreeText    bool             `json:"is_free_text,omitempty"`
	Options       []QuestionOption `json:"options"`
	AllowOther    bool             `json:"allow_other"`
}

// ACPCommandItem represents a slash command or skill announced by ACP available_commands_update.
type ACPCommandItem struct {
	Name        string `json:"name"`
	Description string `json:"description"`
	Category    string `json:"category"` // "native" | "skill"
}

// AutoApprovedAction records a code/file edit auto-approved in autonomous mode for post-action audit.
type AutoApprovedAction struct {
	Tool      string             `json:"tool"`
	Command   string             `json:"command,omitempty"`
	Files     []string           `json:"files,omitempty"`
	Diffs     []ApprovalDiffHunk `json:"diffs,omitempty"`
	Reason    string             `json:"reason,omitempty"`
	Timestamp string             `json:"timestamp"`
}

// TurnUsageInfo captures context window utilization and plan tier reported by AGY ACP.
type TurnUsageInfo struct {
	InputTokens       int     `json:"input_tokens,omitempty"`
	OutputTokens      int     `json:"output_tokens,omitempty"`
	ContextUsedPct    float64 `json:"context_used_pct,omitempty"`
	ContextWindowSize int     `json:"context_window_size,omitempty"`
	TierName          string  `json:"tier_name,omitempty"`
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
	AudioPrompt           bool
	EmbeddedContext       bool
	Fork                  bool
	List                  bool
	Load                  bool
	Close                 bool
	AdditionalDirectories bool
	SystemPromptAppend    bool
	Tier                  bool
	AutoReview            bool
	TurnUsage             bool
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
				Audio           bool `json:"audio"`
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
					Tier       bool `json:"tier"`
					AutoReview bool `json:"autoReview"`
					TurnUsage  bool `json:"turnUsage"`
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
		AudioPrompt:           parsed.AgentCapabilities.PromptCapabilities.Audio,
		EmbeddedContext:       parsed.AgentCapabilities.PromptCapabilities.EmbeddedContext,
		Fork:                  hasCap(sc.Fork, scs.Fork),
		List:                  hasCap(sc.List, scs.List),
		Load:                  hasCap(sc.Load, scs.Load),
		Close:                 hasCap(sc.Close, scs.Close),
		AdditionalDirectories: hasCap(sc.AdditionalDirectories, scs.AdditionalDirectories),
		SystemPromptAppend:    parsed.AgentCapabilities.Meta.Antigravity.SystemPrompt.Append,
		Tier:                  parsed.AgentCapabilities.Meta.Antigravity.Tier,
		AutoReview:            parsed.AgentCapabilities.Meta.Antigravity.AutoReview,
		TurnUsage:             parsed.AgentCapabilities.Meta.Antigravity.TurnUsage,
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
	if len(attachedFiles) == 0 || (!caps.ImagePrompt && !caps.AudioPrompt && !caps.EmbeddedContext) {
		return blocks, inlineIncluded
	}

	imageExts := map[string]string{
		".png":  "image/png",
		".jpg":  "image/jpeg",
		".jpeg": "image/jpeg",
		".webp": "image/webp",
		".gif":  "image/gif",
	}
	audioExts := map[string]string{
		".mp3":  "audio/mpeg",
		".wav":  "audio/wav",
		".m4a":  "audio/mp4",
		".aac":  "audio/aac",
		".ogg":  "audio/ogg",
		".opus": "audio/opus",
		".flac": "audio/flac",
		".webm": "audio/webm",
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
	const maxAudioBytes = 8 << 20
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
		if audMime, isAud := audioExts[ext]; isAud && caps.AudioPrompt {
			if info.Size() <= maxAudioBytes {
				if raw, err := os.ReadFile(localPath); err == nil {
					if m := mime.TypeByExtension(ext); m != "" {
						audMime = strings.Split(m, ";")[0]
					}
					blocks = append(blocks, map[string]any{
						"type":     "audio",
						"data":     base64.StdEncoding.EncodeToString(raw),
						"mimeType": audMime,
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
	autoApproved := []AutoApprovedAction{}
	var latestUsage *TurnUsageInfo
	sawSwarm := false

	var reqWG sync.WaitGroup
	readDone := make(chan struct{})

	var stderrMu sync.Mutex
	var stderrBuf strings.Builder
	go func() {
		_, _ = io.Copy(&lockedWriter{mu: &stderrMu, w: &stderrBuf}, io.LimitReader(stderr, 8192))
	}()

	getConvID := func() string {
		stateMu.Lock()
		defer stateMu.Unlock()
		return currentConvID
	}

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
					m.handleACPServerRequest(ctx, client, jobID, permMode, getConvID, req, func(act AutoApprovedAction) {
						stateMu.Lock()
						autoApproved = append(autoApproved, act)
						stateMu.Unlock()
					})
				}(msg)
				continue
			}
			if msg.Method == "session/update" {
				m.handleACPUpdate(jobID, getConvID(), msg.Params, &stateMu, &respBuilder, &emittedAny, &executedTools, seenTools, &toolTimeline, toolStarts, &sawSwarm, &latestUsage)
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
	var sessRaw json.RawMessage
	if currentConvID != "" {
		sessionParams["sessionId"] = currentConvID
		var sessErr error
		sessRaw, sessErr = client.call(ctx, "session/resume", sessionParams)
		if sessErr != nil {
			_ = stdin.Close()
			<-readDone
			_ = cmd.Wait()
			m.failJob(jobID, currentConvID, ctx, sessErr.Error())
			return true
		}
		_ = json.Unmarshal(sessRaw, &sessParsed)
	} else {
		var sessErr error
		sessRaw, sessErr = client.call(ctx, "session/new", sessionParams)
		if sessErr != nil {
			_ = stdin.Close()
			<-readDone
			_ = cmd.Wait()
			m.failJob(jobID, currentConvID, ctx, sessErr.Error())
			return true
		}
		if json.Unmarshal(sessRaw, &sessParsed) == nil && sessParsed.SessionID != "" {
			stateMu.Lock()
			currentConvID = sessParsed.SessionID
			stateMu.Unlock()
			_ = m.store.UpdateJob(jobID, &currentConvID, nil, nil)
			m.recordInputAttachmentsOnce(&opts.inputRecorded, currentConvID, jobID, opts.userPrompt, opts.attachedFiles)
		}
	}

	tierName := extractACPTierName(sessRaw)
	if tierName != "" {
		stateMu.Lock()
		latestUsage = &TurnUsageInfo{TierName: tierName}
		stateMu.Unlock()
	}

	initPayload := map[string]any{
		"type":            "init",
		"conversation_id": nullableStr(currentConvID),
		"model":           selectedModel,
	}
	if tierName != "" {
		initPayload["tier"] = tierName
	}
	m.emitEvent(jobID, "init", initPayload)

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

	promptRaw, promptErr := client.call(ctx, "session/prompt", map[string]any{
		"sessionId": currentConvID,
		"prompt":    promptBlocks,
	})
	if len(promptRaw) > 0 {
		if usage := extractTurnUsageFromRaw(promptRaw); usage != nil {
			stateMu.Lock()
			if latestUsage != nil && usage.TierName == "" {
				usage.TierName = latestUsage.TierName
			}
			latestUsage = usage
			stateMu.Unlock()
			m.emitEvent(jobID, "usage_update", map[string]any{
				"type":  "usage_update",
				"usage": usage,
			})
		}
	}
	close(cancelWatchDone)
	reqWG.Wait()
	stateMu.Lock()
	sawSwarmBeforeClose := sawSwarm
	stateMu.Unlock()
	if caps.Close && currentConvID != "" && ctx.Err() == nil && !sawSwarmBeforeClose {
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
	autoApprovedSnapshot := append([]AutoApprovedAction{}, autoApproved...)
	var usageSnapshot *TurnUsageInfo
	if latestUsage != nil {
		cp := *latestUsage
		usageSnapshot = &cp
	}
	hasSwarmSnapshot := sawSwarm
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
	donePayload := map[string]any{
		"type":            "done",
		"conversation_id": nullableStr(currentConvID),
		"status":          "SUCCESS",
		"executed_tools":  toolsSnapshot,
		"tool_timeline":   timelineSnapshot,
		"response":        finalResp,
		"outbox_files":    newOutbox,
	}
	if len(autoApprovedSnapshot) > 0 {
		donePayload["auto_approved_actions"] = autoApprovedSnapshot
	}
	if usageSnapshot != nil {
		donePayload["turn_usage"] = usageSnapshot
	}
	if hasSwarmSnapshot {
		donePayload["has_swarm"] = true
	}
	m.emitEvent(jobID, "done", donePayload)
	doneStatus := "completed"
	_ = m.store.UpdateJob(jobID, strPtrOrNil(currentConvID), &doneStatus, nil)

	m.recordJobOutcome(jobID, currentConvID, "completed", "", toolsSnapshot)
	m.notifyJobResult(jobID, currentConvID, "completed", "AGY Concluído", fmt.Sprintf("Sessão finalizada (%s).", selectedModel), "default")
	return true
}

func mapPermModeToACP(permMode string) string {
	switch permMode {
	case "readonly":
		return "plan"
	case "copilot":
		return "accept-edits"
	case "auto":
		return "auto"
	case "autonomous":
		// Keep --dangerously-skip-permissions active without downgrading via session/set_mode.
		return ""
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
	return m.openControlACPClientWithNotify(ctx, nil)
}

func (m *Manager) openControlACPClientWithNotify(ctx context.Context, onUpdate func(json.RawMessage)) (runner.InteractiveRunner, *exec.Cmd, *acpClient, io.WriteCloser, <-chan struct{}, acpCapabilities, error) {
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
			if msg.Method == "session/update" && onUpdate != nil {
				onUpdate(msg.Params)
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

var nativeACPCommandSet = map[string]bool{
	"swarm":    true,
	"grill-me": true,
	"plan":     true,
	"goal":     true,
	"boost":    true,
	"teamwork": true,
	"learn":    true,
	"schedule": true,
	"browser":  true,
	"btw":      true,
	"compact":  true,
	"usage":    true,
}

func defaultNativeACPCommands() []ACPCommandItem {
	return []ACPCommandItem{
		{Name: "swarm", Description: "Orquestrar equipe paralela de agentes (Preview · consome mais cota)", Category: "native"},
		{Name: "grill-me", Description: "Entrevista guiada para alinhar um plano antes de codar", Category: "native"},
		{Name: "plan", Description: "Planejar cuidadosamente antes de executar uma tarefa", Category: "native"},
		{Name: "goal", Description: "Executar continuamente até verificar o objetivo concluído", Category: "native"},
		{Name: "boost", Description: "Raciocínio multi-agente para bugs e algoritmos complexos", Category: "native"},
		{Name: "teamwork", Description: "Equipe autônoma de agentes para projetos grandes", Category: "native"},
		{Name: "learn", Description: "Capturar regras ou skills reutilizáveis da sessão", Category: "native"},
		{Name: "schedule", Description: "Agendar tarefa recorrente ou timer único", Category: "native"},
		{Name: "browser", Description: "Delegar navegação e testes web ao subagente browser", Category: "native"},
		{Name: "btw", Description: "Pergunta lateral rápida sem alterar o histórico", Category: "native"},
		{Name: "compact", Description: "Compactar o histórico da conversa para liberar contexto", Category: "native"},
		{Name: "usage", Description: "Consultar cota restante de modelos", Category: "native"},
	}
}

func mergeACPCommands(discovered []ACPCommandItem) []ACPCommandItem {
	byName := map[string]ACPCommandItem{}
	order := []string{}
	add := func(item ACPCommandItem) {
		name := strings.ToLower(strings.TrimPrefix(strings.TrimSpace(item.Name), "/"))
		if name == "" {
			return
		}
		cat := item.Category
		if nativeACPCommandSet[name] {
			cat = "native"
		} else if cat == "" {
			cat = "skill"
		}
		desc := strings.TrimSpace(item.Description)
		if prev, exists := byName[name]; exists {
			if desc == "" {
				desc = prev.Description
			}
			byName[name] = ACPCommandItem{Name: name, Description: desc, Category: cat}
			return
		}
		byName[name] = ACPCommandItem{Name: name, Description: desc, Category: cat}
		order = append(order, name)
	}
	for _, d := range defaultNativeACPCommands() {
		add(d)
	}
	for _, d := range discovered {
		add(d)
	}
	out := make([]ACPCommandItem, 0, len(order))
	for _, name := range order {
		if byName[name].Category == "native" {
			out = append(out, byName[name])
		}
	}
	skillNames := []string{}
	for _, name := range order {
		if byName[name].Category != "native" {
			skillNames = append(skillNames, name)
		}
	}
	sort.Strings(skillNames)
	for _, name := range skillNames {
		out = append(out, byName[name])
	}
	return out
}

func parseAvailableCommandsUpdate(upd map[string]any) []ACPCommandItem {
	rawList, ok := upd["availableCommands"].([]any)
	if !ok || len(rawList) == 0 {
		return nil
	}
	out := make([]ACPCommandItem, 0, len(rawList))
	for _, entry := range rawList {
		em, ok := entry.(map[string]any)
		if !ok {
			continue
		}
		name, _ := em["name"].(string)
		desc, _ := em["description"].(string)
		name = strings.TrimPrefix(strings.TrimSpace(name), "/")
		if name == "" {
			continue
		}
		cat := "skill"
		if nativeACPCommandSet[strings.ToLower(name)] {
			cat = "native"
		}
		out = append(out, ACPCommandItem{
			Name:        name,
			Description: strings.TrimSpace(desc),
			Category:    cat,
		})
	}
	return out
}

func (m *Manager) updateACPCommandsFromRaw(upd map[string]any) {
	items := parseAvailableCommandsUpdate(upd)
	if len(items) == 0 {
		return
	}
	merged := mergeACPCommands(items)
	m.mu.Lock()
	m.acpCommands = merged
	m.acpCmdsAt = time.Now().UTC()
	m.mu.Unlock()
}

// InvalidateACPCommands clears the cached host slash command list (e.g. after switching hosts).
func (m *Manager) InvalidateACPCommands() {
	m.mu.Lock()
	m.acpCommands = nil
	m.acpCmdsAt = time.Time{}
	m.mu.Unlock()
}

// ListAGYACPCommands returns cached native commands and host skills from ACP available_commands_update.
func (m *Manager) ListAGYACPCommands(ctx context.Context, forceRefresh bool) ([]ACPCommandItem, time.Time) {
	const cacheTTL = 5 * time.Minute
	m.mu.Lock()
	if !forceRefresh && len(m.acpCommands) > 0 && time.Since(m.acpCmdsAt) < cacheTTL {
		cp := append([]ACPCommandItem{}, m.acpCommands...)
		ts := m.acpCmdsAt
		m.mu.Unlock()
		return cp, ts
	}
	m.mu.Unlock()

	cmdsCh := make(chan []ACPCommandItem, 1)
	onUpdate := func(raw json.RawMessage) {
		var env struct {
			Update map[string]any `json:"update"`
		}
		if json.Unmarshal(raw, &env) != nil || env.Update == nil {
			return
		}
		if kind, _ := env.Update["sessionUpdate"].(string); kind == "available_commands_update" {
			if parsed := parseAvailableCommandsUpdate(env.Update); len(parsed) > 0 {
				select {
				case cmdsCh <- parsed:
				default:
				}
			}
		}
	}

	cctx, cancel := context.WithTimeout(ctx, 12*time.Second)
	defer cancel()

	ir, cmd, client, stdin, readDone, caps, err := m.openControlACPClientWithNotify(cctx, onUpdate)
	if err != nil {
		merged := mergeACPCommands(nil)
		return merged, time.Now().UTC()
	}
	defer func() {
		_ = stdin.Close()
		<-readDone
		_ = cmd.Wait()
	}()

	var sessRes acpSessionResult
	sessRaw, err := client.call(cctx, "session/new", map[string]any{
		"cwd":        ir.AGYWorkingDir(cctx),
		"mcpServers": []any{},
	})
	if err == nil {
		_ = json.Unmarshal(sessRaw, &sessRes)
	}

	var discovered []ACPCommandItem
	if err == nil {
		waitTimer := time.NewTimer(2 * time.Second)
		select {
		case discovered = <-cmdsCh:
		case <-waitTimer.C:
		case <-cctx.Done():
		}
		waitTimer.Stop()
	}
	if caps.Close && sessRes.SessionID != "" {
		closeCtx, closeCancel := context.WithTimeout(context.Background(), 2*time.Second)
		_, _ = client.call(closeCtx, "session/close", map[string]any{"sessionId": sessRes.SessionID})
		closeCancel()
	}

	merged := mergeACPCommands(discovered)
	now := time.Now().UTC()
	m.mu.Lock()
	m.acpCommands = merged
	m.acpCmdsAt = now
	m.mu.Unlock()
	return append([]ACPCommandItem{}, merged...), now
}

func extractACPTierName(sessRaw json.RawMessage) string {
	if len(sessRaw) == 0 {
		return ""
	}
	var parsed struct {
		Meta struct {
			Antigravity struct {
				Tier struct {
					Name string `json:"name"`
				} `json:"tier"`
			} `json:"antigravity"`
		} `json:"_meta"`
	}
	if json.Unmarshal(sessRaw, &parsed) != nil {
		return ""
	}
	return strings.TrimSpace(parsed.Meta.Antigravity.Tier.Name)
}

func asIntValue(v any) int {
	switch n := v.(type) {
	case float64:
		return int(n)
	case int:
		return n
	case int64:
		return int(n)
	case json.Number:
		i, _ := n.Int64()
		return int(i)
	default:
		return 0
	}
}

func asFloatValue(v any) float64 {
	switch n := v.(type) {
	case float64:
		return n
	case int:
		return float64(n)
	case json.Number:
		f, _ := n.Float64()
		return f
	default:
		return 0
	}
}

func extractTurnUsageFromMap(m map[string]any) *TurnUsageInfo {
	if len(m) == 0 {
		return nil
	}
	u := &TurnUsageInfo{
		InputTokens:       asIntValue(firstAny(m, "inputTokens", "input_tokens", "promptTokens", "prompt_tokens")),
		OutputTokens:      asIntValue(firstAny(m, "outputTokens", "output_tokens", "completionTokens", "completion_tokens")),
		ContextUsedPct:    asFloatValue(firstAny(m, "contextUsedPercent", "context_used_pct", "usedPercentage", "used_percentage")),
		ContextWindowSize: asIntValue(firstAny(m, "contextWindowSize", "context_window_size", "maxTokens", "max_tokens")),
	}
	if u.ContextUsedPct == 0 && u.ContextWindowSize > 0 && u.InputTokens > 0 {
		u.ContextUsedPct = float64(u.InputTokens) * 100.0 / float64(u.ContextWindowSize)
	}
	if u.InputTokens == 0 && u.OutputTokens == 0 && u.ContextUsedPct == 0 && u.ContextWindowSize == 0 {
		return nil
	}
	return u
}

func firstAny(m map[string]any, keys ...string) any {
	for _, k := range keys {
		if v, ok := m[k]; ok && v != nil {
			return v
		}
	}
	return nil
}

func extractTurnUsageFromRaw(raw json.RawMessage) *TurnUsageInfo {
	var parsed map[string]any
	if len(raw) == 0 || json.Unmarshal(raw, &parsed) != nil {
		return nil
	}
	if meta, ok := parsed["_meta"].(map[string]any); ok {
		if ag, ok := meta["antigravity"].(map[string]any); ok {
			if tu, ok := ag["turnUsage"].(map[string]any); ok {
				if u := extractTurnUsageFromMap(tu); u != nil {
					return u
				}
			}
		}
	}
	if usage, ok := parsed["usage"].(map[string]any); ok {
		return extractTurnUsageFromMap(usage)
	}
	return nil
}

var swarmToolNames = map[string]bool{
	"swarm":        true,
	"post_message": true,
	"read_board":   true,
	"swarm_wait":   true,
}

func (m *Manager) handleACPUpdate(
	jobID string,
	convID string,
	rawParams json.RawMessage,
	mu *sync.Mutex,
	respBuilder *strings.Builder,
	emittedAny *bool,
	executedTools *[]string,
	seenTools map[string]bool,
	toolTimeline *[]ToolTimelineEntry,
	toolStarts map[string]time.Time,
	sawSwarm *bool,
	latestUsage **TurnUsageInfo,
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
	case "available_commands_update":
		m.updateACPCommandsFromRaw(upd)

	case "agent_thought_chunk":
		// Keep internal thoughts out of the final rendered response buffer.
		return

	case "usage_update", "turn_usage":
		u := extractTurnUsageFromMap(upd)
		if u == nil {
			if nested, ok := upd["usage"].(map[string]any); ok {
				u = extractTurnUsageFromMap(nested)
			}
		}
		if u != nil {
			mu.Lock()
			if *latestUsage != nil && u.TierName == "" {
				u.TierName = (*latestUsage).TierName
			}
			*latestUsage = u
			mu.Unlock()
			m.emitEvent(jobID, "usage_update", map[string]any{
				"type":  "usage_update",
				"usage": u,
			})
		}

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
		isSwarmTool := swarmToolNames[strings.ToLower(strings.TrimSpace(toolName))]
		if isSwarmTool && sawSwarm != nil {
			*sawSwarm = true
		}
		mu.Unlock()

		m.emitEvent(jobID, "tool", map[string]any{
			"type":    "tool",
			"name":    toolName,
			"state":   toolState,
			"preview": truncateStr(preview, 80),
		})
		if isSwarmTool {
			m.emitEvent(jobID, "swarm_update", map[string]any{
				"type":            "swarm_update",
				"conversation_id": nullableStr(convID),
				"tool":            toolName,
				"state":           toolState,
				"preview":         truncateStr(preview, 100),
			})
		}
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

var (
	autonomousCodeTools = map[string]bool{
		"edit_file":                 true,
		"write_file":                true,
		"create_file":               true,
		"delete_file":               true,
		"replace_file_content":      true,
		"multi_replace_file_content": true,
		"write_to_file":             true,
		"apply_edits":               true,
		"fast_apply_edits":          true,
		"mcp_agy-fast_fast_apply_edits": true,
		"patch_file":                true,
		"str_replace_editor":        true,
	}
	autonomousBlockedShellTools = map[string]bool{
		"run_command":     true,
		"bash":            true,
		"shell":           true,
		"execute_command": true,
		"terminal":        true,
		"command":         true,
		"curl":            true,
		"wget":            true,
		"fetch":           true,
		"http":            true,
	}
	destructiveCommandRe = regexp.MustCompile(`(?i)(\bsudo\b|\bsu\s+|\bpkexec\b|\brm\s+-[a-z]*r[a-z]*f|\brm\s+-[a-z]*f[a-z]*r|\bdd\s+|\bmkfs\b|git\s+push\s+.*(--force|-f\b)|\buci\s+|\bsystemctl\s+)`)
)

func isPrivilegedOrDestructiveCommand(cmd string) bool {
	trimmed := strings.TrimSpace(cmd)
	if trimmed == "" {
		return false
	}
	return destructiveCommandRe.MatchString(trimmed)
}

func isSensitiveOrProtectedPath(raw string) bool {
	clean := strings.TrimSpace(strings.ReplaceAll(raw, `\`, "/"))
	if clean == "" {
		return true
	}
	low := strings.ToLower(strings.TrimRight(clean, "/"))
	if low == "" || low == "/" || low == "~" || low == "c:" {
		return true
	}
	base := filepath.Base(low)
	if base == ".env" || strings.HasPrefix(base, ".env.") || strings.HasSuffix(base, ".env") {
		if strings.HasSuffix(base, ".env.example") || strings.HasSuffix(base, ".env.sample") || strings.HasSuffix(base, ".env.template") {
			return false
		}
		return true
	}
	sensitiveExts := []string{".pem", ".key", ".pfx", ".p12"}
	for _, ext := range sensitiveExts {
		if strings.HasSuffix(base, ext) {
			return true
		}
	}
	if base == "id_rsa" || base == "id_ed25519" || base == ".vault-token" || base == ".secrets.env" || base == "secrets.fish" || base == "credentials.json" || base == "oauth.json" || base == "oauth_token" {
		return true
	}
	padded := "/" + strings.TrimPrefix(low, "/") + "/"
	sensitiveSegments := []string{
		"/.ssh/",
		"/.gnupg/",
		"/.aws/",
		"/.config/gcloud/",
		"/.azure/",
		"/.docker/",
		"/.kube/",
		"/etc/sudoers",
		"/etc/shadow",
		"/etc/gshadow",
		"/etc/fstab",
		"/etc/systemd/",
		"/.gemini/antigravity-cli/auth",
	}
	for _, seg := range sensitiveSegments {
		if strings.Contains(padded, seg) {
			return true
		}
	}
	return false
}

func collectEditTargetPaths(toolCall map[string]any, diffs []ApprovalDiffHunk) []string {
	seen := map[string]bool{}
	out := []string{}
	add := func(p string) {
		trimmed := strings.TrimSpace(p)
		if trimmed == "" || seen[trimmed] {
			return
		}
		seen[trimmed] = true
		out = append(out, trimmed)
	}
	for _, d := range diffs {
		add(d.Path)
	}
	for _, field := range []string{"rawInput", "args"} {
		inp, ok := toolCall[field].(map[string]any)
		if !ok {
			continue
		}
		for _, k := range []string{"Path", "path", "TargetFile", "file", "FilePath"} {
			if s, ok := inp[k].(string); ok {
				add(s)
			}
		}
		if edits, ok := inp["edits"].([]any); ok {
			for _, eraw := range edits {
				if em, ok := eraw.(map[string]any); ok {
					for _, k := range []string{"path", "Path", "TargetFile", "file"} {
						if s, ok := em[k].(string); ok {
							add(s)
						}
					}
				}
			}
		}
		if edits, ok := inp["Edits"].([]any); ok {
			for _, eraw := range edits {
				if em, ok := eraw.(map[string]any); ok {
					for _, k := range []string{"path", "Path", "TargetFile", "file"} {
						if s, ok := em[k].(string); ok {
							add(s)
						}
					}
				}
			}
		}
	}
	return out
}

func classifyAutonomousCodeApproval(permMode, toolName string, toolCall map[string]any, diffs []ApprovalDiffHunk) (bool, []string, string) {
	if permMode != "autonomous" {
		return false, nil, ""
	}
	lowTool := strings.ToLower(strings.TrimSpace(toolName))
	if autonomousBlockedShellTools[lowTool] || strings.HasPrefix(lowTool, "browser_") {
		return false, nil, "shell/browser tool requires HITL"
	}
	if strings.HasPrefix(lowTool, "mcp_") && lowTool != "mcp_agy-fast_fast_apply_edits" {
		return false, nil, "external MCP tool requires HITL"
	}
	cmdPreview := extractACPToolPreview(toolCall)
	if isPrivilegedOrDestructiveCommand(cmdPreview) {
		return false, nil, "privileged/destructive command requires HITL"
	}
	isCodeTool := autonomousCodeTools[lowTool] || len(diffs) > 0
	if !isCodeTool {
		return false, nil, "non-code tool requires HITL"
	}
	files := collectEditTargetPaths(toolCall, diffs)
	if len(files) == 0 {
		return false, nil, "missing target path (fail-closed)"
	}
	for _, f := range files {
		if isSensitiveOrProtectedPath(f) {
			return false, files, "sensitive/protected path requires HITL"
		}
	}
	return true, files, "Edição de código auto-aprovada no modo Autônomo"
}

func selectAutoApproveOptionID(opts []PermissionOption) string {
	for _, o := range opts {
		if o.Scope == "once" {
			return o.OptionID
		}
	}
	for _, o := range opts {
		if o.Scope == "session" {
			return o.OptionID
		}
	}
	return ""
}

func (m *Manager) handleACPServerRequest(ctx context.Context, client *acpClient, jobID, permMode string, getConvID func() string, req acpRPCMessage, onAutoApproved func(AutoApprovedAction)) {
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
		go m.sendNtfy("AGY aguarda resposta", msgText, "", "high")

		select {
		case reply := <-ch:
			act := strings.ToLower(strings.TrimSpace(reply.Action))
			if act == "accept" && len(reply.Content) > 0 {
				client.replyResult(req.ID, map[string]any{
					"action":  "accept",
					"content": reply.Content,
				})
			} else if act == "cancel" {
				client.replyResult(req.ID, map[string]any{"action": "cancel"})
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

		if ok, files, reason := classifyAutonomousCodeApproval(permMode, toolName, params.ToolCall, diffs); ok {
			if allowID := selectAutoApproveOptionID(opts); allowID != "" {
				client.replyResult(req.ID, map[string]any{
					"outcome": map[string]any{
						"outcome":  "selected",
						"optionId": allowID,
					},
				})
				act := AutoApprovedAction{
					Tool:      toolName,
					Command:   cmdPreview,
					Files:     files,
					Diffs:     diffs,
					Reason:    reason,
					Timestamp: time.Now().UTC().Format(time.RFC3339),
				}
				if onAutoApproved != nil {
					onAutoApproved(act)
				}
				convID := ""
				if getConvID != nil {
					convID = getConvID()
				}
				_ = m.store.RecordTelemetryEvent(db.TelemetryEvent{
					Kind:          "autonomous_code_approved",
					ConvID:        convID,
					JobID:         jobID,
					PromptPreview: fmt.Sprintf("%s: %s", toolName, strings.Join(files, ", ")),
				})
				m.emitEvent(jobID, "auto_approved", map[string]any{
					"type":      "auto_approved",
					"mode":      "autonomous",
					"tool":      toolName,
					"command":   cmdPreview,
					"files":     files,
					"diffs":     diffs,
					"reason":    reason,
					"timestamp": act.Timestamp,
				})
				return
			}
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
		go m.sendNtfy("AGY aguarda aprovação", fmt.Sprintf("%s: %s", toolName, truncateStr(cmdPreview, 120)), "", "high")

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
			options = append(options, QuestionOption{
				Const:       cVal,
				Title:       oTitle,
				Recommended: strings.Contains(strings.ToLower(oTitle), "(recommended)"),
			})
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
		if len(options) == 0 && propType == "string" {
			item.IsFreeText = true
			item.AllowOther = true
			item.OtherKey = key
		} else if hasOther {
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
