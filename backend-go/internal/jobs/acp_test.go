package jobs

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Phoenix7290/agy-mobile-gateway/backend-go/internal/config"
	"github.com/Phoenix7290/agy-mobile-gateway/backend-go/internal/db"
	"github.com/Phoenix7290/agy-mobile-gateway/backend-go/internal/runner"
)

type fakeInteractiveRunner struct {
	runner.Runner
	testName string
}

func (f *fakeInteractiveRunner) AGYWorkingDir(_ context.Context) string {
	return "/tmp"
}

func (f *fakeInteractiveRunner) StartInteractiveAGYProcess(ctx context.Context, _ []string) (*exec.Cmd, io.WriteCloser, io.ReadCloser, io.ReadCloser, error) {
	cmd := exec.CommandContext(ctx, os.Args[0], "-test.run=^"+f.testName+"$")
	cmd.Env = append(os.Environ(), "GO_WANT_ACP_HELPER=1")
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
