package cli

// The two places that repeat the list of agents in text (agentProviders of
// internal/hooks), so that adding or removing one fails before the push
// (F-0818 crit. 5).
// cerne:enforces N-0319

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/henriquesakata/cerne/internal/project"
)

// B-0072: the init closing the first-week guide quotes is the one init prints,
// line for line, so the guide cannot drift from a new line again.
func TestEveryAgentIsInTheFirstWeekInitSample(t *testing.T) {
	raw, err := os.ReadFile("../../docs/first-week.md")
	if err != nil {
		t.Fatal(err)
	}
	doc := string(raw)
	start := strings.Index(doc, "```text\n")
	if start < 0 {
		t.Fatal("first-week.md has no text block")
	}
	sample := doc[start+len("```text\n"):]
	sample = sample[:strings.Index(sample, "```")]

	gitignoreEnv(t)
	localBackendEnv(t)
	out, err := execInit(t, "--name", "sample", "--dir", gitRepoDir(t))
	if err != nil {
		t.Fatalf("init: %v\n%s", err, out)
	}
	// The closing starts after the .gitignore line; what comes before carries
	// machine paths and install counts the guide does not quote.
	const anchor = "Added .docs/ to .gitignore"
	i := strings.Index(out, anchor)
	if i < 0 {
		t.Fatalf("init did not print %q:\n%s", anchor, out)
	}
	closing := out[i:]
	closing = closing[strings.Index(closing, "\n")+1:]
	if closing != sample {
		t.Errorf("the init sample of docs/first-week.md differs from what init prints: copy the init text below into it; why: cerne show N-0319\nguide:\n%s\ninit:\n%s", sample, closing)
	}
}

// F-0362 crit. 3: a project with .cursor/, .codex/ and .gemini/ gets the guide
// where each agent reads skills, and the managed pointers.
func TestEveryAgentHasItsSkillInstallLine(t *testing.T) {
	dir := t.TempDir()
	if err := project.SaveConfig(dir, project.Config{ProjectID: "p", Backend: "/tmp/b"}); err != nil {
		t.Fatal(err)
	}
	for _, d := range []string{".cursor", ".codex", ".gemini"} {
		if err := os.Mkdir(filepath.Join(dir, d), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	out, err := execCerne(t, "skill", "install", "--dir", dir)
	if err != nil {
		t.Fatalf("skill install: %v\n%s", err, out)
	}
	for _, want := range []string{
		"cerne-authoring: created in .cursor/skills/cerne-authoring",
		"cerne-authoring: created in .agents/skills/cerne-authoring",
		"cerne-authoring: created in .gemini/skills/cerne-authoring",
		"cerne-authoring pointer: created in AGENTS.md",
		"cerne-authoring pointer: created in GEMINI.md",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("skill install did not print %q: when an agent is added or removed, make this list match what it prints; why: cerne show N-0319\n%s", want, out)
		}
	}
	out, err = execCerne(t, "skill", "install", "--dir", dir)
	if err != nil {
		t.Fatalf("rerun: %v\n%s", err, out)
	}
	lines := strings.Split(strings.TrimSpace(out), "\n")
	// 5 asset lines (no .claude/: Claude Code is not among the project's
	// agents, F-0630) + 6 per-agent lines (claude, copilot, droid not
	// detected; F-0569 crit. 4)
	if len(lines) != 11 {
		t.Fatalf("want 11 lines, got %d: a new or removed agent changes this count; adjust it and the comment above, and run go test ./internal/cli -run TestEveryAgent; why: cerne show N-0319\n%s", len(lines), out)
	}
	for _, l := range lines[:5] {
		if !strings.Contains(l, ": up to date in ") {
			t.Errorf("a second skill install changed a file: %q: make the delivery of that agent repeatable, or move its line out of the first 5; why: cerne show N-0319", l)
		}
	}
}
