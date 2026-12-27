package cli

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// seedLeftoverChannel writes rooms/channel/ as cerne 0.23.1 left it, from
// literal text: a person's message, an agent's and one from a card's page to
// sess-a, all recent, plus a delivery row and the seq mark.
func seedLeftoverChannel(t *testing.T, repoDir, work string) (dir string, files map[string]string) {
	t.Helper()
	at := time.Now().UTC().Format(time.RFC3339Nano)
	files = map[string]string{
		"messages.jsonl": `{"seq":1,"type":"message","nick":"Pessoa","body":"leftover-human","time":"` + at + `","human":true}
{"seq":2,"type":"message","nick":"W-9999","body":"leftover-agent for ` + work + `","time":"` + at + `","session":"sess-z"}
{"seq":3,"type":"message","nick":"Pessoa","body":"leftover-card","time":"` + at + `","human":true,"ref":"F-0001","to":["sess-a"]}
`,
		"deliveries.jsonl": `{"session":"sess-x","seqs":[1],"peek":true,"at":"` + at + `"}
`,
		"seq": "3\n",
	}
	dir = filepath.Join(filepath.Dir(repoDir), "rooms", "channel")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	for name, body := range files {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return dir, files
}

// F-0769 crit. 4: messages left in rooms/channel/ by an older cerne are
// ignored at every contact point, and the files stay byte for byte.
func TestLeftoverChannelIsIgnored(t *testing.T) {
	boardOff(t)
	t.Setenv("CLAUDE_ENV_FILE", "")
	hook := func(stdin func(t *testing.T, p string) string, args ...string) func(*testing.T, string) (string, error) {
		return func(t *testing.T, p string) (string, error) { return execCerneStdin(t, stdin(t, p), args...) }
	}
	start := func(t *testing.T, p string) string { return sessionStartJSON(t, "sess-a", p) }
	for _, c := range []struct {
		name string
		run  func(t *testing.T, p string) (string, error)
	}{
		{"session start", hook(start, "hook", "channel", "--point", "session-start")},
		{"session start, provider envelope", hook(func(t *testing.T, p string) string {
			return hookJSON(t, "sess-a", p, "", nil, nil)
		}, "hook", "session-context", "--format", "codex")},
		{"subagent start", hook(start, "hook", "channel", "--point", "subagent")},
		{"prompt", hook(func(t *testing.T, p string) string { return promptJSON(t, "sess-a", p, "continua") }, "hook", "prompt-notes")},
		{"command", hook(func(t *testing.T, p string) string { return bashJSON(t, "sess-a", p, "go test ./...") }, "hook", "tool-notes")},
		{"edit", hook(func(t *testing.T, p string) string {
			return hookJSON(t, "sess-a", p, "Edit", map[string]any{"file_path": filepath.Join(p, "a.go")}, nil)
		}, "hook", "work-gate")},
		{"end of turn", hook(func(t *testing.T, p string) string { return stopPayload(t, "sess-a", p) }, "hook", "stop-check")},
		{"next", func(t *testing.T, p string) (string, error) { return execCerne(t, "next", "--dir", p) }},
		{"status active", func(t *testing.T, p string) (string, error) {
			return execCerne(t, "status", "--active", "--dir", p)
		}},
	} {
		t.Run(c.name, func(t *testing.T) {
			projDir, _, repoDir := setupProject(t)
			t.Setenv("CERNE_SESSION", "sess-a")
			work := startBoundWork(t, projDir, repoDir, "sess-a", "Mexer no servidor")
			dir, files := seedLeftoverChannel(t, repoDir, work)

			out, err := c.run(t, projDir)
			if err != nil {
				t.Fatalf("%v\n%s", err, out)
			}
			for _, leak := range []string{"leftover-", "cerne channel", "cerne msg"} {
				if strings.Contains(out, leak) {
					t.Errorf("output carries %q:\n%s", leak, out)
				}
			}
			entries, err := os.ReadDir(dir)
			if err != nil || len(entries) != len(files) {
				t.Errorf("rooms/channel/ = %v (%v), want the %d seeded files", entries, err, len(files))
			}
			for name, want := range files {
				if got, err := os.ReadFile(filepath.Join(dir, name)); err != nil || string(got) != want {
					t.Errorf("%s changed (%v):\n%s", name, err, got)
				}
			}
		})
	}
}
