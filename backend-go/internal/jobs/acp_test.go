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
