package cli

import (
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/henriquesakata/cerne/internal/domain"
	"github.com/henriquesakata/cerne/internal/gitback"
	"github.com/henriquesakata/cerne/internal/store"
)

// pushTeammateNote is a teammate on another machine: its own clone of origin,
// a note written and pushed. Nothing on this machine has seen it.
func pushTeammateNote(t *testing.T, origin, id, title string) {
	t.Helper()
	mate := filepath.Join(t.TempDir(), "mate")
	if err := gitback.Clone(origin, mate); err != nil {
		t.Fatalf("clone mate: %v", err)
	}
	now := time.Now().UTC()
	if err := store.SaveNote(mate, store.Note{ID: id, Title: title, State: domain.NoteActive, CreatedAt: now, UpdatedAt: now}); err != nil {
		t.Fatal(err)
	}
	if _, err := gitback.CommitAndPush(mate, "note "+id); err != nil {
		t.Fatalf("mate push: %v", err)
	}
}

// F-0575 crit. 5: a read command fetches the teammate's note into the clone,
// and the next search finds it — no pull, no local write.
func TestIndexCatchUpSearchFindsTeammateNote(t *testing.T) {
	projDir, origin, _ := setupProject(t)
	if out, err := execCerne(t, "search", "qualquer", "--dir", projDir); err != nil {
		t.Fatalf("search (builds the index): %v\n%s", err, out)
	}
	pushTeammateNote(t, origin, "N-0001", "Rotação da chave zebrafinch")
	gitback.ResetSyncMarks() // past the read refresh's 60 s window

	if out, err := execCerne(t, "status", "--dir", projDir); err != nil {
		t.Fatalf("status: %v\n%s", err, out)
	}
	out, err := execCerne(t, "search", "zebrafinch", "--dir", projDir)
	if err != nil {
		t.Fatalf("search: %v\n%s", err, out)
	}
	if !strings.Contains(out, "N-0001") {
		t.Fatalf("search after a read refresh misses the teammate's note:\n%s", out)
	}
}
