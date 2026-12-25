package jobs

import (
	"bufio"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Phoenix7290/agy-mobile-gateway/backend-go/internal/config"
	"github.com/Phoenix7290/agy-mobile-gateway/backend-go/internal/db"
	"github.com/Phoenix7290/agy-mobile-gateway/backend-go/internal/runner"
)

type fakeInteractiveRunner struct {
	runner.Runner
	testName     string
	extraEnv     []string
	mu           sync.Mutex
	capturedArgs [][]string
}

func (f *fakeInteractiveRunner) AGYWorkingDir(_ context.Context) string {
	return "/tmp"
}

func (f *fakeInteractiveRunner) ListOutbox(ctx context.Context) ([]runner.OutboxFile, error) {
	if f.Runner != nil {
		return f.Runner.ListOutbox(ctx)
	}
	return nil, nil
}

func (f *fakeInteractiveRunner) StartInteractiveAGYProcess(ctx context.Context, args []string) (*exec.Cmd, io.WriteCloser, io.ReadCloser, io.ReadCloser, error) {
	f.mu.Lock()
	f.capturedArgs = append(f.capturedArgs, append([]string{}, args...))
	f.mu.Unlock()
	cmd := exec.CommandContext(ctx, os.Args[0], "-test.run=^"+f.testName+"$")
	cmd.Env = append(os.Environ(), "GO_WANT_ACP_HELPER=1")
	cmd.Env = append(cmd.Env, f.extraEnv...)
	stdin, err := cmd.StdinPipe()
	if err != nil {
		return nil, nil, nil, nil, err
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return nil, nil, nil, nil, err
	}
	stderr, err := cmd.StderrPipe()
	if err != nil {
		return nil, nil, nil, nil, err
	}
	if err := cmd.Start(); err != nil {
		return nil, nil, nil, nil, err
	}
	return cmd, stdin, stdout, stderr, nil
}

func TestACPHelperProcess(t *testing.T) {
	if os.Getenv("GO_WANT_ACP_HELPER") != "1" {
		return
	}
	scanner := bufio.NewScanner(os.Stdin)
	writeLine := func(v any) {
		b, _ := json.Marshal(v)
		_, _ = fmt.Fprintln(os.Stdout, string(b))
	}
	nextLine := func() (map[string]any, bool) {
		for scanner.Scan() {
			line := strings.TrimSpace(scanner.Text())
			if line == "" {
				continue
			}
			var m map[string]any
			if json.Unmarshal([]byte(line), &m) == nil {
				return m, true
			}
		}
		return nil, false
	}

	for {
		msg, ok := nextLine()
		if !ok {
			os.Exit(0)
		}
		method, _ := msg["method"].(string)
		id := msg["id"]

		switch method {
		case "initialize":
			writeLine(map[string]any{
				"jsonrpc": "2.0",
				"id":      id,
				"result": map[string]any{
					"protocolVersion": 1,
				},
			})
		case "session/new":
			writeLine(map[string]any{
				"jsonrpc": "2.0",
				"id":      id,
				"result": map[string]any{
					"sessionId": "conv-acp-123",
				},
			})
		case "session/set_model", "session/set_mode":
			writeLine(map[string]any{
				"jsonrpc": "2.0",
				"id":      id,
				"result":  map[string]any{},
			})
		case "session/prompt":
			// 1. Emit tool_call + elicitation/create
			writeLine(map[string]any{
				"jsonrpc": "2.0",
				"method":  "session/update",
				"params": map[string]any{
					"sessionId": "conv-acp-123",
					"update": map[string]any{
						"sessionUpdate": "tool_call",
						"name":          "ask_question",
						"status":        "in_progress",
						"title":         "Run ask_question",
					},
				},
			})
			writeLine(map[string]any{
				"jsonrpc": "2.0",
				"id":      "elic-1",
				"method":  "elicitation/create",
				"params": map[string]any{
					"sessionId": "conv-acp-123",
					"mode":      "form",
					"message":   "Escolha suas preferências",
					"requestedSchema": map[string]any{
						"type": "object",
						"properties": map[string]any{
							"q1": map[string]any{
								"type":  "string",
								"title": "Cor?",
								"oneOf": []map[string]any{
									{"const": "1", "title": "(Recommended) Azul"},
									{"const": "2", "title": "Verde"},
								},
							},
							"q1_other": map[string]any{
								"type":  "string",
								"title": "Other",
							},
						},
					},
				},
			})
			elicResp, ok := nextLine()
			if !ok {
				os.Exit(1)
			}
			resObj, _ := elicResp["result"].(map[string]any)
			content, _ := resObj["content"].(map[string]any)
			pickedColor, _ := content["q1"].(string)

			// 2. Emit permission request
			writeLine(map[string]any{
				"jsonrpc": "2.0",
				"id":      "perm-1",
				"method":  "session/request_permission",
				"params": map[string]any{
					"sessionId": "conv-acp-123",
					"toolCall": map[string]any{
						"name":  "run_command",
						"title": "echo ok",
						"rawInput": map[string]any{
							"CommandLine": "echo ok",
						},
					},
					"options": []map[string]any{
						{"optionId": "allow", "name": "Allow", "kind": "allow_once"},
						{"optionId": "deny", "name": "Deny", "kind": "reject_once"},
					},
				},
			})
			permResp, ok := nextLine()
			if !ok {
				os.Exit(1)
			}
			permRes, _ := permResp["result"].(map[string]any)
			outcome, _ := permRes["outcome"].(map[string]any)
			pickedOpt, _ := outcome["optionId"].(string)

			// 3. Emit agent response + complete prompt
			writeLine(map[string]any{
				"jsonrpc": "2.0",
				"method":  "session/update",
				"params": map[string]any{
					"sessionId": "conv-acp-123",
					"update": map[string]any{
						"sessionUpdate": "agent_message_chunk",
						"content": map[string]any{
							"type": "text",
							"text": fmt.Sprintf("q1=%s perm=%s", pickedColor, pickedOpt),
						},
					},
				},
			})
			writeLine(map[string]any{
				"jsonrpc": "2.0",
				"id":      id,
				"result": map[string]any{
					"stopReason": "end_turn",
				},
			})
		}
	}
}

