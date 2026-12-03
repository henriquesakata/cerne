package cli

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/henriquesakata/cerne/internal/project"
)

// TestSettingsPinBranchThroughCLI: the dotless key goes through set, get, list
// and unset like any other. F-0551 crit. 3, F-0551 crit. 4
func TestSettingsPinBranchThroughCLI(t *testing.T) {
	projDir, _ := settingsProject(t, "[mindmap]\nenabled = true\n")
	if out, err := execCerne(t, "settings", "set", "pin_branch", "main", "--scope", "project", "--dir", projDir); err != nil {
		t.Fatalf("set: %v\n%s", err, out)
	}
	raw, err := os.ReadFile(filepath.Join(projDir, ".cernerc"))
	if err != nil {
		t.Fatal(err)
	}
	if text := string(raw); !strings.Contains(text, "pin_branch = \"main\"\n") || !strings.Contains(text, "autocommit_lock = true\n") ||
		strings.Index(text, "pin_branch") > strings.Index(text, "[mindmap]") {
		t.Errorf(".cernerc lacks the root keys above [mindmap]:\n%s", text)
	}
	if out, err := execCerne(t, "settings", "get", "pin_branch", "--dir", projDir); err != nil || out != "main\n" {
		t.Errorf("get = %q (%v), want main", out, err)
	}
	if w := settingsJSON(t, projDir)["pin_branch"]; w.Value != "main" || w.Origin != project.ScopeProject {
		t.Errorf("pin_branch = %v from %s, want main from project", w.Value, w.Origin)
	}
	if out, err := execCerne(t, "settings", "unset", "pin_branch", "--scope", "project", "--dir", projDir); err != nil {
		t.Fatalf("unset: %v\n%s", err, out)
	}
	raw, _ = os.ReadFile(filepath.Join(projDir, ".cernerc"))
	if text := string(raw); strings.Contains(text, "pin_branch") || !strings.Contains(text, "autocommit_lock = true") {
		t.Errorf("after unset .cernerc = \n%s\nwant no pin_branch and autocommit_lock kept", text)
	}
}
