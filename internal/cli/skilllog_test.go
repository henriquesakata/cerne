package cli

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func skillLogPath(repoDir string) string {
	return filepath.Join(filepath.Dir(repoDir), "skilllog.ndjson")
}

// F-0667 crit. 1
func TestHookSkillCallRecordsName(t *testing.T) {
	projDir, _, repoDir := setupProject(t)
	in := hookJSON(t, "sess-sk", projDir, "Skill", map[string]any{"skill": "learned-x", "args": "SECRET-USER-TEXT"}, nil)
	out, err := execCerneStdin(t, in, "hook", "tool-notes", "--after")
	if err != nil || out != "" {
		t.Fatalf("err %v, out %q", err, out)
	}
	raw, err := os.ReadFile(skillLogPath(repoDir))
	if err != nil {
		t.Fatalf("no skill log: %v", err)
	}
	s := string(raw)
	if strings.Count(s, "\n") != 1 || !strings.Contains(s, `"session":"sess-sk"`) || !strings.Contains(s, `"skill":"learned-x"`) {
		t.Errorf("log = %q", s)
	}
	if strings.Contains(s, "SECRET") {
		t.Errorf("args leaked into the log: %q", s)
	}
	// Another tool writes nothing.
	b := hookJSON(t, "sess-sk", projDir, "Bash", map[string]any{"command": "ls"}, nil)
	_, _ = execCerneStdin(t, b, "hook", "tool-notes", "--after")
	if raw2, _ := os.ReadFile(skillLogPath(repoDir)); string(raw2) != s {
		t.Errorf("a Bash call changed the log")
	}
}

// F-0667 crit. 5
func TestHookSkillCallFailOpen(t *testing.T) {
	projDir, _, repoDir := setupProject(t)
	if err := os.Mkdir(skillLogPath(repoDir), 0o755); err != nil {
		t.Fatal(err)
	}
	for name, in := range map[string]string{
		"log is a folder": hookJSON(t, "s", projDir, "Skill", map[string]any{"skill": "a"}, nil),
		"not json":        "{{{",
		"outside project": hookJSON(t, "s", t.TempDir(), "Skill", map[string]any{"skill": "a"}, nil),
		"no skill field":  hookJSON(t, "s", projDir, "Skill", map[string]any{"args": "x"}, nil),
		"input not map":   `{"session_id":"s","cwd":"` + projDir + `","tool_name":"Skill","tool_input":"str"}`,
	} {
		if out, err := execCerneStdin(t, in, "hook", "tool-notes", "--after"); err != nil || out != "" {
			t.Errorf("%s: err %v, out %q", name, err, out)
		}
	}
}

func skillFixture(t *testing.T, root, dir, desc string) {
	t.Helper()
	p := filepath.Join(root, ".claude", "skills", dir)
	if err := os.MkdirAll(p, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(p, "SKILL.md"), []byte("---\nname: "+dir+"\ndescription: "+desc+"\n---\n"), 0o644); err != nil {
		t.Fatal(err)
	}
}

// F-0667 crit. 2
func TestSessionStartRecordsSkillListing(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	projDir, _, repoDir := setupProject(t)
	skillFixture(t, projDir, "alpha", "aa")
	skillFixture(t, projDir, "beta", "bbb")
	skillFixture(t, home, "mine", "m")

	if _, err := execCerneStdin(t, sessionStartJSON(t, "sess-list", projDir), "hook", "channel", "--point", "session-start"); err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(skillLogPath(repoDir))
	if err != nil {
		t.Fatalf("no skill log: %v", err)
	}
	s := string(raw)
	for _, want := range []string{`"kind":"list"`, `"session":"sess-list"`,
		`{"name":"alpha","bytes":7,"scope":"project"}`, `{"name":"beta","bytes":7,"scope":"project"}`, `{"name":"mine","bytes":5,"scope":"user"}`} {
		if !strings.Contains(s, want) {
			t.Errorf("log %q misses %s", s, want)
		}
	}
	if _, err := execCerneStdin(t, sessionStartJSON(t, "sess-list", projDir), "hook", "channel", "--point", "subagent"); err != nil {
		t.Fatal(err)
	}
	if raw2, _ := os.ReadFile(skillLogPath(repoDir)); string(raw2) != s {
		t.Error("the subagent point wrote a listing")
	}
}

