package events

import (
	"context"
	"log"
	"sync"
	"time"
)

// EventType identifies a Core lifecycle event published on the internal Event Bus.
type EventType string

const (
	EventJobCompleted      EventType = "job.completed"
	EventJobFailed         EventType = "job.failed"
	EventOutboxFileCreated EventType = "outbox.file_created"
	EventHostStatusChanged EventType = "host.status_changed"
	EventInteractionNeeded EventType = "job.interaction_needed"
)

// Event is the typed envelope delivered to generic bus subscribers.
type Event struct {
	Type      EventType `json:"type"`
	Timestamp time.Time `json:"timestamp"`
	Payload   any       `json:"payload"`
}

// JobEvent carries metadata for OnJobCompleted and OnJobFailed notifications.
type JobEvent struct {
	JobID          string        `json:"job_id"`
	ConversationID string        `json:"conversation_id,omitempty"`
	Engine         string        `json:"engine,omitempty"`
	Model          string        `json:"model,omitempty"`
	Status         string        `json:"status"` // "completed" | "error"
	Title          string        `json:"title,omitempty"`
	Summary        string        `json:"summary,omitempty"`
	Error          string        `json:"error,omitempty"`
	QuotaExceeded  bool          `json:"quota_exceeded,omitempty"`
	OutboxFiles    []string      `json:"outbox_files,omitempty"`
	Elapsed        time.Duration `json:"elapsed"`
	Timestamp      time.Time     `json:"timestamp"`
}

// OutboxFileEvent carries metadata for OnOutboxFileCreated notifications.
type OutboxFileEvent struct {
	Filename       string    `json:"filename"`
	Filenames      []string  `json:"filenames,omitempty"`
	JobID          string    `json:"job_id,omitempty"`
	ConversationID string    `json:"conversation_id,omitempty"`
	Snippet        string    `json:"snippet,omitempty"`
	Timestamp      time.Time `json:"timestamp"`
}

// HostStatusEvent carries metadata for OnHostStatusChanged notifications.
type HostStatusEvent struct {
	HostName       string    `json:"host_name"`
	Online         bool      `json:"online"`
	PreviousOnline *bool     `json:"previous_online,omitempty"`
	DowntimeEvents int       `json:"downtime_events"`
	Timestamp      time.Time `json:"timestamp"`
}

// InteractionEvent carries metadata for HITL question/approval prompts emitted by a running job.
type InteractionEvent struct {
	JobID          string    `json:"job_id"`
	ConversationID string    `json:"conversation_id,omitempty"`
	Kind           string    `json:"kind"` // "question" | "approval"
	Title          string    `json:"title"`
	Message        string    `json:"message"`
	Timestamp      time.Time `json:"timestamp"`
}

// Handler processes a published event envelope.
type Handler func(ctx context.Context, ev Event)

type subscription struct {
	id uint64
	fn Handler
}

// Bus is a lightweight, concurrency-safe in-process pub/sub Event Bus that decouples
// Core publishers (jobs, outbox, watchdog) from optional packages and notification channels.
type Bus struct {
	mu      sync.RWMutex
	nextID  uint64
	subs    map[EventType][]subscription
	allSubs []subscription
	wg      sync.WaitGroup
}

// NewBus constructs a ready-to-use Event Bus.
func NewBus() *Bus {
	return &Bus{
		subs: make(map[EventType][]subscription),
	}
}

// Subscribe attaches a generic handler for a single EventType and returns an unsubscribe function.
func (b *Bus) Subscribe(eventType EventType, fn Handler) func() {
	if b == nil || fn == nil {
		return func() {}
	}
	b.mu.Lock()
	b.nextID++
	id := b.nextID
	b.subs[eventType] = append(b.subs[eventType], subscription{id: id, fn: fn})
	b.mu.Unlock()

	return func() {
		b.mu.Lock()
		defer b.mu.Unlock()
		list := b.subs[eventType]
		for i := range list {
			if list[i].id == id {
				b.subs[eventType] = append(list[:i], list[i+1:]...)
				break
			}
		}
	}
}

// SubscribeAll attaches a wildcard handler that receives every published Core event.
func (b *Bus) SubscribeAll(fn Handler) func() {
	if b == nil || fn == nil {
		return func() {}
	}
	b.mu.Lock()
	b.nextID++
	id := b.nextID
	b.allSubs = append(b.allSubs, subscription{id: id, fn: fn})
	b.mu.Unlock()

	return func() {
		b.mu.Lock()
		defer b.mu.Unlock()
		for i := range b.allSubs {
			if b.allSubs[i].id == id {
				b.allSubs = append(b.allSubs[:i], b.allSubs[i+1:]...)
				break
			}
		}
	}
}

// OnJobCompleted subscribes a typed handler for completed jobs.
func (b *Bus) OnJobCompleted(fn func(context.Context, JobEvent)) func() {
	if fn == nil {
		return func() {}
	}
	return b.Subscribe(EventJobCompleted, func(ctx context.Context, ev Event) {
		if payload, ok := ev.Payload.(JobEvent); ok {
			fn(ctx, payload)
		}
	})
}

// OnJobFailed subscribes a typed handler for failed jobs.
func (b *Bus) OnJobFailed(fn func(context.Context, JobEvent)) func() {
	if fn == nil {
		return func() {}
	}
	return b.Subscribe(EventJobFailed, func(ctx context.Context, ev Event) {
		if payload, ok := ev.Payload.(JobEvent); ok {
			fn(ctx, payload)
		}
	})
}

