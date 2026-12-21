package app

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/henriquesakata/cerne/internal/domain"
	"github.com/henriquesakata/cerne/internal/store"
)

func precedentCard(t *testing.T, repo, id string, st domain.FeatureState, parent string, day int, spec string, comps ...string) {
	t.Helper()
	at := time.Date(2026, 10, day, 12, 0, 0, 0, time.UTC)
	if err := store.SaveFeature(repo, store.Feature{ID: id, Title: "Title " + id, State: st, Parent: parent, Components: comps, CreatedAt: at, UpdatedAt: at}); err != nil {
		t.Fatal(err)
	}
	if spec != "" {
		dir := filepath.Join(repo, "content", "features", id)
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, "spec.md"), []byte("# "+id+"\n\n## Problem\n\n"+spec+"\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

// F-0696 crit. 1: a shared cited path beats a shared component, a component
// beats the date; an epic, the card itself and a rejected card are out; three at most.
func TestPickPrecedents(t *testing.T) {
	repo := t.TempDir()
	precedentCard(t, repo, "F-0001", domain.StateDone, "", 1, "It edits `internal/app/context.go` here.", "cli")
	precedentCard(t, repo, "F-0002", domain.StateImplemented, "", 2, "", "cli", "app")
	precedentCard(t, repo, "F-0003", domain.StateDone, "", 9, "", "app")
	precedentCard(t, repo, "F-0004", domain.StateDone, "", 8, "", "docs")
	precedentCard(t, repo, "F-0005", domain.StateRejected, "", 10, "`internal/app/context.go`", "app")
	precedentCard(t, repo, "E-0006", domain.StateDone, "", 11, "`internal/app/context.go`", "app")
	precedentCard(t, repo, "F-0007", domain.StateDone, "E-0006", 3, "", "app")
	precedentCard(t, repo, "F-0008", domain.StateInDevelopment, "", 4, "", "app", "cli")
	precedentCard(t, repo, "F-0009", domain.StateDone, "", 5, "", "app", "cli")

	got := pickPrecedents(repo, "F-0009", []string{"internal/app/context.go"}, []string{"app", "cli"})
	var ids []string
	for _, p := range got {
		ids = append(ids, p.f.ID)
	}
	// F-0001 by path; then components in common (F-0002 has two); F-0003 and F-0007 have one, the newer first, capped at 3.
	if want := []string{"F-0001", "F-0002", "F-0003"}; !equalStrings(ids, want) {
		t.Fatalf("picked %v, want %v", ids, want)
	}
	if got[0].why != "internal/app/context.go" || got[1].why != "app, cli" {
		t.Errorf("why = %q, %q", got[0].why, got[1].why)
	}
}

func equalStrings(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}