// F-0667 crit. 5
func TestSessionStartListingFailOpen(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	run := func(breakLog bool) string {
		projDir, _, repoDir := setupProject(t)
		skillFixture(t, projDir, "alpha", "aa")
		if breakLog {
			if err := os.Mkdir(skillLogPath(repoDir), 0o755); err != nil {
				t.Fatal(err)
			}
		}
		out, err := execCerneStdin(t, sessionStartJSON(t, "sess-fo", projDir), "hook", "channel", "--point", "session-start")
		if err != nil {
			t.Fatal(err)
		}
		return strings.ReplaceAll(out, projDir, "<proj>")
	}
	if good, bad := run(false), run(true); good != bad {
		t.Errorf("a failed write changed the hook output:\n%q\n%q", good, bad)
	}
}

func skillLogLines(t *testing.T, path string) int {
	t.Helper()
	raw, _ := os.ReadFile(path)
	return strings.Count(string(raw), "\n")
}

// F-0667 crit. 2: a foreign clone (F-0434) and a session of another agent
// (Cursor, Copilot through the .claude layer) record no listing.
func TestSessionStartListingOnlyForClaudeCodeInOurClone(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	projA, _, projB := foreignPair(t)
	logPath := filepath.Join(cacheRootEnv(t), "demo", "skilllog.ndjson")
	skillFixture(t, projB, "alpha", "aa")
	if _, err := execCerneStdin(t, sessionStartJSON(t, "sess-foreign", projB), "hook", "channel", "--point", "session-start"); err != nil {
		t.Fatal(err)
	}
	if n := skillLogLines(t, logPath); n != 0 {
		t.Errorf("a foreign clone logged %d lines", n)
	}

	skillFixture(t, projA, "alpha", "aa")
	cursor := strings.Replace(sessionStartJSON(t, "sess-cur", projA), `{`, `{"cursor_version":"3.25.6","conversation_id":"sess-cur",`, 1)
	if _, err := execCerneStdin(t, cursor, "hook", "channel", "--point", "session-start"); err != nil {
		t.Fatal(err)
	}
	t.Setenv("COPILOT_CLI", "1")
	t.Setenv("CLAUDECODE", "")
	if _, err := execCerneStdin(t, sessionStartJSON(t, "sess-cop", projA), "hook", "channel", "--point", "session-start"); err != nil {
		t.Fatal(err)
	}
	if n := skillLogLines(t, logPath); n != 0 {
		t.Errorf("Cursor or Copilot logged %d lines", n)
	}

	t.Setenv("COPILOT_CLI", "")
	if _, err := execCerneStdin(t, sessionStartJSON(t, "sess-cc", projA), "hook", "channel", "--point", "session-start"); err != nil {
		t.Fatal(err)
	}
	if n := skillLogLines(t, logPath); n != 1 {
		t.Errorf("Claude Code in our clone logged %d lines, want 1", n)
	}
}

// F-0667 crit. 2: the listing is what Claude Code read, taken before the guide
// install adds cerne-authoring; and no HOME still lists the project's skills.
func TestSessionStartListingBeforeGuideInstallWithoutHome(t *testing.T) {
	t.Setenv("HOME", "")
	if err := os.Unsetenv("HOME"); err != nil {
		t.Fatal(err)
	}
	projDir, _, repoDir := setupProject(t)
	if err := os.RemoveAll(filepath.Join(projDir, ".claude", "skills")); err != nil {
		t.Fatal(err)
	}
	skillFixture(t, projDir, "alpha", "aa")
	if _, err := execCerneStdin(t, sessionStartJSON(t, "sess-fresh", projDir), "hook", "channel", "--point", "session-start"); err != nil {
		t.Fatal(err)
	}
	raw, _ := os.ReadFile(skillLogPath(repoDir))
	if !strings.Contains(string(raw), `"name":"alpha"`) || strings.Contains(string(raw), "cerne-authoring") {
		t.Errorf("listing = %q", raw)
	}
}

