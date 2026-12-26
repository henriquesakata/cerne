package cli

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/henriquesakata/cerne/internal/hooks"
	"github.com/henriquesakata/cerne/internal/project"
	"github.com/henriquesakata/cerne/internal/skills"
)

// B-0099: the hooks are tracked, the guide is not: the guide is renewed, the
// hooks are left and named.
func TestAutoRefreshTrackedHooksUntrackedGuide(t *testing.T) {
	projDir := oldProject(t, claudeOnly()...)
	const hook = ".claude/hooks/cerne-prompt-notes.sh"
	trackInGit(t, projDir, hook)
	before := snapshot(t, projDir, hook)
	notice := staleManagedNotice(projDir, false)
	if after := snapshot(t, projDir, hook); after[hook] != before[hook] {
		t.Errorf("the tracked %s was rewritten", hook)
	}
	if s := skills.Stale(projDir); len(s) > 0 {
		t.Errorf("the untracked guide was not renewed: %v", s)
	}
	if !strings.Contains(notice, hook) || !strings.Contains(notice, "versioned in git") {
		t.Errorf("notice does not name the tracked hook:\n%s", notice)
	}
}

// B-0099: the reverse: the guide is tracked, the hooks are renewed.
func TestAutoRefreshTrackedGuideUntrackedHooks(t *testing.T) {
	projDir := oldProject(t, claudeOnly()...)
	const skill = ".claude/skills/cerne-authoring/SKILL.md"
	trackInGit(t, projDir, skill)
	before := snapshot(t, projDir, skill)
	notice := staleManagedNotice(projDir, false)
	if after := snapshot(t, projDir, skill); after[skill] != before[skill] {
		t.Errorf("the tracked %s was rewritten", skill)
	}
	if h := hooks.Stale(projDir); len(h) > 0 {
		t.Errorf("the untracked hooks were not renewed: %v", h)
	}
	if !strings.Contains(notice, skill) {
		t.Errorf("notice does not name the tracked skill:\n%s", notice)
	}
}

// B-0099: sync_skills skips only the tracked skill folder.
func TestAutoRefreshSyncSkillsInstallsTheUntrackedRest(t *testing.T) {
	projDir := oldProject(t, claudeOnly()...)
	trackInGit(t, projDir, ".claude/skills/cerne-authoring/SKILL.md")
	if err := project.SetSuperpowersSkills(projDir, true); err != nil {
		t.Fatal(err)
	}
	other := filepath.Join(projDir, ".claude", "skills", "cerne-brainstorming", "SKILL.md")
	if err := os.MkdirAll(filepath.Dir(other), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(other, []byte("edited\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	staleManagedNotice(projDir, true)
	stale := skills.Stale(projDir)
	if len(stale) != 1 || stale[0] != "cerne-authoring" {
		t.Errorf("stale skills = %v, want only the tracked cerne-authoring", stale)
	}
}

// B-0099: optional skills skipped for a tracked folder say so.
func TestAutoRefreshSaysWhenOptionalSkillsAreSkipped(t *testing.T) {
	projDir := oldProject(t, claudeOnly()...)
	if err := project.SetSuperpowersSkills(projDir, true); err != nil {
		t.Fatal(err)
	}
	const opt = ".claude/skills/cerne-brainstorming/SKILL.md"
	if err := os.MkdirAll(filepath.Dir(filepath.Join(projDir, opt)), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(projDir, opt), []byte("mine"), 0o644); err != nil {
		t.Fatal(err)
	}
	trackInGit(t, projDir, opt)
	notice := staleManagedNotice(projDir, false)
	if !strings.Contains(notice, "Superpowers skills") || !strings.Contains(notice, "versioned in git") {
		t.Errorf("notice says nothing about the skipped optional skills:\n%s", notice)
	}
}
