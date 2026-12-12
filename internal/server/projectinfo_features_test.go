package server

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/henriquesakata/cerne/internal/project"
)

// F-0589 crit. 1, 9: /api/projects carries features.enabled, on by default
// (also with no project dir), off when the project turns it off, on again after.
func TestProjectInfoFeatures(t *testing.T) {
	t.Setenv("CERNE_CONFIG_DIR", t.TempDir())
	if !newProjectInfo("p", "P", "").Features {
		t.Error("no projDir: features = false, want on")
	}
	dir := t.TempDir()
	cfg := "[backend]\nurl = \"" + t.TempDir() + "\"\n"
	if err := os.WriteFile(filepath.Join(dir, ".cernerc"), []byte(cfg), 0o644); err != nil {
		t.Fatal(err)
	}
	if !newProjectInfo("p", "P", dir).Features {
		t.Error("unset: features = false, want on")
	}
	if err := project.SetSetting(dir, "features.enabled", project.ScopeProject, "false"); err != nil {
		t.Fatal(err)
	}
	if newProjectInfo("p", "P", dir).Features {
		t.Error("features.enabled=false: features = true, want off")
	}
	if err := project.SetSetting(dir, "features.enabled", project.ScopeProject, "true"); err != nil {
		t.Fatal(err)
	}
	if !newProjectInfo("p", "P", dir).Features {
		t.Error("features.enabled=true: features = false, want on")
	}
}
