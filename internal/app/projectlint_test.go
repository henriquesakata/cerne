package app

import (
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/henriquesakata/cerne/internal/domain"
	"github.com/henriquesakata/cerne/internal/lint"
	"github.com/henriquesakata/cerne/internal/project"
	"github.com/henriquesakata/cerne/internal/store"
)

// F-0573 crit. 1 and 2: ProjectLint runs the undelivered rule from the log in
// the cache dir beside the clone, and UndeliveredNoteIDs lists the same notes.
func TestProjectLintRunsNoteUndelivered(t *testing.T) {
	repoDir, projDir, _ := newFeatureBackend(t)
	cache := filepath.Dir(repoDir)
	now := time.Date(2026, 12, 5, 12, 0, 0, 0, time.UTC)
	lintNow = func() time.Time { return now }
	t.Cleanup(func() { lintNow = time.Now })
	for _, id := range []string{"N-0001", "N-0002"} {
		if err := store.SaveNote(repoDir, store.Note{ID: id, Title: id, State: domain.NoteActive, CreatedAt: now.AddDate(0, 0, -90)}); err != nil {
			t.Fatal(err)
		}
	}
	var cfg project.Config
	count := func() (n int, detail string) {
		findings, err := ProjectLint(repoDir, projDir, cfg)
		if err != nil {
			t.Fatal(err)
		}
		for _, f := range findings {
			if f.Rule == lint.RuleNoteUndelivered {
				n++
				detail = f.Detail
			}
		}
		return
	}
	if n, detail := count(); n != 1 || strings.Contains(detail, "N-0001") || !strings.Contains(detail, "no delivery log") {
		t.Fatalf("no log: n = %d, detail = %q; want only the no-log line", n, detail)
	}
	RecordNoteDeliveries(cache, now.AddDate(0, 0, -60), DeliveryEdit, "a.go", "", []string{"N-0002"})
	RecordNoteDeliveries(cache, now.AddDate(0, 0, -5), DeliveryEdit, "a.go", "", []string{"N-0002"})
	n, detail := count()
	if n != 1 || !strings.Contains(detail, "N-0001") || strings.Contains(detail, "N-0002") {
		t.Fatalf("n = %d, detail = %q; want one finding naming only N-0001", n, detail)
	}
	notes, err := store.LoadAllNotes(repoDir)
	if err != nil {
		t.Fatal(err)
	}
	if ids := UndeliveredNoteIDs(cache, notes); len(ids) != 1 || ids[0] != "N-0001" {
		t.Fatalf("UndeliveredNoteIDs = %v", ids)
	}
}
