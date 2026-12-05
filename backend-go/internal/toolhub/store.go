package toolhub

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
)

// Store persists Tool Hub manuals, encrypted secrets, MCP server registry, and audit logs in SQLite.
type Store struct {
	mu  sync.Mutex
	sql *sql.DB
}

// NewStore wraps an existing SQLite handle and ensures Tool Hub tables exist.
func NewStore(sqlDB *sql.DB) (*Store, error) {
	if sqlDB == nil {
		return nil, fmt.Errorf("toolhub store requires non-nil *sql.DB")
	}
	s := &Store{sql: sqlDB}
	if err := s.EnsureSchema(); err != nil {
		return nil, err
	}
	return s, nil
}

func utcNow() string {
	return time.Now().UTC().Format(time.RFC3339)
}

// EnsureSchema creates the Tool Hub tables if they do not yet exist.
func (s *Store) EnsureSchema() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	stmts := []string{
		`CREATE TABLE IF NOT EXISTS toolhub_manuals (
			id TEXT PRIMARY KEY,
			name TEXT NOT NULL UNIQUE,
			description TEXT NOT NULL DEFAULT '',
			manual_json TEXT NOT NULL,
			enabled INTEGER NOT NULL DEFAULT 1,
			source TEXT NOT NULL DEFAULT 'ui',
			created_at TEXT NOT NULL,
			updated_at TEXT NOT NULL
		)`,
		`CREATE TABLE IF NOT EXISTS toolhub_secrets (
			key_name TEXT PRIMARY KEY,
			ciphertext TEXT NOT NULL,
			nonce TEXT NOT NULL,
			updated_at TEXT NOT NULL
		)`,
		`CREATE TABLE IF NOT EXISTS toolhub_mcp_servers (
			id TEXT PRIMARY KEY,
			name TEXT NOT NULL UNIQUE,
			transport TEXT NOT NULL DEFAULT 'http',
			url TEXT NOT NULL DEFAULT '',
			command TEXT NOT NULL DEFAULT '',
			args_json TEXT NOT NULL DEFAULT '[]',
			headers_json TEXT NOT NULL DEFAULT '{}',
			enabled INTEGER NOT NULL DEFAULT 1,
			notes TEXT NOT NULL DEFAULT '',
			created_at TEXT NOT NULL,
			updated_at TEXT NOT NULL
		)`,
		`CREATE TABLE IF NOT EXISTS toolhub_audit_logs (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			tool_name TEXT NOT NULL,
			manual_name TEXT NOT NULL,
			method TEXT NOT NULL,
			target_url TEXT NOT NULL,
			actor TEXT NOT NULL,
			source TEXT NOT NULL,
			status TEXT NOT NULL,
			http_status INTEGER NOT NULL DEFAULT 0,
			duration_ms INTEGER NOT NULL DEFAULT 0,
			approved_by TEXT NOT NULL DEFAULT '',
			error_msg TEXT NOT NULL DEFAULT '',
			created_at TEXT NOT NULL
		)`,
	}
	for _, stmt := range stmts {
		if _, err := s.sql.Exec(stmt); err != nil {
			return err
		}
	}
	return nil
}

