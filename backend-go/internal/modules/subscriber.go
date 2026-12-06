package modules

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"log"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/Phoenix7290/agy-mobile-gateway/backend-go/internal/events"
)

// EventSubscriber attaches an optional package (e.g. packages/devhub) strictly as a
// Core Event Bus consumer, buffering recent events and optionally forwarding them via HTTP POST.
type EventSubscriber struct {
	moduleID    string
	endpointURL string
	bearerToken string
	maxRecent   int
	client      *http.Client

	mu     sync.RWMutex
	recent []events.Event
}

// NewEventSubscriber builds an opt-in Event Bus subscriber for an optional sidecar module.
// When baseURL is non-empty and has no explicit path, "/api/events" is appended automatically.
func NewEventSubscriber(moduleID, baseURL, bearerToken string, maxRecent int, client *http.Client) *EventSubscriber {
	if maxRecent <= 0 {
		maxRecent = 50
	}
	if client == nil {
		client = &http.Client{Timeout: 5 * time.Second}
	}
	return &EventSubscriber{
		moduleID:    strings.ToLower(strings.TrimSpace(moduleID)),
		endpointURL: resolveEventEndpoint(baseURL),
		bearerToken: strings.TrimSpace(bearerToken),
		maxRecent:   maxRecent,
		client:      client,
	}
}

func resolveEventEndpoint(raw string) string {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return ""
	}
	parsed, err := url.Parse(trimmed)
	if err != nil || parsed.Scheme == "" || parsed.Host == "" {
		return ""
	}
	if parsed.Path == "" || parsed.Path == "/" {
		parsed.Path = "/api/events"
	}
	return parsed.String()
}

// Attach subscribes strictly to the four Core Event Bus lifecycle events and returns an unsubscribe hook.
func (s *EventSubscriber) Attach(bus *events.Bus) (func(), error) {
	if s == nil || bus == nil {
		return func() {}, nil
	}
	handle := func(ctx context.Context, ev events.Event) {
		s.record(ev)
		s.forward(ctx, ev)
	}
	u1 := bus.OnJobCompleted(func(ctx context.Context, payload events.JobEvent) {
		handle(ctx, events.Event{Type: events.EventJobCompleted, Timestamp: payload.Timestamp, Payload: payload})
	})
	u2 := bus.OnJobFailed(func(ctx context.Context, payload events.JobEvent) {
		handle(ctx, events.Event{Type: events.EventJobFailed, Timestamp: payload.Timestamp, Payload: payload})
	})
	u3 := bus.OnOutboxFileCreated(func(ctx context.Context, payload events.OutboxFileEvent) {
		handle(ctx, events.Event{Type: events.EventOutboxFileCreated, Timestamp: payload.Timestamp, Payload: payload})
	})
	u4 := bus.OnHostStatusChanged(func(ctx context.Context, payload events.HostStatusEvent) {
		handle(ctx, events.Event{Type: events.EventHostStatusChanged, Timestamp: payload.Timestamp, Payload: payload})
	})
	return func() {
		u1()
		u2()
		u3()
		u4()
	}, nil
}

// RecentEvents returns a snapshot copy of the most recently received events.
func (s *EventSubscriber) RecentEvents() []events.Event {
	if s == nil {
		return nil
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := make([]events.Event, len(s.recent))
	copy(out, s.recent)
	return out
}

func (s *EventSubscriber) record(ev events.Event) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.recent = append(s.recent, ev)
	if len(s.recent) > s.maxRecent {
		s.recent = s.recent[len(s.recent)-s.maxRecent:]
	}
}

func (s *EventSubscriber) forward(ctx context.Context, ev events.Event) {
	if s.endpointURL == "" {
		return
	}
	body, err := json.Marshal(ev)
	if err != nil {
		return
	}
	fctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(fctx, http.MethodPost, s.endpointURL, bytes.NewReader(body))
	if err != nil {
		return
	}
	req.Header.Set("Content-Type", "application/json")
	if s.moduleID != "" {
		req.Header.Set("X-AGY-Module", s.moduleID)
	}
	if s.bearerToken != "" {
		req.Header.Set("Authorization", "Bearer "+s.bearerToken)
	}
	resp, err := s.client.Do(req)
	if err != nil {
		log.Printf("[modules/%s] event forward failed (%s): %v", s.moduleID, ev.Type, err)
		return
	}
	_ = resp.Body.Close()
	if resp.StatusCode >= 400 {
		log.Printf("[modules/%s] event forward rejected (%s): %s", s.moduleID, ev.Type, fmt.Sprintf("HTTP %d", resp.StatusCode))
	}
}
