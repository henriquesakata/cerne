package cli

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

// F-0769 crit. 2: cerne msg is an unknown command, whatever follows it, and
// writes nothing.
func TestMsgIsAnUnknownCommand(t *testing.T) {
	projDir, _, repoDir := setupProject(t)
	startBoundWork(t, projDir, repoDir, "sess-a", "Mexer no servidor")
	t.Setenv("CERNE_SESSION", "sess-a")
	t.Chdir(projDir)
	for _, args := range [][]string{{"msg"}, {"msg", "send", "oi"}, {"msg", "read"}, {"msg", "ack", "1"}} {
		out, err := execCerne(t, args...)
		if ExitCode(err) == 0 || err == nil || !strings.Contains(err.Error(), `unknown command "msg"`) {
			t.Errorf("%v: err = %v, want unknown command\n%s", args, err, out)
		}
	}
	if _, err := os.Stat(filepath.Join(filepath.Dir(repoDir), "rooms")); !os.IsNotExist(err) {
		t.Errorf("rooms/ exists (%v), want nothing written", err)
	}
}

// F-0769 crit. 12: the id "channel" is a room that does not exist, to every
// room command, even with the leftover folder on disk.
func TestRoomChannelIsAnUnknownRoom(t *testing.T) {
	dir, port := newRoomTestServer(t, "proj-room-channel-gone")
	dirFlag := []string{"--dir", dir, "--port", strconv.Itoa(port)}
	if out, err := runRoom(t, append([]string{"open", "topic"}, dirFlag...)...); err != nil {
		t.Fatalf("open: %v\n%s", err, out)
	}
	if out, err := runRoom(t, append([]string{"list"}, dirFlag...)...); err != nil || strings.Contains(out, "channel") || strings.Contains(out, "permanent") {
		t.Fatalf("list: %v\n%s", err, out)
	}
	minutes := []string{"--session", "nope", "--minutes", minimalMinutesJSON}
	for _, c := range [][]string{
		{"close", "%s"},
		{"join", "%s", "--nick", "ana"},
		{"say", "%s", "oi", "--session", "nope"},
		append([]string{"minutes", "draft", "%s"}, minutes...),
		{"minutes", "register", "%s"},
	} {
		run := func(id string) (string, string) {
			args := make([]string, len(c))
			for i, a := range c {
				args[i] = strings.ReplaceAll(a, "%s", id)
			}
			out, err := runRoom(t, append(args, dirFlag...)...)
			msg := ""
			if err != nil {
				msg = err.Error()
			}
			return strings.ReplaceAll(out, id, "ID"), strings.ReplaceAll(msg, id, "ID")
		}
		out, msg := run("channel")
		wantOut, want := run("R99")
		if msg == "" || msg != want || out != wantOut {
			t.Errorf("%v: %q %q, want as R99: %q %q", c, msg, out, want, wantOut)
		}
	}
}
