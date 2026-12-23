package server

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/henriquesakata/cerne/internal/project"
)

// F-0723 crit. 19: the ui hides the Dreaming screen and its signs unless the
// project's dream.enabled is on.
func TestProjectInfoCarriesTheDreamSwitch(t *testing.T) {
	t.Setenv("CERNE_CONFIG_DIR", t.TempDir())
	if newProjectInfo("p", "P", "").Dream {
		t.Error("dream is on with no project to read it from")
	}
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, ".cernerc"), []byte("[backend]\nurl = \""+t.TempDir()+"\"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if newProjectInfo("p", "P", dir).Dream {
		t.Error("dream is on in a project that never turned it on")
	}
	for _, v := range []string{"true", "false"} {
		if err := project.SetSetting(dir, "dream.enabled", project.ScopeProject, v); err != nil {
			t.Fatal(err)
		}
		if got := newProjectInfo("p", "P", dir).Dream; got != (v == "true") {
			t.Errorf("dream.enabled = %s: info.Dream = %v", v, got)
		}
	}
}
