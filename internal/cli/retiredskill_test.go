package cli

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/henriquesakata/cerne/internal/project"
)

// retiredProject is a project with Claude Code and Cursor and a
// cerne-self-learning folder in each: Claude's as published, Cursor's edited.
func retiredProject(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	if err := project.SaveConfig(dir, project.Config{ProjectID: "p", Backend: "/tmp/b"}); err != nil {
		t.Fatal(err)
	}
	old, err := os.ReadFile("../skills/testdata/skill-before-f0758.md")
	if err != nil {
		t.Fatal(err)
	}
	for root, body := range map[string]string{".claude": string(old), ".cursor": "mine\n"} {
		f := filepath.Join(dir, root, "skills", "cerne-self-learning", "SKILL.md")
		if err := os.MkdirAll(filepath.Dir(f), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(f, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

// F-0758 crit. 5, 6
func TestSkillInstallSaysWhatHappenedToTheMergedSkill(t *testing.T) {
	out, err := execCerne(t, "skill", "install", "--dir", retiredProject(t))
	if err != nil {
		t.Fatalf("skill install: %v\n%s", err, out)
	}
	for _, want := range []string{
		"cerne-self-learning: removed from .claude/skills/cerne-self-learning — merged into cerne-authoring\n",
		"cerne-self-learning: kept (.cursor/skills/cerne-self-learning) — SKILL.md is not a version cerne published",
		"to remove it by hand: rm -r .cursor/skills/cerne-self-learning",
		"cursor: guide delivered to ",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("output missing %q:\n%s", want, out)
		}
	}
}

// F-0758 crit. 6: init says which folder it kept and counts only what it installed.
func TestInitSaysAKeptSkillAndDoesNotCountIt(t *testing.T) {
	t.Setenv("CERNE_CACHE_DIR", t.TempDir())
	projDir := t.TempDir()
	f := filepath.Join(projDir, ".claude", "skills", "cerne-self-learning", "SKILL.md")
	if err := os.MkdirAll(filepath.Dir(f), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(f, []byte("mine\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	out, err := execInit(t, "--name", "demo", "--backend", newOrigin(t), "--dir", projDir)
	if err != nil {
		t.Fatalf("init: %v\n%s", err, out)
	}
	for _, want := range []string{"Installed 1 skill and ", "cerne-self-learning: kept (.claude/skills/cerne-self-learning)"} {
		if !strings.Contains(out, want) {
			t.Errorf("output missing %q:\n%s", want, out)
		}
	}
}
