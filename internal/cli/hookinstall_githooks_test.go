package cli

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/henriquesakata/cerne/internal/harness"
)

// B-0146: in a project with only Codex, the fix the harness prints for the
// missing git hooks installs them.
func TestHookInstallGitHooksWithoutClaude(t *testing.T) {
	projDir, _, _ := setupProject(t) // TestMain: CERNE_NO_CLI_DETECT, no claude on PATH
	t.Setenv("HOME", t.TempDir())
	initGitRepo(t, projDir, "main")
	if err := os.RemoveAll(filepath.Join(projDir, ".claude")); err != nil { // setupProject's init connects Claude Code
		t.Fatal(err)
	}
	if err := os.Mkdir(filepath.Join(projDir, ".codex"), 0o755); err != nil {
		t.Fatal(err)
	}

	slots := func() map[string]harness.Item {
		t.Helper()
		out, err := execCerne(t, "harness", "--json", "--dir", projDir)
		if err != nil {
			t.Fatalf("harness --json: %v\noutput: %s", err, out)
		}
		var inv harness.Inventory
		if err := json.Unmarshal([]byte(out), &inv); err != nil {
			t.Fatalf("output is not the inventory JSON: %v\n%s", err, out)
		}
		got := map[string]harness.Item{}
		for _, c := range inv.Classes {
			for _, it := range c.Items {
				if c.Name == "hooks" && (it.Name == "commit-msg" || it.Name == "prepare-commit-msg") {
					got[it.Name] = it
				}
			}
		}
		if len(got) != 2 {
			t.Fatalf("want both git slots, got %+v", got)
		}
		return got
	}

	for name, it := range slots() {
		if it.State != harness.StateMissing || it.Fix != "cerne hook install" {
			t.Fatalf("%s before = %+v, want missing with the fix", name, it)
		}
	}
	if out, err := execCerne(t, "hook", "install", "--dir", projDir); err != nil {
		t.Fatalf("hook install: %v\noutput: %s", err, out)
	}
	for name, it := range slots() {
		if it.State != harness.StateOK {
			t.Errorf("%s after hook install = %+v, want ok", name, it)
		}
	}
	if _, err := os.Stat(filepath.Join(projDir, ".claude")); !os.IsNotExist(err) {
		t.Errorf(".claude was created in a project without Claude Code: %v", err)
	}
}
