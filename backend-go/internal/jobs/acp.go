package jobs

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"sort"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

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

func (m *Manager) runAGYJobDispatch(ctx context.Context, jobID string, convID *string, prompt, selectedModel, permMode string) {
	ir, ok := m.runner.(runner.InteractiveRunner)
	if !ok {
		currentConvID := ""
		if convID != nil {
			currentConvID = *convID
		}
		defer m.cleanupJob(jobID)
		m.failJob(jobID, currentConvID, ctx, "Modo estrito ACP ativo: runner atual não suporta o protocolo oficial agy acp (modo headless -p desativado).")
		return
	}
	m.runAGYACPJob(ctx, ir, jobID, convID, prompt, selectedModel, permMode)
}

// runAGYACPJob executes the prompt strictly via bidirectional `agy acp` JSON-RPC (no headless `-p` fallback).
func (m *Manager) runAGYACPJob(ctx context.Context, ir runner.InteractiveRunner, jobID string, convID *string, prompt, selectedModel, permMode string) bool {
	currentConvID := ""
	if convID != nil {
		currentConvID = *convID
	}

	args := []string{"agy", "acp"}
	if permMode == "autonomous" {
		args = append(args, "--dangerously-skip-permissions")
	}

	cmd, stdin, stdout, stderr, err := ir.StartInteractiveAGYProcess(ctx, args)
	if err != nil {
		defer m.cleanupJob(jobID)
		m.failJob(jobID, currentConvID, ctx, fmt.Sprintf("Falha ao iniciar agy acp (modo estrito ACP, fallback -p desativado): %v", err))
		return true
	}

	client := newACPClient(stdin)
	beforeOutbox := m.snapshotOutbox(ctx)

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
	_, initErr := client.call(initCtx, "initialize", map[string]any{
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
		defer m.cleanupJob(jobID)
		m.failJob(jobID, currentConvID, ctx, fmt.Sprintf("Falha no handshake agy acp (modo estrito ACP, fallback -p desativado): %v", initErr))
		return true
	}

	defer m.cleanupJob(jobID)

	cwd := ir.AGYWorkingDir(ctx)
	if currentConvID != "" {
		_, sessErr := client.call(ctx, "session/resume", map[string]any{
			"sessionId":  currentConvID,
			"cwd":        cwd,
			"mcpServers": []any{},
		})
		if sessErr != nil {
			_ = stdin.Close()
			<-readDone
			_ = cmd.Wait()
			m.failJob(jobID, currentConvID, ctx, sessErr.Error())
			return true
		}
	} else {
		sessRaw, sessErr := client.call(ctx, "session/new", map[string]any{
			"cwd":        cwd,
			"mcpServers": []any{},
		})
		if sessErr != nil {
			_ = stdin.Close()
			<-readDone
			_ = cmd.Wait()
			m.failJob(jobID, currentConvID, ctx, sessErr.Error())
			return true
		}
		var sessRes struct {
			SessionID string `json:"sessionId"`
		}
		if json.Unmarshal(sessRaw, &sessRes) == nil && sessRes.SessionID != "" {
			currentConvID = sessRes.SessionID
			_ = m.store.UpdateJob(jobID, &currentConvID, nil, nil)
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
		"prompt": []map[string]any{
			{
				"type": "text",
				"text": prompt,
			},
		},
	})
	close(cancelWatchDone)
	reqWG.Wait()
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
	m.notifyJobResult(jobID, currentConvID, "completed", "AGY Concluído", fmt.Sprintf("Sessão finalizada (%s).", selectedModel), "default")
	return true
}

func mapPermModeToACP(permMode string) string {
	switch permMode {
	case "readonly":
		return "plan"
	case "copilot":
		return "accept-edits"
	default:
		return ""
	}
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
		go m.sendNtfy("AGY aguarda resposta", msgText, "", "high")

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
		opts := make([]PermissionOption, 0, len(params.Options))
		for _, o := range params.Options {
			opts = append(opts, PermissionOption{
				OptionID: o.OptionID,
				Name:     o.Name,
				Kind:     o.Kind,
			})
		}

		ch := m.registerInteraction(jobID, reqID)
		defer m.unregisterInteraction(jobID, reqID)

		m.emitEvent(jobID, "approval_needed", map[string]any{
			"type":       "approval_needed",
			"request_id": reqID,
			"tool":       toolName,
			"command":    cmdPreview,
			"options":    opts,
		})
		go m.sendNtfy("AGY aguarda aprovação", fmt.Sprintf("%s: %s", toolName, truncateStr(cmdPreview, 120)), "", "high")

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
		case <-ctx.Done():
			client.replyResult(req.ID, map[string]any{
				"outcome": map[string]any{"outcome": "cancelled"},
			})
		}

		m.emitEvent(jobID, "approval_resolved", map[string]any{
			"type":       "approval_resolved",
			"request_id": reqID,
		})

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
