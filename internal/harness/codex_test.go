package harness

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/henriquesakata/cerne/internal/hooks"
)

const codexSandboxItemName = "codex: sandbox profile"

// codexHarnessProject: a fixture HOME and a project with a .cernerc whose
// backend is remote, so cerne needs only its cache folder opened.
func codexHarnessProject(t *testing.T) string {
	t.Helper()
	t.Setenv("HOME", t.TempDir())
	t.Setenv("CODEX_HOME", "")
	t.Setenv("CERNE_CACHE_DIR", "")
	t.Setenv("XDG_CACHE_HOME", "")
	proj := t.TempDir()
	writeFile(t, filepath.Join(proj, ".cernerc"), "project_id = \"demo\"\nbackend = \"git@example.com:o/r.git\"\n")
	return proj
}

// TestCodexSandboxItem (F-0563 crit. 5): with Codex detected, the inventory
// lists the sandbox profile with its state, path and fix.
func TestCodexSandboxItem(t *testing.T) { // F-0563 crit. 5
	proj := codexHarnessProject(t)
	if err := os.MkdirAll(filepath.Join(proj, ".codex"), 0o755); err != nil {
		t.Fatal(err)
	}
	check := func(want string) {
		t.Helper()
		it, ok := findItem(Inspect(Options{ProjDir: proj}), "providers", codexSandboxItemName)
		if !ok {
			t.Fatalf("item %q absent (want %s)", codexSandboxItemName, want)
		}
		if it.State != want {
			t.Errorf("state %q, want %q", it.State, want)
		}
		if it.Path != ".codex/config.toml" {
			t.Errorf("path %q", it.Path)
		}
		wantFix := ""
		if want != StateOK {
			wantFix = "cerne hook install --provider codex"
		}
		if it.Fix != wantFix {
			t.Errorf("fix %q, want %q", it.Fix, wantFix)
		}
		if len(it.Consumers) != 1 || it.Consumers[0] != "codex" {
			t.Errorf("consumers %v, want [codex]", it.Consumers)
		}
	}

	check(StateMissing)

	if _, err := hooks.InstallNetwork(proj, false, hooks.ProviderCodex); err != nil {
		t.Fatal(err)
	}
	check(StateOK)

	writeFile(t, filepath.Join(proj, ".codex", "config.toml"), "this is = = not toml\n")
	check(StateDivergent)
}

// TestCodexSandboxItemOmittedWhenNothingNeeded (F-0563 crit. 5): no .cernerc
// means no folder to open; with no project file there is nothing to report.
func TestCodexSandboxItemOmittedWhenNothingNeeded(t *testing.T) { // F-0563 crit. 5
	t.Setenv("HOME", t.TempDir())
	proj := t.TempDir()
	if err := os.MkdirAll(filepath.Join(proj, ".codex"), 0o755); err != nil {
		t.Fatal(err)
	}
	if _, ok := findItem(Inspect(Options{ProjDir: proj}), "providers", codexSandboxItemName); ok {
		t.Fatal("sandbox item listed for a project that needs no folder and has no config.toml")
	}
}

// TestCodexSandboxItemAbsentWhenNotDetected (F-0563 crit. 7): no .codex dir,
// no item.
func TestCodexSandboxItemAbsentWhenNotDetected(t *testing.T) { // F-0563 crit. 7
	proj := codexHarnessProject(t)
	if _, ok := findItem(Inspect(Options{ProjDir: proj}), "providers", codexSandboxItemName); ok {
		t.Fatal("codex sandbox item listed for a project without .codex/")
	}
}
