package cli

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/go-git/go-git/v5"
)

// F-0769 crit. 9: cerne update and the automatic refresh apply the install's
// rule to the Copilot extension and say what happened to it.
func TestRenewalSaysWhatHappenedToTheCopilotExtension(t *testing.T) {
	published, err := os.ReadFile("../hooks/testdata/published-extension.mjs")
	if err != nil {
		t.Fatal(err)
	}
	const rel = ".github/extensions/cerne/extension.mjs"
	for _, tc := range []struct {
		name    string
		tracked bool
		args    []string
		want    []string
	}{
		{"update removes", false, []string{"update", "--files-only"}, []string{"copilot: extension: removed"}},
		{"update keeps", true, []string{"update", "--files-only"}, []string{"copilot: extension: skipped", "git rm " + rel}},
		{"refresh removes", false, []string{"next"}, []string{"copilot: extension: removed"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			projDir, _, _ := setupProject(t)
			t.Setenv("HOME", t.TempDir())
			for _, args := range [][]string{{"hook", "install", "--provider", "copilot"}, {"skill", "install", "--provider", "copilot"}} {
				if out, err := execCerne(t, append(args, "--dir", projDir)...); err != nil {
					t.Fatalf("%v: %v\n%s", args, err, out)
				}
			}
			file := filepath.Join(projDir, filepath.FromSlash(rel))
			if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(file, published, 0o644); err != nil {
				t.Fatal(err)
			}
			if tc.tracked {
				repo, err := git.PlainInit(projDir, false)
				if err != nil {
					t.Fatal(err)
				}
				wt, err := repo.Worktree()
				if err != nil {
					t.Fatal(err)
				}
				if _, err := wt.Add(rel); err != nil {
					t.Fatal(err)
				}
			}
			if tc.args[0] == "next" { // something to renew: the extension alone triggers nothing
				if err := os.Remove(filepath.Join(projDir, ".github", "instructions", "cerne-review.instructions.md")); err != nil {
					t.Fatal(err)
				}
			}
			out, err := execCerne(t, append(tc.args, "--dir", projDir)...)
			if err != nil {
				t.Fatalf("%v: %v\n%s", tc.args, err, out)
			}
			for _, w := range tc.want {
				if !strings.Contains(out, w) {
					t.Errorf("output lacks %q:\n%s", w, out)
				}
			}
			if _, err := os.Stat(file); os.IsNotExist(err) == tc.tracked {
				t.Errorf("extension on disk = %v, tracked = %v", err, tc.tracked)
			}
		})
	}
}
