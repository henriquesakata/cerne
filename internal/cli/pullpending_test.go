package cli

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// F-0724 crit. 1, 2: the answers an agent is still writing survive a pull, and
// push, the lint of the local edits and pull's own merge go on ignoring them.
func TestPullKeepsPendingAnswers(t *testing.T) {
	projDir, _, _ := setupProject(t)
	run := func(args ...string) string {
		t.Helper()
		out, err := execCerne(t, append(args, "--dir", projDir)...)
		if err != nil {
			t.Fatalf("%v: %v\n%s", args, err, out)
		}
		return out
	}
	run("pull")
	files := []string{".docs/dream/.pending/notes-1.md", ".docs/dream/.pending/notes-1.json", ".docs/import/.pending/plan.json", ".docs/links/.pending/suggestions.json", ".docs/wiki/.pending/modules/finance.md"}
	for _, rel := range files {
		p := filepath.Join(projDir, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte("mine"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	for _, args := range [][]string{{"pull"}, {"push"}, {"lint", "--staged"}, {"pull", "--force"}} {
		if out := run(args...); strings.Contains(out, ".pending") || strings.Contains(out, "onflict") || strings.Contains(out, "Sent: ") {
			t.Errorf("%v speaks of the pending files:\n%s", args, out)
		}
		for _, rel := range files {
			if got, err := os.ReadFile(filepath.Join(projDir, filepath.FromSlash(rel))); err != nil || string(got) != "mine" {
				t.Errorf("after %v: %s = %q, %v; want it kept", args, rel, got, err)
			}
		}
	}
}

// F-0724 crit. 1, 2: a round of the wiki outlives a pull, so an answer written
// from sources that changed since is stale, not a page of today.
func TestCompileIngest_SourcesChangedAfterThePrompt(t *testing.T) {
	projDir, _, repoDir := setupProject(t, "finance")
	run := func(args ...string) string {
		t.Helper()
		out, err := execCerne(t, append(args, "--dir", projDir)...)
		if err != nil {
			t.Fatalf("%v: %v\n%s", args, err, out)
		}
		return out
	}
	run("feature", "new", "Boletos", "--context", "ctx de teste", "--module", "finance")
	run("compile")
	e := readPendingManifest(t, projDir).Entries[0]
	if err := os.WriteFile(filepath.Join(projDir, filepath.FromSlash(e.ResponsePath)), []byte("---\nrun_id: "+e.RunID+"\n---\n# Finance\n\nGera boletos."+testPageProse), 0o644); err != nil {
		t.Fatal(err)
	}
	run("feature", "new", "Estorno de cartão", "--context", "another source", "--module", "finance")
	run("pull")
	if out := run("compile", "--ingest"); !strings.Contains(out, "finance: stale") || !strings.Contains(out, "Compiled: 0") {
		t.Errorf("ingest of an answer older than its sources:\n%s", out)
	}
	if _, err := os.Stat(filepath.Join(repoDir, "content", "wiki", "modules", "finance.md")); err == nil {
		t.Error("the page was written as if it covered the new source")
	}
}
