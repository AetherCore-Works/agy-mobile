package db

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/google/uuid"
)

// WorkspaceProfile represents a reusable workspace preset (host + cwd + additional dirs + model/mode + Tool Hub).
type WorkspaceProfile struct {
	ID             string   `json:"id"`
	Name           string   `json:"name"`
	HostID         string   `json:"host_id"`
	Cwd            string   `json:"cwd"`
	AdditionalDirs []string `json:"additional_dirs"`
	DefaultModel   string   `json:"default_model"`
	DefaultEffort  string   `json:"default_effort"`
	DefaultMode    string   `json:"default_mode"`
	Sandbox        bool     `json:"sandbox"`
	ToolHubManuals []string `json:"toolhub_manuals"`
	IsActive       bool     `json:"is_active"`
	CreatedAt      string   `json:"created_at"`
	UpdatedAt      string   `json:"updated_at"`
}

// ListWorkspaces returns all saved workspace profiles ordered by active status then name.
func (g *GatewayDB) ListWorkspaces() ([]WorkspaceProfile, error) {
	g.mu.Lock()
	defer g.mu.Unlock()

	rows, err := g.sql.Query(
		`SELECT id, name, host_id, cwd, additional_dirs_json, default_model, default_effort, default_mode, sandbox, toolhub_manuals_json, is_active, created_at, updated_at
		 FROM workspace_profiles ORDER BY is_active DESC, name ASC`,
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var out []WorkspaceProfile
	for rows.Next() {
		var w WorkspaceProfile
		var dirsJSON, manualsJSON string
		var sandboxInt, activeInt int
		if err := rows.Scan(&w.ID, &w.Name, &w.HostID, &w.Cwd, &dirsJSON, &w.DefaultModel, &w.DefaultEffort, &w.DefaultMode, &sandboxInt, &manualsJSON, &activeInt, &w.CreatedAt, &w.UpdatedAt); err != nil {
			return nil, err
		}
		w.Sandbox = sandboxInt != 0
		w.IsActive = activeInt != 0
		_ = json.Unmarshal([]byte(dirsJSON), &w.AdditionalDirs)
		_ = json.Unmarshal([]byte(manualsJSON), &w.ToolHubManuals)
		if w.AdditionalDirs == nil {
			w.AdditionalDirs = []string{}
		}
		if w.ToolHubManuals == nil {
			w.ToolHubManuals = []string{}
		}
		out = append(out, w)
	}
	return out, rows.Err()
}

// UpsertWorkspace creates or updates a workspace profile.
func (g *GatewayDB) UpsertWorkspace(w WorkspaceProfile) (*WorkspaceProfile, error) {
	w.Name = strings.TrimSpace(w.Name)
	if w.Name == "" {
		return nil, fmt.Errorf("nome do workspace é obrigatório")
	}
	if strings.TrimSpace(w.ID) == "" {
		w.ID = "ws-" + strings.ReplaceAll(uuid.NewString(), "-", "")[:10]
	}
	if w.AdditionalDirs == nil {
		w.AdditionalDirs = []string{}
	}
	if w.ToolHubManuals == nil {
		w.ToolHubManuals = []string{}
	}
	dirsRaw, _ := json.Marshal(w.AdditionalDirs)
	manualsRaw, _ := json.Marshal(w.ToolHubManuals)
	sandboxInt := 0
	if w.Sandbox {
		sandboxInt = 1
	}
	activeInt := 0
	if w.IsActive {
		activeInt = 1
	}
	now := utcNow()

	g.mu.Lock()
	defer g.mu.Unlock()

	_, err := g.sql.Exec(
		`INSERT INTO workspace_profiles (id, name, host_id, cwd, additional_dirs_json, default_model, default_effort, default_mode, sandbox, toolhub_manuals_json, is_active, created_at, updated_at)
		 VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
		 ON CONFLICT(id) DO UPDATE SET
		   name = excluded.name,
		   host_id = excluded.host_id,
		   cwd = excluded.cwd,
		   additional_dirs_json = excluded.additional_dirs_json,
		   default_model = excluded.default_model,
		   default_effort = excluded.default_effort,
		   default_mode = excluded.default_mode,
		   sandbox = excluded.sandbox,
		   toolhub_manuals_json = excluded.toolhub_manuals_json,
		   updated_at = excluded.updated_at`,
		w.ID, w.Name, strings.TrimSpace(w.HostID), strings.TrimSpace(w.Cwd), string(dirsRaw),
		strings.TrimSpace(w.DefaultModel), strings.TrimSpace(w.DefaultEffort), strings.TrimSpace(w.DefaultMode),
		sandboxInt, string(manualsRaw), activeInt, now, now,
	)
	if err != nil {
		return nil, err
	}
	w.CreatedAt = now
	w.UpdatedAt = now
	return &w, nil
}

// DeleteWorkspace deletes a workspace profile by ID.
func (g *GatewayDB) DeleteWorkspace(id string) error {
	g.mu.Lock()
	defer g.mu.Unlock()
	res, err := g.sql.Exec(`DELETE FROM workspace_profiles WHERE id = ?`, strings.TrimSpace(id))
	if err != nil {
		return err
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		return sql.ErrNoRows
	}
	return nil
}

// ActivateWorkspace marks one workspace active (and deactivates others) inside a transaction.
func (g *GatewayDB) ActivateWorkspace(id string) (*WorkspaceProfile, error) {
	cleanID := strings.TrimSpace(id)
	g.mu.Lock()
	defer g.mu.Unlock()

	tx, err := g.sql.Begin()
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback() }()

	if _, err := tx.Exec(`UPDATE workspace_profiles SET is_active = 0`); err != nil {
		return nil, err
	}
	res, err := tx.Exec(`UPDATE workspace_profiles SET is_active = 1, updated_at = ? WHERE id = ?`, utcNow(), cleanID)
	if err != nil {
		return nil, err
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		return nil, nil
	}

	var w WorkspaceProfile
	var dirsJSON, manualsJSON string
	var sandboxInt, activeInt int
	err = tx.QueryRow(
		`SELECT id, name, host_id, cwd, additional_dirs_json, default_model, default_effort, default_mode, sandbox, toolhub_manuals_json, is_active, created_at, updated_at
		 FROM workspace_profiles WHERE id = ?`,
		cleanID,
	).Scan(&w.ID, &w.Name, &w.HostID, &w.Cwd, &dirsJSON, &w.DefaultModel, &w.DefaultEffort, &w.DefaultMode, &sandboxInt, &manualsJSON, &activeInt, &w.CreatedAt, &w.UpdatedAt)
	if err != nil {
		return nil, err
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	w.Sandbox = sandboxInt != 0
	w.IsActive = activeInt != 0
	_ = json.Unmarshal([]byte(dirsJSON), &w.AdditionalDirs)
	_ = json.Unmarshal([]byte(manualsJSON), &w.ToolHubManuals)
	return &w, nil
}
