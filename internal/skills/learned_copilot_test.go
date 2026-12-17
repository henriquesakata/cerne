package skills

import (
	"path/filepath"
	"testing"

	"github.com/henriquesakata/cerne/internal/hooks"
	"github.com/henriquesakata/cerne/internal/project"
)

func twoLearned() []Learned {
	return append(learnedItems(), Learned{ID: "N-0023", Title: "another golden path", Body: "Body.\n"})
}

// F-0630 crit. 5
func TestProjectSkillsDirFollowsTheAgents(t *testing.T) {
	tests := []struct {
		name  string
		files map[string]string
		want  string
	}{
		{"claude connected", map[string]string{".claude/skills/x/SKILL.md": "x", ".github/hooks/cerne.json": "{}"}, ".claude/skills"},
		{"claude wired by settings", map[string]string{".claude/settings.json": wiredSettings, ".github/hooks/cerne.json": "{}"}, ".claude/skills"},
		{"claude dir only, not wired", map[string]string{".claude/settings.local.json": "{}", ".github/hooks/cerne.json": "{}"}, ".claude/skills"},
		{"cursor without claude skills", map[string]string{".cursor/x": "x"}, ".cursor/skills"},
		{"copilot only", map[string]string{".github/hooks/cerne.json": "{}"}, ".github/skills"},
		{"nothing", nil, ".claude/skills"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			dir := t.TempDir()
			for rel, c := range tt.files {
				writeAt(t, dir, rel, c)
			}
			if got, want := ProjectSkillsDir(dir), filepath.Join(dir, filepath.FromSlash(tt.want)); got != want {
				t.Fatalf("ProjectSkillsDir = %q, want %q", got, want)
			}
		})
	}
}

// F-0630 crit. 5
func TestSyncLearnedCopilotOnly(t *testing.T) {
	dir := optInProject(t, true)
	writeAt(t, dir, ".github/hooks/cerne.json", "{}")

	res, err := SyncLearned(dir, twoLearned())
	if err != nil {
		t.Fatal(err)
	}
	if len(res) != 2 {
		t.Fatalf("results = %+v", res)
	}
	for _, r := range res {
		if !exists(dir, ".github/skills/"+r.Skill+"/SKILL.md") {
			t.Errorf("%s not in .github/skills", r.Skill)
		}
	}
	if exists(dir, ".claude") {
		t.Error(".claude must stay absent")
	}
	res, err = SyncLearned(dir, learnedItems())
	if err != nil {
		t.Fatal(err)
	}
	left := 0
	for _, r := range res {
		if r.Status == StatusRemoved {
			left++
		}
	}
	if left != 1 {
		t.Fatalf("pruned %d, want 1: %+v", left, res)
	}

	SyncOptional(dir, hooks.ProviderCopilot)
	for _, n := range []string{"cerne-brainstorming", "cerne-writing-plans"} {
		if !exists(dir, ".github/skills/"+n+"/SKILL.md") {
			t.Errorf("%s not created in .github/skills", n)
		}
	}
	if exists(dir, ".claude") {
		t.Error("SyncOptional created .claude")
	}
	if err := project.SetSuperpowersSkills(dir, false); err != nil {
		t.Fatal(err)
	}
	SyncOptional(dir, hooks.ProviderCopilot)
	for _, n := range []string{"cerne-brainstorming", "cerne-writing-plans"} {
		if exists(dir, ".github/skills/"+n) {
			t.Errorf("%s not removed with the choice off", n)
		}
	}
}

// F-0630 crit. 5
func TestSyncLearnedCursorAndCopilot(t *testing.T) {
	dir := t.TempDir()
	writeAt(t, dir, ".cursor/x", "x")
	writeAt(t, dir, ".github/hooks/cerne.json", "{}")

	res, err := SyncLearned(dir, twoLearned())
	if err != nil {
		t.Fatal(err)
	}
	if len(res) != 4 {
		t.Fatalf("results = %+v", res)
	}
	both := []string{".cursor/skills/", ".github/skills/"}
	for name := range WantLearned(twoLearned()) {
		for _, root := range both {
			if !exists(dir, root+name+"/SKILL.md") {
				t.Errorf("%s missing in %s", name, root)
			}
		}
	}
	if exists(dir, ".claude") {
		t.Error(".claude must stay absent")
	}
	if _, err := SyncLearned(dir, learnedItems()); err != nil {
		t.Fatal(err)
	}
	for name := range WantLearned(twoLearned()) {
		_, kept := WantLearned(learnedItems())[name]
		for _, root := range both {
			if exists(dir, root+name) != kept {
				t.Errorf("%s in %s: present=%v, want %v", name, root, !kept, kept)
			}
		}
	}
}
