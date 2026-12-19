package skills

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func learnedItems() []Learned {
	return []Learned{
		{
			ID:         "N-0022",
			Title:      "cerne ui: processo vivo na 7717 serve UI velha",
			Body:       "Um processo `cerne ui` já em execução segue com o embed velho.\n\nMatar e reiniciar.\n",
			Components: []string{"ui", "install", "golden-path"},
			Skill:      "Restart a stale ui",
		},
	}
}

func TestSyncLearnedCreatesUpdatesRemoves(t *testing.T) {
	dir := t.TempDir()

	res, err := SyncLearned(dir, learnedItems())
	if err != nil {
		t.Fatalf("SyncLearned: %v", err)
	}
	if len(res) != 1 || res[0].Status != StatusCreated {
		t.Fatalf("first sync = %+v, want 1 created", res)
	}
	dst := filepath.Join(dir, ".claude", "skills", res[0].Skill, "SKILL.md")
	if !strings.HasPrefix(res[0].Skill, "learned-") {
		t.Fatalf("skill dir %q missing learned- prefix", res[0].Skill)
	}
	got, err := os.ReadFile(dst)
	if err != nil {
		t.Fatalf("read generated: %v", err)
	}
	content := string(got)
	for _, want := range []string{
		"name: " + res[0].Skill,
		"description:",
		"N-0022",
		"cerne skill sync",
		"processo vivo na 7717",
	} {
		if !strings.Contains(content, want) {
			t.Errorf("generated skill missing %q", want)
		}
	}

	// Idempotent: same items → unchanged.
	res, err = SyncLearned(dir, learnedItems())
	if err != nil {
		t.Fatalf("second sync: %v", err)
	}
	if len(res) != 1 || res[0].Status != StatusUnchanged {
		t.Fatalf("second sync = %+v, want 1 unchanged", res)
	}

	// Changed body → updated.
	items := learnedItems()
	items[0].Body = "Corpo revisado.\n"
	res, err = SyncLearned(dir, items)
	if err != nil {
		t.Fatalf("third sync: %v", err)
	}
	if len(res) != 1 || res[0].Status != StatusUpdated {
		t.Fatalf("third sync = %+v, want 1 updated", res)
	}

	// Item gone → generated dir removed.
	res, err = SyncLearned(dir, nil)
	if err != nil {
		t.Fatalf("empty sync: %v", err)
	}
	if len(res) != 1 || res[0].Status != StatusRemoved {
		t.Fatalf("empty sync = %+v, want 1 removed", res)
	}
	if _, err := os.Stat(filepath.Dir(dst)); !os.IsNotExist(err) {
		t.Fatalf("generated dir still present after removal sync")
	}
}

// TestSyncLearnedCursorOnly (F-0527 crit. 4): without .claude/skills, golden paths
// materialize under .cursor/skills/.
func TestSyncLearnedCursorOnly(t *testing.T) {
	// F-0527 crit. 4
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, ".cursor"), 0o755); err != nil {
		t.Fatal(err)
	}
	res, err := SyncLearned(dir, learnedItems())
	if err != nil {
		t.Fatalf("SyncLearned: %v", err)
	}
	if len(res) != 1 || res[0].Status != StatusCreated {
		t.Fatalf("sync = %+v", res)
	}
	dst := filepath.Join(dir, ".cursor", "skills", res[0].Skill, "SKILL.md")
	if _, err := os.Stat(dst); err != nil {
		t.Fatalf("cursor learned skill: %v", err)
	}
	if _, err := os.Stat(filepath.Join(dir, ".claude", "skills")); !os.IsNotExist(err) {
		t.Fatal(".claude/skills should not be created")
	}
}

