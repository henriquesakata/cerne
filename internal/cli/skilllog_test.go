package cli

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func skillLogPath(repoDir string) string { return filepath.Join(filepath.Dir(repoDir), "skilllog.ndjson") }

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
