package cli

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/henriquesakata/cerne/internal/app"
	"github.com/henriquesakata/cerne/internal/domain"
)

func backendDoc(t *testing.T, repoDir, id, doc string) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(repoDir, "content", "features", id, doc+".md"))
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// showDocOut is `cerne show id --doc doc`: the draft a writer starts from.
func showDocOut(t *testing.T, projDir, id, doc string) string {
	t.Helper()
	out, err := execCerne(t, "show", id, "--doc", doc, "--dir", projDir)
	if err != nil {
		t.Fatalf("show %s --doc %s: %v\n%s", id, doc, err, out)
	}
	return out
}

// F-0714 crit. 1
func TestDraftBaseShowPrintsTheVersion(t *testing.T) {
	projDir, _, repoDir := setupProject(t)
	seedDocFeature(t, repoDir, "F-0001", domain.StateImplemented, "---\ncerne_id: F-0001\ncerne_base: 000000000000\n---\n\n# Spec\n\nText.\n\n\n", realDoc("F-0001", "Plan."))
	writeDoc(t, repoDir, "F-0001", "result.md", realDoc("F-0001", "Result."))
	commitBackend(t, repoDir)
	for _, doc := range []string{"spec", "plan", "result"} {
		stored := backendDoc(t, repoDir, "F-0001", doc)
		out := showDocOut(t, projDir, "F-0001", doc)
		line := "cerne_base: " + app.ContentHash([]byte(stored))[:12] + "\n"
		if strings.Count(out, "cerne_base:") != 1 || !strings.Contains(out, "cerne_id: F-0001\n"+line) {
			t.Errorf("--doc %s: want one %q after cerne_id:\n%s", doc, line, out)
		}
		if doc != "spec" {
			if got := strings.Replace(out, line, "", 1); got != strings.TrimRight(stored, "\n")+"\n" {
				t.Errorf("--doc %s: the rest changed: %q", doc, got)
			}
		}
	}
	for _, args := range [][]string{{"--doc", "plan", "--json"}, {}, {"--all"}} {
		out, err := execCerne(t, append([]string{"show", "F-0001", "--dir", projDir}, args...)...)
		if err != nil || strings.Contains(out, "cerne_base: "+app.ContentHash([]byte(backendDoc(t, repoDir, "F-0001", "plan")))[:12]) {
			t.Errorf("show %v: err %v, output carries the line:\n%s", args, err, out)
		}
	}
	amendDoc(t, projDir, "F-0001", "plan", realDoc("F-0001", "Plan two."), "r")
	out, err := execCerne(t, "show", "F-0001", "--doc", "plan", "--rev", "1", "--dir", projDir)
	if err != nil || strings.Contains(out, "cerne_base") {
		t.Errorf("--rev: err %v\n%s", err, out)
	}
}

// F-0714 crit. 2
func TestDraftBaseShowOutputStoredByEveryPathLosesTheLine(t *testing.T) {
	projDir, _, repoDir := setupProject(t, "finance")
	clean := func(step, id, doc, want string) {
		t.Helper()
		got := backendDoc(t, repoDir, id, doc)
		if strings.Contains(got, "cerne_base") || !strings.Contains(got, want) {
			t.Fatalf("%s: stored %s/%s:\n%s", step, id, doc, got)
		}
	}
	run := func(args ...string) string {
		t.Helper()
		out, err := execCerne(t, append(args, "--dir", projDir)...)
		if err != nil {
			t.Fatalf("%v: %v\n%s", args, err, out)
		}
		return out
	}
	born := "---\ncerne_id: F-0001\ncerne_base: 0123456789ab\n---\n\n## Problema\n\nNascimento.\n"
	run("feature", "new", "Boletos", "--module", "finance", "--file", bodyFile(t, born))
	clean("feature new", "F-0001", "spec", "Nascimento.")

	draft := strings.Replace(showDocOut(t, projDir, "F-0001", "spec"), "Nascimento.", "Nascimento.\nPelo verbo.", 1)
	run("feature", "spec", "F-0001", "--file", bodyFile(t, draft))
	clean("feature spec", "F-0001", "spec", "Pelo verbo.")

	seedDocFeature(t, repoDir, "F-0002", domain.StateInDevelopment, realDoc("F-0002", "Spec."), realDoc("F-0002", "Plan."))
	for _, doc := range []string{"spec", "plan"} {
		draft = strings.Replace(showDocOut(t, projDir, "F-0002", doc), ".\n", ".\nEmendado.\n", 1)
		run("feature", "amend", "F-0002", "--doc", doc, "--file", bodyFile(t, draft), "--reason", "r")
		clean("amend", "F-0002", doc, "Emendado.")
	}

	if err := app.SaveFeatureDoc(repoDir, projDir, "F-0001", "spec", strings.Replace(showDocOut(t, projDir, "F-0001", "spec"), "Pelo verbo.", "Pelo editor.", 1)); err != nil {
		t.Fatal(err)
	}
	clean("editor", "F-0001", "spec", "Pelo editor.")

	run("pull")
	matches, err := filepath.Glob(filepath.Join(projDir, ".docs", "current", "features", "F-0001-*", "spec.md"))
	if err != nil || len(matches) != 1 {
		t.Fatalf("materialized spec: %v %v", matches, err)
	}
	mustWrite(t, matches[0], showDocOut(t, projDir, "F-0001", "spec"))
	if out := run("push", "--dry-run"); strings.Contains(out, "spec.md") {
		t.Errorf("a copy that differs only by the line counts as changed:\n%s", out)
	}
	mustWrite(t, matches[0], strings.Replace(showDocOut(t, projDir, "F-0001", "spec"), "Pelo editor.", "Pelo push.", 1))
	run("push")
	clean("push", "F-0001", "spec", "Pelo push.")
}

// F-0714 crit. 2
func TestDraftBasePushAmendedResultAndLLMDraft(t *testing.T) {
	projDir, _, repoDir, id, resultPath := implementedResultProject(t)
	local, err := os.ReadFile(resultPath)
	if err != nil {
		t.Fatal(err)
	}
	draft := app.AddDraftBase(strings.Replace(string(local), "## ", "Emendado no push.\n\n## ", 1), local)
	mustWrite(t, resultPath, draft)
	if out, err := execCerne(t, "push", "--reason", "r", "--dir", projDir); err != nil {
		t.Fatalf("push: %v\n%s", err, out)
	}
	if got := backendDoc(t, repoDir, id, "result"); strings.Contains(got, "cerne_base") || !strings.Contains(got, "Emendado no push.") {
		t.Fatalf("pushed result:\n%s", got)
	}

	if err := app.WriteStampedDraft(filepath.Join(t.TempDir(), "spec.md"), id, "spec", "x"); err == nil {
		t.Fatal("a too short draft is refused")
	}
	path := filepath.Join(t.TempDir(), "spec.md")
	body := "---\ncerne_id: " + id + "\ncerne_base: 0123456789ab\n---\n\n## Problema\n\n" + strings.Repeat("A sentence of the drafted spec. ", 12) + "\n"
	if err := app.WriteStampedDraft(path, id, "spec", body); err != nil {
		t.Fatal(err)
	}
	if got, _ := os.ReadFile(path); strings.Contains(string(got), "cerne_base") {
		t.Fatalf("LLM draft keeps the line:\n%s", got)
	}
}
