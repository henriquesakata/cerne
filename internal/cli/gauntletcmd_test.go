package cli

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/henriquesakata/cerne/internal/app"
	"github.com/henriquesakata/cerne/internal/cost"
	"github.com/henriquesakata/cerne/internal/domain"
	"github.com/henriquesakata/cerne/internal/gauntlet"
	"github.com/henriquesakata/cerne/internal/project"
	"github.com/henriquesakata/cerne/internal/store"
)

func gitIn(t *testing.T, dir string, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "GIT_AUTHOR_NAME=t", "GIT_AUTHOR_EMAIL=t@t", "GIT_COMMITTER_NAME=t", "GIT_COMMITTER_EMAIL=t@t")
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, out)
	}
	return string(out)
}

// gauntletFixture: a project (pt-BR) with F-0001 carrying a spec and a plan in
// the backend clone, and its project dir as a git repo on a feature branch
// that adds code.go and ui/dist/a.js over main.
func gauntletFixture(t *testing.T) (projDir, repoDir string) {
	t.Helper()
	projDir, _, repoDir = setupProject(t)
	if out, err := execCerne(t, "feature", "new", "Alpha", "--context", "ctx", "--dir", projDir); err != nil {
		t.Fatalf("feature new: %v\n%s", err, out)
	}
	doc := filepath.Join(repoDir, "content", "features", "F-0001")
	if err := os.MkdirAll(doc, 0o755); err != nil {
		t.Fatal(err)
	}
	os.WriteFile(filepath.Join(doc, "spec.md"), []byte("## Problema\n\nprosa\n\n## Objetivo e critérios de aceitação\n\n1. QUANDO x O SISTEMA DEVE y.\n"), 0o644)
	os.WriteFile(filepath.Join(doc, "plan.md"), []byte("## Estratégia\n\nlivre\n\n## Contratos fixados pelo TL\n\n- contrato A\n"), 0o644)

	gitIn(t, projDir, "init", "-q", "-b", "main")
	gitIn(t, projDir, "commit", "-q", "--allow-empty", "-m", "base")
	gitIn(t, projDir, "checkout", "-q", "-b", "feature/x")
	os.WriteFile(filepath.Join(projDir, "code.go"), []byte("package x\n"), 0o644)
	os.MkdirAll(filepath.Join(projDir, "ui", "dist"), 0o755)
	os.WriteFile(filepath.Join(projDir, "ui", "dist", "a.js"), []byte("noise\n"), 0o644)
	gitIn(t, projDir, "add", "code.go", "ui")
	gitIn(t, projDir, "commit", "-q", "-m", "feat")
	return projDir, repoDir
}

func TestGauntletArtifactStdout(t *testing.T) {
	projDir, repoDir := gauntletFixture(t)
	head := gitIn(t, repoDir, "rev-parse", "HEAD")
	docsBefore := treeListing(t, filepath.Join(projDir, ".docs"))
	notes := filepath.Join(t.TempDir(), "notes.md")
	os.WriteFile(notes, []byte("desvio declarado"), 0o644)

	out, err := execCerne(t, "gauntlet", "artifact", "F-0001", "--notes", notes, "--dir", projDir)
	if err != nil {
		t.Fatalf("artifact: %v\n%s", err, out)
	}
	for _, want := range []string{"=== CRITÉRIOS (início) ===", "QUANDO x O SISTEMA DEVE y", "## Contratos fixados pelo TL",
		"## Desvios declarados pelo builder", "desvio declarado", "=== DIFF (início) ===", "code.go", "=== DIFF (fim) ==="} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %q:\n%s", want, out)
		}
	}
	if strings.Contains(out, "ui/dist") || strings.Contains(out, "prosa") {
		t.Errorf("noise in output:\n%s", out)
	}
	// critério 5: nothing written to the backend or .docs/.
	if got := gitIn(t, repoDir, "rev-parse", "HEAD"); got != head {
		t.Errorf("backend HEAD moved: %s -> %s", head, got)
	}
	if got := treeListing(t, filepath.Join(projDir, ".docs")); got != docsBefore {
		t.Errorf(".docs/ changed:\n%s\n--\n%s", docsBefore, got)
	}
}

func TestGauntletArtifactOut(t *testing.T) {
	projDir, _ := gauntletFixture(t)
	dest := filepath.Join(t.TempDir(), "artifact.txt")
	stdout, stderr, err := execCerneSplit(t, "gauntlet", "artifact", "F-0001", "--out", dest, "--exclude", "code.go", "--dir", projDir)
	if err != nil {
		t.Fatalf("artifact: %v\n%s", err, stderr)
	}
	if stdout != "" {
		t.Errorf("stdout should be empty with --out: %q", stdout)
	}
	data, _ := os.ReadFile(dest)
	if strings.Contains(string(data), "code.go") {
		t.Errorf("--exclude ignored:\n%s", data)
	}
	if strings.Contains(string(data), "ui/dist") {
		t.Errorf("--exclude must add to the defaults, ui/dist is back:\n%s", data)
	}
	for _, want := range []string{"cerne: gauntlet artifact for F-0001 → " + dest, " bytes; diff main..HEAD, excluded: ui/dist, docs.lock, code.go)"} {
		if !strings.Contains(stderr, want) {
			t.Errorf("stderr missing %q: %s", want, stderr)
		}
	}
}

// B-0143: --out into a folder that does not exist yet creates it, like judge-pack.
func TestGauntletArtifactOutCreatesFolder(t *testing.T) {
	projDir, _ := gauntletFixture(t)
	dest := filepath.Join(t.TempDir(), "rodada", "b.md")
	if _, stderr, err := execCerneSplit(t, "gauntlet", "artifact", "F-0001", "--out", dest, "--dir", projDir); err != nil {
		t.Fatalf("artifact: %v\n%s", err, stderr)
	}
	if data, err := os.ReadFile(dest); err != nil || len(data) == 0 {
		t.Fatalf("artifact not written to %s: %v", dest, err)
	}
}

func TestGauntletArtifactErrors(t *testing.T) {
	projDir, repoDir := gauntletFixture(t)
	if out, err := execCerne(t, "gauntlet", "artifact", "F-0999", "--dir", projDir); !errors.Is(err, store.ErrNotFound) {
		t.Errorf("unknown feature: err=%v out=%s", err, out)
	}
	if out, err := execCerne(t, "gauntlet", "artifact", "F-0001", "--base", "nope", "--dir", projDir); !errors.Is(err, gauntlet.ErrBadBase) {
		t.Errorf("bad base: err=%v out=%s", err, out)
	}
	// no criteria section: error, nothing written.
	spec := filepath.Join(repoDir, "content", "features", "F-0001", "spec.md")
	os.WriteFile(spec, []byte("## Problema\n\nx\n"), 0o644)
	dest := filepath.Join(t.TempDir(), "a.txt")
	if out, err := execCerne(t, "gauntlet", "artifact", "F-0001", "--out", dest, "--dir", projDir); !errors.Is(err, gauntlet.ErrNoCriteria) || !strings.Contains(err.Error(), "F-0001") {
		t.Errorf("no criteria: err=%v out=%s", err, out)
	}
	if _, err := os.Stat(dest); err == nil {
		t.Error("--out written despite the error")
	}
	// no base: a repo with neither main nor origin.
	gitIn(t, projDir, "branch", "-m", "main", "trunk")
	if out, err := execCerne(t, "gauntlet", "artifact", "F-0001", "--dir", projDir); !errors.Is(err, gauntlet.ErrNoBase) {
		t.Errorf("no base: err=%v out=%s", err, out)
	}
}

func TestGauntletArtifactNotGit(t *testing.T) {
	projDir, _, _ := setupProject(t)
	if out, err := execCerne(t, "feature", "new", "Alpha", "--context", "ctx", "--dir", projDir); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	if out, err := execCerne(t, "gauntlet", "artifact", "F-0001", "--dir", projDir); !errors.Is(err, gauntlet.ErrNotGitRepo) {
		t.Errorf("err=%v out=%s", err, out)
	}
}

func treeListing(t *testing.T, root string) string {
	t.Helper()
	var names []string
	_ = filepath.WalkDir(root, func(p string, _ os.DirEntry, err error) error {
		if err == nil {
			names = append(names, p)
		}
		return nil
	})
	return strings.Join(names, "\n")
}

const recordResultPT = "# R\n\n## Resultado\n\nok\n\n## Aceitação\n\ncritério 1 → teste X.\n\n## O que mudou\n\nx\n\n## Débitos e follow-ups\n\nnenhum\n\n## Aprendizados e desvios\n\nnenhum\n\n## Gauntlet\n\nBarra: o carimbo `## Custo` da F-0309 (`internal/cost/stamp.go`)\n"

// materialize puts a result.md in F-0001's .docs slot, as `cerne pull` does for an active feature.
func materializeResult(t *testing.T, projDir, body string) string {
	t.Helper()
	slot := filepath.Join(projDir, ".docs", "current", "features", "F-0001-alpha")
	if err := os.MkdirAll(slot, 0o755); err != nil {
		t.Fatal(err)
	}
	p := filepath.Join(slot, "result.md")
	if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	return p
}

