package automation

import (
	"context"
	"crypto/ecdh"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/Phoenix7290/agy-mobile-gateway/backend-go/internal/db"
	"github.com/Phoenix7290/agy-mobile-gateway/backend-go/internal/events"
)

func TestEventBusChannelSubscribersDecoupledDelivery(t *testing.T) {
	store, err := db.Open(filepath.Join(t.TempDir(), "bus-alerts.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()

	var mu sync.Mutex
	var ntfyTitles []string
	var pushCount int
	var aegysCount int
	var aegysOutbox []string

	ntfySrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		ntfyTitles = append(ntfyTitles, r.Header.Get("Title"))
		mu.Unlock()
		w.WriteHeader(http.StatusOK)
	}))
	defer ntfySrv.Close()

	pushSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.ReadAll(r.Body)
		mu.Lock()
		pushCount++
		mu.Unlock()
		w.WriteHeader(http.StatusCreated)
	}))
	defer pushSrv.Close()

	aegysSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			OutboxFiles []string `json:"outbox_files"`
		}
		_ = json.NewDecoder(r.Body).Decode(&body)
		mu.Lock()
		aegysCount++
		aegysOutbox = append(aegysOutbox, body.OutboxFiles...)
		mu.Unlock()
		w.WriteHeader(http.StatusOK)
	}))
	defer aegysSrv.Close()

	uaPriv, err := ecdh.P256().GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	authSecret := make([]byte, 16)
	_, _ = rand.Read(authSecret)
	subJSON, _ := json.Marshal(BrowserPushSubscription{
		Endpoint: pushSrv.URL + "/sub/bus-1",
		Keys: struct {
			P256dh string `json:"p256dh"`
			Auth   string `json:"auth"`
		}{
			P256dh: base64.RawURLEncoding.EncodeToString(uaPriv.PublicKey().Bytes()),
			Auth:   base64.RawURLEncoding.EncodeToString(authSecret),
		},
	})
	if err := store.UpsertPushSubscription(pushSrv.URL+"/sub/bus-1", string(subJSON)); err != nil {
		t.Fatal(err)
	}

	if _, err := store.SaveAlertConfig(db.AlertConfig{
		NtfyURL:          ntfySrv.URL,
		NtfyTopic:        "agy-bus-test",
		WebPushEnabled:   true,
		NotifyJobDone:    true,
		NotifyLongJobSec: 0,
		NotifyAegys:      true,
	}); err != nil {
		t.Fatal(err)
	}
	t.Setenv("AEGYS_NOTIFY_URL", aegysSrv.URL)
	t.Setenv("AEGYS_NOTIFY_TARGETS", "telegram:999")

	notifier := NewNotifier(store)
	notifier.desktopNotifyFn = func(context.Context, string, string, string) (bool, error) { return false, nil }

	bus := events.NewBus()
	unsub := notifier.RegisterEventBusSubscribers(bus)
	defer unsub()

	ctx := context.Background()
	bus.PublishJobCompleted(ctx, events.JobEvent{
		JobID:          "job-bus-1",
		ConversationID: "conv-1",
		Model:          "gemini-4-hydrogen-high",
		Status:         "completed",
		Summary:        "Build verde.",
		OutboxFiles:    []string{"bundle.zip"},
		Elapsed:        5 * time.Second,
	})
	prev := true
	bus.PublishHostStatusChanged(ctx, events.HostStatusEvent{
		HostName:       "workstation",
		Online:         false,
		PreviousOnline: &prev,
		DowntimeEvents: 1,
	})
	bus.PublishOutboxFileCreated(ctx, events.OutboxFileEvent{
		Filename: "standalone.png",
	})
	bus.Wait()

	mu.Lock()
	gotNtfy := len(ntfyTitles)
	gotPush := pushCount
	gotAegys := aegysCount
	gotFiles := append([]string(nil), aegysOutbox...)
	mu.Unlock()

	if gotNtfy != 2 {
		t.Fatalf("expected 2 ntfy deliveries (job + host), got %d (%v)", gotNtfy, ntfyTitles)
	}
	if gotPush != 2 {
		t.Fatalf("expected 2 web push deliveries (job + host), got %d", gotPush)
	}
	if gotAegys != 3 {
		t.Fatalf("expected 3 aegys deliveries (job + host + standalone outbox), got %d", gotAegys)
	}
	if len(gotFiles) != 2 {
		t.Fatalf("expected 2 outbox filenames forwarded to Aegys, got %v", gotFiles)
	}

	alertEvents, _, err := store.ListAlertEvents(10)
	if err != nil {
		t.Fatal(err)
	}
	if len(alertEvents) != 2 {
		t.Fatalf("expected 2 persisted alert events (job + watchdog), got %d", len(alertEvents))
	}
}
