package cli

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/henriquesakata/cerne/internal/domain"
	"github.com/henriquesakata/cerne/internal/store"
)

// TestShowPrintsTheSpecDeltaOfAReturnedCard: a card sent back by a spec amend
// and Ready again shows the lines the spec changed since the previous
// delivery; a card never sent back shows no such section.
// F-0612 crit. 6
func TestShowPrintsTheSpecDeltaOfAReturnedCard(t *testing.T) {
	projDir, _, repoDir := setupProject(t)
	seedResultFeatures(t, repoDir, domain.StateImplemented, domain.StateImplemented)
	id, plain := "F-0001", "F-0002"
	t.Setenv("CERNE_ACTOR", "agent")

	file := filepath.Join(t.TempDir(), "spec.md")
	if err := os.WriteFile(file, []byte(realDoc(id, "Spec ajustada a pedido.")), 0o644); err != nil {
		t.Fatal(err)
	}
	if out, err := execCerne(t, "feature", "amend", id, "--doc", "spec", "--file", file, "--reason", "pedido do humano", "--base", currentBase(t, projDir, id, "spec"), "--dir", projDir); err != nil {
		t.Fatalf("amend: %v\n%s", err, out)
	}
	f, _ := store.LoadFeature(repoDir, id)
	if f.State != domain.StateInDevelopment {
		t.Fatalf("state = %s, want in_development", f.State)
	}
	f.State = domain.StateImplemented // the second complete
	if err := store.SaveFeature(repoDir, f); err != nil {
		t.Fatal(err)
	}
	commitBackend(t, repoDir)

	out, err := execCerne(t, "show", id, "--dir", projDir)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"spec changed since the previous delivery (rev 1)", "- Spec.", "+ Spec ajustada a pedido."} {
		if !strings.Contains(out, want) {
			t.Fatalf("show lacks %q:\n%s", want, out)
		}
	}
	if out, _ := execCerne(t, "show", plain, "--dir", projDir); strings.Contains(out, "since the previous delivery") {
		t.Fatalf("a card never sent back shows a delta:\n%s", out)
	}
}
