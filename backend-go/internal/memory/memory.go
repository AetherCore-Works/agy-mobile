package memory

import (
	"database/sql"
	"fmt"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
)

var ftsTokenCleaner = regexp.MustCompile(`[^\p{L}\p{N}_]+`)

// Note represents a lightweight persistent memory note stored in gateway.db (SQLite FTS5).
type Note struct {
	ID        string `json:"id"`
	Project   string `json:"project"`
	Title     string `json:"title"`
	Content   string `json:"content"`
	Tags      string `json:"tags"`
	Pinned    bool   `json:"pinned"`
	CreatedAt string `json:"created_at"`
	UpdatedAt string `json:"updated_at"`
}

// NoteInput describes fields accepted when saving a memory note.
type NoteInput struct {
	ID      string `json:"id"`
	Project string `json:"project"`
	Title   string `json:"title"`
	Content string `json:"content"`
	Tags    string `json:"tags"`
	Pinned  bool   `json:"pinned"`
}

// Store manages zero-setup SQLite FTS5 fallback memory notes.
type Store struct {
	mu  sync.Mutex
	sql *sql.DB
}

// NewStore wraps sqlDB and creates memory_notes + memory_notes_fts tables.
func NewStore(sqlDB *sql.DB) (*Store, error) {
	if sqlDB == nil {
		return nil, fmt.Errorf("memory store requires non-nil *sql.DB")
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

// EnsureSchema creates the fallback memory tables and FTS5 virtual table.
func (s *Store) EnsureSchema() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	stmts := []string{
		`CREATE TABLE IF NOT EXISTS memory_notes (
			id TEXT PRIMARY KEY,
			project TEXT NOT NULL DEFAULT 'default',
			title TEXT NOT NULL,
			content TEXT NOT NULL,
			tags TEXT NOT NULL DEFAULT '',
			pinned INTEGER NOT NULL DEFAULT 0,
			created_at TEXT NOT NULL,
			updated_at TEXT NOT NULL
		)`,
		`CREATE VIRTUAL TABLE IF NOT EXISTS memory_notes_fts USING fts5(
			note_id UNINDEXED,
			project,
			title,
			content,
			tags
		)`,
	}
	for _, stmt := range stmts {
		if _, err := s.sql.Exec(stmt); err != nil {
			return err
		}
	}
	return nil
}

// ShouldDefer returns true when an external or sidecar ai-memory is active on the host,
// ensuring zero overlap or conflicting context injection.
func ShouldDefer(externalAIMemoryActive bool) bool {
	return externalAIMemoryActive
}

// SaveNote inserts or updates a memory note and refreshes its FTS5 index row.
func (s *Store) SaveNote(in NoteInput) (*Note, error) {
	title := strings.TrimSpace(in.Title)
	content := strings.TrimSpace(in.Content)
	if title == "" || content == "" {
		return nil, fmt.Errorf("título e conteúdo da nota são obrigatórios")
	}
	project := strings.TrimSpace(in.Project)
	if project == "" {
		project = "default"
	}
	tags := strings.TrimSpace(in.Tags)
	id := strings.TrimSpace(in.ID)
	if id == "" {
		id = "mem-" + strings.ReplaceAll(uuid.NewString(), "-", "")[:10]
	}
	now := utcNow()
	pinnedInt := 0
	if in.Pinned {
		pinnedInt = 1
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	_, err := s.sql.Exec(
		`INSERT INTO memory_notes (id, project, title, content, tags, pinned, created_at, updated_at)
		 VALUES (?, ?, ?, ?, ?, ?, ?, ?)
		 ON CONFLICT(id) DO UPDATE SET
		   project = excluded.project,
		   title = excluded.title,
		   content = excluded.content,
		   tags = excluded.tags,
		   pinned = excluded.pinned,
		   updated_at = excluded.updated_at`,
		id, project, title, content, tags, pinnedInt, now, now,
	)
	if err != nil {
		return nil, err
	}

	_, _ = s.sql.Exec(`DELETE FROM memory_notes_fts WHERE note_id = ?`, id)
	_, _ = s.sql.Exec(
		`INSERT INTO memory_notes_fts (note_id, project, title, content, tags) VALUES (?, ?, ?, ?, ?)`,
		id, project, title, content, tags,
	)

	return &Note{
		ID:        id,
		Project:   project,
		Title:     title,
		Content:   content,
		Tags:      tags,
		Pinned:    in.Pinned,
		CreatedAt: now,
		UpdatedAt: now,
	}, nil
}

// SearchNotes queries notes using FTS5 prefix matching when query is non-empty,
// or lists recent/pinned notes otherwise.
func (s *Store) SearchNotes(query, project string, limit int) ([]Note, error) {
	if limit <= 0 || limit > 100 {
		limit = 20
	}
	q := strings.TrimSpace(query)
	proj := strings.TrimSpace(project)

	s.mu.Lock()
	defer s.mu.Unlock()

	if q != "" {
		if ftsQuery := buildFTSQuery(q); ftsQuery != "" {
			var rows *sql.Rows
			var err error
			if proj != "" {
				rows, err = s.sql.Query(
					`SELECT n.id, n.project, n.title, n.content, n.tags, n.pinned, n.created_at, n.updated_at
					 FROM memory_notes_fts f
					 JOIN memory_notes n ON n.id = f.note_id
					 WHERE memory_notes_fts MATCH ? AND n.project = ?
					 ORDER BY n.pinned DESC, bm25(memory_notes_fts), n.updated_at DESC
					 LIMIT ?`,
					ftsQuery, proj, limit,
				)
			} else {
				rows, err = s.sql.Query(
					`SELECT n.id, n.project, n.title, n.content, n.tags, n.pinned, n.created_at, n.updated_at
					 FROM memory_notes_fts f
					 JOIN memory_notes n ON n.id = f.note_id
					 WHERE memory_notes_fts MATCH ?
					 ORDER BY n.pinned DESC, bm25(memory_notes_fts), n.updated_at DESC
					 LIMIT ?`,
					ftsQuery, limit,
				)
			}
			if err == nil {
				defer rows.Close()
				if items, scanErr := scanNotes(rows); scanErr == nil {
					return items, nil
				}
			}
		}

		// LIKE fallback
		likePat := "%" + q + "%"
		rows, err := s.sql.Query(
			`SELECT id, project, title, content, tags, pinned, created_at, updated_at
			 FROM memory_notes
			 WHERE (title LIKE ? OR content LIKE ? OR tags LIKE ?) AND (? = '' OR project = ?)
			 ORDER BY pinned DESC, updated_at DESC LIMIT ?`,
			likePat, likePat, likePat, proj, proj, limit,
		)
		if err != nil {
			return nil, err
		}
		defer rows.Close()
		return scanNotes(rows)
	}

	rows, err := s.sql.Query(
		`SELECT id, project, title, content, tags, pinned, created_at, updated_at
		 FROM memory_notes
		 WHERE (? = '' OR project = ?)
		 ORDER BY pinned DESC, updated_at DESC LIMIT ?`,
		proj, proj, limit,
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	return scanNotes(rows)
}

func scanNotes(rows *sql.Rows) ([]Note, error) {
	var out []Note
	for rows.Next() {
		var n Note
		var pinnedInt int
		if err := rows.Scan(&n.ID, &n.Project, &n.Title, &n.Content, &n.Tags, &pinnedInt, &n.CreatedAt, &n.UpdatedAt); err != nil {
			return nil, err
		}
		n.Pinned = pinnedInt != 0
		out = append(out, n)
	}
	return out, rows.Err()
}

func buildFTSQuery(raw string) string {
	cleaned := ftsTokenCleaner.ReplaceAllString(raw, " ")
	fields := strings.Fields(cleaned)
	if len(fields) == 0 {
		return ""
	}
	parts := make([]string, 0, len(fields))
	for _, f := range fields {
		if len(f) > 0 {
			parts = append(parts, `"`+f+`"*`)
		}
	}
	return strings.Join(parts, " AND ")
}

// DeleteNote deletes a memory note and its FTS5 index entry.
func (s *Store) DeleteNote(id string) error {
	cleanID := strings.TrimSpace(id)
	s.mu.Lock()
	defer s.mu.Unlock()
	_, _ = s.sql.Exec(`DELETE FROM memory_notes_fts WHERE note_id = ?`, cleanID)
	res, err := s.sql.Exec(`DELETE FROM memory_notes WHERE id = ?`, cleanID)
	if err != nil {
		return err
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		return sql.ErrNoRows
	}
	return nil
}

// CountNotes returns the total number of stored fallback memory notes.
func (s *Store) CountNotes() int {
	if s == nil || s.sql == nil {
		return 0
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	var count int
	_ = s.sql.QueryRow(`SELECT COUNT(*) FROM memory_notes`).Scan(&count)
	return count
}

// BuildSystemContext builds a concise fallback memory block from pinned or recent notes.
func (s *Store) BuildSystemContext(project string, maxChars int) string {
	if s == nil {
		return ""
	}
	if maxChars <= 0 {
		maxChars = 1200
	}
	notes, err := s.SearchNotes("", project, 5)
	if err != nil || len(notes) == 0 {
		return ""
	}
	var b strings.Builder
	b.WriteString("[Memória Leve do Gateway (SQLite FTS5)]:\n")
	for _, n := range notes {
		line := fmt.Sprintf("- %s: %s\n", n.Title, strings.ReplaceAll(n.Content, "\n", " "))
		if b.Len()+len(line) > maxChars {
			break
		}
		b.WriteString(line)
	}
	return strings.TrimSpace(b.String())
}
