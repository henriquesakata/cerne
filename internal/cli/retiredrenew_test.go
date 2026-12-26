package cli

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/henriquesakata/cerne/internal/project"
)

const (
	oldClaudeDir = ".claude/skills/cerne-self-learning"
	oldCursorDir = ".cursor/skills/cerne-self-learning"
	saidMerged   = "removed cerne-self-learning (" + oldClaudeDir + "): it was merged into cerne-authoring."
)

// plantOld writes the merged skill's folder; an empty body means a published one.
func plantOld(t *testing.T, projDir, rel, body string) {
	t.Helper()
	if body == "" {
		old, err := os.ReadFile("../skills/testdata/skill-before-f0758.md")
		if err != nil {
			t.Fatal(err)
		}
		body = string(old)
	}
	f := filepath.Join(projDir, filepath.FromSlash(rel), "SKILL.md")
	if err := os.MkdirAll(filepath.Dir(f), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(f, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
}

func has(projDir, rel string) bool {
	_, err := os.Stat(filepath.Join(projDir, filepath.FromSlash(rel)))
	return err == nil
}

func setAutoRefresh(t *testing.T, projDir string, on bool) {
	t.Helper()
	if err := project.SetSettingValue(projDir, "hooks.auto_refresh", project.ScopeProject, on); err != nil {
		t.Fatal(err)
	}
}

// F-0758 crit. 5: the session start removes a lone old folder only when it may
// renew the guide, says so once, and says nothing the second time.
func TestSessionStartRemovesTheMergedSkill(t *testing.T) {
	for name, tt := range map[string]struct{ sync, auto, removes bool }{
		"sync on, auto on":   {true, true, true},
		"sync on, auto off":  {true, false, true},
		"sync off, auto on":  {false, true, true},
		"sync off, auto off": {false, false, false},
	} {
		t.Run(name, func(t *testing.T) {
			projDir, _, _ := setupProject(t)
			setSyncSkills(t, projDir, tt.sync)
			setAutoRefresh(t, projDir, tt.auto)
			plantOld(t, projDir, oldClaudeDir, "")
			out := sessionStart(t, projDir)
			if has(projDir, oldClaudeDir) == tt.removes {
				t.Fatalf("folder present = %v\n%s", has(projDir, oldClaudeDir), out)
			}
			if !tt.removes {
				if !strings.Contains(out, "cerne-self-learning (left over: merged into cerne-authoring)") || !strings.Contains(out, "run `cerne update`") {
					t.Errorf("want the leftover named:\n%q", out)
				}
				return
			}
			if !strings.Contains(out, saidMerged) || strings.Contains(out, "updated canonical") || strings.Contains(out, "renewed") {
				t.Errorf("want only the removal said:\n%q", out)
			}
			if again := sessionStart(t, projDir); again != "" {
				t.Errorf("second session = %q", again)
			}
		})
	}
}

// F-0758 crit. 5: a lone folder of another agent renews that agent alone and
// brings no Claude Code file to a project that has none.
func TestSessionStartRemovesACursorOnlyFolder(t *testing.T) {
	for _, sync := range []bool{false, true} {
		projDir, _, _ := setupProject(t)
		setSyncSkills(t, projDir, sync)
		if err := os.RemoveAll(filepath.Join(projDir, ".claude")); err != nil {
			t.Fatal(err)
		}
		if err := os.Mkdir(filepath.Join(projDir, ".cursor"), 0o755); err != nil {
			t.Fatal(err)
		}
		if out, err := execCerne(t, "skill", "install", "--dir", projDir, "--provider", "cursor"); err != nil {
			t.Fatalf("%v\n%s", err, out)
		}
		if out, err := execCerne(t, "hook", "install", "--dir", projDir, "--provider", "cursor"); err != nil {
			t.Fatalf("%v\n%s", err, out)
		}
		plantOld(t, projDir, oldCursorDir, "")
		out := staleManagedNotice(projDir, sync)
		if has(projDir, oldCursorDir) || !strings.Contains(out, "removed cerne-self-learning ("+oldCursorDir+")") {
			t.Errorf("sync=%v: %q", sync, out)
		}
		if has(projDir, ".claude") {
			t.Errorf("sync=%v: .claude came back", sync)
		}
	}
}

// F-0758 crit. 5, 7: a kept folder never asks for an update, never holds the
// rest of the guide back, and the session start does not name it.
func TestKeptMergedSkillAsksForNothing(t *testing.T) {
	for _, sync := range []bool{false, true} {
		projDir, _, _ := setupProject(t)
		setSyncSkills(t, projDir, sync)
		plantOld(t, projDir, oldClaudeDir, "mine\n")
		if out := sessionStart(t, projDir); out != "" {
			t.Errorf("sync=%v: session start = %q", sync, out)
		}
		if out, err := execCerne(t, "update", "--check", "--dir", projDir); err != nil || strings.Contains(out, "self-learning") {
			t.Errorf("sync=%v: update --check: %v\n%s", sync, err, out)
		}
		ref := filepath.Join(projDir, ".claude", "skills", "cerne-authoring", "reference", "capturing-knowledge.md")
		if err := os.Remove(ref); err != nil {
			t.Fatal(err)
		}
		out := sessionStart(t, projDir)
		if _, err := os.Stat(ref); err != nil || strings.Contains(out, "self-learning") || strings.Contains(out, "cerne update") {
			t.Errorf("sync=%v: guide not renewed (%v) or folder named:\n%q", sync, err, out)
		}
		out, err := execCerne(t, "update", "--files-only", "--dir", projDir)
		if err != nil || !strings.Contains(out, "cerne-self-learning: kept ("+oldClaudeDir+") — ") || !strings.Contains(out, "rm -r "+oldClaudeDir) {
			t.Errorf("sync=%v: update: %v\n%s", sync, err, out)
		}
		if !has(projDir, oldClaudeDir+"/SKILL.md") {
			t.Fatal("the edited folder is gone")
		}
	}
}

// F-0758 crit. 5: cerne update and cerne skill install were asked for, so they
// remove with the automatic refresh and sync_skills off, and say it.
func TestUpdateAndSkillInstallRemoveWhenAsked(t *testing.T) {
	for _, args := range [][]string{{"update", "--files-only"}, {"skill", "install"}} {
		projDir, _, _ := setupProject(t)
		setAutoRefresh(t, projDir, false)
		plantOld(t, projDir, oldClaudeDir, "")
		if _, err := execCerne(t, "update", "--check", "--dir", projDir); err == nil {
			t.Error("update --check passed with a removable folder")
		}
		out, err := execCerne(t, append(args, "--dir", projDir)...)
		if err != nil || has(projDir, oldClaudeDir) || !strings.Contains(out, "merged into cerne-authoring") {
			t.Errorf("%v: %v\n%s", args, err, out)
		}
		out, err = execCerne(t, append(args, "--dir", projDir)...)
		if err != nil || strings.Contains(out, "self-learning") {
			t.Errorf("%v again: %v\n%s", args, err, out)
		}
	}
}

// F-0758 crit. 5: the pull removes only with sync_skills, and says why.
func TestPullRemovesTheMergedSkillWithSyncSkills(t *testing.T) {
	projDir, _ := markedNoteProject(t)
	plantOld(t, projDir, oldClaudeDir, "")
	if out, err := execCerne(t, "pull", "--dir", projDir); err != nil || !has(projDir, oldClaudeDir) {
		t.Fatalf("without sync_skills: %v\n%s", err, out)
	}
	setSyncSkills(t, projDir, true)
	out, err := execCerne(t, "pull", "--dir", projDir)
	if err != nil || has(projDir, oldClaudeDir) || !strings.Contains(out, "cerne-self-learning: removed from "+oldClaudeDir+" — merged into cerne-authoring") {
		t.Errorf("with sync_skills: %v\n%s", err, out)
	}
}

// F-0758 crit. 5: under the plugin the automatic refresh does not renew Claude
// Code, so a folder left by an earlier install is named, not removed.
func TestPluginNamesTheMergedSkillAndKeepsIt(t *testing.T) {
	t.Run("with the project's guide", func(t *testing.T) {
		projDir, _, _ := setupProject(t)
		plantOld(t, projDir, oldClaudeDir, "")
		t.Setenv("CERNE_PLUGIN", "1")
		out := sessionStart(t, projDir)
		if !has(projDir, oldClaudeDir) || !strings.Contains(out, "cerne-self-learning (left over") {
			t.Errorf("%q", out)
		}
	})
	t.Run("without it", func(t *testing.T) {
		projDir, _, _ := setupProject(t)
		if err := os.RemoveAll(filepath.Join(projDir, ".claude", "skills", "cerne-authoring")); err != nil {
			t.Fatal(err)
		}
		plantOld(t, projDir, oldClaudeDir, "")
		t.Setenv("CERNE_PLUGIN", "1")
		out := sessionStart(t, projDir)
		if !has(projDir, oldClaudeDir) || strings.Contains(out, "self-learning") {
			t.Errorf("%q", out)
		}
	})
}
