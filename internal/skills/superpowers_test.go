package skills

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/henriquesakata/cerne/internal/hooks"
	"github.com/henriquesakata/cerne/internal/project"
)

// optInProject is a folder with a .cernerc, opted into the Superpowers-based
// skills when chosen is true.
func optInProject(t *testing.T, chosen bool) string {
	t.Helper()
	dir := t.TempDir()
	body := "project_id = \"p\"\nbackend = \"/b\"\n"
	if chosen {
		body += "\n[skills]\nsuperpowers = true\n"
	}
	if err := os.WriteFile(filepath.Join(dir, ".cernerc"), []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	return dir
}

// TestInstallOptionalOnlyWithChoice: the project that chose gets both skills,
// every file of each, in .claude/skills and in each agent's skills folder;
// the one that did not gets none.
func TestInstallOptionalOnlyWithChoice(t *testing.T) { // F-0542 crit. 1, 2
	if got := len(Optional()); got != 2 {
		t.Fatalf("Optional() = %d skills, want 2", got)
	}
	agents := []hooks.Provider{hooks.ProviderCursor, hooks.ProviderCodex, hooks.ProviderGemini, hooks.ProviderCopilot}
	roots := []string{".claude/skills", ".cursor/skills", ".agents/skills", ".gemini/skills", ".github/skills"}

	off := optInProject(t, false)
	if _, err := Install(off, agents...); err != nil {
		t.Fatal(err)
	}
	for _, root := range roots {
		for _, s := range Optional() {
			if _, err := os.Stat(filepath.Join(off, filepath.FromSlash(root), s.Name)); !os.IsNotExist(err) {
				t.Errorf("no choice, yet %s/%s exists (stat %v)", root, s.Name, err)
			}
		}
	}

	on := optInProject(t, true)
	res, err := Install(on, agents...)
	if err != nil {
		t.Fatal(err)
	}
	for _, root := range roots {
		for _, s := range Optional() {
			want := map[string]string{"SKILL.md": s.Content}
			for _, r := range s.References {
				want[r.RelPath] = r.Content
			}
			for rel, content := range want {
				got, err := os.ReadFile(filepath.Join(on, filepath.FromSlash(root), s.Name, rel))
				if err != nil || string(got) != content {
					t.Errorf("%s/%s/%s: not the embedded file (%v)", root, s.Name, rel, err)
				}
			}
			if !slices.ContainsFunc(res, func(r Result) bool { return r.Skill == s.Name && r.Path == root+"/"+s.Name && r.Status == StatusCreated }) {
				t.Errorf("no created result for %s/%s", root, s.Name)
			}
		}
	}
}

// TestInstallRenewsOptionalAndStaleNamesIt: an edited copy is flagged stale
// and rewritten by the next install, only in the project that chose.
func TestInstallRenewsOptionalAndStaleNamesIt(t *testing.T) { // F-0542 crit. 2
	for _, chosen := range []bool{true, false} {
		dir := optInProject(t, chosen)
		dst := filepath.Join(dir, ".claude", "skills", "cerne-writing-plans", "SKILL.md")
		if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(dst, []byte("edited"), 0o644); err != nil {
			t.Fatal(err)
		}
		if _, err := Install(dir); err != nil {
			t.Fatal(err)
		}
		// Install made the canonical skills current: what Stale names now is the optional one only.
		if err := os.WriteFile(dst, []byte("edited"), 0o644); err != nil {
			t.Fatal(err)
		}
		if got := slices.Contains(Stale(dir), "cerne-writing-plans"); got != chosen {
			t.Errorf("chosen=%v: Stale names cerne-writing-plans = %v", chosen, got)
		}
		if _, err := Install(dir); err != nil {
			t.Fatal(err)
		}
		disk, _ := os.ReadFile(dst)
		if renewed := string(disk) != "edited"; renewed != chosen {
			t.Errorf("chosen=%v: install renewed the edited copy = %v", chosen, renewed)
		}
	}
}

// TestOptionalSkipsAgentWithoutSkillsDir: an agent entry with no skills
// folder never resolves to the project root, so a user folder there named
// like an optional skill is neither written into nor deleted.
func TestOptionalSkipsAgentWithoutSkillsDir(t *testing.T) { // F-0542 crit. 1, 3
	const fake hooks.Provider = "no-skills-dir"
	targets[fake] = target{}
	t.Cleanup(func() { delete(targets, fake) })
	dir := optInProject(t, true)
	mine := filepath.Join(dir, "cerne-brainstorming", "notes.md")
	if err := os.MkdirAll(filepath.Dir(mine), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(mine, []byte("mine"), 0o644); err != nil {
		t.Fatal(err)
	}
	if res := installOptional(dir, fake); len(res) != 0 {
		t.Errorf("installOptional for an agent without a skills folder = %+v, want nothing", res)
	}
	if _, err := os.Stat(filepath.Join(dir, "cerne-brainstorming", "SKILL.md")); !os.IsNotExist(err) {
		t.Errorf("a skill was written into the root folder cerne-brainstorming (stat %v)", err)
	}
	if _, err := RemoveOptional(dir); err != nil {
		t.Fatal(err)
	}
	if b, err := os.ReadFile(mine); err != nil || string(b) != "mine" {
		t.Fatalf("the user's root folder cerne-brainstorming was removed (%v)", err)
	}
}

// TestPluginSkipsOptionalSkills: the Claude Code plugin loads every
// <dir>/SKILL.md one level under internal/skills, so the optional skills sit
// one level deeper, where it does not look: a plugin user without the choice
// never gets them.
func TestPluginSkipsOptionalSkills(t *testing.T) { // F-0542 crit. 1
	entries, err := os.ReadDir(".")
	if err != nil {
		t.Fatal(err)
	}
	var loaded []string
	for _, e := range entries {
		if _, err := os.Stat(filepath.Join(e.Name(), "SKILL.md")); e.IsDir() && err == nil {
			loaded = append(loaded, e.Name())
		}
	}
	var canonical []string
	for _, s := range All() {
		canonical = append(canonical, s.Name)
	}
	slices.Sort(loaded)
	slices.Sort(canonical)
	if !slices.Equal(loaded, canonical) {
		t.Fatalf("skills the plugin loads = %v, want only the canonical %v", loaded, canonical)
	}
}

// TestSetSuperpowers: on records the choice; off deletes every optional
// folder, then the choice, and leaves the canonical guide; a folder it
// cannot delete keeps the choice and is named in the refusal, which is all
// the settings screen shows (F-0544).
func TestSetSuperpowers(t *testing.T) { // F-0544 crit. 3, 4
	dir := optInProject(t, false)
	if _, err := SetSuperpowers(dir, true); err != nil {
		t.Fatalf("SetSuperpowers(on): %v", err)
	}
	if !project.SuperpowersSkills(dir) {
		t.Fatal("on did not record the choice")
	}
	if _, err := Install(dir, hooks.ProviderCursor); err != nil {
		t.Fatal(err)
	}
	res, err := SetSuperpowers(dir, false)
	if err != nil {
		t.Fatalf("SetSuperpowers(off): %v", err)
	}
	if project.SuperpowersSkills(dir) {
		t.Fatal("off left the choice in .cernerc")
	}
	for _, root := range []string{".claude/skills", ".cursor/skills"} {
		for _, name := range optionalNames {
			if _, err := os.Stat(filepath.Join(dir, filepath.FromSlash(root), name)); !os.IsNotExist(err) {
				t.Errorf("%s/%s still on disk (stat %v)", root, name, err)
			}
			if !slices.ContainsFunc(res, func(r Result) bool { return r.Path == root+"/"+name && r.Status == StatusRemoved }) {
				t.Errorf("no removed result for %s/%s", root, name)
			}
		}
	}
	if _, err := os.Stat(filepath.Join(dir, ".claude", "skills", "cerne-authoring", "SKILL.md")); err != nil {
		t.Errorf("the canonical guide went with the removal: %v", err)
	}

	stuck := optInProject(t, true)
	target := t.TempDir()
	if err := os.MkdirAll(filepath.Join(target, "cerne-brainstorming"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(filepath.Join(stuck, ".cursor"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(target, filepath.Join(stuck, ".cursor", "skills")); err != nil {
		t.Skipf("no symlinks here: %v", err)
	}
	_, err = SetSuperpowers(stuck, false)
	if !errors.Is(err, ErrOptionalLeft) || !strings.Contains(err.Error(), ".cursor/skills/cerne-brainstorming") {
		t.Fatalf("off with a folder behind a symlink = %v, want ErrOptionalLeft naming .cursor/skills/cerne-brainstorming", err)
	}
	if !project.SuperpowersSkills(stuck) {
		t.Error("the choice was removed although a folder is still there")
	}
}