func TestParseElicitationQuestionsOrderingAndMultiSelect(t *testing.T) {
	params := map[string]any{
		"requestedSchema": map[string]any{
			"properties": map[string]any{
				"q10": map[string]any{
					"type":  "string",
					"title": "Décima",
					"oneOf": []any{
						map[string]any{"const": "1", "title": "Sim"},
					},
				},
				"q2": map[string]any{
					"type":  "array",
					"title": "Tags?",
					"items": map[string]any{
						"anyOf": []any{
							map[string]any{"const": "1", "title": "Go"},
							map[string]any{"const": "2", "title": "Svelte"},
						},
					},
				},
				"q2_other": map[string]any{"type": "string", "title": "Other"},
				"q1": map[string]any{
					"type":  "string",
					"title": "Primeira",
					"oneOf": []any{
						map[string]any{"const": "1", "title": "A"},
					},
				},
			},
		},
	}

	got := parseElicitationQuestions(params)
	if len(got) != 3 {
		t.Fatalf("expected 3 questions, got %d", len(got))
	}
	if got[0].Key != "q1" || got[1].Key != "q2" || got[2].Key != "q10" {
		t.Fatalf("expected numeric key order q1, q2, q10, got %+v", got)
	}
	if !got[1].IsMultiSelect || !got[1].AllowOther || got[1].OtherKey != "q2_other" {
		t.Fatalf("expected multi-select + allow_other for q2, got %+v", got[1])
	}
	if len(got[1].Options) != 2 || got[1].Options[1].Title != "Svelte" {
		t.Fatalf("unexpected q2 options: %+v", got[1].Options)
	}
}

func TestACPElicitationAndPermissionRoundTrip(t *testing.T) {
	tmpDir := t.TempDir()
	t.Setenv("GATEWAY_MODE", "standalone")
	t.Setenv("DATA_DIR", tmpDir)

	cfg := config.Load()
	store, err := db.Open(filepath.Join(tmpDir, "gateway.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()

	baseRunner := runner.NewLocalRunner(cfg)
	fake := &fakeInteractiveRunner{Runner: baseRunner, testName: "TestACPHelperProcess"}
	mgr := NewManager(cfg, store, fake)

	res, err := mgr.StartJob(context.Background(), CreateRequest{
		Prompt: "Pergunte algo e rode comando",
	})
	if err != nil {
		t.Fatalf("StartJob failed: %v", err)
	}
	jobID := res["job_id"].(string)

	waitForEvent := func(targetType string) db.JobEvent {
		t.Helper()
		deadline := time.Now().Add(5 * time.Second)
		cursor := 0
		for time.Now().Before(deadline) {
			events, _ := store.GetJobEventsAfter(jobID, cursor)
			for _, ev := range events {
				cursor = ev.Seq
				if ev.EventType == targetType {
					return ev
				}
			}
			time.Sleep(15 * time.Millisecond)
		}
		t.Fatalf("timed out waiting for event %s", targetType)
		return db.JobEvent{}
	}

	qEv := waitForEvent("question_needed")
	reqID, _ := qEv.Payload["request_id"].(string)
	if reqID == "" {
		t.Fatalf("missing request_id in question_needed: %+v", qEv.Payload)
	}
	if err := mgr.RespondToJob(jobID, RespondRequest{
		RequestID: reqID,
		Action:    "accept",
		Content:   map[string]any{"q1": "2"},
	}); err != nil {
		t.Fatalf("RespondToJob question failed: %v", err)
	}
	waitForEvent("question_resolved")

	aEv := waitForEvent("approval_needed")
	permReqID, _ := aEv.Payload["request_id"].(string)
	if permReqID == "" {
		t.Fatalf("missing request_id in approval_needed: %+v", aEv.Payload)
	}
	if err := mgr.RespondToJob(jobID, RespondRequest{
		RequestID: permReqID,
		OptionID:  "allow",
	}); err != nil {
		t.Fatalf("RespondToJob permission failed: %v", err)
	}
	waitForEvent("approval_resolved")

	doneEv := waitForEvent("done")
	if gotResp, _ := doneEv.Payload["response"].(string); gotResp != "q1=2 perm=allow" {
		t.Fatalf("unexpected final response: %q", gotResp)
	}

	// Duplicate reply after resolution must return ErrInteractionNotFound
	err = mgr.RespondToJob(jobID, RespondRequest{RequestID: reqID, Action: "accept"})
	if !errors.Is(err, ErrInteractionNotFound) {
		t.Fatalf("expected ErrInteractionNotFound on duplicate reply, got %v", err)
	}
}

func TestACPPhase1HelperProcess(t *testing.T) {
	if os.Getenv("GO_WANT_ACP_HELPER") != "1" {
		return
	}
	legacyMode := os.Getenv("ACP_TEST_LEGACY") == "1"
	captureFile := os.Getenv("ACP_CAPTURE_FILE")
	var captured []string
	flushCapture := func() {
		if captureFile != "" {
			_ = os.WriteFile(captureFile, []byte(strings.Join(captured, "\n")+"\n"), 0o644)
		}
	}

	scanner := bufio.NewScanner(os.Stdin)
	scanner.Buffer(make([]byte, 64*1024), 4*1024*1024)
	writeLine := func(v any) {
		b, _ := json.Marshal(v)
		_, _ = fmt.Fprintln(os.Stdout, string(b))
	}

	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" {
			continue
		}
		captured = append(captured, line)
		flushCapture()

		var msg map[string]any
		if json.Unmarshal([]byte(line), &msg) != nil {
			continue
		}
		method, _ := msg["method"].(string)
		id := msg["id"]

		switch method {
		case "initialize":
			if legacyMode {
				writeLine(map[string]any{
					"jsonrpc": "2.0",
					"id":      id,
					"result":  map[string]any{"protocolVersion": 1},
				})
				continue
			}
			writeLine(map[string]any{
				"jsonrpc": "2.0",
				"id":      id,
				"result": map[string]any{
					"protocolVersion": 1,
					"agentCapabilities": map[string]any{
						"promptCapabilities": map[string]any{
							"image":           true,
							"embeddedContext": true,
						},
						"sessionCapabilities": map[string]any{
							"fork":                  map[string]any{},
							"list":                  map[string]any{},
							"close":                 map[string]any{},
							"additionalDirectories": map[string]any{},
						},
						"_meta": map[string]any{
							"antigravity": map[string]any{
								"systemPrompt": map[string]any{"append": true},
							},
						},
					},
				},
			})
		case "session/new":
			writeLine(map[string]any{
				"jsonrpc": "2.0",
				"id":      id,
				"result": map[string]any{
					"sessionId": "conv-phase1-1",
					"configOptions": []map[string]any{
						{
							"id": "thought_level",
							"options": []map[string]any{
								{"value": "low"},
								{"value": "medium"},
								{"value": "high"},
								{"value": "xhigh"},
							},
						},
					},
				},
			})
		case "session/fork":
			writeLine(map[string]any{
				"jsonrpc": "2.0",
				"id":      id,
				"result":  map[string]any{"sessionId": "conv-forked-99"},
			})
		case "session/list":
			writeLine(map[string]any{
				"jsonrpc": "2.0",
				"id":      id,
				"result": map[string]any{
					"sessions": []map[string]any{
						{
							"sessionId": "conv-phase1-1",
							"cwd":       "/tmp",
							"title":     "Sessão via ACP List",
							"updatedAt": "2026-12-04T20:00:00Z",
						},
					},
				},
			})
		case "session/set_model", "session/set_mode", "session/set_config_option", "session/close":
			writeLine(map[string]any{
				"jsonrpc": "2.0",
				"id":      id,
				"result":  map[string]any{},
			})
		case "session/prompt":
			writeLine(map[string]any{
				"jsonrpc": "2.0",
				"method":  "session/update",
				"params": map[string]any{
					"sessionId": "conv-phase1-1",
					"update": map[string]any{
						"sessionUpdate": "agent_message_chunk",
						"content": map[string]any{
							"type": "text",
							"text": "phase1 ok",
						},
					},
				},
			})
			writeLine(map[string]any{
				"jsonrpc": "2.0",
				"id":      id,
				"result":  map[string]any{"stopReason": "end_turn"},
			})
		}
	}
	os.Exit(0)
}

