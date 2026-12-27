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

// loneAgents is each agent that can be a project's only one, and its guide.
var loneAgents = map[string]string{
	"cursor":  ".cursor/skills/cerne-authoring/SKILL.md",
	"copilot": ".github/skills/cerne-authoring/SKILL.md",
	"codex":   ".agents/skills/cerne-authoring/SKILL.md",
	"gemini":  ".gemini/skills/cerne-authoring/SKILL.md",
	"droid":   ".agents/skills/cerne-authoring/SKILL.md",
}

func initLoneAgent(t *testing.T, clis []string, agent string) string {
	t.Helper()
	proj, out, err := initAgentsIn(t, nil, clis, "--agents", agent)
	if err != nil {
		t.Fatalf("init: %v\n%s", err, out)
	}
	if hasPath(proj, ".claude") {
		t.Fatal("fixture has .claude")
	}
	return proj
}

// B-0174: with sync_skills on, the session start renews a stale guide in the
// folder of the project's own agent and never creates .claude.
func TestSyncSkillsWithoutClaudeCode(t *testing.T) {
	for agent, guide := range loneAgents {
		for _, clis := range [][]string{nil, {"claude"}} { // the renewal reads the project, not the PATH
			t.Run(agent+" path="+strings.Join(clis, ","), func(t *testing.T) {
				proj := initLoneAgent(t, clis, agent)
				canonical := snapshot(t, proj, guide)
				setSyncSkills(t, proj, true)
				appendTo(t, filepath.Join(proj, filepath.FromSlash(guide)), "\nold\n")
				notice := staleManagedNotice(proj, true)
				if hasPath(proj, ".claude") {
					t.Error(".claude was created")
				}
				if snapshot(t, proj, guide)[guide] != canonical[guide] {
					t.Errorf("%s was not renewed", guide)
				}
				if !strings.Contains(notice, "updated canonical skill") || strings.Contains(notice, "out of date") {
					t.Errorf("notice = %q", notice)
				}
				if again := staleManagedNotice(proj, true); again != "" {
					t.Errorf("the next session start says %q", again)
				}
			})
		}
	}
}

// B-0174: the same through the real hook, run by the Claude Code plugin.
func TestSyncSkillsFromPluginWithoutClaudeCode(t *testing.T) {
	for agent, guide := range loneAgents {
		t.Run(agent, func(t *testing.T) {
			proj := initLoneAgent(t, nil, agent)
			canonical := snapshot(t, proj, guide)
			setSyncSkills(t, proj, true)
			appendTo(t, filepath.Join(proj, filepath.FromSlash(guide)), "\nold\n")
			t.Setenv("CERNE_PLUGIN", "1")
			out, err := execCerneStdin(t, sessionPayload("s1", proj, "startup"), "hook", "channel", "--point", "session-start")
			if err != nil {
				t.Fatal(err)
			}
			if hasPath(proj, ".claude") {
				t.Error(".claude was created")
			}
			if snapshot(t, proj, guide)[guide] != canonical[guide] || !strings.Contains(out, "updated canonical skill") {
				t.Errorf("%s was not renewed:\n%s", guide, out)
			}
		})
	}
}