func writeVerdict(t *testing.T, body string) string {
	p := filepath.Join(t.TempDir(), "judge.txt")
	os.WriteFile(p, []byte(body), 0o644)
	return p
}

func TestGauntletRecordRound(t *testing.T) { // F-0649 crit. 5 (pins the existing "recorded round N" output)
	projDir, _ := gauntletFixture(t)
	res := materializeResult(t, projDir, recordResultPT)
	v := writeVerdict(t, "Análise.\n\n\"B grava sem prosa.\"\n\nVEREDITO: B\n")
	out, err := execCerne(t, "gauntlet", "record", "--no-push", "F-0001", "--verdict", v, "--ours", "A", "--dir", projDir)
	if err != nil {
		t.Fatalf("record: %v\n%s", err, out)
	}
	if want := "cerne: recorded round 1 — derrota in F-0001 result; run 'cerne push' to send it"; !strings.Contains(out, want) {
		t.Errorf("stdout %q lacks %q", out, want)
	}
	b, _ := os.ReadFile(res)
	if !strings.Contains(string(b), "internal/cost/stamp.go`)\nRodada 1 — derrota: \"B grava sem prosa.\"\n") {
		t.Errorf("result:\n%s", b)
	}
	// second round numbers on; critic line appended
	if _, err := execCerne(t, "gauntlet", "record", "--no-push", "F-0001", "--verdict", v, "--ours", "B", "--quote", "citação", "--dir", projDir); err != nil {
		t.Fatal(err)
	}
	out, err = execCerne(t, "gauntlet", "record", "--no-push", "F-0001", "--critic", "1 achado — corrigido", "--dir", projDir)
	if err != nil || !strings.Contains(out, "cerne: recorded critic findings in F-0001 result; run 'cerne push' to send it") {
		t.Fatalf("critic: %v\n%s", err, out)
	}
	b, _ = os.ReadFile(res)
	if !strings.Contains(string(b), "Rodada 2 — vitória: \"citação\"\nAchados do crítico: 1 achado — corrigido\n") {
		t.Errorf("result:\n%s", b)
	}
}

// T-, E- and B- are feature-shaped: the id passes the shape check and fails
// later, for the real reason (nothing materialized), not as "not a feature id".
func TestGauntletRecordFeatureShapedIDs(t *testing.T) {
	projDir, _ := gauntletFixture(t)
	for _, id := range []string{"T-0006", "E-0001", "B-0001"} {
		out, err := execCerne(t, "gauntlet", "record", "--no-push", id, "--critic", "x", "--dir", projDir)
		if !errors.Is(err, errGauntletNotMaterialized) {
			t.Errorf("%s: err=%v out=%s, want errGauntletNotMaterialized", id, err, out)
		}
	}
}

func TestGauntletRecordRefusals(t *testing.T) {
	projDir, _ := gauntletFixture(t)
	res := materializeResult(t, projDir, recordResultPT)
	good := writeVerdict(t, "Frase.\nVEREDITO: A\n")
	bad := writeVerdict(t, "Frase sem veredito.\n")
	for name, c := range map[string]struct {
		args []string
		want error
	}{
		"no mode":          {[]string{"F-0001"}, errGauntletRecordMode},
		"both modes":       {[]string{"F-0001", "--verdict", good, "--ours", "A", "--critic", "x"}, errGauntletRecordMode},
		"verdict, no ours": {[]string{"F-0001", "--verdict", good}, errGauntletRecordMode},
		"no verdict line":  {[]string{"F-0001", "--verdict", bad, "--ours", "A"}, gauntlet.ErrNoVerdict},
		"bad ours":         {[]string{"F-0001", "--verdict", good, "--ours", "Z"}, gauntlet.ErrBadOurs},
		"not materialized": {[]string{"F-0002", "--verdict", good, "--ours", "A"}, errGauntletNotMaterialized},
	} {
		out, err := execCerne(t, append([]string{"gauntlet", "record", "--no-push"}, append(c.args, "--dir", projDir)...)...)
		if !errors.Is(err, c.want) {
			t.Errorf("%s: err=%v out=%s", name, err, out)
		}
	}
	if b, _ := os.ReadFile(res); string(b) != recordResultPT {
		t.Errorf("a refusal wrote:\n%s", b)
	}
}

// The line the command wrote passes the complete gate (criterion 5), and the
// backend is untouched until `cerne push`.
func TestGauntletRecordPassesTheCompleteGate(t *testing.T) {
	projDir, repoDir := gauntletFixture(t)
	res := materializeResult(t, projDir, recordResultPT)
	head := gitIn(t, repoDir, "rev-parse", "HEAD")
	v := writeVerdict(t, "Frase.\n\"B vence.\"\nVEREDITO: A\n")
	if out, err := execCerne(t, "gauntlet", "record", "--no-push", "F-0001", "--verdict", v, "--ours", "A", "--dir", projDir); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	if gitIn(t, repoDir, "rev-parse", "HEAD") != head {
		t.Error("backend moved")
	}
	f, err := store.LoadFeature(repoDir, "F-0001")
	if err != nil {
		t.Fatal(err)
	}
	body, _ := os.ReadFile(res)
	os.WriteFile(filepath.Join(repoDir, "content", "features", "F-0001", "result.md"), body, 0o644)
	if err := errors.Join(app.CheckResultRecord(repoDir, f, project.GatesConfig{}), app.CheckPaidCited(repoDir, f)); err != nil {
		t.Errorf("gate refused the recorded result: %v", err)
	}
}

func TestGauntletRecordRejectsMalformedID(t *testing.T) {
	projDir, _ := gauntletFixture(t)
	materializeResult(t, projDir, recordResultPT)
	good := writeVerdict(t, "Frase.\nVEREDITO: A\n")
	for _, id := range []string{"F-*", "F-0001-*", "../F-0001", "F-1/x", "f-0001"} {
		_, err := execCerne(t, "gauntlet", "record", "--no-push", id, "--verdict", good, "--ours", "A", "--dir", projDir)
		if !errors.Is(err, errGauntletBadID) {
			t.Errorf("%q: err=%v", id, err)
		}
	}
}

// English project: the lines are English and the gate reads them (criterion 5).
func TestGauntletRecordEnglishPassesTheCompleteGate(t *testing.T) {
	projDir, repoDir := gauntletFixture(t)
	p, err := store.LoadProject(repoDir)
	if err != nil {
		t.Fatal(err)
	}
	p.DocsLanguage = "en"
	if err := store.SaveProject(repoDir, p); err != nil {
		t.Fatal(err)
	}
	spec := "## Problem\n\nx\n\n## Goal and acceptance criteria\n\n1. WHEN x THE SYSTEM SHALL y.\n"
	os.WriteFile(filepath.Join(repoDir, "content", "features", "F-0001", "spec.md"), []byte(spec), 0o644)
	res := materializeResult(t, projDir, "# R\n\n## Result\n\nok\n\n## Acceptance\n\ncriterion 1 → test X.\n\n## What changed\n\nx\n\n## Debts and follow-ups\n\nnone\n\n## Learnings and deviations\n\nnone\n\n## Gauntlet\n\nBar: the cost stamp (`internal/cost/stamp.go`)\n")
	lose := writeVerdict(t, "Fine.\n\"B wins.\"\nVERDICT: B\n")
	win := writeVerdict(t, "Fine.\n\"A wins.\"\nVERDICT: A\n")
	for _, v := range []string{lose, win} {
		if out, err := execCerne(t, "gauntlet", "record", "--no-push", "F-0001", "--verdict", v, "--ours", "A", "--dir", projDir); err != nil {
			t.Fatalf("%v\n%s", err, out)
		}
	}
	body, _ := os.ReadFile(res)
	if !strings.Contains(string(body), "Round 1 — loss: \"B wins.\"\nRound 2 — win: \"A wins.\"\n") {
		t.Fatalf("result:\n%s", body)
	}
	f, _ := store.LoadFeature(repoDir, "F-0001")
	os.WriteFile(filepath.Join(repoDir, "content", "features", "F-0001", "result.md"), body, 0o644)
	if err := errors.Join(app.CheckResultRecord(repoDir, f, project.GatesConfig{}), app.CheckPaidCited(repoDir, f)); err != nil {
		t.Errorf("gate refused the English result: %v", err)
	}
}

func TestGauntletArtifactEvidence(t *testing.T) {
	projDir, _ := gauntletFixture(t)
	tmp := t.TempDir()
	ev := filepath.Join(tmp, "runtime.txt")
	os.WriteFile(ev, []byte("saida real\n"), 0o644)
	dest := filepath.Join(tmp, "a.txt")
	_, stderr, err := execCerneSplit(t, "gauntlet", "artifact", "F-0001", "--evidence", ev, "--out", dest, "--dir", projDir)
	if err != nil {
		t.Fatalf("artifact: %v\n%s", err, stderr)
	}
	data, _ := os.ReadFile(dest)
	for _, want := range []string{"=== EVIDÊNCIA: runtime.txt (início) ===", "saida real", "=== EVIDÊNCIA: runtime.txt (fim) ==="} {
		if !strings.Contains(string(data), want) {
			t.Errorf("bundle missing %q", want)
		}
	}
	if !strings.Contains(stderr, "evidence: runtime.txt 11 bytes") {
		t.Errorf("stderr lacks the evidence size: %s", stderr)
	}
}

