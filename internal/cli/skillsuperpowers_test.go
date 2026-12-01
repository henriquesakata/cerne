package cli

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/henriquesakata/cerne/internal/project"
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
	if err := os.Mkdir(filepath.Join(dir, ".cursor"), 0o755); err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(filepath.Join(dir, ".cernerc"))
	if err != nil {
		t.Fatal(err)
	}
	return dir, raw
}

// TestSkillInstallSuperpowersChoice: --superpowers records the choice in
// .cernerc, --superpowers=false deletes both skill folders wherever cerne
// delivers skills and takes the choice back out; without the flag the
// .cernerc is left as it was.
func TestSkillInstallSuperpowersChoice(t *testing.T) { // F-0542 crit. 1, 3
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
