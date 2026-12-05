package main

import (
	"database/sql"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strconv"
	"strings"

	"github.com/Phoenix7290/agy-mobile-gateway/backend-go/internal/doctor"
	"github.com/Phoenix7290/agy-mobile-gateway/backend-go/internal/memory"
)

func registerDoctorAndMemoryRoutes(mux *http.ServeMux, docSvc *doctor.Service, memStore *memory.Store) {
	if docSvc != nil {
		mux.HandleFunc("GET /api/doctor", func(w http.ResponseWriter, req *http.Request) {
			refresh := req.URL.Query().Get("refresh") == "1" || req.URL.Query().Get("refresh") == "true"
			rep := docSvc.Diagnose(req.Context(), refresh)
			writeJSON(w, http.StatusOK, rep)
		})

		mux.HandleFunc("POST /api/doctor/action", func(w http.ResponseWriter, req *http.Request) {
			var body doctor.ActionRequest
			if err := json.NewDecoder(io.LimitReader(req.Body, 64<<10)).Decode(&body); err != nil {
				writeJSON(w, http.StatusBadRequest, map[string]string{"detail": "JSON inválido"})
				return
			}
			res, err := docSvc.RunAction(req.Context(), body)
			if err != nil {
				status := http.StatusBadRequest
				if res != nil {
					writeJSON(w, http.StatusBadGateway, map[string]any{
						"detail": err.Error(),
						"result": res,
					})
					return
				}
				writeJSON(w, status, map[string]string{"detail": err.Error()})
				return
			}
			writeJSON(w, http.StatusOK, res)
		})
	}

	if memStore != nil {
		mux.HandleFunc("GET /api/memory/notes", func(w http.ResponseWriter, req *http.Request) {
			q := req.URL.Query().Get("q")
			proj := req.URL.Query().Get("project")
			limit, _ := strconv.Atoi(req.URL.Query().Get("limit"))
			notes, err := memStore.SearchNotes(q, proj, limit)
			if err != nil {
				writeJSON(w, http.StatusInternalServerError, map[string]string{"detail": err.Error()})
				return
			}
			if notes == nil {
				notes = []memory.Note{}
			}
			extActive := false
			if docSvc != nil {
				extActive = docSvc.IsExternalAIMemoryActive(req.Context())
			}
			writeJSON(w, http.StatusOK, map[string]any{
				"fallback_active": !memory.ShouldDefer(extActive),
				"notes":           notes,
			})
		})

		mux.HandleFunc("POST /api/memory/notes", func(w http.ResponseWriter, req *http.Request) {
			var body memory.NoteInput
			if err := json.NewDecoder(io.LimitReader(req.Body, 256<<10)).Decode(&body); err != nil {
				writeJSON(w, http.StatusBadRequest, map[string]string{"detail": "JSON inválido"})
				return
			}
			saved, err := memStore.SaveNote(body)
			if err != nil {
				writeJSON(w, http.StatusBadRequest, map[string]string{"detail": err.Error()})
				return
			}
			writeJSON(w, http.StatusOK, saved)
		})

		mux.HandleFunc("DELETE /api/memory/notes/{id}", func(w http.ResponseWriter, req *http.Request) {
			id := strings.TrimSpace(req.PathValue("id"))
			if err := memStore.DeleteNote(id); err != nil {
				if errors.Is(err, sql.ErrNoRows) {
					writeJSON(w, http.StatusNotFound, map[string]string{"detail": "Nota não encontrada"})
					return
				}
				writeJSON(w, http.StatusInternalServerError, map[string]string{"detail": err.Error()})
				return
			}
			writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
		})
	}
}
