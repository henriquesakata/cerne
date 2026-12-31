package app

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/henriquesakata/cerne/internal/domain"
	"github.com/henriquesakata/cerne/internal/materialize"
	"github.com/henriquesakata/cerne/internal/store"
)

// F-0805 crit. 10: a plan missing beside its card's spec was never written, so
// no pull brings it; with no copy of the card at all, the pull is the way.
func TestAPlanNeverWrittenAsksForNoPull(t *testing.T) {
	f := store.Feature{ID: "F-0001", Title: "Feature A", State: domain.StateApproved}
	projDir := t.TempDir()
	if got := PointAtCopies(projDir, f, EditDoc(f, "plan.md")); !strings.Contains(got, "cerne pull") {
		t.Errorf("no copy of the card, and no pull: %s", got)
	}
	spec := filepath.Join(projDir, filepath.FromSlash(materialize.ProjectedDocPath(f.ID, f.Title, "spec.md")))
	if err := os.MkdirAll(filepath.Dir(spec), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(spec, []byte("spec"), 0o644); err != nil {
		t.Fatal(err)
	}
	if got := PointAtCopies(projDir, f, EditDoc(f, "plan.md")); strings.Contains(got, "cerne pull") || !strings.Contains(got, "no such file? create it") {
		t.Errorf("a pull that brings nothing: %s", got)
	}
}