// critério 2: a missing evidence file refuses, names the file, writes nothing.
func TestGauntletArtifactEvidenceMissing(t *testing.T) {
	projDir, _ := gauntletFixture(t)
	dest := filepath.Join(t.TempDir(), "a.txt")
	missing := filepath.Join(t.TempDir(), "ghost.txt")
	out, err := execCerne(t, "gauntlet", "artifact", "F-0001", "--evidence", missing, "--out", dest, "--dir", projDir)
	if !errors.Is(err, os.ErrNotExist) || !strings.Contains(err.Error(), missing) {
		t.Errorf("err=%v out=%s", err, out)
	}
	if _, err := os.Stat(dest); err == nil {
		t.Error("--out written despite the missing evidence")
	}
}

func TestGauntletArtifactCommits(t *testing.T) {
	projDir, _ := gauntletFixture(t)
	gitIn(t, projDir, "checkout", "-q", "main")
	os.WriteFile(filepath.Join(projDir, "m1.go"), []byte("package m\n"), 0o644)
	gitIn(t, projDir, "add", "m1.go")
	gitIn(t, projDir, "commit", "-q", "-m", "feat: m1 (F-0001)")
	os.WriteFile(filepath.Join(projDir, "m2.go"), []byte("package m\n"), 0o644)
	gitIn(t, projDir, "add", "m2.go")
	gitIn(t, projDir, "commit", "-q", "-m", "feat: m2 F-00010")
	gitIn(t, projDir, "checkout", "-q", "feature/x")
	ev := filepath.Join(t.TempDir(), "run.txt")
	os.WriteFile(ev, []byte("ok"), 0o644)
	dest := filepath.Join(t.TempDir(), "a.txt")

	_, stderr, err := execCerneSplit(t, "gauntlet", "artifact", "F-0001", "--commits", "--evidence", ev, "--out", dest, "--dir", projDir)
	if err != nil {
		t.Fatalf("artifact: %v\n%s", err, stderr)
	}
	data, _ := os.ReadFile(dest)
	if !strings.Contains(string(data), "m1.go") || strings.Contains(string(data), "m2.go") || strings.Contains(string(data), "code.go") {
		t.Errorf("wrong diff for --commits:\n%s", data)
	}
	lines := strings.Split(strings.TrimSpace(stderr), "\n")
	if len(lines) != 2 || !strings.HasSuffix(lines[0], " feat: m1 (F-0001)") || len(strings.Fields(lines[0])[0]) < 7 {
		t.Fatalf("stderr = %q", stderr)
	}
	if !strings.Contains(lines[1], "(") || !strings.Contains(lines[1], "; 1 commits citing F-0001 on main, excluded: ui/dist, docs.lock; evidence: run.txt 2 bytes)") {
		t.Errorf("final line: %s", lines[1])
	}

	// no commit cites it: refuses, writes nothing.
	dest2 := filepath.Join(t.TempDir(), "b.txt")
	out, err := execCerne(t, "gauntlet", "artifact", "F-0001", "--commits", "--base", "HEAD", "--out", dest2, "--dir", projDir)
	if !errors.Is(err, gauntlet.ErrNoFeatureCommits) {
		t.Errorf("err=%v out=%s", err, out)
	}
	if _, err := os.Stat(dest2); err == nil {
		t.Error("--out written despite no commits")
	}
}

func TestGauntletArtifactEmptyDiffWarns(t *testing.T) {
	projDir, _ := gauntletFixture(t)
	gitIn(t, projDir, "checkout", "-q", "main")
	_, stderr, err := execCerneSplit(t, "gauntlet", "artifact", "F-0001", "--dir", projDir)
	if err != nil {
		t.Fatal(err)
	}
	want := "warning: empty diff against main; for a feature already merged pass --commits, and add runtime output with --evidence"
	if !strings.Contains(stderr, want) {
		t.Errorf("stderr = %q", stderr)
	}
	// a non-empty diff stays silent: the delivery cites its id (F-0592).
	gitIn(t, projDir, "checkout", "-q", "feature/x")
	gitIn(t, projDir, "commit", "-q", "--allow-empty", "-m", "feat: alpha (F-0001)")
	if _, stderr, _ := execCerneSplit(t, "gauntlet", "artifact", "F-0001", "--dir", projDir); strings.Contains(stderr, "warning") {
		t.Errorf("unexpected warning: %q", stderr)
	}
}

// two evidence files with one basename would share a fence name: refused, naming both.
func TestGauntletArtifactEvidenceDuplicateName(t *testing.T) {
	projDir, _ := gauntletFixture(t)
	tmp := t.TempDir()
	a, b := filepath.Join(tmp, "x", "run.txt"), filepath.Join(tmp, "y", "run.txt")
	for _, p := range []string{a, b} {
		os.MkdirAll(filepath.Dir(p), 0o755)
		os.WriteFile(p, []byte("o"), 0o644)
	}
	dest := filepath.Join(tmp, "a.txt")
	out, err := execCerne(t, "gauntlet", "artifact", "F-0001", "--evidence", a, "--evidence", b, "--out", dest, "--dir", projDir)
	if err == nil || !strings.Contains(err.Error(), a) || !strings.Contains(err.Error(), b) {
		t.Errorf("err=%v out=%s", err, out)
	}
	if _, err := os.Stat(dest); err == nil {
		t.Error("--out written despite the duplicate")
	}
}

func TestGauntletArtifactCommitsSkippedOnStderr(t *testing.T) {
	projDir, _ := gauntletFixture(t)
	gitIn(t, projDir, "checkout", "-q", "main")
	for _, c := range [][2]string{{"a.go", "feat: a (F-0001)"}, {"b.go", "fix: b (F-0002)"}} {
		os.WriteFile(filepath.Join(projDir, c[0]), []byte("package m\n"), 0o644)
		gitIn(t, projDir, "add", c[0])
		gitIn(t, projDir, "commit", "-q", "-m", c[1], "-m", "also F-0001")
	}
	gitIn(t, projDir, "checkout", "-q", "feature/x")
	dest := filepath.Join(t.TempDir(), "a.txt")
	_, stderr, err := execCerneSplit(t, "gauntlet", "artifact", "F-0001", "--commits", "--out", dest, "--dir", projDir)
	if err != nil {
		t.Fatalf("artifact: %v\n%s", err, stderr)
	}
	lines := strings.Split(strings.TrimSpace(stderr), "\n")
	if len(lines) != 3 || !strings.HasSuffix(lines[0], " feat: a (F-0001)") ||
		!strings.HasPrefix(lines[1], "skipped ") || !strings.HasSuffix(lines[1], " fix: b (F-0002) (subject cites F-0002)") ||
		!strings.Contains(lines[2], "1 commits citing F-0001 on main") {
		t.Fatalf("stderr = %q", stderr)
	}
	if data, _ := os.ReadFile(dest); strings.Contains(string(data), "b.go") {
		t.Errorf("skipped commit in the bundle")
	}
}

// provedFix is a fix in the form the critic command accepts.
const provedFix = "cenario; conserto | proof: a.go:1"

// criticFixture: a pt-BR project with F-0001 (its result in .docs/) and
// F-0002 (in the backend only).
func criticFixture(t *testing.T) (projDir, origin, repoDir, res string) {
	t.Helper()
	projDir, origin, repoDir = setupProject(t)
	for _, title := range []string{"Alpha", "Beta"} {
		if out, err := execCerne(t, "feature", "new", title, "--context", "ctx", "--dir", projDir); err != nil {
			t.Fatalf("feature new: %v\n%s", err, out)
		}
	}
	return projDir, origin, repoDir, materializeResult(t, projDir, recordResultPT)
}

func criticEvents(t *testing.T, dir string) []domain.Event {
	t.Helper()
	evs, err := store.ReadEvents(dir)
	if err != nil {
		t.Fatal(err)
	}
	var out []domain.Event
	for _, ev := range evs {
		if ev.Type == "gauntlet.critic_pass" {
			out = append(out, ev)
		}
	}
	return out
}

