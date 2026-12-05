package memory

import (
	"database/sql"
	"path/filepath"
	"strings"
	"testing"

	_ "modernc.org/sqlite"
)

func openTestDB(t *testing.T) *sql.DB {
	t.Helper()
	db, err := sql.Open("sqlite", filepath.Join(t.TempDir(), "mem.db"))
	if err != nil {
		t.Fatalf("sql.Open: %v", err)
	}
	t.Cleanup(func() { _ = db.Close() })
	return db
}

func TestMemoryStoreFTSAndDeferRule(t *testing.T) {
	if !ShouldDefer(true) {
		t.Fatalf("expected ShouldDefer(true) == true when external ai-memory is active")
	}
	if ShouldDefer(false) {
		t.Fatalf("expected ShouldDefer(false) == false when no external ai-memory is active")
	}

	store, err := NewStore(openTestDB(t))
	if err != nil {
		t.Fatalf("NewStore: %v", err)
	}

	n1, err := store.SaveNote(NoteInput{
		Project: "gateway",
		Title:   "Regra de Build",
		Content: "Sempre rodar npm run build antes de go test -race",
		Tags:    "build,go,svelte",
		Pinned:  true,
	})
	if err != nil {
		t.Fatalf("SaveNote: %v", err)
	}
	_, err = store.SaveNote(NoteInput{
		Project: "gateway",
		Title:   "Outra Nota",
		Content: "Configuração de rede genérica",
		Tags:    "rede",
	})
	if err != nil {
		t.Fatalf("SaveNote 2: %v", err)
	}

	if got := store.CountNotes(); got != 2 {
		t.Fatalf("expected 2 notes, got %d", got)
	}

	hits, err := store.SearchNotes("svelte", "gateway", 10)
	if err != nil || len(hits) != 1 || hits[0].ID != n1.ID {
		t.Fatalf("expected FTS5 search hit for 'svelte', got %+v err=%v", hits, err)
	}

	ctxBlock := store.BuildSystemContext("gateway", 1000)
	if !strings.Contains(ctxBlock, "Regra de Build") {
		t.Fatalf("expected BuildSystemContext to contain pinned note, got %q", ctxBlock)
	}

	if err := store.DeleteNote(n1.ID); err != nil {
		t.Fatalf("DeleteNote: %v", err)
	}
	if got := store.CountNotes(); got != 1 {
		t.Fatalf("expected 1 note after delete, got %d", got)
	}
}
