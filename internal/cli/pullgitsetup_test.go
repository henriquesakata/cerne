package cli

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// lateGitProject is a project init'd outside git that then became a repository
// (the F-0644 path): no .gitignore, .gitattributes or driver yet.
func lateGitProject(t *testing.T) string {
	t.Helper()
	gitignoreEnv(t)
	projDir, _, _ := setupProject(t)
	runGit(t, projDir, "init", "-q", "-b", "main")
	return projDir
}

func pullSplit(t *testing.T, projDir string) (stdout, stderr string) {
	t.Helper()
	o, e, err := execCerneSplit(t, "pull", "--dir", projDir)
	if err != nil {
		t.Fatalf("pull: %v\n%s%s", err, o, e)
	}
	return o, e
}

// F-0644 crit. 1: the pull adds .docs/ by the init's rules.
func TestPullInstallsDocsIgnore(t *testing.T) {
	for _, c := range []struct{ name, before, want string }{
		{"absent", "", ".docs/\n"},
		{"without .docs/", "a\n", "a\n.docs/\n"},
		{"no final newline", "a", "a\n.docs/\n"},
		{"CRLF", "a\r\nb", "a\r\nb\r\n.docs/\r\n"},
	} {
		t.Run(c.name, func(t *testing.T) {
			projDir := lateGitProject(t)
			if c.before != "" {
				os.WriteFile(filepath.Join(projDir, ".gitignore"), []byte(c.before), 0o644)
			}
			pullSplit(t, projDir)
			if got := readFile(t, filepath.Join(projDir, ".gitignore")); got != c.want {
				t.Fatalf(".gitignore = %q, want %q", got, c.want)
			}
		})
	}
	t.Run("symlink is not written through", func(t *testing.T) {
		projDir := lateGitProject(t)
		target := filepath.Join(t.TempDir(), "shared")
		os.WriteFile(target, []byte("a\n"), 0o644)
		if err := os.Symlink(target, filepath.Join(projDir, ".gitignore")); err != nil {
			t.Skip("symlinks unavailable")
		}
		_, stderr := pullSplit(t, projDir)
		if got := readFile(t, target); got != "a\n" {
			t.Fatalf("wrote through the symlink: %q", got)
		}
		if !strings.Contains(stderr, "symlink") {
			t.Fatalf("no warning:\n%s", stderr)
		}
	})
}

// F-0644 crit. 2: the stderr line names each file written, and only those.
func TestPullSaysWhatItWrote(t *testing.T) {
	const tail = "): commit "
	t.Run("both", func(t *testing.T) {
		projDir := lateGitProject(t)
		_, stderr := pullSplit(t, projDir)
		for _, w := range []string{"cerne: installed cerne's git integration here (", `added .docs/ to .gitignore`, `added "docs.lock merge=cerne-lock" to .gitattributes`, tail + ".gitattributes and .gitignore"} {
			if !strings.Contains(stderr, w) {
				t.Fatalf("missing %q:\n%s", w, stderr)
			}
		}
	})
	t.Run("only .gitignore", func(t *testing.T) {
		projDir := lateGitProject(t)
		pullSplit(t, projDir)
		os.Remove(filepath.Join(projDir, ".gitignore"))
		_, stderr := pullSplit(t, projDir)
		if !strings.Contains(stderr, "added .docs/ to .gitignore") || strings.Contains(stderr, ".gitattributes") {
			t.Fatalf("stderr:\n%s", stderr)
		}
	})
	t.Run("only .gitattributes", func(t *testing.T) {
		projDir := lateGitProject(t)
		pullSplit(t, projDir)
		os.Remove(filepath.Join(projDir, ".gitattributes"))
		_, stderr := pullSplit(t, projDir)
		if !strings.Contains(stderr, `added "docs.lock merge=cerne-lock" to .gitattributes`) || strings.Contains(stderr, ".gitignore") {
			t.Fatalf("stderr:\n%s", stderr)
		}
	})
}

// F-0644 crit. 3: a complete integration is left alone, tracked .docs/ or not.
func TestPullLeavesACompleteIntegrationAlone(t *testing.T) {
	for _, tracked := range []bool{false, true} {
		name := "untracked"
		if tracked {
			name = "docs tracked"
		}
		t.Run(name, func(t *testing.T) {
			projDir := lateGitProject(t)
			pullSplit(t, projDir)
			if tracked {
				os.WriteFile(filepath.Join(projDir, ".docs", "x.md"), []byte("x"), 0o644)
				gitCommitAll(t, projDir)
			}
			files := []string{".gitignore", ".gitattributes", filepath.Join(".git", "config")}
			before := map[string]string{}
			for _, f := range files {
				before[f] = readFile(t, filepath.Join(projDir, f))
			}
			_, stderr := pullSplit(t, projDir)
			for _, f := range files {
				if readFile(t, filepath.Join(projDir, f)) != before[f] {
					t.Fatalf("%s changed", f)
				}
			}
			if strings.Contains(stderr, "installed cerne's git integration") {
				t.Fatalf("second pull announced a write:\n%s", stderr)
			}
		})
	}
}

// F-0644 crit. 4: init outside git + git init + pull == init inside git.
func TestPullLateGitEqualsInitInGit(t *testing.T) {
	a := lateGitProject(t)
	pullSplit(t, a)
	b, _, _ := setupGitProject(t)
	for _, f := range []string{".gitignore", ".gitattributes"} {
		if x, y := readFile(t, filepath.Join(a, f)), readFile(t, filepath.Join(b, f)); x != y {
			t.Fatalf("%s: late %q vs in-git %q", f, x, y)
		}
	}
	for _, k := range []string{"merge.cerne-lock.name", "merge.cerne-lock.driver"} {
		if x, y := runGit(t, a, "config", "--get", k), runGit(t, b, "config", "--get", k); x != y || x == "" {
			t.Fatalf("%s: late %q vs in-git %q", k, x, y)
		}
	}
}

// F-0644 crit. 7: tracked .docs/ gets the command, never a run of it.
func TestPullWarnsOfTrackedDocs(t *testing.T) {
	projDir := lateGitProject(t)
	pullSplit(t, projDir)
	os.WriteFile(filepath.Join(projDir, ".docs", "x.md"), []byte("x"), 0o644)
	gitCommitAll(t, projDir)
	before := runGit(t, projDir, "ls-files", ".docs")
	_, stderr := pullSplit(t, projDir)
	if !strings.Contains(stderr, "git tracks .docs/, the generated projection: run 'git rm -r --cached .docs/' and commit.") {
		t.Fatalf("stderr:\n%s", stderr)
	}
	if after := runGit(t, projDir, "ls-files", ".docs"); after != before {
		t.Fatalf("index changed:\n%s\nvs\n%s", before, after)
	}
}