func TestGauntletCriticRecordsThePass(t *testing.T) { // F-0593 crit. 1, 9
	projDir, origin, repoDir := setupProject(t)
	if out, err := execCerne(t, "feature", "new", "Alpha", "--context", "ctx", "--dir", projDir); err != nil {
		t.Fatalf("feature new: %v\n%s", err, out)
	}
	// A result pulled from the backend, as an active feature has it, so the
	// line can ride the next push.
	writeBackendDoc(t, repoDir, "content/features/F-0001/result.md", "---\ncerne_id: F-0001\n---\n\n"+recordResultPT)
	gitIn(t, repoDir, "add", "-A")
	gitIn(t, repoDir, "commit", "-q", "-m", "seed result")
	gitIn(t, repoDir, "push", "-q", "origin", "HEAD")
	if out, err := execCerne(t, "pull", "--dir", projDir); err != nil {
		t.Fatalf("pull: %v\n%s", err, out)
	}
	res, err := gauntletResultSlot(projDir, "F-0001")
	if err != nil {
		t.Fatal(err)
	}
	out, err := execCerne(t, "gauntlet", "critic", "F-0001", "--pass", "1", "--majors", "2", "--fixed", provedFix, "--refuted", "x.go:3", "--minors", "0", "--dir", projDir)
	if err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	if want := "cerne: critic pass 1 of F-0001 recorded in the backend (2 majors in 1 pass); critic line rewritten in the result and sent it\n"; !strings.Contains(out, want) {
		t.Errorf("stdout %q lacks %q", out, want)
	}
	line := "Achados do crítico: 2 graves em 1 passada (r1 2) — corrigidos 1 (r1: " + provedFix + "); refutados 1 (r1: x.go:3); aceitos como limite 0; menores: 0 em 1 passada (r1 0) — corrigidos 0; refutados 0; aceitos como limite 0"
	if b, _ := os.ReadFile(res); !strings.Contains(string(b), "internal/cost/stamp.go`)\n"+line+"\n") {
		t.Errorf("result:\n%s", b)
	}
	// Synced at once: a fresh clone of the origin has the event.
	fresh := filepath.Join(t.TempDir(), "fresh")
	gitIn(t, t.TempDir(), "clone", "-q", origin, fresh)
	if evs := criticEvents(t, fresh); len(evs) != 1 || evs[0].EntityID != "F-0001" || evs[0].Payload["majors"] != "2" {
		t.Errorf("origin events: %+v", evs)
	}
	// The line was sent with the pass: the event's commit did not get in its way.
	if b, _ := os.ReadFile(filepath.Join(repoDir, "content", "features", "F-0001", "result.md")); !strings.Contains(string(b), line) {
		t.Errorf("backend result after push:\n%s", b)
	}
}

func TestGauntletCriticReplacesAPass(t *testing.T) { // F-0593 crit. 4
	projDir, _, _, res := criticFixture(t)
	for _, args := range [][]string{
		{"--pass", "3", "--majors", "1", "--fixed", "old; f | proof: a.go:1", "--minors", "0"},
		{"--pass", "1", "--majors", "0", "--minors", "0"},
	} {
		if out, err := execCerne(t, append([]string{"gauntlet", "critic", "F-0001", "--no-push", "--dir", projDir}, args...)...); err != nil || strings.Contains(out, "replaced") {
			t.Fatalf("%v: %v\n%s", args, err, out)
		}
	}
	out, err := execCerne(t, "gauntlet", "critic", "F-0001", "--pass", "3", "--majors", "2", "--fixed", "new; f | proof: a.go:1", "--limit", "teto", "--minors", "0", "--no-push", "--dir", projDir)
	if err != nil || !strings.Contains(out, "replaced pass 3") || !strings.Contains(out, "(2 majors in 2 passes)") {
		t.Fatalf("%v\n%s", err, out)
	}
	b, _ := os.ReadFile(res)
	if want := "Achados do crítico: 2 graves em 2 passadas (r1 0, r3 2) — corrigidos 1 (r3: new; f | proof: a.go:1); refutados 0; aceitos como limite 1 (r3: teto); menores: 0 em 2 passadas (r1 0, r3 0) — corrigidos 0; refutados 0; aceitos como limite 0\n"; !strings.Contains(string(b), want) || strings.Contains(string(b), "old") || strings.Count(string(b), "Achados do crítico") != 1 {
		t.Errorf("result:\n%s", b)
	}
}

func TestGauntletCriticRewritesWithoutPass(t *testing.T) { // F-0593 crit. 6
	projDir, _, repoDir, res := criticFixture(t)
	out, err := execCerne(t, "gauntlet", "critic", "F-0001", "--no-push", "--dir", projDir)
	if !errors.Is(err, errGauntletNoCriticPass) || !strings.Contains(err.Error(), "no critic pass recorded for F-0001") {
		t.Fatalf("no pass: %v\n%s", err, out)
	}
	if b, _ := os.ReadFile(res); string(b) != recordResultPT {
		t.Errorf("the refusal wrote:\n%s", b)
	}
	if out, err := execCerne(t, "gauntlet", "critic", "F-0001", "--pass", "2", "--majors", "1", "--fixed", provedFix, "--minors", "0", "--no-push", "--dir", projDir); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	os.WriteFile(res, []byte(recordResultPT), 0o644) // the line lost in .docs/
	before := len(criticEvents(t, repoDir))
	out, err = execCerne(t, "gauntlet", "critic", "F-0001", "--no-push", "--dir", projDir)
	if err != nil || strings.Contains(out, "recorded in the backend") {
		t.Fatalf("%v\n%s", err, out)
	}
	if b, _ := os.ReadFile(res); !strings.Contains(string(b), "Achados do crítico: 1 grave em 1 passada (r2 1) — corrigidos 1 (r2: "+provedFix+"); refutados 0; aceitos como limite 0; menores: 0 em 1 passada (r2 0) — corrigidos 0; refutados 0; aceitos como limite 0\n") {
		t.Errorf("result:\n%s", b)
	}
	if after := len(criticEvents(t, repoDir)); after != before {
		t.Errorf("events %d → %d: a rewrite recorded a pass", before, after)
	}
}

func TestGauntletCriticRefusals(t *testing.T) { // F-0593 crit. 2, 7
	projDir, _, repoDir, res := criticFixture(t)
	for name, c := range map[string]struct {
		args []string
		want error
		msg  string
	}{
		"sum":              {[]string{"F-0001", "--pass", "4", "--majors", "2", "--fixed", provedFix, "--minors", "0"}, gauntlet.ErrCriticSum, "pass 4: --majors 2 but 1 dispositions (--fixed, --refuted, --limit); every major needs exactly one"},
		"not materialized": {[]string{"F-0002", "--pass", "1", "--majors", "1", "--fixed", provedFix, "--minors", "0"}, errGauntletNotMaterialized, ""},
		"no pass":          {[]string{"F-0001", "--fixed", "a"}, errGauntletCriticFlags, ""},
		"bad id":           {[]string{"F-1/x", "--pass", "1", "--majors", "0", "--minors", "0"}, errGauntletBadID, ""},
		"blank text":       {[]string{"F-0001", "--pass", "1", "--majors", "1", "--fixed", " ", "--minors", "0"}, gauntlet.ErrCriticBlank, `pass 1: --fixed " "`},
		"negative majors":  {[]string{"F-0001", "--pass", "1", "--majors=-1", "--minors", "0"}, gauntlet.ErrCriticMajors, "pass 1: --majors -1"},
	} {
		out, err := execCerne(t, append([]string{"gauntlet", "critic"}, append(c.args, "--no-push", "--dir", projDir)...)...)
		if !errors.Is(err, c.want) || !strings.Contains(fmt.Sprint(err), c.msg) {
			t.Errorf("%s: err=%v out=%s", name, err, out)
		}
	}
	if _, err := execCerne(t, "gauntlet", "critic", "F-0001", "--pass", "1", "--no-push", "--dir", projDir); err == nil || !strings.Contains(err.Error(), "majors") {
		t.Errorf("--pass without --majors: %v", err)
	}
	if evs := criticEvents(t, repoDir); len(evs) != 0 {
		t.Errorf("a refusal recorded %+v", evs)
	}
	if b, _ := os.ReadFile(res); string(b) != recordResultPT {
		t.Errorf("a refusal wrote:\n%s", b)
	}
}

const judgeSpecPT = "## Problema\n\nprosa\n\n## Verificação\n\nBarra: referência nomeada — acesso\nMétodo: m\nSaída: s\nPergunta ao juiz: qual dos dois é mais claro?\n"

// judgeFixture is a project whose F-0001 has a spec with a bar and a judge
// question and a materialized result, as an active feature has them.
func judgeFixture(t *testing.T, spec string) (projDir, origin, repoDir, res string) {
	t.Helper()
	projDir, origin, repoDir = setupProject(t)
	if out, err := execCerne(t, "feature", "new", "Alpha", "--context", "ctx", "--dir", projDir); err != nil {
		t.Fatalf("feature new: %v\n%s", err, out)
	}
	writeBackendDoc(t, repoDir, "content/features/F-0001/spec.md", "---\ncerne_id: F-0001\n---\n\n"+spec)
	writeBackendDoc(t, repoDir, "content/features/F-0001/result.md", "---\ncerne_id: F-0001\n---\n\n"+recordResultPT)
	gitIn(t, repoDir, "add", "-A")
	gitIn(t, repoDir, "commit", "-q", "-m", "seed docs")
	gitIn(t, repoDir, "push", "-q", "origin", "HEAD")
	if out, err := execCerne(t, "pull", "--dir", projDir); err != nil {
		t.Fatalf("pull: %v\n%s", err, out)
	}
	res, err := gauntletResultSlot(projDir, "F-0001")
	if err != nil {
		t.Fatal(err)
	}
	return projDir, origin, repoDir, res
}

