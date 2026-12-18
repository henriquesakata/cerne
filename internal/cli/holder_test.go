package cli

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/henriquesakata/cerne/internal/app"
	"github.com/henriquesakata/cerne/internal/domain"
	"github.com/henriquesakata/cerne/internal/gitback"
	"github.com/henriquesakata/cerne/internal/store"
)

// heldCard builds a project whose in-development card id is held by W-0001,
// bound to another session ("fedd3bd2-…") whose last signal is two days old.
// This session is "mine0000-…". It returns the project dir and backend clone.
func heldCard(t *testing.T, id string) (projDir, repoDir string) {
	t.Helper()
	projDir, _, repoDir = setupProject(t)
	t.Setenv("USER", "u")
	t.Setenv("CERNE_SESSION", "mine0000-aaaa")
	putFeature(t, repoDir, id, domain.StateInDevelopment)
	now := time.Now().UTC()
	w := store.Work{ID: "W-0001", Title: "Passada pelas transcrições", State: domain.WorkActive,
		Actor: "agent:m-9994a981", Refs: []string{id}, CreatedAt: now.Add(-48 * time.Hour), UpdatedAt: now}
	if err := store.SaveWork(repoDir, w); err != nil {
		t.Fatal(err)
	}
	if _, err := gitback.CommitAndPush(repoDir, "seed held card"); err != nil {
		t.Fatal(err)
	}
	cacheDir := filepath.Dir(repoDir)
	if err := app.BindSession(cacheDir, "fedd3bd2-0000", "W-0001"); err != nil {
		t.Fatal(err)
	}
	at := now.Add(-48 * time.Hour)
	if err := os.Chtimes(filepath.Join(cacheDir, "sessions", "fedd3bd2-0000"), at, at); err != nil {
		t.Fatal(err)
	}
	return projDir, repoDir
}

// F-0650 crit. 4: work start --ref on a card another session holds registers
// the work and warns on stderr who holds it, the last signal and to confirm.
func TestWorkStartRefWarnsWhenAnotherSessionHoldsTheCard(t *testing.T) {
	projDir, repoDir := heldCard(t, "F-0001")
	stdout, stderr, err := execCerneSplit(t, "work", "start", "Retomar o fechamento", "--ref", "F-0001", "--dir", projDir)
	if err != nil {
		t.Fatalf("work start: %v\n%s%s", err, stdout, stderr)
	}
	if _, err := store.LoadWork(repoDir, "W-0002"); err != nil {
		t.Fatalf("the work must be registered: %v", err)
	}
	for _, want := range []string{"F-0001", "W-0001", "session: fedd3bd2 signal 2d ago", "confirm with whoever holds it before going on"} {
		if !strings.Contains(stderr, want) {
			t.Fatalf("stderr missing %q:\n%s", want, stderr)
		}
	}
	if _, stderr, _ := execCerneSplit(t, "work", "start", "Outra coisa sem ref", "--dir", projDir); strings.Contains(stderr, "confirm with") {
		t.Fatalf("no ref, yet warned:\n%s", stderr)
	}
}
