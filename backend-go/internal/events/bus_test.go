package events

import (
	"context"
	"sync/atomic"
	"testing"
	"time"
)

func TestBusTypedEventsUnsubscribeAndPanicIsolation(t *testing.T) {
	bus := NewBus()

	var completedCount, failedCount, outboxCount, hostCount, wildcardCount atomic.Int32
	var gotOutboxName atomic.Value
	var gotHostOnline atomic.Bool

	unsubCompleted := bus.OnJobCompleted(func(_ context.Context, ev JobEvent) {
		if ev.JobID == "j-1" {
			completedCount.Add(1)
		}
	})
	bus.OnJobCompleted(func(_ context.Context, _ JobEvent) {
		panic("simulated buggy optional package")
	})
	bus.OnJobFailed(func(_ context.Context, ev JobEvent) {
		if ev.Status == "error" && ev.QuotaExceeded {
			failedCount.Add(1)
		}
	})
	bus.OnOutboxFileCreated(func(_ context.Context, ev OutboxFileEvent) {
		gotOutboxName.Store(ev.Filename)
		outboxCount.Add(1)
	})
	bus.OnHostStatusChanged(func(_ context.Context, ev HostStatusEvent) {
		gotHostOnline.Store(ev.Online)
		hostCount.Add(1)
	})
	unsubAll := bus.SubscribeAll(func(_ context.Context, _ Event) {
		wildcardCount.Add(1)
	})

	ctx := context.Background()
	bus.PublishJobCompleted(ctx, JobEvent{JobID: "j-1", Model: "gemini", Elapsed: 3 * time.Second})
	bus.PublishJobFailed(ctx, JobEvent{JobID: "j-2", Error: "429", QuotaExceeded: true})
	bus.PublishOutboxFileCreated(ctx, OutboxFileEvent{Filename: "report.pdf", JobID: "j-1"})
	prev := true
	bus.PublishHostStatusChanged(ctx, HostStatusEvent{HostName: "workstation", Online: false, PreviousOnline: &prev, DowntimeEvents: 1})
	bus.Wait()

	if completedCount.Load() != 1 {
		t.Fatalf("expected completedCount=1 despite sibling panic, got %d", completedCount.Load())
	}
	if failedCount.Load() != 1 {
		t.Fatalf("expected failedCount=1, got %d", failedCount.Load())
	}
	if outboxCount.Load() != 1 || gotOutboxName.Load() != "report.pdf" {
		t.Fatalf("unexpected outbox event: count=%d name=%v", outboxCount.Load(), gotOutboxName.Load())
	}
	if hostCount.Load() != 1 || gotHostOnline.Load() {
		t.Fatalf("unexpected host status event: count=%d online=%v", hostCount.Load(), gotHostOnline.Load())
	}
	if wildcardCount.Load() != 4 {
		t.Fatalf("expected wildcardCount=4, got %d", wildcardCount.Load())
	}

	unsubCompleted()
	unsubAll()
	bus.PublishJobCompleted(ctx, JobEvent{JobID: "j-1"})
	bus.Wait()

	if completedCount.Load() != 1 {
		t.Fatalf("expected unsubscribed handler not to fire, got %d", completedCount.Load())
	}
	if wildcardCount.Load() != 4 {
		t.Fatalf("expected unsubscribed wildcard handler not to fire, got %d", wildcardCount.Load())
	}
}