// judgeFiles writes n delivery files and n bar files, with distinct names.
func judgeFiles(t *testing.T, n int) (args []string, ours, bar []string) {
	t.Helper()
	d := t.TempDir()
	for i := range n {
		o, b := filepath.Join(d, fmt.Sprintf("minha-%d.png", i)), filepath.Join(d, fmt.Sprintf("kiro-%d.png", i))
		os.WriteFile(o, []byte{1, byte(i)}, 0o644)
		os.WriteFile(b, []byte{2, byte(i)}, 0o644)
		ours, bar = append(ours, o), append(bar, b)
		args = append(args, "--ours", o, "--bar", b)
	}
	return args, ours, bar
}

func fixDraw(t *testing.T, side string) {
	t.Helper()
	prev := gauntlet.DrawSide
	gauntlet.DrawSide = func() (string, error) { return side, nil }
	t.Cleanup(func() { gauntlet.DrawSide = prev })
}

func judgeEvents(t *testing.T, dir string) (evs []domain.Event) {
	t.Helper()
	all, err := store.ReadEvents(dir)
	if err != nil {
		t.Fatal(err)
	}
	for _, ev := range all {
		if strings.HasPrefix(ev.Type, "gauntlet.") && ev.Type != "gauntlet.critic_pass" {
			evs = append(evs, ev)
		}
	}
	return evs
}

func TestGauntletJudgePackBuilds(t *testing.T) { // F-0596 crit. 1, 2, 3
	for _, side := range []string{"A", "B"} {
		t.Run(side, func(t *testing.T) {
			fixDraw(t, side)
			projDir, origin, _, _ := judgeFixture(t, judgeSpecPT)
			files, ours, _ := judgeFiles(t, 2)
			out := filepath.Join(t.TempDir(), "judge")
			stdout, stderr, err := execCerneSplit(t, append([]string{"gauntlet", "judge-pack", "F-0001", "--out", out, "--dir", projDir}, files...)...)
			if err != nil {
				t.Fatalf("%v\n%s%s", err, stdout, stderr)
			}
			got, _ := os.ReadFile(filepath.Join(out, side+"-2.png"))
			want, _ := os.ReadFile(ours[1])
			if string(got) != string(want) {
				t.Errorf("%s-2.png is not our second file", side)
			}
			req, _ := os.ReadFile(filepath.Join(out, "request.md"))
			for _, bad := range []string{"F-0001", "Alpha", "Barra", "referência nomeada", "minha-", "kiro-", filepath.Dir(ours[0])} {
				if strings.Contains(string(req), bad) {
					t.Errorf("request.md leaks %q:\n%s", bad, req)
				}
			}
			if !strings.Contains(string(req), "qual dos dois é mais claro?") || !strings.Contains(string(req), "VEREDITO: EMPATE") {
				t.Errorf("request.md:\n%s", req)
			}
			// nothing printed names the side: the delivery's side is the one thing the TL must not know
			for _, text := range []string{stdout, stderr} {
				if strings.Contains(text, side+"-") || strings.Contains(text, "ours") || strings.Contains(text, " "+side+" ") {
					t.Errorf("output names the side: %q", text)
				}
			}
			if !strings.Contains(stdout, "cerne gauntlet record F-0001 --verdict") {
				t.Errorf("stdout lacks the next step: %q", stdout)
			}
			fresh := filepath.Join(t.TempDir(), "fresh")
			gitIn(t, t.TempDir(), "clone", "-q", origin, fresh)
			if evs := judgeEvents(t, fresh); len(evs) != 1 || evs[0].Type != "gauntlet.judge_pack" || evs[0].Payload["ours"] != side || evs[0].Payload["pairs"] != "2" {
				t.Errorf("origin events: %+v", evs)
			}
		})
	}
}

func TestGauntletJudgePackRefusals(t *testing.T) { // F-0596 crit. 4
	fixDraw(t, "A")
	projDir, _, repoDir, _ := judgeFixture(t, judgeSpecPT)
	files, _, _ := judgeFiles(t, 2)
	notEmpty := t.TempDir()
	os.WriteFile(filepath.Join(notEmpty, "x"), nil, 0o644)
	for name, c := range map[string]struct {
		args []string
		out  string
		want error
	}{
		"count":      {[]string{"--ours", "a", "--bar", "b", "--bar", "c"}, filepath.Join(t.TempDir(), "o"), gauntlet.ErrPackCount},
		"unreadable": {[]string{"--ours", "/nope", "--bar", files[3]}, filepath.Join(t.TempDir(), "o"), gauntlet.ErrPackUnread},
		"not empty":  {files, notEmpty, gauntlet.ErrPackNotEmpty},
	} {
		out, err := execCerne(t, append([]string{"gauntlet", "judge-pack", "F-0001", "--out", c.out, "--dir", projDir}, c.args...)...)
		if !errors.Is(err, c.want) {
			t.Errorf("%s: err=%v out=%s", name, err, out)
		}
		if name != "not empty" {
			if _, err := os.Stat(c.out); err == nil {
				t.Errorf("%s: created %s", name, c.out)
			}
		}
	}
	if es, _ := os.ReadDir(notEmpty); len(es) != 1 {
		t.Errorf("the non-empty folder changed: %v", es)
	}
	if evs := judgeEvents(t, repoDir); len(evs) != 0 {
		t.Errorf("a refusal wrote events: %+v", evs)
	}
}

func TestGauntletJudgePackNoQuestion(t *testing.T) { // F-0596 crit. 4
	exempt := "## Problema\n\nprosa\n\n## Verificação\n\nBarra: não aplicável (texto puro) — padrão alternativo: teste\n"
	for name, spec := range map[string]string{
		"exempt":      exempt,
		"no question": "## Problema\n\nprosa\n\n## Verificação\n\nBarra: referência nomeada — acesso\nMétodo: m\nSaída: s\n",
	} {
		projDir, _, repoDir, _ := judgeFixture(t, spec)
		files, _, _ := judgeFiles(t, 1)
		out := filepath.Join(t.TempDir(), "judge")
		o, err := execCerne(t, append([]string{"gauntlet", "judge-pack", "F-0001", "--out", out, "--dir", projDir}, files...)...)
		if !errors.Is(err, app.ErrNoJudgeQuestion) {
			t.Errorf("%s: err=%v out=%s", name, err, o)
		}
		if _, err := os.Stat(out); err == nil {
			t.Errorf("%s: created %s", name, out)
		}
		if evs := judgeEvents(t, repoDir); len(evs) != 0 {
			t.Errorf("%s: events %+v", name, evs)
		}
	}
}

func TestGauntletRecordFromTheJudgePack(t *testing.T) { // F-0596 crit. 5, 6
	projDir, _, repoDir, res := judgeFixture(t, judgeSpecPT)
	round := 0
	for _, side := range []string{"A", "B"} {
		for verdict, win := range map[string]string{"A": "A", "B": "B", "EMPATE": ""} {
			fixDraw(t, side)
			files, _, _ := judgeFiles(t, 1)
			if out, err := execCerne(t, append([]string{"gauntlet", "judge-pack", "F-0001", "--out", filepath.Join(t.TempDir(), "j"), "--dir", projDir}, files...)...); err != nil {
				t.Fatalf("judge-pack: %v\n%s", err, out)
			}
			want := map[bool]string{true: "vitória", false: "derrota"}[win == side]
			if win == "" {
				want = "empate"
			}
			round++
			v := writeVerdict(t, "Análise.\n\"A frase decide.\"\nVEREDITO: "+verdict+"\n")
			out, err := execCerne(t, "gauntlet", "record", "--no-push", "F-0001", "--verdict", v, "--dir", projDir)
			if err != nil {
				t.Fatalf("draw %s verdict %s: %v\n%s", side, verdict, err, out)
			}
			if !strings.Contains(out, fmt.Sprintf("recorded round %d — %s", round, want)) || !strings.Contains(out, "ours was "+side+", from the judge pack of ") {
				t.Errorf("draw %s verdict %s: stdout %q, want %s", side, verdict, out, want)
			}
			if b, _ := os.ReadFile(res); !strings.Contains(string(b), fmt.Sprintf("Rodada %d — %s: \"A frase decide.\"\n", round, want)) {
				t.Errorf("draw %s verdict %s: result:\n%s", side, verdict, b)
			}
			evs := judgeEvents(t, repoDir)
			if last := evs[len(evs)-1]; last.Type != "gauntlet.verdict" || last.Payload["outcome"] != want || last.Payload["round"] != fmt.Sprint(round) {
				t.Errorf("verdict event: %+v", last)
			}
		}
	}
	// the pack is closed: a second record without a new pack refuses, writes nothing
	before, _ := os.ReadFile(res)
	n := len(judgeEvents(t, repoDir))
	v := writeVerdict(t, "\"x.\"\nVEREDITO: A\n")
	out, err := execCerne(t, "gauntlet", "record", "--no-push", "F-0001", "--verdict", v, "--dir", projDir)
	if !errors.Is(err, errGauntletRecordMode) || !strings.Contains(err.Error(), "no open judge pack for F-0001: build one with 'cerne gauntlet judge-pack', or pass --ours A|B") {
		t.Errorf("second record: err=%v out=%s", err, out)
	}
	if after, _ := os.ReadFile(res); string(after) != string(before) || len(judgeEvents(t, repoDir)) != n {
		t.Error("the refusal wrote")
	}
}

