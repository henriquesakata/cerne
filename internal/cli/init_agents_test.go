package cli

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/henriquesakata/cerne/internal/hooks"
	"github.com/henriquesakata/cerne/internal/project"
)

// initIn runs cerne init in a fresh git repo holding dirs, with the given
// executables "on PATH". The probe is replaced, not PATH itself: the test
// binary sets CERNE_NO_CLI_DETECT, which makes the real one find nothing.
func initAgentsIn(t *testing.T, dirs, clis []string, args ...string) (proj, out string, err error) {
	t.Helper()
	old := project.FoundSubscriptionCLIs
	project.FoundSubscriptionCLIs = func() []string { return clis }
	t.Cleanup(func() { project.FoundSubscriptionCLIs = old })
	gitignoreEnv(t)
	proj = gitRepoDir(t)
	for _, d := range dirs {
		if err := os.MkdirAll(filepath.Join(proj, filepath.FromSlash(d)), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	out, err = execInit(t, append([]string{"--name", "agt", "--dir", proj}, args...)...)
	return proj, out, err
}

func hasPath(proj, rel string) bool {
	_, err := os.Stat(filepath.Join(proj, filepath.FromSlash(rel)))
	return err == nil
}

// F-0630 crit. 1
func TestInitDetectsAgents(t *testing.T) {
	const ghSkill = ".github/skills/cerne-authoring/SKILL.md"
	const clSkill = ".claude/skills/cerne-authoring/SKILL.md"
	tests := []struct {
		name         string
		dirs, clis   []string
		args         []string
		want, absent []string
		instrPoints  string
		line         string
	}{
		{"copilot folder", []string{".github/hooks"}, nil, nil,
			[]string{".github/hooks/cerne.json", ghSkill, ".github/skills/cerne-self-learning/SKILL.md"},
			[]string{".claude"}, ".github/skills/cerne-authoring/SKILL.md", "Agents connected: copilot."},
		{"cursor folder", []string{".cursor"}, nil, nil,
			[]string{".cursor/hooks.json", ".cursor/skills/cerne-authoring/SKILL.md"},
			[]string{".claude", ".github"}, "", "Agents connected: cursor."},
		{"copilot on PATH", nil, []string{"copilot"}, nil,
			[]string{".github/hooks/cerne.json", ghSkill}, []string{".claude"}, ".github/skills/cerne-authoring/SKILL.md", "Agents connected: copilot."},
		{"claude and copilot on PATH", nil, []string{"claude", "copilot"}, nil,
			[]string{clSkill, ".github/hooks/cerne.json"}, []string{".github/skills"}, ".claude/skills/cerne-authoring/SKILL.md", "Agents connected: claude, copilot."},
		{"nothing found", nil, nil, nil,
			[]string{clSkill, ".claude/settings.json"}, []string{".github"}, "", "Agents connected: claude. Claude Code is the default: no agent was found in this folder or on PATH (choose with --agents)."},
		{"--agents copilot beats the folder", []string{".cursor"}, nil, []string{"--agents", "copilot"},
			[]string{ghSkill}, []string{".cursor/skills", ".cursor/hooks.json", ".claude"}, ".github/skills/cerne-authoring/SKILL.md", "Agents connected: copilot."},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			proj, out, err := initAgentsIn(t, tt.dirs, tt.clis, tt.args...)
			if err != nil {
				t.Fatalf("init: %v\n%s", err, out)
			}
			for _, f := range tt.want {
				if !hasPath(proj, f) {
					t.Errorf("%s missing", f)
				}
			}
			for _, f := range tt.absent {
				if hasPath(proj, f) {
					t.Errorf("%s exists", f)
				}
			}
			if tt.instrPoints != "" {
				b, err := os.ReadFile(filepath.Join(proj, ".github", "instructions", "cerne.instructions.md"))
				if err != nil || !strings.Contains(string(b), "`"+tt.instrPoints+"`") {
					t.Errorf("instructions do not point to %s: %v\n%s", tt.instrPoints, err, b)
				}
			}
			if !strings.Contains(out, tt.line) {
				t.Errorf("output lacks %q:\n%s", tt.line, out)
			}
		})
	}
}

// F-0630 crit. 2
func TestInitAgentsRejectsUnknown(t *testing.T) {
	proj, out, err := initAgentsIn(t, nil, nil, "--agents", "claude,foo")
	if !errors.Is(err, hooks.ErrUnknownProvider) {
		t.Fatalf("err = %v, want ErrUnknownProvider\n%s", err, out)
	}
	for _, f := range []string{".cernerc", "docs.lock", ".claude"} {
		if hasPath(proj, f) {
			t.Errorf("%s was written", f)
		}
	}
}

// F-0630 crit. 2
func TestInitWithoutClaudeWritesNoClaudeDir(t *testing.T) {
	proj, out, err := initAgentsIn(t, nil, nil, "--agents", "copilot")
	if err != nil {
		t.Fatalf("init: %v\n%s", err, out)
	}
	if hasPath(proj, ".claude") {
		t.Fatal(".claude was created")
	}
}

// F-0630 crit. 3
func TestInitAgentsConnectedLine(t *testing.T) {
	_, out, err := initAgentsIn(t, nil, nil, "--agents", "claude,copilot")
	if err != nil {
		t.Fatalf("init: %v\n%s", err, out)
	}
	if !strings.Contains(out, "Agents connected: claude, copilot. To connect cursor, codex, gemini, droid: ") {
		t.Errorf("claude,copilot line wrong:\n%s", out)
	}
	_, out, err = initAgentsIn(t, nil, nil, "--agents", "copilot")
	if err != nil {
		t.Fatalf("init: %v\n%s", err, out)
	}
	if !strings.Contains(out, "Agents connected: copilot. To connect claude, cursor, codex, gemini, droid: ") {
		t.Errorf("copilot line wrong:\n%s", out)
	}
}
