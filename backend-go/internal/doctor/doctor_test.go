package doctor

import (
	"context"
	"database/sql"
	"io"
	"net/http"
	"net/http/httptest"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Phoenix7290/agy-mobile-gateway/backend-go/internal/config"
	"github.com/Phoenix7290/agy-mobile-gateway/backend-go/internal/memory"
	"github.com/Phoenix7290/agy-mobile-gateway/backend-go/internal/runner"
	_ "modernc.org/sqlite"
)

type stubDoctorRunner struct {
	online bool
	osName string
	mcpOut string
}

func (s *stubDoctorRunner) CheckOnline(context.Context, time.Duration) bool { return s.online }
func (s *stubDoctorRunner) ActiveOS(context.Context) string               { return s.osName }
func (s *stubDoctorRunner) HostName(context.Context) string               { return "test-host" }
func (s *stubDoctorRunner) SetActiveHost(runner.HostTarget)               {}
func (s *stubDoctorRunner) ActiveTarget() runner.HostTarget               { return runner.HostTarget{ID: "h1", Host: "localhost"} }
func (s *stubDoctorRunner) StartAGYProcess(ctx context.Context, args []string) (*exec.Cmd, io.ReadCloser, io.ReadCloser, error) {
	out := ""
	if len(args) > 0 && args[0] == "--version" {
		out = "agy version 1.5.24"
	} else if len(args) >= 2 && args[0] == "mcp" && args[1] == "list" {
		out = s.mcpOut
	} else if len(args) >= 2 && args[0] == "plugin" && args[1] == "list" {
		out = "No plugins installed"
	}
	cmd := exec.CommandContext(ctx, "printf", "%s", out)
	stdout, _ := cmd.StdoutPipe()
	stderr, _ := cmd.StderrPipe()
	err := cmd.Start()
	return cmd, stdout, stderr, err
}
func (s *stubDoctorRunner) OpenOllamaChat(context.Context, []byte) (io.ReadCloser, func() error, error) {
	return nil, nil, nil
}
func (s *stubDoctorRunner) ListAGYModels(context.Context) []runner.ModelInfo    { return nil }
func (s *stubDoctorRunner) ListOllamaModels(context.Context) []runner.ModelInfo { return nil }
func (s *stubDoctorRunner) ListAGYConversations(context.Context, int) ([]runner.ConversationSummary, error) {
	return nil, nil
}
func (s *stubDoctorRunner) GetAGYConversation(context.Context, string) (*runner.ConversationDetail, error) {
	return nil, nil
}
func (s *stubDoctorRunner) GetSwarmState(context.Context, string, int) (*runner.SwarmState, error) {
	return &runner.SwarmState{HasSwarm: false, Members: []runner.SwarmMember{}, Posts: []runner.SwarmBoardPost{}}, nil
}
func (s *stubDoctorRunner) DeleteAGYConversation(context.Context, string) (bool, error) { return false, nil }
func (s *stubDoctorRunner) GetAGYUsage(context.Context) (*runner.UsageReport, error)    { return nil, nil }
func (s *stubDoctorRunner) CompactAGYConversation(context.Context, string) (string, error) {
	return "", nil
}
func (s *stubDoctorRunner) SaveToInbox(context.Context, string, string) (string, error) { return "", nil }
func (s *stubDoctorRunner) OpenInboxFile(context.Context, string) (io.ReadCloser, func() error, error) {
	return nil, nil, nil
}
func (s *stubDoctorRunner) ListOutbox(context.Context) ([]runner.OutboxFile, error)     { return nil, nil }
func (s *stubDoctorRunner) OpenOutboxFile(context.Context, string) (io.ReadCloser, func() error, error) {
	return nil, nil, nil
}
func (s *stubDoctorRunner) DeleteOutboxFile(context.Context, string) error { return nil }
func (s *stubDoctorRunner) GetTelemetry(context.Context) runner.TelemetryData {
	return runner.TelemetryData{}
}

func TestDoctorNonOverlapRuleAndRecommendations(t *testing.T) {
	sqlDB, err := sql.Open("sqlite", filepath.Join(t.TempDir(), "doc.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer sqlDB.Close()

	memStore, err := memory.NewStore(sqlDB)
	if err != nil {
		t.Fatal(err)
	}

	// Case 1: No external ai-memory -> fallback memory is active and recommendation is emitted
	svc1 := NewService(config.GatewaySettings{Mode: "standalone", Port: "8088", ToolHubEnabled: true}, &stubDoctorRunner{
		online: true,
		osName: "linux",
		mcpOut: "No MCP servers configured",
	}, memStore)
	rep1 := svc1.Diagnose(context.Background(), true)
	if !rep1.AGYInstalled || rep1.AGYVersion != "1.5.24" {
		t.Fatalf("expected agy 1.5.24, got %+v", rep1)
	}
	if rep1.ExternalAIMemoryActive || !rep1.FallbackMemoryActive {
		t.Fatalf("expected fallback memory active when no ai-memory present: %+v", rep1)
	}
	if len(rep1.Recommendations) < 2 {
		t.Fatalf("expected ai-memory and gateway-kit recommendations, got %+v", rep1.Recommendations)
	}

	// Case 2: External ai-memory reachable -> fallback memory defers (no overlap)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))
	defer srv.Close()

	svc2 := NewService(config.GatewaySettings{
		Mode:        "standalone",
		Port:        "8088",
		AIMemoryURL: srv.URL,
	}, &stubDoctorRunner{
		online: true,
		osName: "linux",
		mcpOut: "ai-memory: http://127.0.0.1:49374/mcp",
	}, memStore)
	rep2 := svc2.Diagnose(context.Background(), true)
	if !rep2.ExternalAIMemoryActive || rep2.FallbackMemoryActive {
		t.Fatalf("expected fallback memory to defer when external ai-memory active: %+v", rep2)
	}

	if _, err := svc2.RunAction(context.Background(), ActionRequest{Action: "connect_ai_memory", URL: "ftp://bad"}); err == nil || !strings.Contains(err.Error(), "URL inválida") {
		t.Fatalf("expected URL validation error, got %v", err)
	}

	// Case 3: AIMemoryURL unset & Mods nil, URL discovered automatically from `agy mcp list`
	svc3 := NewService(config.GatewaySettings{
		Mode: "gateway",
		Port: "8088",
	}, &stubDoctorRunner{
		online: true,
		osName: "linux",
		mcpOut: "NAME        TYPE   STATUS   COMMAND/URL\nai-memory   http   enabled  " + srv.URL + "/mcp",
	}, memStore)
	rep3 := svc3.Diagnose(context.Background(), true)
	if !rep3.AIMemoryMCPConfigured || !rep3.AIMemoryReachable || !rep3.ExternalAIMemoryActive || rep3.FallbackMemoryActive {
		t.Fatalf("expected discovered ai-memory from mcp list to be active and reachable: %+v", rep3)
	}
	for _, rec := range rep3.Recommendations {
		if rec.ID == "ai-memory" {
			t.Fatalf("did not expect ai-memory recommendation when discovered via mcp list: %+v", rep3.Recommendations)
		}
	}
}
