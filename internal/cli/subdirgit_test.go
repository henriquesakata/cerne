package cli

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/henriquesakata/cerne/internal/app"
)

// subdirProject inits a project in repo/app, a subfolder of a git repository.
func subdirProject(t *testing.T) (top, projDir string) {
	t.Helper()
	gitignoreEnv(t)
	top = t.TempDir()
	runGit(t, top, "init", "-q", "-b", "main")
	projDir = filepath.Join(top, "app")
	if err := os.Mkdir(projDir, 0o755); err != nil {
		t.Fatal(err)
	}
	out, err := execInit(t, "--name", "app", "--backend", newOrigin(t), "--dir", projDir)
	if err != nil {
		t.Fatalf("init: %v\n%s", err, out)
	}
	return top, projDir
}

// B-0125: init in a repository's subfolder writes the merge integration at the
// repository top (path relative to it), registers the driver and pins docs.lock.
func TestInitInSubfolderInstallsMergeIntegration(t *testing.T) {
	top, projDir := subdirProject(t)
	if got := readFile(t, filepath.Join(top, ".gitattributes")); got != "app/docs.lock merge=cerne-lock\n" {
		t.Fatalf("top .gitattributes = %q", got)
	}
	if _, err := os.Stat(filepath.Join(projDir, ".gitattributes")); err == nil {
		t.Fatal("wrote .gitattributes inside the subfolder")
	}
	if got := strings.TrimSpace(runGit(t, top, "config", "--get", "merge.cerne-lock.driver")); got == "" {
		t.Fatal("driver not registered")
	}
	if !strings.Contains(readFile(t, filepath.Join(projDir, ".cernerc")), `pin_branch = "main"`) {
		t.Fatalf(".cernerc lacks pin_branch:\n%s", readFile(t, filepath.Join(projDir, ".cernerc")))
	}
	// the pin really restricts: another branch must not write docs.lock
	runGit(t, top, "-c", "user.name=t", "-c", "user.email=t@t", "commit", "-q", "--allow-empty", "-m", "x")
	if !app.PinAllowed(projDir) {
		t.Fatal("pin not allowed on main")
	}
	runGit(t, top, "checkout", "-q", "-b", "feat")
	if app.PinAllowed(projDir) {
		t.Fatal("pin allowed on a feature branch: pin_branch is inert in a subfolder")
	}
}

// B-0125: next names what a subfolder project lacks and pull installs it.
func TestNextAndPullHealSubfolderProject(t *testing.T) {
	top, projDir := subdirProject(t)
	os.Remove(filepath.Join(top, ".gitattributes"))
	runGit(t, top, "config", "--remove-section", "merge.cerne-lock")
	want := "app/docs.lock merge=cerne-lock in .gitattributes, the cerne-lock merge driver"
	if out := nextText(t, projDir); !strings.Contains(out, want) {
		t.Fatalf("next does not name %q:\n%s", want, out)
	}
	pullSplit(t, projDir)
	if got := readFile(t, filepath.Join(top, ".gitattributes")); got != "app/docs.lock merge=cerne-lock\n" {
		t.Fatalf("top .gitattributes = %q", got)
	}
	if got := nextJSONOf(t, projDir).GitSetupMissing; len(got) != 0 {
		t.Fatalf("still missing after pull: %v", got)
	}
}