// ListManuals returns all persisted UTCP manuals ordered by name.
func (s *Store) ListManuals() ([]StoredManual, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	rows, err := s.sql.Query(
		`SELECT id, name, description, manual_json, enabled, source, created_at, updated_at
		 FROM toolhub_manuals ORDER BY name ASC`,
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var out []StoredManual
	for rows.Next() {
		var item StoredManual
		var rawJSON string
		var enabledInt int
		if err := rows.Scan(&item.ID, &item.Name, &item.Description, &rawJSON, &enabledInt, &item.Source, &item.CreatedAt, &item.UpdatedAt); err != nil {
			return nil, err
		}
		item.Enabled = enabledInt != 0
		_ = json.Unmarshal([]byte(rawJSON), &item.Manual)
		item.ToolCount = len(item.Manual.Tools)
		out = append(out, item)
	}
	return out, rows.Err()
}

// UpsertManual inserts or updates a UTCP manual by id or name.
func (s *Store) UpsertManual(id string, m Manual, enabled bool, source string) (*StoredManual, error) {
	m.Name = strings.TrimSpace(m.Name)
	if m.Name == "" {
		return nil, fmt.Errorf("nome do manual é obrigatório")
	}
	if m.ManualVersion == "" {
		m.ManualVersion = "1.0"
	}
	if m.UTCPVersion == "" {
		m.UTCPVersion = "0.1"
	}
	if source == "" {
		source = "ui"
	}
	raw, err := json.Marshal(m)
	if err != nil {
		return nil, err
	}
	now := utcNow()
	enabledInt := 0
	if enabled {
		enabledInt = 1
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	if strings.TrimSpace(id) == "" {
		var existingID string
		err := s.sql.QueryRow(`SELECT id FROM toolhub_manuals WHERE name = ?`, m.Name).Scan(&existingID)
		if err == nil && existingID != "" {
			id = existingID
		} else {
			id = "th-" + strings.ReplaceAll(uuid.NewString(), "-", "")[:10]
		}
	}

	_, err = s.sql.Exec(
		`INSERT INTO toolhub_manuals (id, name, description, manual_json, enabled, source, created_at, updated_at)
		 VALUES (?, ?, ?, ?, ?, ?, ?, ?)
		 ON CONFLICT(id) DO UPDATE SET
		   name = excluded.name,
		   description = excluded.description,
		   manual_json = excluded.manual_json,
		   enabled = excluded.enabled,
		   source = excluded.source,
		   updated_at = excluded.updated_at`,
		id, m.Name, m.Description, string(raw), enabledInt, source, now, now,
	)
	if err != nil {
		return nil, err
	}

	return &StoredManual{
		ID:          id,
		Name:        m.Name,
		Description: m.Description,
		Enabled:     enabled,
		Source:      source,
		Manual:      m,
		ToolCount:   len(m.Tools),
		CreatedAt:   now,
		UpdatedAt:   now,
	}, nil
}

// DeleteManual deletes a persisted manual by ID.
func (s *Store) DeleteManual(id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	res, err := s.sql.Exec(`DELETE FROM toolhub_manuals WHERE id = ?`, strings.TrimSpace(id))
	if err != nil {
		return err
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		return sql.ErrNoRows
	}
	return nil
}

// ListSecretKeys returns only secret names and timestamps (never plaintext values).
func (s *Store) ListSecretKeys() ([]SecretMeta, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	rows, err := s.sql.Query(`SELECT key_name, updated_at FROM toolhub_secrets ORDER BY key_name ASC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []SecretMeta
	for rows.Next() {
		var item SecretMeta
		if err := rows.Scan(&item.KeyName, &item.UpdatedAt); err != nil {
			return nil, err
		}
		out = append(out, item)
	}
	return out, rows.Err()
}

// PutSecret stores an encrypted secret in SQLite.
func (s *Store) PutSecret(keyName, ciphertextB64, nonceB64 string) error {
	keyName = strings.TrimSpace(keyName)
	if keyName == "" {
		return fmt.Errorf("nome da chave é obrigatório")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	_, err := s.sql.Exec(
		`INSERT INTO toolhub_secrets (key_name, ciphertext, nonce, updated_at)
		 VALUES (?, ?, ?, ?)
		 ON CONFLICT(key_name) DO UPDATE SET ciphertext = excluded.ciphertext, nonce = excluded.nonce, updated_at = excluded.updated_at`,
		keyName, ciphertextB64, nonceB64, utcNow(),
	)
	return err
}

// GetSecretCipher returns encrypted ciphertext + nonce for keyName.
func (s *Store) GetSecretCipher(keyName string) (ciphertextB64, nonceB64 string, ok bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	err := s.sql.QueryRow(`SELECT ciphertext, nonce FROM toolhub_secrets WHERE key_name = ?`, strings.TrimSpace(keyName)).
		Scan(&ciphertextB64, &nonceB64)
	if err != nil {
		return "", "", false
	}
	return ciphertextB64, nonceB64, true
}

// DeleteSecret removes a secret by key name.
func (s *Store) DeleteSecret(keyName string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	res, err := s.sql.Exec(`DELETE FROM toolhub_secrets WHERE key_name = ?`, strings.TrimSpace(keyName))
	if err != nil {
		return err
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		return sql.ErrNoRows
	}
	return nil
}

// ListMCPServers returns all registered external MCP servers.
func (s *Store) ListMCPServers() ([]MCPServerEntry, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	rows, err := s.sql.Query(
		`SELECT id, name, transport, url, command, args_json, headers_json, enabled, notes, created_at, updated_at
		 FROM toolhub_mcp_servers ORDER BY name ASC`,
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []MCPServerEntry
	for rows.Next() {
		var e MCPServerEntry
		var argsJSON, headersJSON string
		var enabledInt int
		if err := rows.Scan(&e.ID, &e.Name, &e.Transport, &e.URL, &e.Command, &argsJSON, &headersJSON, &enabledInt, &e.Notes, &e.CreatedAt, &e.UpdatedAt); err != nil {
			return nil, err
		}
		e.Enabled = enabledInt != 0
		_ = json.Unmarshal([]byte(argsJSON), &e.Args)
		_ = json.Unmarshal([]byte(headersJSON), &e.Headers)
		out = append(out, e)
	}
	return out, rows.Err()
}

// UpsertMCPServer creates or updates an MCP server entry.
func (s *Store) UpsertMCPServer(e MCPServerEntry) (*MCPServerEntry, error) {
	e.Name = strings.TrimSpace(e.Name)
	if e.Name == "" {
		return nil, fmt.Errorf("nome do servidor MCP é obrigatório")
	}
	if e.Transport == "" {
		e.Transport = "http"
	}
	if strings.TrimSpace(e.ID) == "" {
		e.ID = "mcp-" + strings.ReplaceAll(uuid.NewString(), "-", "")[:10]
	}
	argsRaw, _ := json.Marshal(e.Args)
	headersRaw, _ := json.Marshal(e.Headers)
	now := utcNow()
	enabledInt := 0
	if e.Enabled {
		enabledInt = 1
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	_, err := s.sql.Exec(
		`INSERT INTO toolhub_mcp_servers (id, name, transport, url, command, args_json, headers_json, enabled, notes, created_at, updated_at)
		 VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
		 ON CONFLICT(id) DO UPDATE SET
		   name = excluded.name,
		   transport = excluded.transport,
		   url = excluded.url,
		   command = excluded.command,
		   args_json = excluded.args_json,
		   headers_json = excluded.headers_json,
		   enabled = excluded.enabled,
		   notes = excluded.notes,
		   updated_at = excluded.updated_at`,
		e.ID, e.Name, e.Transport, e.URL, e.Command, string(argsRaw), string(headersRaw), enabledInt, e.Notes, now, now,
	)
	if err != nil {
		return nil, err
	}
	e.CreatedAt = now
	e.UpdatedAt = now
	return &e, nil
}

// DeleteMCPServer removes an MCP server entry by ID.
func (s *Store) DeleteMCPServer(id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	res, err := s.sql.Exec(`DELETE FROM toolhub_mcp_servers WHERE id = ?`, strings.TrimSpace(id))
	if err != nil {
		return err
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		return sql.ErrNoRows
	}
	return nil
}

// RecordAudit inserts an audit log row.
func (s *Store) RecordAudit(e AuditEntry) {
	if e.CreatedAt == "" {
		e.CreatedAt = utcNow()
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	_, _ = s.sql.Exec(
		`INSERT INTO toolhub_audit_logs (tool_name, manual_name, method, target_url, actor, source, status, http_status, duration_ms, approved_by, error_msg, created_at)
		 VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		e.ToolName, e.ManualName, e.Method, e.TargetURL, e.Actor, e.Source, e.Status, e.HTTPStatus, e.DurationMs, e.ApprovedBy, e.ErrorMsg, e.CreatedAt,
	)
}

// ListAudit returns the most recent audit entries (up to limit).
func (s *Store) ListAudit(limit int) ([]AuditEntry, error) {
	if limit <= 0 || limit > 500 {
		limit = 100
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	rows, err := s.sql.Query(
		`SELECT id, tool_name, manual_name, method, target_url, actor, source, status, http_status, duration_ms, approved_by, error_msg, created_at
		 FROM toolhub_audit_logs ORDER BY id DESC LIMIT ?`, limit,
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []AuditEntry
	for rows.Next() {
		var e AuditEntry
		if err := rows.Scan(&e.ID, &e.ToolName, &e.ManualName, &e.Method, &e.TargetURL, &e.Actor, &e.Source, &e.Status, &e.HTTPStatus, &e.DurationMs, &e.ApprovedBy, &e.ErrorMsg, &e.CreatedAt); err != nil {
			return nil, err
		}
		out = append(out, e)
	}
	return out, rows.Err()
}