func TestGauntletRecordOursContradictsThePack(t *testing.T) { // F-0596 crit. 7, 8
	fixDraw(t, "A")
	projDir, _, repoDir, res := judgeFixture(t, judgeSpecPT)
	files, _, _ := judgeFiles(t, 1)
	if out, err := execCerne(t, append([]string{"gauntlet", "judge-pack", "F-0001", "--out", filepath.Join(t.TempDir(), "j"), "--dir", projDir}, files...)...); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	before, _ := os.ReadFile(res)
	n := len(judgeEvents(t, repoDir))
	v := writeVerdict(t, "\"x.\"\nVEREDITO: A\n")
	out, err := execCerne(t, "gauntlet", "record", "--no-push", "F-0001", "--verdict", v, "--ours", "B", "--dir", projDir)
	if err == nil || !strings.Contains(err.Error(), "--ours B contradicts the judge pack of F-0001 drawn at ") || !strings.HasSuffix(err.Error(), "; drop --ours") {
		t.Fatalf("err=%v out=%s", err, out)
	}
	if after, _ := os.ReadFile(res); string(after) != string(before) || len(judgeEvents(t, repoDir)) != n {
		t.Error("the refusal wrote")
	}
	// the same side as the pack is not a contradiction
	if out, err := execCerne(t, "gauntlet", "record", "--no-push", "F-0001", "--verdict", v, "--ours", "a", "--dir", projDir); err != nil || !strings.Contains(out, "ours was A") {
		t.Errorf("matching --ours: %v\n%s", err, out)
	}
}

// With no open pack, --ours records as before and the backend is not touched.
func TestGauntletRecordOursWithoutPackWritesNoEvent(t *testing.T) { // F-0596 crit. 8
	projDir, _, repoDir, _ := judgeFixture(t, judgeSpecPT)
	v := writeVerdict(t, "\"x.\"\nVEREDITO: A\n")
	if out, err := execCerne(t, "gauntlet", "record", "--no-push", "F-0001", "--verdict", v, "--ours", "A", "--dir", projDir); err != nil || strings.Contains(out, "judge pack") {
		t.Fatalf("%v\n%s", err, out)
	}
	if evs := judgeEvents(t, repoDir); len(evs) != 0 {
		t.Errorf("events: %+v", evs)
	}
}

func TestGauntletJudgePackRefusesWhileOneIsOpen(t *testing.T) { // F-0596 crit. 3, review 1
	fixDraw(t, "A")
	projDir, _, repoDir, _ := judgeFixture(t, judgeSpecPT)
	files, _, _ := judgeFiles(t, 1)
	pack := func(out string) error {
		_, err := execCerne(t, append([]string{"gauntlet", "judge-pack", "F-0001", "--out", out, "--dir", projDir}, files...)...)
		return err
	}
	if err := pack(filepath.Join(t.TempDir(), "one")); err != nil {
		t.Fatal(err)
	}
	second := filepath.Join(t.TempDir(), "two")
	if err := pack(second); !errors.Is(err, app.ErrJudgePackOpen) || !strings.Contains(err.Error(), "cerne gauntlet record F-0001") {
		t.Fatalf("second pack: %v", err)
	}
	if _, err := os.Stat(second); err == nil {
		t.Error("the refusal created the folder")
	}
	if evs := judgeEvents(t, repoDir); len(evs) != 1 {
		t.Errorf("events: %+v", evs)
	}
}

// The round is written before the pack is closed; whichever step fails, the
// pack stays open, the result is as it was and a retry records the round once.
func TestGauntletRecordFailurePaths(t *testing.T) { // F-0596 crit. 6, review 2
	for name, inject := range map[string]func(t *testing.T, res string){
		"result write fails": func(t *testing.T, res string) {
			os.Chmod(res, 0o444)
			t.Cleanup(func() { os.Chmod(res, 0o644) })
		},
		"close fails": func(t *testing.T, res string) {
			prev := closeJudgePack
			closeJudgePack = func(string, string, string, string, int, string, string) error { return errors.New("backend down") }
			t.Cleanup(func() { closeJudgePack = prev })
		},
	} {
		t.Run(name, func(t *testing.T) {
			fixDraw(t, "A")
			projDir, _, repoDir, res := judgeFixture(t, judgeSpecPT)
			files, _, _ := judgeFiles(t, 1)
			if out, err := execCerne(t, append([]string{"gauntlet", "judge-pack", "F-0001", "--out", filepath.Join(t.TempDir(), "j"), "--dir", projDir}, files...)...); err != nil {
				t.Fatalf("%v\n%s", err, out)
			}
			before, _ := os.ReadFile(res)
			v := writeVerdict(t, "\"x.\"\nVEREDITO: A\n")
			inject(t, res)
			if out, err := execCerne(t, "gauntlet", "record", "--no-push", "F-0001", "--verdict", v, "--dir", projDir); err == nil {
				t.Fatalf("record did not fail:\n%s", out)
			}
			os.Chmod(res, 0o644)
			if after, _ := os.ReadFile(res); string(after) != string(before) {
				t.Errorf("a failed record left the result changed:\n%s", after)
			}
			if _, open, _ := onlyOpenPack(repoDir, "F-0001"); !open {
				t.Error("the pack was closed by a failed record")
			}
			t.Cleanup(func() {}) // the injected failure is lifted below
			closeJudgePack = app.CloseJudgePack
			if out, err := execCerne(t, "gauntlet", "record", "--no-push", "F-0001", "--verdict", v, "--dir", projDir); err != nil {
				t.Fatalf("retry: %v\n%s", err, out)
			}
			if b, _ := os.ReadFile(res); strings.Count(string(b), "Rodada ") != 1 {
				t.Errorf("the retry double-wrote:\n%s", b)
			}
		})
	}
}

// A failure after the folder was filled leaves it as it was found.
func TestGauntletJudgePackCleansUpOnFailure(t *testing.T) { // F-0596 crit. 4, review 5
	fixDraw(t, "A")
	projDir, _, _, _ := judgeFixture(t, judgeSpecPT)
	prev := recordJudgePack
	recordJudgePack = func(string, string, string, string, int, string) error { return errors.New("backend down") }
	t.Cleanup(func() { recordJudgePack = prev })
	files, _, _ := judgeFiles(t, 1)
	existing, fresh := t.TempDir(), filepath.Join(t.TempDir(), "new")
	for _, out := range []string{existing, fresh} {
		if _, err := execCerne(t, append([]string{"gauntlet", "judge-pack", "F-0001", "--out", out, "--dir", projDir}, files...)...); err == nil {
			t.Fatal("judge-pack did not fail")
		}
	}
	if es, _ := os.ReadDir(existing); len(es) != 0 {
		t.Errorf("files left in the existing folder: %v", es)
	}
	if _, err := os.Stat(fresh); err == nil {
		t.Error("the new folder was left")
	}
}

func TestGauntletJudgePackMask(t *testing.T) { // F-0609 crit. 3, 6, 8
	for _, side := range []string{"A", "B"} {
		t.Run(side, func(t *testing.T) {
			fixDraw(t, side)
			projDir, origin, _, _ := judgeFixture(t, judgeSpecPT)
			cfg, _ := os.ReadFile(filepath.Join(projDir, ".cernerc"))
			id := regexp.MustCompile(`(?m)^project_id\s*=\s*"([^"]+)"`).FindStringSubmatch(string(cfg))[1]
			d := t.TempDir()
			o, b := filepath.Join(d, "entrega.md"), filepath.Join(d, "barra.md")
			os.WriteFile(o, []byte("# Resposta — lado A\nservico Zeta em "+id+"\n"), 0o644)
			os.WriteFile(b, []byte("# Resposta — lado B\nZETA\n"), 0o644)
			mask := filepath.Join(d, "mask.txt")
			os.WriteFile(mask, []byte("Zeta==>svc\nZETA==>svc\n"+id+"==>proj\n"), 0o644)
			out := filepath.Join(t.TempDir(), "judge")
			args := []string{"gauntlet", "judge-pack", "F-0001", "--ours", o, "--bar", b, "--out", out, "--mask", mask, "--dir", projDir}
			// the first sed had no pair for "— lado A": refused, naming the source file and line
			_, err := execCerne(t, args...)
			if err == nil || !strings.Contains(err.Error(), o+":1: lado A") || !strings.Contains(err.Error(), b+":1: lado B") {
				t.Fatalf("err = %v", err)
			}
			if strings.Contains(err.Error(), "A-1") || strings.Contains(err.Error(), "B-1") {
				t.Errorf("refusal names a pack file: %v", err)
			}
			if _, e := os.Stat(out); e == nil {
				t.Error("refusal created the folder")
			}
			fresh := filepath.Join(t.TempDir(), "fresh")
			gitIn(t, t.TempDir(), "clone", "-q", origin, fresh)
			if evs := judgeEvents(t, fresh); len(evs) != 0 {
				t.Errorf("refusal recorded %+v", evs)
			}
			// with the pairs the pack comes out, masked, and stdout counts the pairs without the side
			os.WriteFile(mask, []byte("Zeta==>svc\nZETA==>svc\n"+id+"==>proj\n— lado A==>\n— lado B==>\n"), 0o644)
			stdout, _, err := execCerneSplit(t, args...)
			if err != nil {
				t.Fatal(err)
			}
			if !strings.Contains(stdout, "masked with 5 pairs") || strings.Contains(stdout, " "+side+" ") {
				t.Errorf("stdout = %q", stdout)
			}
			got, _ := os.ReadFile(filepath.Join(out, side+"-1.md"))
			if string(got) != "# Resposta \nservico svc em proj\n" {
				t.Errorf("masked ours = %q", got)
			}
		})
	}
}

