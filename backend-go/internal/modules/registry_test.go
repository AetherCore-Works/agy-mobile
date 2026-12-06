package modules

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/Phoenix7290/agy-mobile-gateway/backend-go/internal/events"
)

func TestOptionalModuleContractAndEventBusIsolation(t *testing.T) {
	if EnvFlagFor("devhub") != "ENABLE_DEVHUB" {
		t.Fatalf("unexpected env flag: %q", EnvFlagFor("devhub"))
	}
	if PackageDirFor("cockpit") != "packages/cockpit" {
		t.Fatalf("unexpected package dir: %q", PackageDirFor("cockpit"))
	}
	if IsEnabled("devhub") {
		t.Fatal("expected optional module disabled by default")
	}

	t.Setenv("ENABLE_DEVHUB", "true")
	if !IsEnabled("devhub") {
		t.Fatal("expected ENABLE_DEVHUB=true to enable module")
	}

	bus := events.NewBus()
	reg := NewRegistry(bus)

	var disabledHookCalled atomic.Int32
	if err := reg.Register(Spec{
		ID:      "cockpit",
		Enabled: false,
		Register: func(b *events.Bus) (func(), error) {
			return b.OnHostStatusChanged(func(_ context.Context, _ events.HostStatusEvent) {
				disabledHookCalled.Add(1)
			}), nil
		},
	}); err != nil {
		t.Fatalf("register disabled module failed: %v", err)
	}

	var devhubEvents atomic.Int32
	if err := reg.Register(Spec{
		ID:          "devhub",
		Description: "Developer Hub optional event subscriber",
		Enabled:     IsEnabled("devhub"),
		Register: func(b *events.Bus) (func(), error) {
			u1 := b.OnJobCompleted(func(_ context.Context, _ events.JobEvent) { devhubEvents.Add(1) })
			u2 := b.OnOutboxFileCreated(func(_ context.Context, _ events.OutboxFileEvent) { devhubEvents.Add(1) })
			return func() { u1(); u2() }, nil
		},
	}); err != nil {
		t.Fatalf("register enabled module failed: %v", err)
	}

	bus.PublishJobCompleted(context.Background(), events.JobEvent{JobID: "j1"})
	bus.PublishOutboxFileCreated(context.Background(), events.OutboxFileEvent{Filename: "out.png"})
	bus.PublishHostStatusChanged(context.Background(), events.HostStatusEvent{HostName: "pc", Online: true})
	bus.Wait()

	if disabledHookCalled.Load() != 0 {
		t.Fatalf("disabled module must not subscribe, got %d calls", disabledHookCalled.Load())
	}
	if devhubEvents.Load() != 2 {
		t.Fatalf("expected enabled devhub module to receive 2 events, got %d", devhubEvents.Load())
	}

	statuses := reg.Map()
	if statuses["cockpit"].Enabled || statuses["cockpit"].Registered || statuses["cockpit"].EnvFlag != "ENABLE_COCKPIT" {
		t.Fatalf("unexpected cockpit status: %+v", statuses["cockpit"])
	}
	if !statuses["devhub"].Enabled || !statuses["devhub"].Registered || statuses["devhub"].PackageDir != "packages/devhub" {
		t.Fatalf("unexpected devhub status: %+v", statuses["devhub"])
	}

	reg.Close()
	bus.PublishJobCompleted(context.Background(), events.JobEvent{JobID: "j2"})
	bus.Wait()
	if devhubEvents.Load() != 2 {
		t.Fatalf("expected Close() to unsubscribe module, got %d", devhubEvents.Load())
	}
}

func TestEventSubscriberBuffersAndForwardsCoreEvents(t *testing.T) {
	var mu sync.Mutex
	var receivedTypes []events.EventType
	var gotAuth, gotModuleHeader string

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/events" {
			t.Errorf("unexpected path %q", r.URL.Path)
		}
		var ev events.Event
		if err := json.NewDecoder(r.Body).Decode(&ev); err != nil {
			t.Errorf("decode failed: %v", err)
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		mu.Lock()
		receivedTypes = append(receivedTypes, ev.Type)
		gotAuth = r.Header.Get("Authorization")
		gotModuleHeader = r.Header.Get("X-AGY-Module")
		mu.Unlock()
		w.WriteHeader(http.StatusAccepted)
	}))
	defer srv.Close()

	bus := events.NewBus()
	reg := NewRegistry(bus)
	sub := NewEventSubscriber("devhub", srv.URL, "secret-devhub-token", 10, srv.Client())
	if err := reg.Register(Spec{
		ID:       "devhub",
		Enabled:  true,
		Register: sub.Attach,
	}); err != nil {
		t.Fatalf("register devhub subscriber failed: %v", err)
	}

	ctx := context.Background()
	bus.PublishJobCompleted(ctx, events.JobEvent{JobID: "j-ok"})
	bus.PublishJobFailed(ctx, events.JobEvent{JobID: "j-err", Error: "boom"})
	bus.PublishOutboxFileCreated(ctx, events.OutboxFileEvent{Filename: "chart.png"})
	bus.PublishHostStatusChanged(ctx, events.HostStatusEvent{HostName: "gpu-box", Online: false})
	bus.Wait()

	if len(sub.RecentEvents()) != 4 {
		t.Fatalf("expected 4 buffered recent events, got %d", len(sub.RecentEvents()))
	}

	mu.Lock()
	defer mu.Unlock()
	if len(receivedTypes) != 4 {
		t.Fatalf("expected 4 forwarded HTTP events, got %d (%v)", len(receivedTypes), receivedTypes)
	}
	if gotAuth != "Bearer secret-devhub-token" {
		t.Fatalf("expected bearer token header, got %q", gotAuth)
	}
	if gotModuleHeader != "devhub" {
		t.Fatalf("expected X-AGY-Module=devhub, got %q", gotModuleHeader)
	}

	reg.Close()
	if bus.SubscriberCount(events.EventJobCompleted) != 0 ||
		bus.SubscriberCount(events.EventJobFailed) != 0 ||
		bus.SubscriberCount(events.EventOutboxFileCreated) != 0 ||
		bus.SubscriberCount(events.EventHostStatusChanged) != 0 {
		t.Fatal("expected reg.Close() to detach all devhub subscriptions")
	}
}