func runPhase1JobAndReadTrace(t *testing.T, legacy bool, req CreateRequest, setupUploads func(cacheDir, inboxDir string)) ([]map[string]any, [][]string) {
	t.Helper()
	tmpDir := t.TempDir()
	cacheDir := filepath.Join(tmpDir, "cache")
	inboxDir := filepath.Join(tmpDir, "inbox")
	outboxDir := filepath.Join(tmpDir, "outbox")
	_ = os.MkdirAll(filepath.Join(cacheDir, "uploads"), 0o755)
	_ = os.MkdirAll(inboxDir, 0o755)
	_ = os.MkdirAll(outboxDir, 0o755)

	t.Setenv("GATEWAY_MODE", "standalone")
	t.Setenv("DATA_DIR", tmpDir)
	t.Setenv("CACHE_DIR", cacheDir)
	t.Setenv("INBOX_DIR", inboxDir)
	t.Setenv("OUTBOX_DIR", outboxDir)
	if setupUploads != nil {
		setupUploads(cacheDir, inboxDir)
	}

	cfg := config.Load()
	store, err := db.Open(filepath.Join(tmpDir, "gateway.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()

	captureFile := filepath.Join(tmpDir, "rpc_trace.jsonl")
	extraEnv := []string{"ACP_CAPTURE_FILE=" + captureFile}
	if legacy {
		extraEnv = append(extraEnv, "ACP_TEST_LEGACY=1")
	}

	fake := &fakeInteractiveRunner{
		Runner:   runner.NewLocalRunner(cfg),
		testName: "TestACPPhase1HelperProcess",
		extraEnv: extraEnv,
	}
	mgr := NewManager(cfg, store, fake)

	res, err := mgr.StartJob(context.Background(), req)
	if err != nil {
		t.Fatalf("StartJob failed: %v", err)
	}
	jobID := res["job_id"].(string)

	deadline := time.Now().Add(5 * time.Second)
	cursor := 0
	done := false
	for time.Now().Before(deadline) && !done {
		events, _ := store.GetJobEventsAfter(jobID, cursor)
		for _, ev := range events {
			cursor = ev.Seq
			if ev.EventType == "done" || ev.EventType == "error" {
				if ev.EventType == "error" {
					t.Fatalf("unexpected job error: %+v", ev.Payload)
				}
				done = true
			}
		}
		if !done {
			time.Sleep(15 * time.Millisecond)
		}
	}
	if !done {
		t.Fatal("timed out waiting for job done")
	}

	raw, err := os.ReadFile(captureFile)
	if err != nil {
		t.Fatalf("read capture file failed: %v", err)
	}
	var out []map[string]any
	for _, line := range strings.Split(strings.TrimSpace(string(raw)), "\n") {
		if line == "" {
			continue
		}
		var m map[string]any
		if json.Unmarshal([]byte(line), &m) == nil {
			out = append(out, m)
		}
	}
	return out, fake.capturedArgs
}

func TestACPSystemPromptAppendAndLegacyFallback(t *testing.T) {
	trace, _ := runPhase1JobAndReadTrace(t, false, CreateRequest{
		Prompt: "Listar containers ativos",
	}, nil)

	var sessNewParams, promptParams map[string]any
	for _, msg := range trace {
		switch msg["method"] {
		case "session/new":
			sessNewParams, _ = msg["params"].(map[string]any)
		case "session/prompt":
			promptParams, _ = msg["params"].(map[string]any)
		}
	}
	if sessNewParams == nil || promptParams == nil {
		t.Fatalf("missing session/new or session/prompt in trace: %+v", trace)
	}

	meta, _ := sessNewParams["_meta"].(map[string]any)
	antigravity, _ := meta["antigravity"].(map[string]any)
	sysPrompt, _ := antigravity["systemPrompt"].(map[string]any)
	appendText, _ := sysPrompt["append"].(string)
	if !strings.Contains(appendText, "Contexto AGY Mobile Outbox") {
		t.Fatalf("expected systemPrompt.append to carry Outbox directive, got %q", appendText)
	}

	promptBlocks, _ := promptParams["prompt"].([]any)
	if len(promptBlocks) != 1 {
		t.Fatalf("expected 1 prompt block, got %d", len(promptBlocks))
	}
	b0, _ := promptBlocks[0].(map[string]any)
	if b0["text"] != "Listar containers ativos" {
		t.Fatalf("expected clean user prompt in session/prompt, got %q", b0["text"])
	}

	// Legacy CLI without systemPrompt.append falls back to suffix inside prompt text
	legacyTrace, _ := runPhase1JobAndReadTrace(t, true, CreateRequest{
		Prompt: "Listar containers ativos",
	}, nil)
	for _, msg := range legacyTrace {
		if msg["method"] == "session/prompt" {
			p, _ := msg["params"].(map[string]any)
			blocks, _ := p["prompt"].([]any)
			b, _ := blocks[0].(map[string]any)
			txt, _ := b["text"].(string)
			if !strings.Contains(txt, "Contexto AGY Mobile Outbox") {
				t.Fatalf("expected legacy fallback to embed Outbox directive in text, got %q", txt)
			}
		}
	}
}

func TestACPMultimodalImageAndEmbeddedContextBlocks(t *testing.T) {
	pngBytes, _ := base64.StdEncoding.DecodeString("iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mP8z8BQDwAEhQGAhKmMIQAAAABJRU5ErkJggg==")
	trace, _ := runPhase1JobAndReadTrace(t, false, CreateRequest{
		Prompt:        "Analise estes anexos",
		AttachedFiles: []string{"/remote/inbox/shot.png", "/remote/inbox/notes.md", "/remote/inbox/missing.bin"},
	}, func(cacheDir, _ string) {
		_ = os.WriteFile(filepath.Join(cacheDir, "uploads", "shot.png"), pngBytes, 0o644)
		_ = os.WriteFile(filepath.Join(cacheDir, "uploads", "notes.md"), []byte("# Notas\nTudo certo."), 0o644)
	})

	var blocks []any
	for _, msg := range trace {
		if msg["method"] == "session/prompt" {
			p, _ := msg["params"].(map[string]any)
			blocks, _ = p["prompt"].([]any)
		}
	}
	if len(blocks) != 3 {
		t.Fatalf("expected 3 content blocks (text + image + resource), got %d: %+v", len(blocks), blocks)
	}
	b1, _ := blocks[1].(map[string]any)
	b2, _ := blocks[2].(map[string]any)
	if b1["type"] != "image" || b1["mimeType"] != "image/png" || b1["data"] == "" {
		t.Fatalf("unexpected image block: %+v", b1)
	}
	resObj, _ := b2["resource"].(map[string]any)
	if b2["type"] != "resource" || !strings.Contains(fmt.Sprint(resObj["text"]), "Tudo certo.") {
		t.Fatalf("unexpected resource block: %+v", b2)
	}
}

func TestACPSessionOptionsAndFork(t *testing.T) {
	effort := "max"
	perm := "auto"
	trace, argsList := runPhase1JobAndReadTrace(t, false, CreateRequest{
		Prompt:         "Rodar em sandbox",
		PermissionMode: &perm,
		Effort:         &effort,
		Sandbox:        true,
		AdditionalDirs: []string{"/workspace/a", "/workspace/b", "/workspace/a"},
	}, nil)

	if len(argsList) == 0 || !strings.Contains(strings.Join(argsList[0], " "), "--sandbox") {
		t.Fatalf("expected --sandbox passed to agy acp, got %+v", argsList)
	}

	var sawAddDirs, sawMode, sawThought, sawClose bool
	for _, msg := range trace {
		switch msg["method"] {
		case "session/new":
			p, _ := msg["params"].(map[string]any)
			dirs, _ := p["additionalDirectories"].([]any)
			if len(dirs) == 2 && dirs[0] == "/workspace/a" && dirs[1] == "/workspace/b" {
				sawAddDirs = true
			}
		case "session/set_mode":
			p, _ := msg["params"].(map[string]any)
			if p["modeId"] == "auto" {
				sawMode = true
			}
		case "session/set_config_option":
			p, _ := msg["params"].(map[string]any)
			if p["configId"] == "thought_level" && p["value"] == "xhigh" {
				sawThought = true
			}
		case "session/close":
			sawClose = true
		}
	}
	if !sawAddDirs || !sawMode || !sawThought || !sawClose {
		t.Fatalf("missing ACP session options: addDirs=%v mode=%v thought=%v close=%v", sawAddDirs, sawMode, sawThought, sawClose)
	}

	// Verify ForkAGYConversation & ListAGYSessionsACP
	tmpDir := t.TempDir()
	t.Setenv("GATEWAY_MODE", "standalone")
	t.Setenv("DATA_DIR", tmpDir)
	cfg := config.Load()
	store, err := db.Open(filepath.Join(tmpDir, "gateway.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()

	mgr := NewManager(cfg, store, &fakeInteractiveRunner{
		Runner:   runner.NewLocalRunner(cfg),
		testName: "TestACPPhase1HelperProcess",
	})
	forkedID, err := mgr.ForkAGYConversation(context.Background(), "conv-phase1-1", []string{"/workspace/extra"})
	if err != nil || forkedID != "conv-forked-99" {
		t.Fatalf("ForkAGYConversation got %q err=%v", forkedID, err)
	}
	listed, err := mgr.ListAGYSessionsACP(context.Background())
	if err != nil || len(listed) != 1 || listed[0].ID != "conv-phase1-1" || listed[0].Title != "Sessão via ACP List" {
		t.Fatalf("ListAGYSessionsACP got %+v err=%v", listed, err)
	}
}

func TestExtractACPPermissionDiffsAndScope(t *testing.T) {
	if got := classifyPermissionScope("allow_once", "opt-1"); got != "once" {
		t.Fatalf("expected once, got %q", got)
	}
	if got := classifyPermissionScope("allow_always", "opt-2"); got != "session" {
		t.Fatalf("expected session, got %q", got)
	}
	if got := classifyPermissionScope("reject_once", "deny"); got != "reject" {
		t.Fatalf("expected reject, got %q", got)
	}

	toolCall := map[string]any{
		"name": "edit_file",
		"content": []any{
			map[string]any{
				"type":    "diff",
				"path":    "internal/jobs/acp.go",
				"oldText": "line1\noldLine\nline3\n",
				"newText": "line1\nnewLine\nline3\n",
			},
		},
	}
	diffs := extractACPPermissionDiffs(toolCall)
	if len(diffs) != 1 || diffs[0].Path != "internal/jobs/acp.go" {
		t.Fatalf("unexpected diffs: %+v", diffs)
	}
	if !strings.Contains(diffs[0].Unified, "-oldLine") || !strings.Contains(diffs[0].Unified, "+newLine") {
		t.Fatalf("expected unified diff markers, got:\n%s", diffs[0].Unified)
	}

	fallbackTool := map[string]any{
		"rawInput": map[string]any{
			"TargetFile": "foo.go",
			"Edits": []any{
				map[string]any{"Target": "a := 1", "Replacement": "a := 2"},
			},
		},
	}
	fallbackDiffs := extractACPPermissionDiffs(fallbackTool)
	if len(fallbackDiffs) != 1 || !strings.Contains(fallbackDiffs[0].Unified, "+a := 2") {
		t.Fatalf("expected fallback rawInput diff, got %+v", fallbackDiffs)
	}
}

func TestACPPermissionTimeoutFailClosed(t *testing.T) {
	opts := []PermissionOption{
		{OptionID: "allow_once", Name: "Allow once", Kind: "allow_once", Scope: classifyPermissionScope("allow_once", "allow_once")},
		{OptionID: "reject_once", Name: "Reject once", Kind: "reject_once", Scope: classifyPermissionScope("reject_once", "reject_once")},
	}
	if got := selectFailClosedOptionID(opts); got != "reject_once" {
		t.Fatalf("expected reject_once fail-closed selection, got %q", got)
	}
	if got := selectFailClosedOptionID(opts[:1]); got != "" {
		t.Fatalf("expected empty fallback when only allow option exists, got %q", got)
	}

	tmpDir := t.TempDir()
	store, err := db.Open(filepath.Join(tmpDir, "test.db"))
	if err != nil {
		t.Fatalf("db.Open: %v", err)
	}
	defer store.Close()

	cfg := config.GatewaySettings{
		Mode:                   "standalone",
		HitlApprovalTimeoutSec: 1,
		Dirs: config.AppDirs{
			DataDir: tmpDir,
		},
	}
	mgr := NewManager(cfg, store, nil)
	if got := mgr.resolveHITLTimeoutSec(); got != 1 {
		t.Fatalf("expected default HITL timeout 1, got %d", got)
	}
	_, _ = store.UpdateSettings(map[string]any{"hitl_approval_timeout_sec": 45})
	if got := mgr.resolveHITLTimeoutSec(); got != 45 {
		t.Fatalf("expected persisted HITL timeout 45, got %d", got)
	}
	_, _ = store.UpdateSettings(map[string]any{"hitl_approval_timeout_sec": 0})
	if got := mgr.resolveHITLTimeoutSec(); got != 0 {
		t.Fatalf("expected disabled HITL timeout 0, got %d", got)
	}
}

func TestClassifyAutonomousCodeApprovalAndGuards(t *testing.T) {
	okEdit := map[string]any{
		"name":     "edit_file",
		"rawInput": map[string]any{"Path": "/home/ryanslx/code/app/main.go"},
	}
	if ok, files, _ := classifyAutonomousCodeApproval("copilot", "edit_file", okEdit, nil); ok || len(files) != 0 {
		t.Fatalf("copilot mode must never auto-approve edits, got ok=%v files=%v", ok, files)
	}
	if ok, files, _ := classifyAutonomousCodeApproval("autonomous", "edit_file", okEdit, nil); !ok || len(files) != 1 {
		t.Fatalf("autonomous edit_file on code must auto-approve, got ok=%v files=%v", ok, files)
	}

	envExample := map[string]any{"rawInput": map[string]any{"Path": "/repo/.env.example"}}
	if ok, _, _ := classifyAutonomousCodeApproval("autonomous", "write_file", envExample, nil); !ok {
		t.Fatal(".env.example should be auto-approvable in autonomous mode")
	}

	blockedPaths := []string{
		"/repo/.env",
		"/repo/.env.local",
		"/home/ai/.ssh/config",
		"/home/ai/.ssh/id_ed25519",
		"/repo/certs/server.pem",
		"/etc/sudoers",
		"/etc/systemd/system/foo.service",
		"/",
		"",
	}
	for _, p := range blockedPaths {
		tc := map[string]any{"rawInput": map[string]any{"Path": p}}
		if ok, _, reason := classifyAutonomousCodeApproval("autonomous", "edit_file", tc, nil); ok {
			t.Fatalf("expected fail-closed HITL for path %q, but auto-approved (reason=%q)", p, reason)
		}
	}

	sudoTool := map[string]any{"rawInput": map[string]any{"CommandLine": "sudo systemctl restart nginx"}}
	if ok, _, _ := classifyAutonomousCodeApproval("autonomous", "run_command", sudoTool, nil); ok {
		t.Fatal("sudo run_command must require HITL even in autonomous mode")
	}
	rmTool := map[string]any{"rawInput": map[string]any{"CommandLine": "rm -rf /tmp/foo"}}
	if ok, _, _ := classifyAutonomousCodeApproval("autonomous", "run_command", rmTool, nil); ok {
		t.Fatal("rm -rf must require HITL even in autonomous mode")
	}
	forcePush := map[string]any{"rawInput": map[string]any{"CommandLine": "git push --force origin main"}}
	if ok, _, _ := classifyAutonomousCodeApproval("autonomous", "bash", forcePush, nil); ok {
		t.Fatal("git push --force must require HITL even in autonomous mode")
	}
	fastApply := map[string]any{
		"rawInput": map[string]any{
			"edits": []any{map[string]any{"path": "/repo/src/index.ts"}},
		},
	}
	if ok, files, _ := classifyAutonomousCodeApproval("autonomous", "mcp_agy-fast_fast_apply_edits", fastApply, nil); !ok || len(files) != 1 {
		t.Fatalf("expected mcp_agy-fast_fast_apply_edits on code to auto-approve, got ok=%v files=%v", ok, files)
	}
	otherMCP := map[string]any{"rawInput": map[string]any{"path": "/repo/src/index.ts"}}
	if ok, _, _ := classifyAutonomousCodeApproval("autonomous", "mcp_external_deploy", otherMCP, nil); ok {
		t.Fatal("external MCP tools must remain fail-closed HITL")
	}
	if !isPrivilegedOrDestructiveCommand("git push -f origin main") {
		t.Fatal("expected git push -f to be flagged destructive")
	}
}

func TestParseElicitationFreeTextAndRecommended(t *testing.T) {
	params := map[string]any{
		"requestedSchema": map[string]any{
			"properties": map[string]any{
				"q1": map[string]any{
					"type":  "string",
					"title": "Stack?",
					"oneOf": []any{
						map[string]any{"const": "go", "title": "(Recommended) Go"},
						map[string]any{"const": "py", "title": "Python"},
					},
				},
				"q2": map[string]any{
					"type":  "string",
					"title": "Descreva o objetivo:",
				},
			},
		},
	}
	qs := parseElicitationQuestions(params)
	if len(qs) != 2 {
		t.Fatalf("expected 2 questions, got %d", len(qs))
	}
	if !qs[0].Options[0].Recommended || qs[0].Options[1].Recommended {
		t.Fatalf("unexpected Recommended flags: %+v", qs[0].Options)
	}
	if !qs[1].IsFreeText || !qs[1].AllowOther || qs[1].OtherKey != "q2" {
		t.Fatalf("expected free-text question for q2, got %+v", qs[1])
	}
}

func TestACPAudioPromptBlocks(t *testing.T) {
	tmp := t.TempDir()
	inbox := filepath.Join(tmp, "inbox")
	if err := os.MkdirAll(inbox, 0o755); err != nil {
		t.Fatal(err)
	}
	audioPath := filepath.Join(inbox, "note.ogg")
	if err := os.WriteFile(audioPath, []byte("OggS-fake-audio"), 0o644); err != nil {
		t.Fatal(err)
	}
	blocks, inline := buildACPPromptBlocks("Transcreva isso", []string{audioPath}, tmp, inbox, acpCapabilities{AudioPrompt: true})
	if !inline[audioPath] || len(blocks) != 2 || blocks[1]["type"] != "audio" {
		t.Fatalf("expected inline audio block, got blocks=%+v inline=%+v", blocks, inline)
	}
	blocksNoCap, inlineNoCap := buildACPPromptBlocks("Transcreva isso", []string{audioPath}, tmp, inbox, acpCapabilities{AudioPrompt: false})
	if inlineNoCap[audioPath] || len(blocksNoCap) != 1 {
		t.Fatalf("expected no inline audio block without capability, got blocks=%+v", blocksNoCap)
	}
}

func TestACPv16FeaturesHelperProcess(t *testing.T) {
	if os.Getenv("GO_WANT_ACP_HELPER") != "1" {
		return
	}
	scenario := os.Getenv("ACP_V16_SCENARIO")
	scanner := bufio.NewScanner(os.Stdin)
	writeLine := func(v any) {
		b, _ := json.Marshal(v)
		_, _ = fmt.Fprintln(os.Stdout, string(b))
	}
	nextLine := func() (map[string]any, bool) {
		for scanner.Scan() {
			line := strings.TrimSpace(scanner.Text())
			if line == "" {
				continue
			}
			var m map[string]any
			if json.Unmarshal([]byte(line), &m) == nil {
				return m, true
			}
		}
		return nil, false
	}
	for {
		msg, ok := nextLine()
		if !ok {
			os.Exit(0)
		}
		method, _ := msg["method"].(string)
		id := msg["id"]
		switch method {
		case "initialize":
			writeLine(map[string]any{
				"jsonrpc": "2.0",
				"id":      id,
				"result": map[string]any{
					"protocolVersion": 1,
					"agentCapabilities": map[string]any{
						"promptCapabilities": map[string]any{"audio": true, "image": true},
						"sessionCapabilities": map[string]any{
							"close": map[string]any{},
						},
						"_meta": map[string]any{
							"antigravity": map[string]any{"tier": true, "turnUsage": true, "autoReview": true},
						},
					},
				},
			})
		case "session/new":
			writeLine(map[string]any{
				"jsonrpc": "2.0",
				"id":      id,
				"result": map[string]any{
					"sessionId": "conv-v16-1",
					"_meta": map[string]any{
						"antigravity": map[string]any{
							"tier": map[string]any{"name": "Google AI Pro"},
						},
					},
				},
			})
			writeLine(map[string]any{
				"jsonrpc": "2.0",
				"method":  "session/update",
				"params": map[string]any{
					"sessionId": "conv-v16-1",
					"update": map[string]any{
						"sessionUpdate": "available_commands_update",
						"availableCommands": []map[string]any{
							{"name": "swarm", "description": "Parallel swarm"},
							{"name": "grill-me", "description": "Interview"},
							{"name": "custom-skill", "description": "My custom skill"},
						},
					},
				},
			})
		case "session/set_mode":
			if scenario == "autonomous_edit" {
				writeLine(map[string]any{"jsonrpc": "2.0", "id": id, "error": map[string]any{"code": -1, "message": "should not call set_mode in autonomous"}})
				os.Exit(2)
			}
			writeLine(map[string]any{"jsonrpc": "2.0", "id": id, "result": map[string]any{}})
		case "session/set_model", "session/close":
			writeLine(map[string]any{"jsonrpc": "2.0", "id": id, "result": map[string]any{}})
		case "session/prompt":
			switch scenario {
			case "autonomous_edit":
				writeLine(map[string]any{
					"jsonrpc": "2.0",
					"id":      "perm-code-1",
					"method":  "session/request_permission",
					"params": map[string]any{
						"toolCall": map[string]any{
							"name": "edit_file",
							"rawInput": map[string]any{
								"Path":        "/repo/main.go",
								"Target":      "v := 1",
								"Replacement": "v := 2",
							},
						},
						"options": []map[string]any{
							{"optionId": "allow_once", "name": "Allow once", "kind": "allow_once"},
							{"optionId": "reject_once", "name": "Reject", "kind": "reject_once"},
						},
					},
				})
				permResp, ok := nextLine()
				if !ok {
					os.Exit(3)
				}
				resMap, _ := permResp["result"].(map[string]any)
				outcome, _ := resMap["outcome"].(map[string]any)
				if outcome["optionId"] != "allow_once" {
					os.Exit(4)
				}
				writeLine(map[string]any{
					"jsonrpc": "2.0",
					"method":  "session/update",
					"params": map[string]any{
						"update": map[string]any{
							"sessionUpdate": "agent_thought_chunk",
							"content":       map[string]any{"text": "SECRET_THOUGHT"},
						},
					},
				})
				writeLine(map[string]any{
					"jsonrpc": "2.0",
					"method":  "session/update",
					"params": map[string]any{
						"update": map[string]any{
							"sessionUpdate": "tool_call",
							"name":          "swarm",
							"status":        "in_progress",
							"title":         "Start swarm",
						},
					},
				})
				writeLine(map[string]any{
					"jsonrpc": "2.0",
					"method":  "session/update",
					"params": map[string]any{
						"update": map[string]any{
							"sessionUpdate": "agent_message_chunk",
							"content":       map[string]any{"text": "Done editing."},
						},
					},
				})
				writeLine(map[string]any{
					"jsonrpc": "2.0",
					"id":      id,
					"result": map[string]any{
						"_meta": map[string]any{
							"antigravity": map[string]any{
								"turnUsage": map[string]any{
									"inputTokens":        1200,
									"outputTokens":       300,
									"contextUsedPercent": 42.5,
									"contextWindowSize":  100000,
								},
							},
						},
					},
				})
			case "autonomous_sensitive":
				writeLine(map[string]any{
					"jsonrpc": "2.0",
					"id":      "perm-env-1",
					"method":  "session/request_permission",
					"params": map[string]any{
						"toolCall": map[string]any{
							"name":     "edit_file",
							"rawInput": map[string]any{"Path": "/repo/.env"},
						},
						"options": []map[string]any{
							{"optionId": "allow_once", "name": "Allow once", "kind": "allow_once"},
							{"optionId": "reject_once", "name": "Reject", "kind": "reject_once"},
						},
					},
				})
				_, _ = nextLine()
				writeLine(map[string]any{"jsonrpc": "2.0", "id": id, "result": map[string]any{}})
			case "grill_cancel":
				writeLine(map[string]any{
					"jsonrpc": "2.0",
					"id":      "elic-cancel",
					"method":  "elicitation/create",
					"params": map[string]any{
						"message": "Grill round 1",
						"requestedSchema": map[string]any{
							"properties": map[string]any{
								"q1": map[string]any{"type": "string", "title": "Goal?"},
							},
						},
					},
				})
				resp, ok := nextLine()
				if !ok {
					os.Exit(5)
				}
				rm, _ := resp["result"].(map[string]any)
				if rm["action"] != "cancel" {
					writeLine(map[string]any{"jsonrpc": "2.0", "id": id, "error": map[string]any{"code": -1, "message": fmt.Sprintf("expected cancel, got %v", rm["action"])}})
					os.Exit(6)
				}
				writeLine(map[string]any{"jsonrpc": "2.0", "id": id, "result": map[string]any{}})
			}
		}
	}
}

func TestACPAutonomousAutoApproveSwarmAndGrillCancel(t *testing.T) {
	runScenario := func(scenario, permMode string, onEvent func(jobID string, ev db.JobEvent)) ([]db.JobEvent, *Manager, *db.GatewayDB) {
		t.Helper()
		tmpDir := t.TempDir()
		store, err := db.Open(filepath.Join(tmpDir, "test.db"))
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = store.Close() })
		cfg := config.GatewaySettings{Mode: "standalone", HitlApprovalTimeoutSec: 5, Dirs: config.AppDirs{DataDir: tmpDir}}
		fake := &fakeInteractiveRunner{
			testName: "TestACPv16FeaturesHelperProcess",
			extraEnv: []string{"ACP_V16_SCENARIO=" + scenario},
		}
		mgr := NewManager(cfg, store, fake)
		model := "gemini-4-neon-high"
		pm := permMode
		started, err := mgr.StartJob(context.Background(), CreateRequest{
			Prompt:         "test prompt",
			Model:          &model,
			PermissionMode: &pm,
		})
		if err != nil {
			t.Fatal(err)
		}
		jobID := started["job_id"].(string)
		deadline := time.Now().Add(8 * time.Second)
		lastSeq := 0
		var collected []db.JobEvent
		for time.Now().Before(deadline) {
			evs, _ := store.GetJobEventsAfter(jobID, lastSeq)
			for _, ev := range evs {
				lastSeq = ev.Seq
				collected = append(collected, ev)
				if onEvent != nil {
					onEvent(jobID, ev)
				}
				if ev.EventType == "done" || ev.EventType == "error" {
					return collected, mgr, store
				}
			}
			time.Sleep(25 * time.Millisecond)
		}
		t.Fatalf("scenario %s timed out waiting for done (events=%d)", scenario, len(collected))
		return collected, mgr, store
	}

	// 1. Autonomous code edit: auto-approved, no approval_needed, thought filtered, swarm_update + turn_usage + commands cached
	evs, mgr, _ := runScenario("autonomous_edit", "autonomous", nil)
	var sawAutoApproved, sawApprovalNeeded, sawSwarm, sawUsage, sawDone bool
	for _, ev := range evs {
		switch ev.EventType {
		case "auto_approved":
			sawAutoApproved = true
		case "approval_needed":
			sawApprovalNeeded = true
		case "swarm_update":
			sawSwarm = true
		case "usage_update":
			sawUsage = true
		case "delta":
			if strings.Contains(fmt.Sprint(ev.Payload["text"]), "SECRET_THOUGHT") {
				t.Fatal("agent_thought_chunk leaked into delta")
			}
		case "done":
			sawDone = true
			if ev.Payload["auto_approved_actions"] == nil {
				t.Fatalf("done event missing auto_approved_actions: %+v", ev.Payload)
			}
		}
	}
	if !sawAutoApproved || sawApprovalNeeded || !sawSwarm || !sawUsage || !sawDone {
		t.Fatalf("unexpected autonomous_edit events: auto=%v hitl=%v swarm=%v usage=%v done=%v", sawAutoApproved, sawApprovalNeeded, sawSwarm, sawUsage, sawDone)
	}
	cmds, _ := mgr.ListAGYACPCommands(context.Background(), false)
	foundSkill := false
	for _, c := range cmds {
		if c.Name == "custom-skill" && c.Category == "skill" {
			foundSkill = true
		}
	}
	if !foundSkill {
		t.Fatalf("expected cached custom-skill in ListAGYACPCommands, got %+v", cmds)
	}

	// 2. Autonomous edit on .env: MUST remain fail-closed HITL (approval_needed)
	var hitlTriggered bool
	evs2, _, _ := runScenario("autonomous_sensitive", "autonomous", func(jobID string, ev db.JobEvent) {
		if ev.EventType == "approval_needed" {
			hitlTriggered = true
			reqID, _ := ev.Payload["request_id"].(string)
			_ = mgr.RespondToJob(jobID, RespondRequest{RequestID: reqID, OptionID: "reject_once"})
		}
	})
	if !hitlTriggered {
		t.Fatalf("expected approval_needed fail-closed for .env in autonomous mode; events=%+v", evs2)
	}

	// 3. Grill-me cancel round-trip
	var mgr3 *Manager
	var cancelSent bool
	_ = mgr3
	tmpDir := t.TempDir()
	store3, err := db.Open(filepath.Join(tmpDir, "test3.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer store3.Close()
	mgr3 = NewManager(config.GatewaySettings{Mode: "standalone", HitlApprovalTimeoutSec: 5, Dirs: config.AppDirs{DataDir: tmpDir}}, store3, &fakeInteractiveRunner{
		testName: "TestACPv16FeaturesHelperProcess",
		extraEnv: []string{"ACP_V16_SCENARIO=grill_cancel"},
	})
	model := "gemini-4-neon-high"
	pm := "copilot"
	started3, err := mgr3.StartJob(context.Background(), CreateRequest{Prompt: "/grill-me test", Model: &model, PermissionMode: &pm})
	if err != nil {
		t.Fatal(err)
	}
	jobID3 := started3["job_id"].(string)
	deadline3 := time.Now().Add(8 * time.Second)
	lastSeq3 := 0
	done3 := false
	for time.Now().Before(deadline3) && !done3 {
		evs3, _ := store3.GetJobEventsAfter(jobID3, lastSeq3)
		for _, ev := range evs3 {
			lastSeq3 = ev.Seq
			if ev.EventType == "question_needed" {
				reqID, _ := ev.Payload["request_id"].(string)
				if err := mgr3.RespondToJob(jobID3, RespondRequest{RequestID: reqID, Action: "cancel"}); err != nil {
					t.Fatalf("RespondToJob cancel failed: %v", err)
				}
				cancelSent = true
			}
			if ev.EventType == "done" {
				done3 = true
				break
			}
			if ev.EventType == "error" {
				t.Fatalf("grill_cancel returned error: %+v", ev.Payload)
			}
		}
		time.Sleep(25 * time.Millisecond)
	}
	if !cancelSent || !done3 {
		t.Fatalf("expected grill_cancel success: cancelSent=%v done=%v", cancelSent, done3)
	}
}
