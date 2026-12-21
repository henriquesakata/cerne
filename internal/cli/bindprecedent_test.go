package cli

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/henriquesakata/cerne/internal/domain"
	"github.com/henriquesakata/cerne/internal/store"
)

// F-0696 crit. 3: the binding points print one line per precedent, with the
// id, the title and what it measured, and point at the package for the rest.
func TestBindIndexPrintsPrecedents(t *testing.T) {
	projDir := contextProject(t)
	repoDir := filepath.Join(os.Getenv("CERNE_CACHE_DIR"), "demo", "repo")
	at := time.Now().UTC()
	if err := store.SaveFeature(repoDir, store.Feature{ID: "F-0900", Title: "Conta anterior", State: domain.StateDone,
		Components: []string{"gitea"}, CreatedAt: at, UpdatedAt: at}); err != nil {
		t.Fatal(err)
	}
	commitBackend(t, repoDir)
	var b strings.Builder
	printTaskIndex(&b, projDir, repoDir, "F-0001", "", true)
	want := "Precedents (delivered cards like F-0001; the rest: cerne context F-0001):\n" +
		"  F-0900  Conta anterior — rework not measured · critic majors not measured · rounds lost not measured\n"
	if !strings.Contains(b.String(), want) {
		t.Fatalf("index:\n%s", b.String())
	}
	if !strings.HasSuffix(b.String(), "Task package: cerne context F-0001\n") {
		t.Errorf("the last line moved:\n%s", b.String())
	}
	// work start --ref reaches the same index
	out, err := execCerne(t, "work", "start", "look", "--ref", "F-0001", "--dir", projDir)
	if err != nil || !strings.Contains(out, "  F-0900  Conta anterior —") {
		t.Fatalf("work start: %v\n%s", err, out)
	}
}
