package cli

import (
	"os/exec"
	"strings"
	"testing"

	"github.com/henriquesakata/cerne/internal/hooks"
	"github.com/henriquesakata/cerne/internal/refresh"
)

// trackInGit puts rels in the git index of projDir, as a project that
// versions its managed files does.
func trackInGit(t *testing.T, projDir string, rels ...string) {
	t.Helper()
	for _, args := range [][]string{{"init", "-q"}, append([]string{"add", "-f", "--"}, rels...)} {
		c := exec.Command("git", args...)
		c.Dir = projDir
		if out, err := c.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
}

// B-0099: a managed file the project's git tracks is not rewritten by the
// session-start renewal; the notice names it and the command that renews it.
func TestAutoRefreshLeavesATrackedHook(t *testing.T) {
	projDir := oldProject(t, claudeOnly()...)
	const hook = ".claude/hooks/cerne-prompt-notes.sh"
	v := refresh.Classify(projDir, hooks.ProviderClaude, true)
	if v.State != refresh.Renewable {
		t.Fatalf("fixture is not renewable: %+v", v)
	}
	trackInGit(t, projDir, hook)
	before := snapshot(t, projDir, hook)

	notice := staleManagedNotice(projDir, false)
	if after := snapshot(t, projDir, hook); after[hook] != before[hook] {
		t.Errorf("the tracked %s was rewritten", hook)
	}
	for _, want := range []string{hook, "versioned in git", "cerne hook install"} {
		if !strings.Contains(notice, want) {
			t.Errorf("notice misses %q:\n%s", want, notice)
		}
	}
}

// B-0099: nothing tracked (or no git repository at all) is renewed as before.
func TestAutoRefreshRenewsWhatGitDoesNotTrack(t *testing.T) {
	projDir := oldProject(t, claudeOnly()...)
	if notice := staleManagedNotice(projDir, false); countLines(notice, "cerne: renewed claude") != 1 {
		t.Fatalf("untracked files were not renewed:\n%s", notice)
	}
}

// B-0099: sync_skills does not rewrite a tracked canonical skill either.
func TestAutoRefreshSyncSkillsLeavesATrackedSkill(t *testing.T) {
	projDir := oldProject(t, claudeOnly()...)
	const skill = ".claude/skills/cerne-authoring/SKILL.md"
	trackInGit(t, projDir, skill)
	before := snapshot(t, projDir, skill)
	notice := staleManagedNotice(projDir, true)
	if after := snapshot(t, projDir, skill); after[skill] != before[skill] {
		t.Errorf("the tracked %s was rewritten", skill)
	}
	// Another, untracked skill may be renewed legitimately; only the tracked one must not be.
	renewedTracked := false
	for _, l := range strings.Split(notice, "\n") {
		if strings.Contains(l, "updated canonical skill") && strings.Contains(l, "cerne-authoring") {
			renewedTracked = true
		}
	}
	if renewedTracked || !strings.Contains(notice, "cerne skill install") {
		t.Errorf("notice = %q, want the tracked skill left with its command", notice)
	}
}