// OnOutboxFileCreated subscribes a typed handler for new Outbox artifacts.
func (b *Bus) OnOutboxFileCreated(fn func(context.Context, OutboxFileEvent)) func() {
	if fn == nil {
		return func() {}
	}
	return b.Subscribe(EventOutboxFileCreated, func(ctx context.Context, ev Event) {
		if payload, ok := ev.Payload.(OutboxFileEvent); ok {
			fn(ctx, payload)
		}
	})
}

// OnHostStatusChanged subscribes a typed handler for host online/offline transitions.
func (b *Bus) OnHostStatusChanged(fn func(context.Context, HostStatusEvent)) func() {
	if fn == nil {
		return func() {}
	}
	return b.Subscribe(EventHostStatusChanged, func(ctx context.Context, ev Event) {
		if payload, ok := ev.Payload.(HostStatusEvent); ok {
			fn(ctx, payload)
		}
	})
}

// OnInteractionNeeded subscribes a typed handler for HITL question/approval events.
func (b *Bus) OnInteractionNeeded(fn func(context.Context, InteractionEvent)) func() {
	if fn == nil {
		return func() {}
	}
	return b.Subscribe(EventInteractionNeeded, func(ctx context.Context, ev Event) {
		if payload, ok := ev.Payload.(InteractionEvent); ok {
			fn(ctx, payload)
		}
	})
}

// Publish dispatches ev asynchronously to every matching subscriber, isolating panics
// so optional modules cannot crash the Core process.
func (b *Bus) Publish(ctx context.Context, ev Event) {
	if b == nil {
		return
	}
	if ctx == nil {
		ctx = context.Background()
	}
	if ev.Timestamp.IsZero() {
		ev.Timestamp = time.Now().UTC()
	}

	b.mu.RLock()
	typed := b.subs[ev.Type]
	handlers := make([]Handler, 0, len(typed)+len(b.allSubs))
	for _, s := range typed {
		handlers = append(handlers, s.fn)
	}
	for _, s := range b.allSubs {
		handlers = append(handlers, s.fn)
	}
	b.mu.RUnlock()

	for _, h := range handlers {
		handler := h
		b.wg.Add(1)
		go func() {
			defer b.wg.Done()
			defer func() {
				if r := recover(); r != nil {
					log.Printf("[event-bus] subscriber panic on %s: %v", ev.Type, r)
				}
			}()
			handler(ctx, ev)
		}()
	}
}

// PublishJobCompleted emits an EventJobCompleted event.
func (b *Bus) PublishJobCompleted(ctx context.Context, ev JobEvent) {
	if ev.Status == "" {
		ev.Status = "completed"
	}
	if ev.Timestamp.IsZero() {
		ev.Timestamp = time.Now().UTC()
	}
	b.Publish(ctx, Event{
		Type:      EventJobCompleted,
		Timestamp: ev.Timestamp,
		Payload:   ev,
	})
}

// PublishJobFailed emits an EventJobFailed event.
func (b *Bus) PublishJobFailed(ctx context.Context, ev JobEvent) {
	if ev.Status == "" {
		ev.Status = "error"
	}
	if ev.Timestamp.IsZero() {
		ev.Timestamp = time.Now().UTC()
	}
	b.Publish(ctx, Event{
		Type:      EventJobFailed,
		Timestamp: ev.Timestamp,
		Payload:   ev,
	})
}

// PublishOutboxFileCreated emits an EventOutboxFileCreated event.
func (b *Bus) PublishOutboxFileCreated(ctx context.Context, ev OutboxFileEvent) {
	if ev.Timestamp.IsZero() {
		ev.Timestamp = time.Now().UTC()
	}
	b.Publish(ctx, Event{
		Type:      EventOutboxFileCreated,
		Timestamp: ev.Timestamp,
		Payload:   ev,
	})
}

// PublishHostStatusChanged emits an EventHostStatusChanged event.
func (b *Bus) PublishHostStatusChanged(ctx context.Context, ev HostStatusEvent) {
	if ev.Timestamp.IsZero() {
		ev.Timestamp = time.Now().UTC()
	}
	b.Publish(ctx, Event{
		Type:      EventHostStatusChanged,
		Timestamp: ev.Timestamp,
		Payload:   ev,
	})
}

// PublishInteractionNeeded emits an EventInteractionNeeded event.
func (b *Bus) PublishInteractionNeeded(ctx context.Context, ev InteractionEvent) {
	if ev.Timestamp.IsZero() {
		ev.Timestamp = time.Now().UTC()
	}
	b.Publish(ctx, Event{
		Type:      EventInteractionNeeded,
		Timestamp: ev.Timestamp,
		Payload:   ev,
	})
}

// Wait blocks until all currently dispatched event handlers have finished.
func (b *Bus) Wait() {
	if b == nil {
		return
	}
	b.wg.Wait()
}

// SubscriberCount returns the number of handlers registered for eventType (excluding wildcard).
func (b *Bus) SubscriberCount(eventType EventType) int {
	if b == nil {
		return 0
	}
	b.mu.RLock()
	defer b.mu.RUnlock()
	return len(b.subs[eventType])
}