func TestGauntletJudgePackMaskQuestion(t *testing.T) { // F-0609 crit. 3, 6
	fixDraw(t, "A")
	spec := strings.Replace(judgeSpecPT, "qual dos dois", "qual dos dois do Zorb", 1)
	projDir, _, _, _ := judgeFixture(t, spec)
	d := t.TempDir()
	o, b, mask := filepath.Join(d, "o.md"), filepath.Join(d, "b.md"), filepath.Join(d, "m.txt")
	os.WriteFile(o, []byte("x\n"), 0o644)
	os.WriteFile(b, []byte("y\n"), 0o644)
	os.WriteFile(mask, []byte("Other==>z\n"), 0o644)
	out := filepath.Join(t.TempDir(), "judge")
	args := []string{"gauntlet", "judge-pack", "F-0001", "--ours", o, "--bar", b, "--out", out, "--mask", mask, "--dir", projDir}
	os.WriteFile(mask, []byte("Zorb==>z\n"), 0o644)
	if _, err := execCerne(t, args...); err != nil {
		t.Fatal(err)
	}
	if req, _ := os.ReadFile(filepath.Join(out, "request.md")); strings.Contains(string(req), "Zorb") {
		t.Errorf("question not masked: %s", req)
	}
	os.RemoveAll(out)
	os.WriteFile(mask, []byte("Zorb==>Zorb2\nqual==>Zorb\n"), 0o644)
	if _, err := execCerne(t, args...); err == nil || !strings.Contains(err.Error(), "request.md: Zorb") {
		t.Errorf("err = %v", err)
	}
}

func TestGauntletJudgePackMaskProjectOnBothSidesAndQuestion(t *testing.T) { // B-0129
	fixDraw(t, "A")
	// the question of the approved spec names the project, as in the E-0011 round
	projDir, _, _, _ := judgeFixture(t, strings.Replace(judgeSpecPT, "qual dos dois", "qual dos dois recebeu do demo", 1))
	cfg, _ := os.ReadFile(filepath.Join(projDir, ".cernerc"))
	if id := regexp.MustCompile(`(?m)^project_id\s*=\s*"([^"]+)"`).FindStringSubmatch(string(cfg))[1]; id != "demo" {
		t.Fatalf("fixture project_id = %q, the question names demo", id)
	}
	d := t.TempDir()
	o, b, mask := filepath.Join(d, "o.md"), filepath.Join(d, "b.md"), filepath.Join(d, "m.txt")
	os.WriteFile(o, []byte("o agente recebeu do demo o contexto\n"), 0o644)
	os.WriteFile(b, []byte("x\no agente leu o Demo\n"), 0o644)
	os.WriteFile(mask, []byte("Zeta==>svc\n"), 0o644)
	pack := func() error {
		_, err := execCerne(t, "gauntlet", "judge-pack", "F-0001", "--ours", o, "--bar", b, "--out", filepath.Join(t.TempDir(), "judge"), "--mask", mask, "--dir", projDir)
		return err
	}
	if err := pack(); err != nil {
		t.Fatalf("project on both sides and in the question refused: %v", err)
	}
	// a mask term left on one side is still refused, and the project is not named
	os.WriteFile(b, []byte("x\no agente leu o Demo e o ZETA\n"), 0o644)
	if err := pack(); err == nil || !strings.Contains(err.Error(), b+":2: ZETA") || strings.Contains(err.Error(), ": Demo") || strings.Contains(err.Error(), ": demo") {
		t.Errorf("err = %v", err)
	}
}

// openPair builds a judge pack labelled pair, with the draw fixed to side.
func openPair(t *testing.T, projDir, side, pair string) (string, error) {
	t.Helper()
	fixDraw(t, side)
	files, _, _ := judgeFiles(t, 1)
	args := []string{"gauntlet", "judge-pack", "F-0001", "--out", filepath.Join(t.TempDir(), "j-"+pair), "--dir", projDir}
	if pair != "" {
		args = append(args, "--pair", pair)
	}
	return execCerne(t, append(args, files...)...)
}

func TestGauntletJudgePackPerPair(t *testing.T) { // F-0657 crit. 1, 2, 5
	projDir, _, repoDir, _ := judgeFixture(t, judgeSpecPT)
	for pair, side := range map[string]string{"cli": "A", "app": "B"} {
		if out, err := openPair(t, projDir, side, pair); err != nil || !strings.Contains(out, "cerne gauntlet record F-0001 --pair "+pair+" --verdict") {
			t.Fatalf("pair %s: %v\n%s", pair, err, out)
		}
	}
	if open, _ := app.OpenJudgePacks(repoDir, "F-0001"); len(open) != 2 {
		t.Fatalf("open: %+v", open)
	}
	// a label of only spaces is no label: refused while packs are open
	if _, err := openPair(t, projDir, "A", " "); !errors.Is(err, app.ErrJudgePackOpen) {
		t.Errorf("blank label: %v", err)
	}
	if _, err := openPair(t, projDir, "A", "cli"); !errors.Is(err, app.ErrJudgePackOpen) || !strings.Contains(err.Error(), "record F-0001 --pair cli --verdict") {
		t.Errorf("same label: %v", err)
	}
	if _, err := openPair(t, projDir, "A", ""); !errors.Is(err, app.ErrJudgePackOpen) {
		t.Errorf("no label: %v", err)
	}
}

func TestGauntletRecordPerPair(t *testing.T) { // F-0657 crit. 3, 4, 6
	projDir, _, repoDir, res := judgeFixture(t, judgeSpecPT)
	for pair, side := range map[string]string{"cli": "A", "app": "B"} {
		if out, err := openPair(t, projDir, side, pair); err != nil {
			t.Fatalf("pair %s: %v\n%s", pair, err, out)
		}
	}
	v := writeVerdict(t, "Análise.\n\"A frase decide.\"\nVEREDITO: A\n")
	rec := func(args ...string) (string, error) {
		return execCerne(t, append([]string{"gauntlet", "record", "--no-push", "F-0001", "--verdict", v, "--dir", projDir}, args...)...)
	}
	// without --pair and two open: refused, listing the labels, nothing written
	before, _ := os.ReadFile(res)
	if _, err := rec(); !errors.Is(err, errGauntletPackAmbiguous) || !strings.Contains(err.Error(), "app, cli") {
		t.Fatalf("ambiguous: %v", err)
	}
	if _, err := rec("--pair", "nope"); !errors.Is(err, errGauntletPairNotOpen) || errors.Is(err, errGauntletPackAmbiguous) ||
		!strings.Contains(err.Error(), `no open judge pack has that label: "nope" (open: app, cli)`) || strings.Contains(err.Error(), "pass --pair") {
		t.Fatalf("unknown pair: %v", err)
	}
	if after, _ := os.ReadFile(res); string(after) != string(before) {
		t.Error("a refusal wrote")
	}
	// the order of recording is the order of the rounds, each with its own draw
	if out, err := rec("--pair", "app"); err != nil || !strings.Contains(out, "recorded round 1 — derrota") || !strings.Contains(out, "ours was B") {
		t.Fatalf("app: %v\n%s", err, out)
	}
	if open, _ := app.OpenJudgePacks(repoDir, "F-0001"); len(open) != 1 || open[0].Pair != "cli" {
		t.Fatalf("open after app: %+v", open)
	}
	// one pack left: record without --pair closes it, as before
	if out, err := rec(); err != nil || !strings.Contains(out, "recorded round 2 — vitória") || !strings.Contains(out, "ours was A") {
		t.Fatalf("cli: %v\n%s", err, out)
	}
	b, _ := os.ReadFile(res)
	if !strings.Contains(string(b), "Rodada 1 — derrota: \"A frase decide.\"\nRodada 2 — vitória: \"A frase decide.\"\n") {
		t.Errorf("result:\n%s", b)
	}
	if open, _ := app.OpenJudgePacks(repoDir, "F-0001"); len(open) != 0 {
		t.Errorf("still open: %+v", open)
	}
}

func TestGauntletRecordPairRefusals(t *testing.T) { // F-0657 crit. 3
	projDir, _, _, _ := judgeFixture(t, judgeSpecPT)
	if out, err := openPair(t, projDir, "A", "cli"); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	v := writeVerdict(t, "\"x.\"\nVEREDITO: A\n")
	if _, err := execCerne(t, "gauntlet", "record", "--no-push", "F-0001", "--critic", "x", "--pair", "cli", "--dir", projDir); !errors.Is(err, errGauntletRecordMode) {
		t.Errorf("--pair with --critic: %v", err)
	}
	if _, err := execCerne(t, "gauntlet", "record", "--no-push", "F-0001", "--verdict", v, "--pair", "cli", "--ours", "B", "--dir", projDir); err == nil || !strings.Contains(err.Error(), "--ours B contradicts the judge pack") {
		t.Errorf("--ours contradicts: %v", err)
	}
}

