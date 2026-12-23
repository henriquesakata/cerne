package server

import (
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/henriquesakata/cerne/internal/project"
)

// F-0728 crit. 8: the settings endpoint carries, on the key that has one, the
// value another worktree keeps; no field without worktrees or difference.
func TestSettingsEndpointCarriesElsewhere(t *testing.T) {
	old := project.ElsewhereBudget
	project.ElsewhereBudget = time.Minute // never the real clock
	t.Cleanup(func() { project.ElsewhereBudget = old })
	h, projDir, _ := settingsBackend(t, "")
	get := func() string {
		t.Helper()
		rec := doJSON(t, h, http.MethodGet, "/api/settings", "", &map[string]any{})
		if rec.Code != http.StatusOK {
			t.Fatalf("status %d: %s", rec.Code, rec.Body.String())
		}
		return rec.Body.String()
	}
	if body := get(); strings.Contains(body, `"elsewhere"`) {
		t.Fatalf("elsewhere without worktrees: %s", body)
	}
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	wt := filepath.Join(root, "on")
	for _, args := range [][]string{{"init", "-q"}, {"add", ".cernerc"}, {"commit", "-q", "-m", "i"}, {"worktree", "add", "-q", "-b", "on", wt}} {
		cmd := exec.Command("git", append([]string{"-C", projDir, "-c", "user.name=t", "-c", "user.email=t@t", "-c", "commit.gpgsign=false"}, args...)...)
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
	if err := os.WriteFile(filepath.Join(wt, ".cernerc"), []byte("project_id = \"p\"\n[dream]\nenabled = true\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	var view project.SettingsView
	doJSON(t, h, http.MethodGet, "/api/settings", "", &view)
	for _, s := range view.Settings {
		switch {
		case s.ID == "dream.enabled":
			if len(s.Elsewhere) != 1 || s.Elsewhere[0].Value != true || s.Elsewhere[0].Dir != wt || s.Elsewhere[0].Branch != "on" {
				t.Errorf("dream.enabled elsewhere = %+v", s.Elsewhere)
			}
		case len(s.Elsewhere) != 0:
			t.Errorf("%s elsewhere = %+v", s.ID, s.Elsewhere)
		}
	}
}
