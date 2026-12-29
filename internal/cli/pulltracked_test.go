package cli

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/henriquesakata/cerne/internal/project"
)

const (
	trackedInstructions = ".github/instructions/cerne.instructions.md"
	trackedReview       = ".github/instructions/cerne-review.instructions.md"
	trackedGuide        = ".claude/skills/cerne-authoring/SKILL.md"
	trackedLearned      = ".claude/skills/learned-deploy-gotcha/SKILL.md"
)

// trackedOld writes "old" at each path and, when commit is set, has the
// project's git track it.
func trackedOld(t *testing.T, projDir string, commit bool, paths ...string) {
	t.Helper()
	// .github/skills is what says Copilot is connected
	if err := os.MkdirAll(filepath.Join(projDir, ".github", "skills"), 0o755); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(projDir, ".git")); err != nil {
		gitRun(t, projDir, "init", "-q")
	}
	for _, p := range paths {
		abs := filepath.Join(projDir, filepath.FromSlash(p))
		if err := os.MkdirAll(filepath.Dir(abs), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(abs, []byte("old"), 0o644); err != nil {
			t.Fatal(err)
		}
		if commit {
			gitRun(t, projDir, "add", "-f", p)
		}
	}
}

func readRel(t *testing.T, projDir, rel string) string {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join(projDir, filepath.FromSlash(rel)))
	if err != nil {
		return ""
	}
	return string(raw)
}

func pullSkills(t *testing.T, projDir string) (out, note string) {
	t.Helper()
	out, err := execCerne(t, "pull", "--sync-skills", "--dir", projDir)
	if err != nil {
		t.Fatalf("pull: %v\n%s", err, out)
	}
	for _, l := range strings.Split(out, "\n") {
		if strings.HasPrefix(l, "cerne: left as they are") {
			note += l + "\n"
		}
	}
	return out, note
}

// B-0183
func TestPullLeavesTheFilesGitTracks(t *testing.T) {
	projDir, _ := markedNoteProject(t)
	all := []string{trackedInstructions, trackedReview, trackedGuide, trackedLearned}
	trackedOld(t, projDir, true, all...)

	out, note := pullSkills(t, projDir)
	for _, p := range all {
		if got := readRel(t, projDir, p); got != "old" {
			t.Errorf("%s was rewritten:\n%s", p, out)
		}
	}
	if strings.Count(note, "\n") != 1 {
		t.Fatalf("want one line about the files left, got %q:\n%s", note, out)
	}
	for _, want := range []string{trackedInstructions, trackedReview, ".claude/skills/cerne-authoring", ".claude/skills/learned-deploy-gotcha", "cerne skill install", "cerne skill sync"} {
		if !strings.Contains(note, want) {
			t.Errorf("the line does not name %q: %s", want, note)
		}
	}

	// asked for on purpose, it still writes
	if out, err := execCerne(t, "skill", "install", "--provider", "copilot", "--dir", projDir); err != nil {
		t.Fatalf("skill install: %v\n%s", err, out)
	}
	if readRel(t, projDir, trackedInstructions) == "old" {
		t.Error("skill install left the tracked file")
	}
}

// B-0183
func TestPullRenewsWhatGitDoesNotTrack(t *testing.T) {
	projDir, learnedSkill := markedNoteProject(t)
	trackedOld(t, projDir, false, trackedInstructions, trackedGuide, trackedLearned)
	if err := os.Remove(learnedSkill); err != nil {
		t.Fatal(err)
	}

	out, note := pullSkills(t, projDir)
	for _, p := range []string{trackedInstructions, trackedReview, trackedGuide, trackedLearned} {
		if got := readRel(t, projDir, p); got == "" || got == "old" {
			t.Errorf("%s was not renewed or created:\n%s", p, out)
		}
	}
	if note != "" {
		t.Errorf("unexpected line: %s", note)
	}

	// tracked and current: nothing to say
	gitRun(t, projDir, "add", "-f", trackedInstructions, trackedReview, trackedGuide, trackedLearned)
	if out, note := pullSkills(t, projDir); note != "" {
		t.Errorf("nothing differs, yet: %s\n%s", note, out)
	}
}

// B-0183: a tracked folder the sync would delete stays too: the learned skills
// turned off, and the optional skills turned off.
func TestPullKeepsTrackedFoldersItWouldDelete(t *testing.T) {
	projDir, _ := markedNoteProject(t)
	optional := ".claude/skills/cerne-brainstorming/SKILL.md"
	trackedOld(t, projDir, true, optional)
	managed := "Generated from N-0001 by `cerne skill sync`"
	trackedOld(t, projDir, true, trackedLearned)
	if err := os.WriteFile(filepath.Join(projDir, filepath.FromSlash(trackedLearned)), []byte(managed), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := project.SetSuperpowersSkills(projDir, false); err != nil {
		t.Fatal(err)
	}
	if out, err := execCerne(t, "settings", "set", "skills.learned", "false", "--scope", "project", "--dir", projDir); err != nil {
		t.Fatalf("settings: %v\n%s", err, out)
	}
	// the setting removes the folder at once, on purpose; bring it back as a pulled commit would
	trackedOld(t, projDir, false, trackedLearned)
	if err := os.WriteFile(filepath.Join(projDir, filepath.FromSlash(trackedLearned)), []byte(managed), 0o644); err != nil {
		t.Fatal(err)
	}

	out, note := pullSkills(t, projDir)
	if readRel(t, projDir, optional) != "old" || readRel(t, projDir, trackedLearned) != managed {
		t.Fatalf("a tracked folder was removed or rewritten:\n%s", out)
	}
	if !strings.Contains(note, ".claude/skills/cerne-brainstorming") || !strings.Contains(note, ".claude/skills/learned-deploy-gotcha") {
		t.Errorf("the line does not name them: %q", note)
	}
}

// B-0183: the session start shares the rule, so with sync_skills it no longer
// rewrites a tracked instructions file either.
func TestSessionStartLeavesTrackedInstructions(t *testing.T) {
	projDir, _ := markedNoteProject(t)
	trackedOld(t, projDir, true, trackedInstructions, trackedReview)

	notice := staleManagedNotice(projDir, true)
	for _, p := range []string{trackedInstructions, trackedReview} {
		if readRel(t, projDir, p) != "old" {
			t.Errorf("%s was rewritten:\n%s", p, notice)
		}
		if !strings.Contains(notice, p) {
			t.Errorf("the notice does not name %s:\n%s", p, notice)
		}
	}
	if strings.Contains(notice, "updated canonical skill(s)") {
		t.Errorf("says it updated what it left:\n%s", notice)
	}
}