func TestGauntletRecordUnlabelledAmongSeveral(t *testing.T) { // F-0657 crit. 3
	projDir, _, _, _ := judgeFixture(t, judgeSpecPT)
	for _, pair := range []string{"", "cli"} {
		if out, err := openPair(t, projDir, "A", pair); err != nil {
			t.Fatalf("pair %q: %v\n%s", pair, err, out)
		}
	}
	v := writeVerdict(t, "\"x.\"\nVEREDITO: A\n")
	_, err := execCerne(t, "gauntlet", "record", "--no-push", "F-0001", "--verdict", v, "--dir", projDir)
	if !errors.Is(err, errGauntletPackAmbiguous) || !strings.Contains(err.Error(), "(no label), cli") ||
		!strings.Contains(err.Error(), "record the labelled ones with --pair first; the last one closes without --pair") {
		t.Fatalf("err = %v", err)
	}
}

// usageFile writes a `claude -p --output-format json` result with these counters.
func usageFile(t *testing.T, dir, name string, in, cw, cr, out int) string {
	t.Helper()
	p := filepath.Join(dir, name)
	body := fmt.Sprintf(`{"type":"result","subtype":"success","usage":{"input_tokens":%d,"cache_creation_input_tokens":%d,"cache_read_input_tokens":%d,"output_tokens":%d}}`+"\n", in, cw, cr, out)
	if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	return p
}

func TestGauntletJudgePackCarriesUsage(t *testing.T) { // F-0683 crit. 1
	for _, side := range []string{"A", "B"} {
		t.Run(side, func(t *testing.T) {
			fixDraw(t, side)
			other := map[string]string{"A": "B", "B": "A"}[side]
			projDir, _, _, _ := judgeFixture(t, judgeSpecPT)
			files, _, _ := judgeFiles(t, 2)
			d := t.TempDir()
			// weighted: 100 + 0 + 0 + 5*20 = 200, and so on
			args := []string{"--ours-usage", usageFile(t, d, "sessao-nossa-1.json", 100, 0, 0, 20), "--ours-usage", usageFile(t, d, "sessao-nossa-2.json", 0, 400, 0, 0),
				"--bar-usage", usageFile(t, d, "sessao-barra-1.json", 0, 0, 1000, 0), "--bar-usage", usageFile(t, d, "sessao-barra-2.json", 1, 1, 1, 1)}
			out := filepath.Join(t.TempDir(), "judge")
			cmdArgs := append(append([]string{"gauntlet", "judge-pack", "F-0001", "--out", out, "--dir", projDir}, files...), args...)
			if o, err := execCerne(t, cmdArgs...); err != nil {
				t.Fatalf("%v\n%s", err, o)
			}
			req, _ := os.ReadFile(filepath.Join(out, "request.md"))
			for _, w := range []string{
				"| " + side + "-1 | 200 | 100 | 0 | 0 | 20 |", "| " + side + "-2 | 500 | 0 | 400 | 0 | 0 |",
				"| " + other + "-1 | 100 | 0 | 0 | 1000 | 0 |", "| " + other + "-2 | 7,35 | 1 | 1 | 1 | 1 |",
				"Custo de cada registro",
			} {
				if !strings.Contains(string(req), w) {
					t.Errorf("request.md lacks %q:\n%s", w, req)
				}
			}
			if strings.Contains(string(req), "sessao-") || strings.Contains(string(req), d) {
				t.Errorf("request.md names a transcript:\n%s", req)
			}
			if es, _ := os.ReadDir(out); len(es) != 5 { // 4 files + request.md: no transcript copied
				t.Errorf("pack has %d entries", len(es))
			}
		})
	}
}

func TestGauntletJudgePackUsageRefusals(t *testing.T) { // F-0683 crit. 4
	prev := gauntlet.DrawSide
	drawn := false
	gauntlet.DrawSide = func() (string, error) { drawn = true; return "A", nil }
	t.Cleanup(func() { gauntlet.DrawSide = prev })
	projDir, _, repoDir, _ := judgeFixture(t, judgeSpecPT)
	files, _, _ := judgeFiles(t, 2)
	d := t.TempDir()
	good := usageFile(t, d, "good.json", 1, 1, 1, 1)
	noUsage := filepath.Join(d, "sem-usage.jsonl")
	os.WriteFile(noUsage, []byte(`{"type":"user"}`+"\n"), 0o644)
	for name, c := range map[string]struct {
		args []string
		want error
		in   string
	}{
		"count":     {[]string{"--ours-usage", good, "--bar-usage", good, "--bar-usage", good}, gauntlet.ErrPackUsage, ""},
		"only ours": {[]string{"--ours-usage", good, "--ours-usage", good}, gauntlet.ErrPackUsage, ""},
		"no usage":  {[]string{"--ours-usage", good, "--ours-usage", noUsage, "--bar-usage", good, "--bar-usage", good}, cost.ErrNoUsage, "sem-usage.jsonl"},
	} {
		out := filepath.Join(t.TempDir(), "judge")
		o, err := execCerne(t, append(append([]string{"gauntlet", "judge-pack", "F-0001", "--out", out, "--dir", projDir}, files...), c.args...)...)
		if !errors.Is(err, c.want) || (c.in != "" && !strings.Contains(err.Error(), c.in)) {
			t.Errorf("%s: err=%v out=%s", name, err, o)
		}
		if _, err := os.Stat(out); err == nil {
			t.Errorf("%s: created %s", name, out)
		}
	}
	if drawn {
		t.Error("a refusal drew the side")
	}
	if evs := judgeEvents(t, repoDir); len(evs) != 0 {
		t.Errorf("a refusal wrote events: %+v", evs)
	}
}

func TestGauntletUsage(t *testing.T) { // F-0683 crit. 5, 2
	d := t.TempDir()
	a := usageFile(t, d, "a.json", 14, 32652, 191744, 4830)
	b := usageFile(t, d, "b.json", 1, 0, 0, 0)
	want := cost.OldWeighted(cost.Counters{Input: 14, CacheCreation: 32652, CacheRead: 191744, Output: 4830})
	out, err := execCerne(t, "gauntlet", "usage", a, b)
	if err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	lines := strings.Split(strings.TrimSpace(out), "\n")
	if len(lines) != 2 || !strings.HasPrefix(lines[0], a) || !strings.Contains(lines[0], "weighted=84153.4 ") ||
		!strings.Contains(lines[0], "32652") || !strings.Contains(lines[0], "191744") {
		t.Errorf("text output:\n%s", out)
	}
	out, err = execCerne(t, "gauntlet", "usage", "--json", a, b)
	if err != nil {
		t.Fatal(err)
	}
	var rows []struct {
		Path          string  `json:"path"`
		Input         int64   `json:"input"`
		CacheCreation int64   `json:"cache_creation"`
		CacheRead     int64   `json:"cache_read"`
		Output        int64   `json:"output"`
		Weighted      float64 `json:"weighted"`
	}
	if err := json.Unmarshal([]byte(out), &rows); err != nil || len(rows) != 2 {
		t.Fatalf("json: %v\n%s", err, out)
	}
	if rows[0].Path != a || rows[0].Input != 14 || rows[0].CacheCreation != 32652 || rows[0].CacheRead != 191744 || rows[0].Output != 4830 || rows[0].Weighted != want {
		t.Errorf("row 0 = %+v, want weighted %v", rows[0], want)
	}
	bad := filepath.Join(d, "none.jsonl")
	os.WriteFile(bad, []byte("{}\n"), 0o644)
	if o, err := execCerne(t, "gauntlet", "usage", a, bad); !errors.Is(err, cost.ErrNoUsage) || !strings.Contains(err.Error(), bad) {
		t.Errorf("err = %v\n%s", err, o)
	}
}

func TestGauntletRecordWarnsOnTheFirstSentence(t *testing.T) { // B-0182
	projDir, _ := gauntletFixture(t)
	materializeResult(t, projDir, recordResultPT)
	const warning = "so its first sentence was recorded"
	for body, warns := range map[string]bool{
		"Motivo um. Motivo dois.\nVEREDITO: B\n":                     true,
		"Motivo.\n**Frase que decide:** \"A certa.\"\nVEREDITO: B\n": false,
	} {
		out, err := execCerne(t, "gauntlet", "record", "--no-push", "F-0001", "--verdict", writeVerdict(t, body), "--ours", "A", "--dir", projDir)
		if err != nil || strings.Contains(out, warning) != warns || strings.Contains(out, "--quote") != warns {
			t.Errorf("%q: warns=%v: %v\n%s", body, warns, err, out)
		}
	}
	out, err := execCerne(t, "gauntlet", "record", "--no-push", "F-0001", "--verdict", writeVerdict(t, "Motivo.\nVEREDITO: B\n"), "--ours", "A", "--quote", "minha", "--dir", projDir)
	if err != nil || strings.Contains(out, warning) {
		t.Errorf("--quote must not warn: %v\n%s", err, out)
	}
}