// F-0667 crit. 1, 3: one Skill call counts once: a Claude Code call that both
// the project hook and the plugin deliver (same tool_use_id), and a Copilot
// plugin call whose project has its own hooks. Cursor is not counted at all.
func TestSkillCallCountsOnce(t *testing.T) {
	projDir, _, repoDir := setupProject(t)
	cc := `{"session_id":"sess-d","hook_event_name":"PostToolUse","tool_use_id":"toolu_1","cwd":"` + projDir + `","tool_name":"Skill","tool_input":{"skill":"learned-x"}}`
	for i := 0; i < 2; i++ {
		if _, err := execCerneStdin(t, cc, "hook", "tool-notes", "--after"); err != nil {
			t.Fatal(err)
		}
	}
	if n := skillLogLines(t, skillLogPath(repoDir)); n != 1 {
		t.Errorf("a Claude Code call delivered twice logged %d lines", n)
	}
	// Without a tool_use_id there is no identity: each delivery counts.
	bare := hookJSON(t, "sess-e", projDir, "Skill", map[string]any{"skill": "learned-z"}, nil)
	for i := 0; i < 2; i++ {
		_, _ = execCerneStdin(t, bare, "hook", "tool-notes", "--after")
	}
	if n := skillLogLines(t, skillLogPath(repoDir)); n != 3 {
		t.Errorf("two calls without tool_use_id: %d lines, want 3 in all", n)
	}

	hooksFile := filepath.Join(projDir, ".github", "hooks", "cerne.json")
	if err := os.MkdirAll(filepath.Dir(hooksFile), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(hooksFile, []byte("{}"), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Setenv("CERNE_PLUGIN", "copilot")
	plain := hookJSON(t, "sess-p", projDir, "Skill", map[string]any{"skill": "learned-y"}, nil)
	if _, err := execCerneStdin(t, plain, "hook", "tool-notes", "--after"); err != nil {
		t.Fatal(err)
	}
	if n := skillLogLines(t, skillLogPath(repoDir)); n != 3 {
		t.Errorf("a plugin call that yields to the project hooks logged (%d lines in all)", n)
	}
}

// F-0667 crit. 1: Cursor's Skill call is not counted (the FAQ says other
// agents are not), and neither is one in a foreign clone (F-0434).
func TestSkillCallOnlyForClaudeCodeInOurClone(t *testing.T) {
	projA, _, projB := foreignPair(t)
	logPath := filepath.Join(cacheRootEnv(t), "demo", "skilllog.ndjson")
	cursor := `{"cursor_version":"3.25.6","conversation_id":"sess-c","session_id":"sess-c","hook_event_name":"postToolUse","tool_use_id":"tu-9","cwd":"` + projA + `","tool_name":"Skill","tool_input":{"skill":"learned-x"}}`
	if _, err := execCerneStdin(t, cursor, "hook", "tool-notes", "--after"); err != nil {
		t.Fatal(err)
	}
	if _, err := execCerneStdin(t, hookJSON(t, "sess-f", projB, "Skill", map[string]any{"skill": "learned-x"}, nil), "hook", "tool-notes", "--after"); err != nil {
		t.Fatal(err)
	}
	if n := skillLogLines(t, logPath); n != 0 {
		t.Errorf("Cursor or a foreign clone logged %d lines", n)
	}
	if _, err := execCerneStdin(t, hookJSON(t, "sess-g", projA, "Skill", map[string]any{"skill": "learned-x"}, nil), "hook", "tool-notes", "--after"); err != nil {
		t.Fatal(err)
	}
	if n := skillLogLines(t, logPath); n != 1 {
		t.Errorf("Claude Code in our clone logged %d lines, want 1", n)
	}
}