// B-0174: an agent folder that holds no cerne skill is not filled by a session
// of the Claude Code plugin, which delivers the skills itself.
func TestPluginLeavesAnAgentFolderWithoutSkills(t *testing.T) {
	proj := initLoneAgent(t, nil, "cursor")
	if err := os.RemoveAll(filepath.Join(proj, ".cursor")); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(filepath.Join(proj, ".cursor"), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("CERNE_PLUGIN", "1")
	if n := staleManagedNotice(proj, true); n != "" || hasPath(proj, ".cursor/skills") {
		t.Errorf("notice = %q, .cursor/skills created = %v", n, hasPath(proj, ".cursor/skills"))
	}
}

// B-0174, B-0099: a guide the project's git tracks is left and named, in the
// folder of any agent.
func TestSyncSkillsLeavesATrackedGuideOfAnyAgent(t *testing.T) {
	check := func(t *testing.T, proj, guide string) {
		t.Helper()
		appendTo(t, filepath.Join(proj, filepath.FromSlash(guide)), "\nold\n")
		trackInGit(t, proj, guide)
		before := snapshot(t, proj, guide)
		notice := staleManagedNotice(proj, true)
		if snapshot(t, proj, guide)[guide] != before[guide] {
			t.Errorf("the tracked %s was rewritten", guide)
		}
		for _, want := range []string{filepath.ToSlash(filepath.Dir(guide)), "versioned in git", "cerne skill install"} {
			if !strings.Contains(notice, want) {
				t.Errorf("notice misses %q:\n%s", want, notice)
			}
		}
	}
	for agent, guide := range loneAgents {
		t.Run(agent, func(t *testing.T) {
			proj := initLoneAgent(t, nil, agent)
			setSyncSkills(t, proj, true)
			check(t, proj, guide)
			if hasPath(proj, ".claude") {
				t.Error(".claude was created")
			}
		})
		if agent == "copilot" {
			continue // beside Claude Code it reads .claude/skills
		}
		t.Run("claude,"+agent, func(t *testing.T) {
			proj, out, err := initAgentsIn(t, nil, nil, "--agents", "claude,"+agent)
			if err != nil {
				t.Fatalf("init: %v\n%s", err, out)
			}
			setSyncSkills(t, proj, true)
			appendTo(t, filepath.Join(proj, ".claude", "skills", "cerne-authoring", "SKILL.md"), "\nold\n")
			check(t, proj, guide)
			if s := skills.Stale(proj); len(s) > 0 {
				t.Errorf("Claude Code's untracked guide was not renewed: %v", s)
			}
		})
	}
}

// B-0174: the optional skills go to the agent's own folder too, and a tracked
// one there holds their sync back.
func TestOptionalSkillsWithoutClaudeCode(t *testing.T) {
	for agent, guide := range loneAgents {
		t.Run(agent, func(t *testing.T) {
			proj := initLoneAgent(t, nil, agent)
			if err := project.SetSuperpowersSkills(proj, true); err != nil {
				t.Fatal(err)
			}
			staleManagedNotice(proj, false)
			opt := strings.Replace(guide, "cerne-authoring", "cerne-brainstorming", 1)
			if !hasPath(proj, opt) {
				t.Fatalf("%s was not delivered", opt)
			}
			if hasPath(proj, ".claude") {
				t.Error(".claude was created")
			}
			appendTo(t, filepath.Join(proj, filepath.FromSlash(opt)), "\nold\n")
			trackInGit(t, proj, opt)
			before := snapshot(t, proj, opt)
			notice := staleManagedNotice(proj, false)
			if snapshot(t, proj, opt)[opt] != before[opt] || !strings.Contains(notice, "Superpowers skills not synced") {
				t.Errorf("the tracked %s was not left and named:\n%s", opt, notice)
			}
		})
	}
}

// B-0174: a project with no agent at all still gets Claude Code's guide.
func TestSyncSkillsWithNoAgentStillWritesClaudeCode(t *testing.T) {
	proj := t.TempDir()
	staleManagedNotice(proj, true)
	if !hooks.Detected(proj, hooks.ProviderClaude) || len(skills.Stale(proj)) > 0 {
		t.Errorf("stale = %v, want .claude/skills written", skills.Stale(proj))
	}
}

// B-0174, F-0758: a tracked stale guide is left, so the skill merged into it
// stays too: the agent would otherwise read neither.
func TestSyncSkillsKeepsTheMergedSkillBesideATrackedStaleGuide(t *testing.T) {
	for agent, tt := range map[string]struct{ guide, old string }{
		"claude": {".claude/skills/cerne-authoring/SKILL.md", oldClaudeDir},
		"cursor": {".cursor/skills/cerne-authoring/SKILL.md", oldCursorDir},
	} {
		t.Run(agent, func(t *testing.T) {
			proj, out, err := initAgentsIn(t, nil, nil, "--agents", "claude,cursor")
			if err != nil {
				t.Fatalf("init: %v\n%s", err, out)
			}
			setSyncSkills(t, proj, true)
			plantOld(t, proj, oldClaudeDir, "")
			plantOld(t, proj, oldCursorDir, "")
			appendTo(t, filepath.Join(proj, filepath.FromSlash(tt.guide)), "\nold\n")
			trackInGit(t, proj, tt.guide)
			before := snapshot(t, proj, tt.guide)
			notice := staleManagedNotice(proj, true)
			if snapshot(t, proj, tt.guide)[tt.guide] != before[tt.guide] {
				t.Errorf("the tracked %s was rewritten", tt.guide)
			}
			for _, old := range []string{oldClaudeDir, oldCursorDir} {
				if want := old == tt.old; hasPath(proj, old) != want {
					t.Errorf("%s present = %v, want %v\n%s", old, !want, want, notice)
				}
			}
		})
	}
}
