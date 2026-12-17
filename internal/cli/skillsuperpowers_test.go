package cli

import (
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/henriquesakata/cerne/internal/project"
	"github.com/henriquesakata/cerne/internal/skills"
)

var superpowersSkillNames = []string{"cerne-brainstorming", "cerne-writing-plans"}

// superpowersProject is a .cernerc folder with Cursor detected; it returns the
// folder and the .cernerc bytes as written.
func superpowersProject(t *testing.T) (dir string, cernerc []byte) {
	t.Helper()
	dir = t.TempDir()
	if err := project.SaveConfig(dir, project.Config{ProjectID: "p", Backend: "/tmp/b"}); err != nil {
		t.Fatal(err)
	}
	// Claude Code and Cursor: without .claude/ the default agent set leaves
	// Claude Code out, and without .claude/skills the project is Cursor-only
	// (F-0630, F-0527).
	for _, d := range []string{".claude/skills", ".cursor"} {
		if err := os.MkdirAll(filepath.Join(dir, d), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	raw, err := os.ReadFile(filepath.Join(dir, ".cernerc"))
	if err != nil {
		t.Fatal(err)
	}
	return dir, raw
}

// TestPullRenewsSuperpowersSkillsOnlyWhenChosen: the pull's skill renewal
// deletes a copy of an optional skill in a project that did not choose it (a
// leftover of a choice turned off elsewhere, F-0544), and rewrites it in one
// that did.
func TestPullRenewsSuperpowersSkillsOnlyWhenChosen(t *testing.T) { // F-0542 crit. 2
	// F-0544 crit. 6: the leftover half.
	projDir, _, _ := setupProject(t)
	dst := filepath.Join(projDir, ".claude", "skills", "cerne-brainstorming", "SKILL.md")
	plant := func() {
		t.Helper()
		if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(dst, []byte("edited"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	plant()
	out, err := execCerne(t, "pull", "--dir", projDir, "--sync-skills")
	if err != nil {
		t.Fatalf("pull: %v\n%s", err, out)
	}
	if _, err := os.Stat(filepath.Dir(dst)); !os.IsNotExist(err) {
		t.Fatalf("pull left cerne-brainstorming in a project that did not choose it (stat %v)", err)
	}
	if !strings.Contains(out, "cerne-brainstorming: removed in .claude/skills/cerne-brainstorming") {
		t.Errorf("pull output does not report the removal:\n%s", out)
	}
	if _, err := os.Stat(filepath.Join(projDir, ".claude", "skills", "cerne-writing-plans")); !os.IsNotExist(err) {
		t.Fatalf("pull created cerne-writing-plans without the choice (stat %v)", err)
	}

	if out, err := execCerne(t, "skill", "install", "--dir", projDir, "--superpowers"); err != nil {
		t.Fatalf("skill install --superpowers: %v\n%s", err, out)
	}
	plant()
	out, err = execCerne(t, "pull", "--dir", projDir, "--sync-skills")
	if err != nil {
		t.Fatalf("pull: %v\n%s", err, out)
	}
	if disk, _ := os.ReadFile(dst); string(disk) == "edited" {
		t.Fatalf("pull did not renew cerne-brainstorming in the project that chose it:\n%s", out)
	}
	if !strings.Contains(out, "cerne-brainstorming: updated in .claude/skills/cerne-brainstorming") {
		t.Errorf("pull output does not report the renewal:\n%s", out)
	}
}

// TestSessionStartRenewsSuperpowersSkill: with sync_skills on, the session
// start rewrites an optional skill that alone went stale, the canonical
// ones being current.
func TestSessionStartRenewsSuperpowersSkill(t *testing.T) { // F-0542 crit. 2
	dir, _ := superpowersProject(t)
	if out, err := execCerne(t, "skill", "install", "--dir", dir, "--superpowers"); err != nil {
		t.Fatalf("skill install --superpowers: %v\n%s", err, out)
	}
	dst := filepath.Join(dir, ".claude", "skills", "cerne-writing-plans", "SKILL.md")
	if err := os.WriteFile(dst, []byte("edited"), 0o644); err != nil {
		t.Fatal(err)
	}
	notice := staleManagedNotice(dir, true)
	if disk, _ := os.ReadFile(dst); string(disk) == "edited" {
		t.Fatalf("session start left the stale cerne-writing-plans; notice:\n%s", notice)
	}
	if !strings.Contains(notice, "cerne-writing-plans") {
		t.Errorf("notice does not name the renewed skill:\n%s", notice)
	}
}

// TestSessionStartRemovesLeftoverSuperpowersSkill: with sync_skills on and
// the choice off, the session start deletes an optional skill folder a
// clone kept after the choice was turned off elsewhere, and says so.
func TestSessionStartRemovesLeftoverSuperpowersSkill(t *testing.T) { // F-0544 crit. 6
	dir, _ := superpowersProject(t)
	if out, err := execCerne(t, "skill", "install", "--dir", dir); err != nil {
		t.Fatalf("skill install: %v\n%s", err, out)
	}
	dst := filepath.Join(dir, ".claude", "skills", "cerne-writing-plans", "SKILL.md")
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(dst, []byte("left over"), 0o644); err != nil {
		t.Fatal(err)
	}
	notice := staleManagedNotice(dir, true)
	if _, err := os.Stat(filepath.Dir(dst)); !os.IsNotExist(err) {
		t.Fatalf("session start left cerne-writing-plans (stat %v); notice:\n%s", err, notice)
	}
	if !strings.Contains(notice, "cerne-writing-plans") {
		t.Errorf("notice does not name the deleted skill:\n%s", notice)
	}
}

// TestSessionStartSyncsSuperpowersWithoutSyncSkills: with the automatic
// refresh on (the default) and sync_skills off, the session start installs
// the two skills a pulled .cernerc chose and deletes them once it reads off,
// and leaves an edited canonical guide alone (F-0544).
func TestSessionStartSyncsSuperpowersWithoutSyncSkills(t *testing.T) { // F-0544 crit. 6
	dir, _ := superpowersProject(t)
	if out, err := execCerne(t, "skill", "install", "--dir", dir); err != nil {
		t.Fatalf("skill install: %v\n%s", err, out)
	}
	guide := filepath.Join(dir, ".claude", "skills", "cerne-authoring", "SKILL.md")
	if err := os.WriteFile(guide, []byte("edited"), 0o644); err != nil {
		t.Fatal(err)
	}
	optional := []string{
		filepath.Join(dir, ".claude", "skills", "cerne-brainstorming", "SKILL.md"),
		filepath.Join(dir, ".cursor", "skills", "cerne-writing-plans", "SKILL.md"),
	}
	// What a git pull of a teammate's .cernerc brings.
	if err := project.SetSuperpowersSkills(dir, true); err != nil {
		t.Fatal(err)
	}
	notice := staleManagedNotice(dir, false)
	for _, p := range optional {
		if _, err := os.Stat(p); err != nil {
			t.Errorf("choice on: %s not installed by the session start: %v\n%s", p, err, notice)
		}
	}
	if !strings.Contains(notice, "cerne-brainstorming") {
		t.Errorf("notice does not name the installed skill:\n%s", notice)
	}
	if disk, _ := os.ReadFile(guide); string(disk) != "edited" {
		t.Errorf("the session start rewrote the edited canonical guide")
	}

	if err := project.SetSuperpowersSkills(dir, false); err != nil {
		t.Fatal(err)
	}
	notice = staleManagedNotice(dir, false)
	for _, p := range optional {
		if _, err := os.Stat(filepath.Dir(p)); !os.IsNotExist(err) {
			t.Errorf("choice off: %s left by the session start (stat %v)\n%s", filepath.Dir(p), err, notice)
		}
	}
	if !strings.Contains(notice, "cerne-brainstorming") {
		t.Errorf("notice does not name the deleted skill:\n%s", notice)
	}
}

// TestSkillInstallSuperpowersInstallsBoth: the flag installs both skills in
// .claude/skills and in the detected agent's folder, and says so.
func TestSkillInstallSuperpowersInstallsBoth(t *testing.T) { // F-0542 crit. 1
	// F-0544 crit. 5: the same effect, now through skills.SetSuperpowers.
	dir, _ := superpowersProject(t)
	out, err := execCerne(t, "skill", "install", "--dir", dir, "--superpowers")
	if err != nil {
		t.Fatalf("skill install --superpowers: %v\n%s", err, out)
	}
	for _, root := range []string{".claude/skills", ".cursor/skills"} {
		for _, name := range superpowersSkillNames {
			for _, f := range []string{"SKILL.md", "LICENSE"} {
				if _, err := os.Stat(filepath.Join(dir, filepath.FromSlash(root), name, f)); err != nil {
					t.Errorf("%s/%s/%s not installed: %v", root, name, f, err)
				}
			}
			if want := name + ": created in " + root + "/" + name; !strings.Contains(out, want) {
				t.Errorf("output missing %q:\n%s", want, out)
			}
		}
	}
}

// TestSkillInstallSuperpowersOffKeepsChoiceWhenADeleteFails: the folders go
// first and the choice only after every one of them is gone, so a folder
// that cannot be deleted leaves the choice on (and renewed) instead of an
// orphan nothing renews.
func TestSkillInstallSuperpowersOffKeepsChoiceWhenADeleteFails(t *testing.T) { // F-0542 crit. 3
	// F-0544 crit. 5: the same effect, now through skills.SetSuperpowers.
	if runtime.GOOS == "windows" || os.Geteuid() == 0 {
		t.Skip("needs a folder this user cannot delete from")
	}
	dir, _ := superpowersProject(t)
	if out, err := execCerne(t, "skill", "install", "--dir", dir, "--superpowers"); err != nil {
		t.Fatalf("skill install --superpowers: %v\n%s", err, out)
	}
	locked := filepath.Join(dir, ".cursor", "skills")
	if err := os.Chmod(locked, 0o555); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.Chmod(locked, 0o755) })
	out, err := execCerne(t, "skill", "install", "--dir", dir, "--superpowers=false")
	if !errors.Is(err, skills.ErrOptionalLeft) {
		t.Fatalf("--superpowers=false with an undeletable folder: err = %v, want ErrOptionalLeft\n%s", err, out)
	}
	if !project.SuperpowersSkills(dir) {
		t.Fatalf("the choice was removed although a folder is still there:\n%s", out)
	}
}

// TestSkillInstallSuperpowersChoice: --superpowers records the choice in
// .cernerc, --superpowers=false deletes both skill folders wherever cerne
// delivers skills and takes the choice back out; without the flag the
// .cernerc is left as it was.
func TestSkillInstallSuperpowersChoice(t *testing.T) { // F-0542 crit. 1, 3
	// F-0544 crit. 5: the same effect, now through skills.SetSuperpowers.
	dir, before := superpowersProject(t)
	if out, err := execCerne(t, "skill", "install", "--dir", dir); err != nil {
		t.Fatalf("skill install: %v\n%s", err, out)
	}
	if raw, _ := os.ReadFile(filepath.Join(dir, ".cernerc")); string(raw) != string(before) {
		t.Fatalf("skill install without the flag changed .cernerc:\n%s", raw)
	}

	if out, err := execCerne(t, "skill", "install", "--dir", dir, "--superpowers"); err != nil {
		t.Fatalf("skill install --superpowers: %v\n%s", err, out)
	}
	if !project.SuperpowersSkills(dir) {
		raw, _ := os.ReadFile(filepath.Join(dir, ".cernerc"))
		t.Fatalf("--superpowers did not record the choice:\n%s", raw)
	}

	// Folders on disk, whoever wrote them: the removal takes them all.
	for _, root := range []string{".claude/skills", ".cursor/skills", ".agents/skills"} {
		for _, name := range superpowersSkillNames {
			p := filepath.Join(dir, filepath.FromSlash(root), name)
			if err := os.MkdirAll(p, 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(p, "SKILL.md"), []byte("x"), 0o644); err != nil {
				t.Fatal(err)
			}
		}
	}
	out, err := execCerne(t, "skill", "install", "--dir", dir, "--superpowers=false")
	if err != nil {
		t.Fatalf("skill install --superpowers=false: %v\n%s", err, out)
	}
	if raw, _ := os.ReadFile(filepath.Join(dir, ".cernerc")); string(raw) != string(before) {
		t.Fatalf("--superpowers=false left .cernerc as:\n%s\nwant:\n%s", raw, before)
	}
	for _, root := range []string{".claude/skills", ".cursor/skills", ".agents/skills"} {
		for _, name := range superpowersSkillNames {
			if _, err := os.Stat(filepath.Join(dir, filepath.FromSlash(root), name)); !os.IsNotExist(err) {
				t.Errorf("%s/%s still on disk (stat %v)", root, name, err)
			}
		}
	}
	if !strings.Contains(out, "cerne-brainstorming: removed in .claude/skills/cerne-brainstorming") {
		t.Errorf("output does not say what it removed:\n%s", out)
	}
	if _, err := os.Stat(filepath.Join(dir, ".claude", "skills", "cerne-authoring", "SKILL.md")); err != nil {
		t.Errorf("the canonical guide went with the removal: %v", err)
	}
}

// TestSettingsSetSuperpowersMovesTheFolders: cerne settings set turns the
// skills on and installs them, saying so; unset deletes them and gives the
// .cernerc back as it was (F-0544).
func TestSettingsSetSuperpowersMovesTheFolders(t *testing.T) { // F-0544 crit. 2, 3
	dir, before := superpowersProject(t)
	out, err := execCerne(t, "settings", "set", "skills.superpowers", "true", "--scope", "project", "--dir", dir)
	if err != nil {
		t.Fatalf("settings set: %v\n%s", err, out)
	}
	for _, root := range []string{".claude/skills", ".cursor/skills"} {
		for _, name := range superpowersSkillNames {
			if _, err := os.Stat(filepath.Join(dir, filepath.FromSlash(root), name, "SKILL.md")); err != nil {
				t.Errorf("%s/%s not installed: %v", root, name, err)
			}
		}
	}
	if !strings.Contains(out, "cerne-brainstorming: created in .claude/skills/cerne-brainstorming") {
		t.Errorf("settings set does not say what it installed:\n%s", out)
	}
	out, err = execCerne(t, "settings", "unset", "skills.superpowers", "--scope", "project", "--dir", dir)
	if err != nil {
		t.Fatalf("settings unset: %v\n%s", err, out)
	}
	for _, root := range []string{".claude/skills", ".cursor/skills"} {
		for _, name := range superpowersSkillNames {
			if _, err := os.Stat(filepath.Join(dir, filepath.FromSlash(root), name)); !os.IsNotExist(err) {
				t.Errorf("%s/%s still on disk (stat %v)", root, name, err)
			}
		}
	}
	if !strings.Contains(out, "cerne-brainstorming: removed in .claude/skills/cerne-brainstorming") {
		t.Errorf("settings unset does not say what it removed:\n%s", out)
	}
	if raw, _ := os.ReadFile(filepath.Join(dir, ".cernerc")); string(raw) != string(before) {
		t.Errorf("unset left .cernerc as:\n%s\nwant:\n%s", raw, before)
	}
}
