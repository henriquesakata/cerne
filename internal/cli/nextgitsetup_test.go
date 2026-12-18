package cli

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func nextText(t *testing.T, projDir string) string {
	t.Helper()
	out, _, err := execCerneSplit(t, "next", "--dir", projDir)
	if err != nil {
		t.Fatalf("next: %v\n%s", err, out)
	}
	return out
}

func nextJSONOf(t *testing.T, projDir string) nextJSON {
	t.Helper()
	out, _, err := execCerneSplit(t, "next", "--json", "--dir", projDir)
	if err != nil {
		t.Fatalf("next --json: %v\n%s", err, out)
	}
	var j nextJSON
	if err := json.Unmarshal([]byte(out), &j); err != nil {
		t.Fatalf("json: %v\n%s", err, out)
	}
	return j
}

// F-0644 crit. 5: a repository missing a piece gets a line naming it and
// 'cerne pull'; the same list is in git_setup_missing.
func TestNextNamesMissingGitPieces(t *testing.T) {
	for _, c := range []struct {
		name, piece string
		drop        func(t *testing.T, dir string)
	}{
		{"nothing installed", ".docs/ in .gitignore, docs.lock merge=cerne-lock in .gitattributes, the cerne-lock merge driver", func(t *testing.T, dir string) {}},
		{"no .gitignore", ".docs/ in .gitignore", func(t *testing.T, dir string) { os.Remove(filepath.Join(dir, ".gitignore")) }},
		{"no .gitattributes", "docs.lock merge=cerne-lock in .gitattributes", func(t *testing.T, dir string) { os.Remove(filepath.Join(dir, ".gitattributes")) }},
		{"no driver", "the cerne-lock merge driver", func(t *testing.T, dir string) {
			runGit(t, dir, "config", "--remove-section", "merge.cerne-lock")
		}},
	} {
		t.Run(c.name, func(t *testing.T) {
			projDir := lateGitProject(t)
			if c.name != "nothing installed" {
				pullSplit(t, projDir)
			}
			c.drop(t, projDir)
			want := "This repository lacks cerne's git integration (" + c.piece + "): run 'cerne pull' to install it, then commit .gitattributes and .gitignore."
			if out := nextText(t, projDir); !strings.Contains(out, want) {
				t.Fatalf("missing %q in:\n%s", want, out)
			}
			if got := strings.Join(nextJSONOf(t, projDir).GitSetupMissing, ", "); got != c.piece {
				t.Fatalf("git_setup_missing = %q, want %q", got, c.piece)
			}
		})
	}
	t.Run("complete says nothing", func(t *testing.T) {
		projDir := lateGitProject(t)
		pullSplit(t, projDir)
		if out := nextText(t, projDir); strings.Contains(out, "git integration") {
			t.Fatalf("line on a complete setup:\n%s", out)
		}
		if m := nextJSONOf(t, projDir).GitSetupMissing; len(m) != 0 {
			t.Fatalf("git_setup_missing = %v", m)
		}
	})
}

// F-0644 crit. 6: a folder that is not a repository gets neither the line nor the field.
func TestNextSaysNothingOutsideGit(t *testing.T) {
	gitignoreEnv(t)
	projDir, _, _ := setupProject(t)
	if out := nextText(t, projDir); strings.Contains(out, "git integration") {
		t.Fatalf("line outside git:\n%s", out)
	}
	out, _, _ := execCerneSplit(t, "next", "--json", "--dir", projDir)
	if strings.Contains(out, "git_setup_missing") || strings.Contains(out, "docs_tracked") {
		t.Fatalf("fields outside git:\n%s", out)
	}
}

// F-0644 crit. 7: tracked .docs/ gets the command from next, without touching the index.
func TestNextWarnsOfTrackedDocs(t *testing.T) {
	projDir := lateGitProject(t)
	pullSplit(t, projDir)
	os.WriteFile(filepath.Join(projDir, ".docs", "x.md"), []byte("x"), 0o644)
	gitCommitAll(t, projDir)
	before := runGit(t, projDir, "ls-files", ".docs")
	if out := nextText(t, projDir); !strings.Contains(out, docsTrackedLine) {
		t.Fatalf("no tracked warning:\n%s", out)
	}
	if !nextJSONOf(t, projDir).DocsTracked {
		t.Fatal("docs_tracked missing")
	}
	if runGit(t, projDir, "ls-files", ".docs") != before {
		t.Fatal("index changed")
	}
}
