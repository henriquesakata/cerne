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

func artifactOut(t *testing.T, projDir string, extra ...string) (bundle, stderr string, err error) {
	t.Helper()
	dest := filepath.Join(t.TempDir(), "b.txt")
	_, stderr, err = execCerneSplit(t, append([]string{"gauntlet", "artifact", "F-0001", "--out", dest, "--dir", projDir}, extra...)...)
	b, _ := os.ReadFile(dest)
	return string(b), stderr, err
}

func TestGauntletArtifactHistory(t *testing.T) { // F-0594 crit. 4, 5, 7
	projDir, _ := gauntletFixture(t)
	h1 := strings.TrimSpace(gitIn(t, projDir, "rev-parse", "HEAD"))
	recordPass(t, projDir, "nota da um\n")
	if b, _, err := artifactOut(t, projDir); err != nil || strings.Contains(b, "=== DELTA") ||
		!strings.Contains(b, "## Histórico das passadas") || !strings.Contains(b, "### Passada 1 ("+h1[:7]+")") ||
		!strings.Contains(b, "Não reporte de novo um achado que já tem destino, salvo se o DELTA o reabrir.") {
		t.Errorf("one pass: err=%v\n%s", err, b)
	}
	h2 := commitFile(t, projDir, "a.go")
	recordPass(t, projDir, "nota da dois\n")
	commitFile(t, projDir, "b.go")
	b, stderr, err := artifactOut(t, projDir)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"nota da um", "### Passada 2 (" + h2[:7] + ")", "nota da dois", "=== DELTA: " + h1[:7] + "..HEAD (início) ===", "b.go", "=== DELTA: " + h1[:7] + "..HEAD (fim) ==="} {
		if !strings.Contains(b, want) {
			t.Errorf("missing %q:\n%s", want, b)
		}
	}
	if d := b[strings.Index(b, "=== DELTA"):strings.Index(b, "=== DIFF (início)")]; strings.Contains(d, "code.go") || !strings.Contains(d, "a.go") {
		t.Errorf("delta fence:\n%s", d)
	}
	if !strings.Contains(b[strings.Index(b, "=== DIFF (início)"):], "code.go") {
		t.Errorf("the diff fence lost the whole branch:\n%s", b)
	}
	if !strings.Contains(stderr, "warning: HEAD moved since pass 2 ("+h2[:7]+"); record the next pass with 'cerne gauntlet pass F-0001 --notes <file>' (or --amend) before handing the bundle to the critic") {
		t.Errorf("stderr: %s", stderr)
	}
	recordPass(t, projDir, "nota da tres\n")
	if _, stderr, _ := artifactOut(t, projDir); strings.Contains(stderr, "HEAD moved") {
		t.Errorf("warned with HEAD on the last pass: %s", stderr)
	}
}

func TestGauntletArtifactSince(t *testing.T) { // F-0594 crit. 6
	projDir, _ := gauntletFixture(t)
	commitFile(t, projDir, "a.go")
	b, _, err := artifactOut(t, projDir, "--since", "HEAD~1")
	if err != nil || !strings.Contains(b, "=== DELTA: HEAD~1..HEAD (início) ===") {
		t.Fatalf("since: %v\n%s", err, b)
	}
	if d := b[strings.Index(b, "=== DELTA"):strings.Index(b, "=== DIFF (início)")]; !strings.Contains(d, "a.go") || strings.Contains(d, "code.go") {
		t.Errorf("delta:\n%s", d)
	}
	dest := filepath.Join(t.TempDir(), "x.txt")
	if out, err := execCerne(t, "gauntlet", "artifact", "F-0001", "--since", "nope", "--out", dest, "--dir", projDir); err == nil || !strings.Contains(err.Error(), "base ref not found: nope") {
		t.Errorf("bad since: %v %s", err, out)
	}
	if out, err := execCerne(t, "gauntlet", "artifact", "F-0001", "--since", "HEAD~1", "--commits", "--out", dest, "--dir", projDir); err == nil || !strings.Contains(err.Error(), "--since does not combine with --commits") {
		t.Errorf("since+commits: %v %s", err, out)
	}
	if _, err := os.Stat(dest); err == nil {
		t.Error("a refusal wrote the bundle")
	}
}

func TestGauntletArtifactNotesWithHistory(t *testing.T) { // F-0594 crit. 8
	projDir, _ := gauntletFixture(t)
	recordPass(t, projDir, "n\n")
	dest := filepath.Join(t.TempDir(), "x.txt")
	out, err := execCerne(t, "gauntlet", "artifact", "F-0001", "--notes", notesFile(t, "x"), "--out", dest, "--dir", projDir)
	if err == nil || !strings.Contains(err.Error(), "notes are stored per pass: use 'cerne gauntlet pass F-0001 --notes <file>'") {
		t.Errorf("err=%v %s", err, out)
	}
	if _, err := os.Stat(dest); err == nil {
		t.Error("a refusal wrote the bundle")
	}
}

// F-0594 crit. 10: no pass recorded and no --since: the bundle is today's.
func TestGauntletArtifactUnchangedWithoutHistory(t *testing.T) {
	projDir, _ := gauntletFixture(t)
	b, stderr, err := artifactOut(t, projDir, "--notes", notesFile(t, "desvio"))
	if err != nil || strings.Contains(b, "DELTA") || strings.Contains(b, "Histórico") || !strings.Contains(b, "## Desvios declarados pelo builder\n\ndesvio") || strings.Contains(stderr, "HEAD moved") {
		t.Errorf("err=%v stderr=%s\n%s", err, stderr, b)
	}
}
