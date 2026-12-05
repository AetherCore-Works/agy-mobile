package main

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/Phoenix7290/agy-mobile-gateway/backend-go/internal/automation"
	"github.com/Phoenix7290/agy-mobile-gateway/backend-go/internal/db"
	"github.com/Phoenix7290/agy-mobile-gateway/backend-go/internal/doctor"
	"github.com/Phoenix7290/agy-mobile-gateway/backend-go/internal/memory"
	"github.com/Phoenix7290/agy-mobile-gateway/backend-go/internal/runner"
	"github.com/Phoenix7290/agy-mobile-gateway/backend-go/internal/toolhub"
	"github.com/google/uuid"
)

func registerWorkspaceAndHandoffRoutes(
	mux *http.ServeMux,
	store *db.GatewayDB,
	r runner.Runner,
	docSvc *doctor.Service,
	memStore *memory.Store,
	notifier *automation.Notifier,
	hub *toolhub.Hub,
	onHostSwitched func(),
) {
	mux.HandleFunc("GET /api/workspaces", func(w http.ResponseWriter, _ *http.Request) {
		items, err := store.ListWorkspaces()
		if err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]string{"detail": err.Error()})
			return
		}
		if items == nil {
			items = []db.WorkspaceProfile{}
		}
		writeJSON(w, http.StatusOK, items)
	})

	mux.HandleFunc("POST /api/workspaces", func(w http.ResponseWriter, req *http.Request) {
		var body db.WorkspaceProfile
		if err := json.NewDecoder(io.LimitReader(req.Body, 256<<10)).Decode(&body); err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]string{"detail": "JSON inválido"})
			return
		}
		saved, err := store.UpsertWorkspace(body)
		if err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]string{"detail": err.Error()})
			return
		}
		writeJSON(w, http.StatusOK, saved)
	})

	mux.HandleFunc("PUT /api/workspaces/{id}", func(w http.ResponseWriter, req *http.Request) {
		var body db.WorkspaceProfile
		if err := json.NewDecoder(io.LimitReader(req.Body, 256<<10)).Decode(&body); err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]string{"detail": "JSON inválido"})
			return
		}
		body.ID = strings.TrimSpace(req.PathValue("id"))
		saved, err := store.UpsertWorkspace(body)
		if err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]string{"detail": err.Error()})
			return
		}
		writeJSON(w, http.StatusOK, saved)
	})

	mux.HandleFunc("DELETE /api/workspaces/{id}", func(w http.ResponseWriter, req *http.Request) {
		if err := store.DeleteWorkspace(req.PathValue("id")); err != nil {
			if errors.Is(err, sql.ErrNoRows) {
				writeJSON(w, http.StatusNotFound, map[string]string{"detail": "Workspace não encontrado"})
				return
			}
			writeJSON(w, http.StatusInternalServerError, map[string]string{"detail": err.Error()})
			return
		}
		writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
	})

	mux.HandleFunc("POST /api/workspaces/{id}/activate", func(w http.ResponseWriter, req *http.Request) {
		ws, err := store.ActivateWorkspace(req.PathValue("id"))
		if err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]string{"detail": err.Error()})
			return
		}
		if ws == nil {
			writeJSON(w, http.StatusNotFound, map[string]string{"detail": "Workspace não encontrado"})
			return
		}

		var activatedHost *db.HostProfile
		if strings.TrimSpace(ws.HostID) != "" {
			if h, err := store.ActivateHostProfile(ws.HostID); err == nil && h != nil {
				activatedHost = h
				r.SetActiveHost(runner.HostTarget{
					ID:     h.ID,
					Name:   h.Name,
					Host:   h.Host,
					User:   h.SSHUser,
					Port:   h.SSHPort,
					WolMAC: h.WolMAC,
					OSHint: h.OSHint,
				})
				if onHostSwitched != nil {
					onHostSwitched()
				}
			}
		}

		writeJSON(w, http.StatusOK, map[string]any{
			"ok":          true,
			"workspace":   ws,
			"active_host": activatedHost,
		})
	})

	mux.HandleFunc("GET /api/handoff/pending", func(w http.ResponseWriter, req *http.Request) {
		ctx, cancel := context.WithTimeout(req.Context(), 6*time.Second)
		defer cancel()

		online := r.CheckOnline(ctx, 2500*time.Millisecond)
		hostName := r.HostName(ctx)
		aiMemActive := false
		if docSvc != nil {
			aiMemActive = docSvc.IsExternalAIMemoryActive(ctx)
		}

		var sessions []runner.ConversationSummary
		if online {
			sessions, _ = r.ListAGYConversations(ctx, 5)
		}
		if sessions == nil {
			sessions = []runner.ConversationSummary{}
		}

		var pinnedNotes []memory.Note
		if memStore != nil {
			if notes, err := memStore.SearchNotes("", "", 5); err == nil {
				for _, n := range notes {
					if n.Pinned {
						pinnedNotes = append(pinnedNotes, n)
					}
				}
			}
		}
		if pinnedNotes == nil {
			pinnedNotes = []memory.Note{}
		}

		writeJSON(w, http.StatusOK, map[string]any{
			"host_name":        hostName,
			"host_online":      online,
			"ai_memory_active": aiMemActive,
			"recent_sessions":  sessions,
			"pinned_notes":     pinnedNotes,
		})
	})

	mux.HandleFunc("POST /api/briefing/morning", func(w http.ResponseWriter, req *http.Request) {
		var body struct {
			SendNotify   bool `json:"send_notify"`
			ScheduleCron bool `json:"schedule_cron"`
		}
		_ = json.NewDecoder(io.LimitReader(req.Body, 16<<10)).Decode(&body)

		ctx, cancel := context.WithTimeout(req.Context(), 8*time.Second)
		defer cancel()

		online := r.CheckOnline(ctx, 2500*time.Millisecond)
		hostName := r.HostName(ctx)
		hostOS := r.ActiveOS(ctx)
		unread, _ := store.CountUnreadAlerts()
		pendingApprovals := 0
		if hub != nil {
			pendingApprovals = len(hub.ListPendingApprovals())
		}

		quotaLine := "Cota AGY: indisponível"
		if online {
			if rep, err := r.GetAGYUsage(ctx); err == nil && rep != nil && rep.Available && len(rep.Groups) > 0 && len(rep.Groups[0].Buckets) > 0 {
				b0 := rep.Groups[0].Buckets[0]
				quotaLine = fmt.Sprintf("Cota AGY (%s): %d%% restante", b0.Name, b0.RemainingPercent)
			}
		}

		var sessions []runner.ConversationSummary
		if online {
			sessions, _ = r.ListAGYConversations(ctx, 3)
		}

		var b strings.Builder
		statusWord := "offline"
		if online {
			statusWord = "online"
		}
		b.WriteString(fmt.Sprintf("Host %s (%s): %s\n", hostName, hostOS, statusWord))
		b.WriteString(quotaLine + "\n")
		b.WriteString(fmt.Sprintf("Alertas não lidos: %d | Aprovações Tool Hub: %d\n", unread, pendingApprovals))
		if len(sessions) > 0 {
			b.WriteString("Sessões recentes:\n")
			for _, s := range sessions {
				b.WriteString(fmt.Sprintf("- %s (%s)\n", s.Title, s.ID))
			}
		}
		summary := strings.TrimSpace(b.String())

		dispatched := false
		if body.SendNotify && notifier != nil {
			notifier.Dispatch(ctx, automation.AlertInput{
				Source:   "briefing",
				Severity: "info",
				Title:    "Morning Briefing — AGY Gateway",
				Message:  summary,
				Priority: "default",
			})
			dispatched = true
		}

		scheduled := false
		if body.ScheduleCron {
			existing, _ := store.ListAutomations()
			found := false
			for _, a := range existing {
				if strings.Contains(strings.ToLower(a.Name), "morning briefing") {
					found = true
					break
				}
			}
			if !found {
				_, err := store.CreateAutomation(db.Automation{
					ID:             "auto-" + strings.ReplaceAll(uuid.NewString(), "-", "")[:8],
					Name:           "Morning Briefing Diário",
					CronExpr:       "0 8 * * *",
					Kind:           "check",
					Prompt:         "Resuma saúde do host, cota restante do AGY e pendências recentes em 5 linhas.",
					Model:          "gemini-4-hydrogen-high",
					PermissionMode: "readonly",
					NotifyNtfy:     true,
					NotifyPush:     true,
					NotifyOn:       "always",
					Enabled:        true,
				})
				if err == nil {
					scheduled = true
				}
			} else {
				scheduled = true
			}
		}

		writeJSON(w, http.StatusOK, map[string]any{
			"ok":           true,
			"summary":      summary,
			"dispatched":   dispatched,
			"scheduled":    scheduled,
			"generated_at": time.Now().UTC().Format(time.RFC3339),
		})
	})
}
