package server

import (
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/henriquesakata/cerne/internal/project"
)

// TestSettingsSuperpowersMovesTheFolders: the settings screen's PUT true
// installs both skills, its PUT false and DELETE remove them and the choice,
// and a folder that cannot be deleted is a 409 whose text names it, with the
// choice kept (F-0544).
func TestSettingsSuperpowersMovesTheFolders(t *testing.T) { // F-0544 crit. 2, 3, 4
	h, projDir, _ := settingsBackend(t, "")
	skill := filepath.Join(projDir, ".claude", "skills", "cerne-brainstorming", "SKILL.md")
	put := func(value string) project.ResolvedSetting {
		t.Helper()
		var view project.SettingsView
		rec := doLocal(t, h, http.MethodPut, "/api/settings/skills.superpowers", `{"scope":"project","value":`+value+`}`, &view)
		if rec.Code != http.StatusOK {
			t.Fatalf("PUT %s: status %d: %s", value, rec.Code, rec.Body.String())
		}
		return resolvedByID(view)["skills.superpowers"]
	}
	if s := put("true"); s.Value != true || s.Origin != project.ScopeProject {
		t.Errorf("after PUT true: %v from %s", s.Value, s.Origin)
	}
	if _, err := os.Stat(skill); err != nil {
		t.Fatalf("PUT true did not install cerne-brainstorming: %v", err)
	}
	if s := put("false"); s.Value != false || s.Origin != project.OriginDefault {
		t.Errorf("after PUT false: %v from %s, want false from default", s.Value, s.Origin)
	}
	if _, err := os.Stat(filepath.Dir(skill)); !os.IsNotExist(err) {
		t.Fatalf("PUT false left cerne-brainstorming (stat %v)", err)
	}
	put("true")
	var view project.SettingsView
	if rec := doLocal(t, h, http.MethodDelete, "/api/settings/skills.superpowers?scope=project", "", &view); rec.Code != http.StatusOK {
		t.Fatalf("DELETE: status %d: %s", rec.Code, rec.Body.String())
	}
	if _, err := os.Stat(filepath.Dir(skill)); !os.IsNotExist(err) || project.SuperpowersSkills(projDir) {
		t.Fatalf("DELETE left the folder (stat %v) or the choice (%v)", err, project.SuperpowersSkills(projDir))
	}

	if runtime.GOOS == "windows" || os.Geteuid() == 0 {
		t.Skip("needs a folder this user cannot delete from")
	}
	put("true")
	locked := filepath.Join(projDir, ".claude", "skills")
	if err := os.Chmod(locked, 0o555); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.Chmod(locked, 0o755) })
	var body map[string]string
	rec := doLocal(t, h, http.MethodPut, "/api/settings/skills.superpowers", `{"scope":"project","value":false}`, &body)
	if rec.Code != http.StatusConflict || !strings.Contains(rec.Body.String(), ".claude/skills/cerne-brainstorming") {
		t.Fatalf("off with an undeletable folder: status %d, body %s; want 409 naming the folder", rec.Code, rec.Body.String())
	}
	if !project.SuperpowersSkills(projDir) {
		t.Error("the choice was removed although a folder is still there")
	}
}
