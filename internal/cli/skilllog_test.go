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