// TestSyncLearnedPrunesManagedCursorCopy (F-0527 crit. 4): when both trees
// exist, managed learned-* copies are removed from .cursor/skills/.
func TestSyncLearnedPrunesManagedCursorCopy(t *testing.T) {
	// F-0527 crit. 4
	dir := t.TempDir()
	if _, err := Install(dir); err != nil {
		t.Fatal(err)
	}
	name := learnedPrefix + "stale-copy"
	managed := filepath.Join(dir, ".cursor", "skills", name, "SKILL.md")
	if err := os.MkdirAll(filepath.Dir(managed), 0o755); err != nil {
		t.Fatal(err)
	}
	body := "---\nname: x\n---\n\n> Generated from N-0001 by `cerne skill sync`\n"
	if err := os.WriteFile(managed, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	foreign := filepath.Join(dir, ".cursor", "skills", learnedPrefix+"user-owned", "SKILL.md")
	if err := os.MkdirAll(filepath.Dir(foreign), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(foreign, []byte("hand-written\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	res, err := SyncLearned(dir, learnedItems())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(managed); !os.IsNotExist(err) {
		t.Fatal("managed copy should be pruned from .cursor/skills")
	}
	if _, err := os.Stat(foreign); err != nil {
		t.Fatal("user-owned learned skill must remain in .cursor/skills")
	}
	if len(res) != 1 {
		t.Fatalf("sync = %+v", res)
	}
	claudePath := filepath.Join(dir, ".claude", "skills", res[0].Skill, "SKILL.md")
	if _, err := os.Stat(claudePath); err != nil {
		t.Fatal("learned skill should live under .claude/skills when both exist")
	}
}

func TestSyncLearnedLeavesForeignSkillsAlone(t *testing.T) {
	dir := t.TempDir()
	if _, err := Install(dir); err != nil {
		t.Fatalf("Install: %v", err)
	}
	userSkill := filepath.Join(dir, ".claude", "skills", "my-own", "SKILL.md")
	if err := os.MkdirAll(filepath.Dir(userSkill), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(userSkill, []byte("mine\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	if _, err := SyncLearned(dir, nil); err != nil {
		t.Fatalf("SyncLearned: %v", err)
	}
	for _, keep := range []string{
		filepath.Join(dir, ".claude", "skills", "cerne-authoring", "SKILL.md"),
		filepath.Join(dir, ".claude", "skills", "cerne-self-learning", "SKILL.md"),
		userSkill,
	} {
		if _, err := os.Stat(keep); err != nil {
			t.Errorf("foreign skill touched by sync: %v", err)
		}
	}
}

// F-0663 crit. 6: the description is the entity title and nothing else; the
// body and the provenance notice keep the id.
func TestLearnedDescriptionIsTheTitle(t *testing.T) {
	dir := t.TempDir()
	res, err := SyncLearned(dir, learnedItems())
	if err != nil || len(res) != 1 {
		t.Fatalf("sync: %v %+v", err, res)
	}
	if res[0].Skill != "learned-restart-a-stale-ui" {
		t.Fatalf("folder = %q, want learned-restart-a-stale-ui", res[0].Skill)
	}
	raw, _ := os.ReadFile(filepath.Join(dir, ".claude", "skills", res[0].Skill, "SKILL.md"))
	want := "---\nname: learned-restart-a-stale-ui\ndescription: \"cerne ui: processo vivo na 7717 serve UI velha\"\n---\n\n# cerne ui: processo vivo na 7717 serve UI velha\n\n> Generated from N-0022 by `cerne skill sync`"
	if !strings.HasPrefix(string(raw), want) {
		t.Fatalf("SKILL.md head = %q", raw)
	}
	for _, gone := range []string{"Applies to", "harvested"} {
		if strings.Contains(string(raw), gone) {
			t.Errorf("description still carries %q", gone)
		}
	}
	if !strings.Contains(string(raw), "Matar e reiniciar.") {
		t.Error("body lost")
	}
}

// F-0663 crit. 1: an entity without a promotion name is no skill, whatever its
// components say.
func TestGoldenPathAloneIsNoSkill(t *testing.T) {
	items := learnedItems()
	items[0].Skill = ""
	if got := WantLearned(items); len(got) != 0 {
		t.Fatalf("want = %v, want none", got)
	}
}

// F-0663 crit. 3: two promoted entities that map to one folder do not
// overwrite each other: the lower id keeps it and the other is reported.
func TestWantLearnedKeepsLowerIDOnCollision(t *testing.T) {
	items := []Learned{
		{ID: "N-0009", Title: "Nine", Body: "b9", Skill: "Tag a release"},
		{ID: "N-0002", Title: "Two", Body: "b2", Skill: "tag-a-release"},
	}
	want := WantLearned(items)
	if len(want) != 1 || !strings.Contains(want["learned-tag-a-release"], "N-0002") {
		t.Fatalf("want = %v, want the folder held by N-0002", want)
	}
	warns := LearnedCollisions(items)
	if len(warns) != 1 || !strings.Contains(warns[0], "N-0009") || !strings.Contains(warns[0], "N-0002") {
		t.Fatalf("warnings = %v", warns)
	}
	if len(LearnedCollisions(items[:1])) != 0 {
		t.Fatal("a lone entity was reported")
	}
}

// F-0663 crit. 6: an entity with an empty title never renders description: "".
func TestRenderLearnedFallsBackToNameOnEmptyTitle(t *testing.T) {
	got := WantLearned([]Learned{{ID: "N-0001", Title: "  ", Body: "b", Skill: "Tag a release"}})["learned-tag-a-release"]
	if strings.Contains(got, `description: ""`) || !strings.Contains(got, `description: "learned-tag-a-release"`) {
		t.Fatalf("render = %s", got)
	}
}
