package cli

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/henriquesakata/cerne/internal/app"
	"github.com/henriquesakata/cerne/internal/gitback"
	"github.com/henriquesakata/cerne/internal/store"
)

func notesFile(t *testing.T, body string) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), "notes.md")
	if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	return p
}

func commitFile(t *testing.T, projDir, name string) string {
	t.Helper()
	os.WriteFile(filepath.Join(projDir, name), []byte("package x\n"), 0o644)
	gitIn(t, projDir, "add", name)
	gitIn(t, projDir, "commit", "-q", "-m", "more "+name)
	return strings.TrimSpace(gitIn(t, projDir, "rev-parse", "HEAD"))
}

func recordPass(t *testing.T, projDir, notes string, extra ...string) string {
	t.Helper()
	out, err := execCerne(t, append([]string{"gauntlet", "pass", "F-0001", "--notes", notesFile(t, notes), "--dir", projDir}, extra...)...)
	if err != nil {
		t.Fatalf("pass: %v\n%s", err, out)
	}
	return out
}

func TestGauntletPassRecords(t *testing.T) { // F-0594 crit. 1, 2
	projDir, repoDir := gauntletFixture(t)
	head := strings.TrimSpace(gitIn(t, projDir, "rev-parse", "HEAD"))
	if out := recordPass(t, projDir, "primeira\n"); !strings.Contains(out, "cerne: pass 1 of F-0001 recorded at "+head[:7]) {
		t.Errorf("output: %s", out)
	}
	if out := recordPass(t, projDir, "segunda\n"); !strings.Contains(out, "pass 2 of F-0001") {
		t.Errorf("output: %s", out)
	}
	h, err := store.LoadGauntlet(repoDir, "F-0001")
	if err != nil || len(h.Passes) != 2 || h.Passes[0].Notes != "primeira\n" || h.Passes[1].Head != head {
		t.Fatalf("history %+v, %v", h, err)
	}
	next := commitFile(t, projDir, "n.go")
	if out := recordPass(t, projDir, "emendada\n", "--amend"); !strings.Contains(out, "pass 2 of F-0001 recorded at "+next[:7]) {
		t.Errorf("amend output: %s", out)
	}
	h, _ = store.LoadGauntlet(repoDir, "F-0001")
	if len(h.Passes) != 2 || h.Passes[1].Notes != "emendada\n" || h.Passes[1].Head != next || h.Passes[0].Notes != "primeira\n" {
		t.Errorf("after amend: %+v", h)
	}
}

func TestGauntletPassRefusals(t *testing.T) { // F-0594 crit. 2, 3
	projDir, repoDir := gauntletFixture(t)
	if out, err := execCerne(t, "gauntlet", "pass", "F-0001", "--notes", notesFile(t, "n"), "--amend", "--dir", projDir); !errors.Is(err, app.ErrNoPassToAmend) {
		t.Errorf("amend without pass: %v %s", err, out)
	}
	if out, err := execCerne(t, "gauntlet", "pass", "F-0999", "--notes", notesFile(t, "n"), "--dir", projDir); !errors.Is(err, store.ErrNotFound) {
		t.Errorf("unknown: %v %s", err, out)
	}
	if out, err := execCerne(t, "gauntlet", "pass", "F-0001", "--notes", notesFile(t, "  \n"), "--dir", projDir); !errors.Is(err, app.ErrPassNotesEmpty) {
		t.Errorf("empty: %v %s", err, out)
	}
	if out, err := execCerne(t, "gauntlet", "pass", "F-0001", "--notes", filepath.Join(t.TempDir(), "missing"), "--dir", projDir); err == nil || !strings.Contains(err.Error(), "reading --notes") {
		t.Errorf("missing file: %v %s", err, out)
	}
	f, _ := store.LoadFeature(repoDir, "F-0001")
	f.State = "done"
	store.SaveFeature(repoDir, f)
	if _, err := gitback.CommitAndPush(repoDir, "done"); err != nil {
		t.Fatal(err)
	}
	if out, err := execCerne(t, "gauntlet", "pass", "F-0001", "--notes", notesFile(t, "n"), "--dir", projDir); !errors.Is(err, app.ErrFeatureFrozen) {
		t.Errorf("done: %v %s", err, out)
	}
	if _, err := store.LoadGauntlet(repoDir, "F-0001"); !errors.Is(err, store.ErrNotFound) {
		t.Errorf("a refusal wrote: %v", err)
	}
}
