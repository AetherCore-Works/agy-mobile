package automation

import (
	"context"
	"fmt"
	"log"
	"os"
	"strings"
	"time"

	"github.com/Phoenix7290/agy-mobile-gateway/backend-go/internal/db"
	"github.com/Phoenix7290/agy-mobile-gateway/backend-go/internal/events"
)

func resolveNtfyConfig(cfg db.AlertConfig) (baseURL, topic string) {
	topic = strings.TrimSpace(cfg.NtfyTopic)
	if topic == "" {
		topic = strings.TrimSpace(os.Getenv("NTFY_TOPIC"))
	}
	baseURL = strings.TrimRight(cfg.NtfyURL, "/")
	if baseURL == "" {
		baseURL = strings.TrimRight(os.Getenv("NTFY_URL"), "/")
	}
	if baseURL == "" {
		baseURL = "https://ntfy.sh"
	}
	return baseURL, topic
}

func buildJobAlertInput(cfg db.AlertConfig, ev events.JobEvent) (AlertInput, bool) {
	elapsedSec := int(ev.Elapsed.Seconds())
	if ev.Status == "error" || ev.Error != "" {
		title := "AGY: Erro na tarefa"
		if ev.QuotaExceeded {
			title = "AGY: Cota atingida"
		}
		msg := strings.TrimSpace(ev.Error)
		if msg == "" {
			msg = strings.TrimSpace(ev.Summary)
		}
		return AlertInput{
			Source:   "job",
			Severity: "error",
			Priority: "high",
			Title:    title,
			Message:  msg,
			ConvID:   ev.ConversationID,
			JobID:    ev.JobID,
		}, true
	}

	if !cfg.NotifyJobDone {
		return AlertInput{}, false
	}
	if cfg.NotifyLongJobSec > 0 && elapsedSec < cfg.NotifyLongJobSec {
		return AlertInput{}, false
	}

	msg := fmt.Sprintf("Sessão concluída em %ds (%s).", elapsedSec, ev.Model)
	if strings.TrimSpace(ev.Summary) != "" {
		msg = fmt.Sprintf("[%ds · %s] %s", elapsedSec, ev.Model, strings.TrimSpace(ev.Summary))
	}
	return AlertInput{
		Source:      "job",
		Severity:    "ok",
		Priority:    "default",
		Title:       "AGY: Tarefa concluída",
		Message:     msg,
		ConvID:      ev.ConversationID,
		JobID:       ev.JobID,
		OutboxFiles: ev.OutboxFiles,
	}, true
}

func buildHostStatusAlertInput(ev events.HostStatusEvent) AlertInput {
	host := strings.TrimSpace(ev.HostName)
	if host == "" {
		host = "host"
	}
	if ev.Online {
		return AlertInput{
			Source:   "watchdog",
			Severity: "ok",
			Priority: "default",
			Title:    fmt.Sprintf("Host online: %s", host),
			Message:  fmt.Sprintf("O host %s voltou a responder ao watchdog.", host),
		}
	}
	return AlertInput{
		Source:   "watchdog",
		Severity: "warning",
		Priority: "high",
		Title:    fmt.Sprintf("Host offline: %s", host),
		Message:  fmt.Sprintf("O host %s parou de responder (quedas registradas: %d).", host, ev.DowntimeEvents),
	}
}

func buildInteractionAlertInput(ev events.InteractionEvent) AlertInput {
	title := strings.TrimSpace(ev.Title)
	if title == "" {
		title = "AGY aguarda interação"
	}
	return AlertInput{
		Source:   "hitl",
		Severity: "warning",
		Priority: "high",
		Title:    title,
		Message:  strings.TrimSpace(ev.Message),
		ConvID:   ev.ConversationID,
		JobID:    ev.JobID,
	}
}

// RegisterEventBusSubscribers attaches independent Core alert history, ntfy, Web Push, and
// Aegys Bot subscribers to bus, returning a cleanup function that unsubscribes all of them.
func (n *Notifier) RegisterEventBusSubscribers(bus *events.Bus) func() {
	if n == nil || bus == nil {
		return func() {}
	}
	unsubs := []func(){
		n.registerAlertHistorySubscriber(bus),
		n.registerNtfySubscriber(bus),
		n.registerWebPushSubscriber(bus),
		n.registerAegysBotSubscriber(bus),
	}
	return func() {
		for _, fn := range unsubs {
			fn()
		}
	}
}

func (n *Notifier) deliverLocalAlert(ctx context.Context, cfg db.AlertConfig, in AlertInput) {
	ev, _ := n.store.InsertAlertEvent(db.AlertEvent{
		Source:   in.Source,
		Severity: in.Severity,
		Title:    in.Title,
		Message:  in.Message,
		ConvID:   in.ConvID,
		JobID:    in.JobID,
	})
	if ev != nil {
		n.publishLive(*ev)
	}
	if cfg.NotifyDesktop && n.desktopNotifyFn != nil {
		if _, err := n.desktopNotifyFn(ctx, in.Title, in.Message, in.Severity); err != nil {
			log.Printf("[alerts] desktop notify failed: %v", err)
		}
	}
}

