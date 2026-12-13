package cli

import (
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"testing"
	"time"
)

// readLine is one line of readlog.ndjson as a test reads it.
type readLine struct {
	TS      time.Time `json:"ts"`
	ID      string    `json:"id"`
	Channel string    `json:"channel"`
	Actor   string    `json:"actor"`
	Session string    `json:"session"`
}

// readLog reads the read log of the project whose clone is repoDir.
func readLog(t *testing.T, repoDir string) []readLine {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join(filepath.Dir(repoDir), "readlog.ndjson"))
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		t.Fatal(err)
	}
	var out []readLine
	for _, l := range strings.Split(strings.TrimSpace(string(raw)), "\n") {
		var r readLine
		if json.Unmarshal([]byte(l), &r) == nil {
			out = append(out, r)
		}
	}
	return out
}

// readSession puts the agent of session sess in the environment.
func readSession(t *testing.T, sess string) {
	t.Helper()
	t.Setenv("CLAUDE_CODE_SESSION_ID", "")
	t.Setenv("CERNE_SESSION", sess)
	t.Setenv("CERNE_ACTOR", "agent")
}

// F-0602 crit. 2: show and context from the terminal add a line with the id
// as stored, the cli channel, the actor and the session; an id that does not
// open adds none.
func TestShowAndContextRecordRead(t *testing.T) {
	projDir, repoDir := queryProject(t)
	readSession(t, "sess-1")
	for _, args := range [][]string{{"show", "f-0001"}, {"context", "F-0001"}} {
		if out, err := execCerne(t, append(args, "--dir", projDir)...); err != nil {
			t.Fatalf("%v: %v\n%s", args, err, out)
		}
	}
	if _, err := execCerne(t, "show", "F-9999", "--dir", projDir); err == nil {
		t.Fatal("show F-9999: no error")
	}
	got := readLog(t, repoDir)
	if len(got) != 2 {
		t.Fatalf("lines = %+v, want 2", got)
	}
	for _, r := range got {
		if r.ID != "F-0001" || r.Channel != "cli" || r.Actor != "agent" || r.Session != "sess-1" || r.TS.IsZero() {
			t.Fatalf("line = %+v", r)
		}
	}
}

// F-0602 crit. 2: the MCP show and context tools run the same commands
// through jsonExec, recorded on the mcp channel.
func TestMCPShowAndContextRecordRead(t *testing.T) {
	projDir, repoDir := queryProject(t)
	readSession(t, "sess-2")
	exec := jsonExec(projDir, false)
	for _, args := range [][]string{{"show", "F-0001", "--json"}, {"context", "F-0001", "--json"}} {
		if _, err := exec(args, ""); err != nil {
			t.Fatalf("%v: %v", args, err)
		}
	}
	got := readLog(t, repoDir)
	if len(got) != 2 || got[0].Channel != "mcp" || got[1].Channel != "mcp" || got[0].Session != "sess-2" || got[1].ID != "F-0001" {
		t.Fatalf("lines = %+v", got)
	}
}

// F-0602 crit. 2: a read-only MCP server (the chat turn's) writes nothing,
// the cache included (F-0530 crit. 8): its reads go unrecorded.
func TestReadOnlyMCPRecordsNoRead(t *testing.T) {
	projDir, repoDir := queryProject(t)
	readSession(t, "sess-3")
	exec := jsonExec(projDir, true)
	for _, args := range [][]string{{"show", "F-0001", "--json"}, {"context", "F-0001", "--json"}} {
		if _, err := exec(args, ""); err != nil {
			t.Fatalf("%v: %v", args, err)
		}
	}
	if got := readLog(t, repoDir); len(got) != 0 {
		t.Fatalf("lines = %+v, want none", got)
	}
}

// F-0602 crit. 3: a read log the user cannot write changes neither the output
// nor the exit code of show and context.
func TestReadLogFailureKeepsShow(t *testing.T) {
	if runtime.GOOS == "windows" || os.Geteuid() == 0 {
		t.Skip("needs unix modes and a user the mode binds")
	}
	projDir, repoDir := queryProject(t)
	readSession(t, "sess-4")
	cmds := [][]string{{"show", "F-0001", "--dir", projDir}, {"context", "F-0001", "--dir", projDir}}
	var want []string
	for _, args := range cmds {
		out, err := execCerne(t, args...)
		if err != nil {
			t.Fatalf("%v: %v\n%s", args, err, out)
		}
		want = append(want, out)
	}
	logPath := filepath.Join(filepath.Dir(repoDir), "readlog.ndjson")
	before, err := os.ReadFile(logPath)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(logPath, 0o400); err != nil {
		t.Fatal(err)
	}
	for i, args := range cmds {
		if got, err := execCerne(t, args...); err != nil || got != want[i] {
			t.Fatalf("%v: err %v\nwant %s\ngot %s", args, err, want[i], got)
		}
	}
	if after, _ := os.ReadFile(logPath); string(after) != string(before) {
		t.Fatalf("the read-only log was written:\n%s", after)
	}
}

// F-0602 crit. 2: the show note_supersede runs on its own, to check the note
// is not golden-path, is cerne's read, not the agent's: no line.
func TestMCPSupersedeRecordsNoRead(t *testing.T) {
	projDir, repoDir := queryProject(t)
	readSession(t, "sess-5")
	cs, _, stop := startMCP(t, projDir)
	text := callTool(t, cs, "note_new", map[string]any{"title": "Backup retention", "body": "The backup keeps 30 days.\n", "components": []any{"ops"}})
	id := regexp.MustCompile(`N-\d{4}`).FindString(text)
	if id == "" {
		t.Fatalf("no note id in %q", text)
	}
	callTool(t, cs, "note_supersede", map[string]any{"id": id, "reason": "retention changed", "body": "The backup keeps 90 days.\n"})
	if err := stop(); err != nil {
		t.Fatal(err)
	}
	if got := readLog(t, repoDir); len(got) != 0 {
		t.Fatalf("lines = %+v, want none", got)
	}
}

// F-0602 crit. 2: show --rev reads a past revision of a document, not the
// entity a search returned: no line.
func TestShowRevRecordsNoRead(t *testing.T) {
	projDir, repoDir := queryProject(t)
	readSession(t, "sess-6")
	if out, err := execCerne(t, "show", "F-0001", "--doc", "spec", "--rev", "1", "--dir", projDir); err != nil {
		t.Fatalf("show --rev: %v\n%s", err, out)
	}
	if got := readLog(t, repoDir); len(got) != 0 {
		t.Fatalf("lines = %+v, want none", got)
	}
}
