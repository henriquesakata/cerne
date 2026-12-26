package cli

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/henriquesakata/cerne/internal/hooks"
)

// B-0172: a project without Claude Code is never told that Claude Code's hook
// scripts are out of date, and a stale file of its own agents still fails the
// check.
func TestUpdateCheckWithoutClaudeCode(t *testing.T) {
	const rule, copilotHooks = ".cursor/rules/cerne.mdc", ".github/hooks/cerne.json"
	tests := []struct {
		agents string
		clis   []string
		stale  []string
	}{
		{"cursor", nil, []string{rule, ".cursor/skills/cerne-authoring/SKILL.md"}},
		{"copilot", nil, []string{copilotHooks, ".github/skills/cerne-authoring/SKILL.md"}},
		{"cursor,copilot", nil, []string{rule, copilotHooks}},
		// The check reads the project, not this machine's PATH.
		{"cursor,copilot", []string{"claude"}, []string{rule, copilotHooks}},
	}
	for _, tt := range tests {
		t.Run(tt.agents+" path="+strings.Join(tt.clis, ","), func(t *testing.T) {
			proj, out, err := initAgentsIn(t, nil, tt.clis, "--agents", tt.agents)
			if err != nil {
				t.Fatalf("init: %v\n%s", err, out)
			}
			if hasPath(proj, ".claude") {
				t.Fatal("fixture has .claude")
			}
			if out, err := execCerne(t, "update", "--check", "--dir", proj); err != nil {
				t.Errorf("update --check on a fresh install: %v\n%s", err, out)
			}
			if n := staleManagedNotice(proj, false); n != "" {
				t.Errorf("session start on a fresh install says %q", n)
			}
			if out, err := execCerne(t, "next", "--dir", proj); err != nil || strings.Contains(out, "older than this cerne build") {
				t.Errorf("next on a fresh install: %v\n%s", err, out)
			}
			for _, rel := range tt.stale {
				path := filepath.Join(proj, filepath.FromSlash(rel))
				canonical, err := os.ReadFile(path)
				if err != nil {
					t.Fatal(err)
				}
				appendTo(t, path, "\nold\n")
				if out, err := execCerne(t, "update", "--check", "--dir", proj); err == nil {
					t.Errorf("update --check passed with a stale %s:\n%s", rel, out)
				}
				if err := os.WriteFile(path, canonical, 0o644); err != nil {
					t.Fatal(err)
				}
			}
			if len(tt.clis) > 0 {
				return // with claude on PATH the renewal connects it (F-0630)
			}
			if out, err := execCerne(t, "update", "--files-only", "--dir", proj); err != nil || !strings.Contains(out, "hooks: up to date") {
				t.Errorf("update --files-only on a fresh install: %v\n%s", err, out)
			}
		})
	}
}

// B-0172: with Claude Code in the project, or no agent at all, the missing
// scripts are still named.
func TestStaleStillNamesMissingClaudeScripts(t *testing.T) {
	for _, dirs := range [][]string{nil, {".claude"}, {".claude", ".cursor", ".github/hooks"}} {
		proj := t.TempDir()
		for _, d := range dirs {
			if err := os.MkdirAll(filepath.Join(proj, filepath.FromSlash(d)), 0o755); err != nil {
				t.Fatal(err)
			}
		}
		if got := hooks.Stale(proj); len(got) != len(hooks.Assets()) {
			t.Errorf("Stale with %v = %v, want every Claude Code script", dirs, got)
		}
	}
}

// B-0173: with Codex, Gemini or Droid and none of the others, the guide is
// looked for in the agent's own folder, not in a .claude/skills the install
// never writes.
func TestUpdateCheckGuideWithoutClaudeCode(t *testing.T) {
	const agents, gemini = ".agents/skills/cerne-authoring/", ".gemini/skills/cerne-authoring/"
	tests := []struct {
		agents string
		guides []string
	}{
		{"codex", []string{agents}},
		{"droid", []string{agents}},
		{"gemini", []string{gemini}},
		{"codex,gemini,droid", []string{agents, gemini}},
	}
	for _, tt := range tests {
		t.Run(tt.agents, func(t *testing.T) {
			proj, out, err := initAgentsIn(t, nil, nil, "--agents", tt.agents)
			if err != nil {
				t.Fatalf("init: %v\n%s", err, out)
			}
			if out, err := execCerne(t, "update", "--check", "--dir", proj); err != nil {
				t.Errorf("update --check on a fresh install: %v\n%s", err, out)
			}
			for _, syncSkills := range []bool{false, true} {
				if n := staleManagedNotice(proj, syncSkills); n != "" {
					t.Errorf("session start on a fresh install (sync_skills %v) says %q", syncSkills, n)
				}
			}
			if out, err := execCerne(t, "next", "--dir", proj); err != nil || strings.Contains(out, "older than this cerne build") {
				t.Errorf("next on a fresh install: %v\n%s", err, out)
			}
			if out, err := execCerne(t, "update", "--files-only", "--dir", proj); err != nil || !strings.Contains(out, "guide: up to date") {
				t.Errorf("update --files-only on a fresh install: %v\n%s", err, out)
			}
			if hasPath(proj, ".claude") {
				t.Fatal(".claude was created")
			}
			for _, dir := range tt.guides {
				for _, name := range []string{"SKILL.md", "reference/gauntlet.md"} {
					path := filepath.Join(proj, filepath.FromSlash(dir+name))
					for what, spoil := range map[string]func(){
						"edited":  func() { appendTo(t, path, "\nold\n") },
						"missing": func() { os.Remove(path) },
					} {
						if !hasPath(proj, dir+name) {
							t.Fatalf("no %s%s in the fixture", dir, name)
						}
						spoil()
						if out, err := execCerne(t, "update", "--check", "--dir", proj); err == nil {
							t.Errorf("update --check passed with %s%s %s:\n%s", dir, name, what, out)
						}
						if out, err := execCerne(t, "update", "--files-only", "--dir", proj); err != nil || !strings.Contains(out, "guide: updated") {
							t.Errorf("update --files-only with %s%s %s: %v\n%s", dir, name, what, err, out)
						}
					}
				}
			}
		})
	}
}