func (n *Notifier) registerAlertHistorySubscriber(bus *events.Bus) func() {
	onJob := func(ctx context.Context, ev events.JobEvent) {
		cfg, _ := n.store.GetAlertConfig()
		in, ok := buildJobAlertInput(cfg, ev)
		if !ok {
			return
		}
		dctx, cancel := context.WithTimeout(ctx, 8*time.Second)
		defer cancel()
		n.deliverLocalAlert(dctx, cfg, in)
	}
	u1 := bus.OnJobCompleted(onJob)
	u2 := bus.OnJobFailed(onJob)
	u3 := bus.OnHostStatusChanged(func(ctx context.Context, ev events.HostStatusEvent) {
		cfg, _ := n.store.GetAlertConfig()
		dctx, cancel := context.WithTimeout(ctx, 8*time.Second)
		defer cancel()
		n.deliverLocalAlert(dctx, cfg, buildHostStatusAlertInput(ev))
	})
	return func() { u1(); u2(); u3() }
}

func (n *Notifier) registerNtfySubscriber(bus *events.Bus) func() {
	send := func(ctx context.Context, in AlertInput) {
		cfg, _ := n.store.GetAlertConfig()
		ntfyURL, topic := resolveNtfyConfig(cfg)
		if topic == "" {
			return
		}
		dctx, cancel := context.WithTimeout(ctx, 8*time.Second)
		defer cancel()
		if err := n.postNtfy(dctx, ntfyURL, topic, in.Title, in.Message, in.ConvID, in.Priority); err != nil {
			log.Printf("[alerts] ntfy subscriber failed: %v", err)
		}
	}
	onJob := func(ctx context.Context, ev events.JobEvent) {
		cfg, _ := n.store.GetAlertConfig()
		if in, ok := buildJobAlertInput(cfg, ev); ok {
			send(ctx, in)
		}
	}
	u1 := bus.OnJobCompleted(onJob)
	u2 := bus.OnJobFailed(onJob)
	u3 := bus.OnHostStatusChanged(func(ctx context.Context, ev events.HostStatusEvent) {
		send(ctx, buildHostStatusAlertInput(ev))
	})
	u4 := bus.OnInteractionNeeded(func(ctx context.Context, ev events.InteractionEvent) {
		send(ctx, buildInteractionAlertInput(ev))
	})
	return func() { u1(); u2(); u3(); u4() }
}

func (n *Notifier) registerWebPushSubscriber(bus *events.Bus) func() {
	send := func(ctx context.Context, in AlertInput) {
		cfg, _ := n.store.GetAlertConfig()
		if !cfg.WebPushEnabled {
			return
		}
		dctx, cancel := context.WithTimeout(ctx, 10*time.Second)
		defer cancel()
		tag := fmt.Sprintf("agy-%s-%d", in.Source, time.Now().UnixMilli())
		_, _, _ = n.broadcastWebPush(dctx, in, tag)
	}
	onJob := func(ctx context.Context, ev events.JobEvent) {
		cfg, _ := n.store.GetAlertConfig()
		if in, ok := buildJobAlertInput(cfg, ev); ok {
			send(ctx, in)
		}
	}
	u1 := bus.OnJobCompleted(onJob)
	u2 := bus.OnJobFailed(onJob)
	u3 := bus.OnHostStatusChanged(func(ctx context.Context, ev events.HostStatusEvent) {
		send(ctx, buildHostStatusAlertInput(ev))
	})
	u4 := bus.OnInteractionNeeded(func(ctx context.Context, ev events.InteractionEvent) {
		send(ctx, buildInteractionAlertInput(ev))
	})
	return func() { u1(); u2(); u3(); u4() }
}

func (n *Notifier) registerAegysBotSubscriber(bus *events.Bus) func() {
	send := func(ctx context.Context, in AlertInput) {
		cfg, _ := n.store.GetAlertConfig()
		if !cfg.NotifyAegys {
			return
		}
		dctx, cancel := context.WithTimeout(ctx, 10*time.Second)
		defer cancel()
		_, _, _ = n.broadcastAegys(dctx, in)
	}
	onJob := func(ctx context.Context, ev events.JobEvent) {
		cfg, _ := n.store.GetAlertConfig()
		if in, ok := buildJobAlertInput(cfg, ev); ok {
			send(ctx, in)
		}
	}
	u1 := bus.OnJobCompleted(onJob)
	u2 := bus.OnJobFailed(onJob)
	u3 := bus.OnOutboxFileCreated(func(ctx context.Context, ev events.OutboxFileEvent) {
		// Job-bound Outbox files are delivered alongside OnJobCompleted; notify standalone creations here.
		if strings.TrimSpace(ev.JobID) != "" || strings.TrimSpace(ev.Filename) == "" {
			return
		}
		send(ctx, AlertInput{
			Source:      "outbox",
			Severity:    "info",
			Priority:    "default",
			Title:       "AGY: Novo arquivo no Outbox",
			Message:     fmt.Sprintf("Arquivo disponível: %s", ev.Filename),
			ConvID:      ev.ConversationID,
			OutboxFiles: []string{ev.Filename},
		})
	})
	u4 := bus.OnHostStatusChanged(func(ctx context.Context, ev events.HostStatusEvent) {
		send(ctx, buildHostStatusAlertInput(ev))
	})
	return func() { u1(); u2(); u3(); u4() }
}
