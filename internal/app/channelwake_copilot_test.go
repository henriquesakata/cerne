package app

import (
	"encoding/json"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/henriquesakata/cerne/internal/cost"
	"github.com/henriquesakata/cerne/internal/hooks"
)

// fakeCopilotHome points COPILOT_HOME at a throwaway folder and returns a
// function that writes the extension's registry for a session, as the
// extension does in <home>/session-state/<sess>/cerne-wake.json.
func fakeCopilotHome(t *testing.T) (register func(sess, socket, mode string, pid int)) {
	t.Helper()
	home := t.TempDir()
	t.Setenv("COPILOT_HOME", home)
	return func(sess, socket, mode string, pid int) {
		t.Helper()
		registerAs(t, home, sess, sess, socket, mode, pid)
	}
}

func registerAs(t *testing.T, home, folder, sessionID, socket, mode string, pid int) {
	t.Helper()
	dir := filepath.Join(home, "session-state", folder)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	raw, _ := json.Marshal(map[string]any{"session_id": sessionID, "pid": pid, "socket": socket, "mode": mode})
	if err := os.WriteFile(filepath.Join(dir, hooks.CopilotWakeRegistry), raw, 0o600); err != nil {
		t.Fatal(err)
	}
}

// F-0640 crit. 3 and 4: a Copilot session with a live extension is written one
// line in the F-0491 shape, and the delivery is recorded.
func TestChannelWakeCopilotSession(t *testing.T) {
	f := newChanFixture(t)
	pinLocal(t)
	register := fakeCopilotHome(t)
	inbox := newFakeInbox(t)
	register("s2", inbox.path, "manual", os.Getpid())
	f.mode("s2", cost.HarnessCopilot, "")

	// A Claude Code entry for the same id changes nothing: the route is Copilot's.
	_, claude := fakeRegistry(t)
	other := newFakeInbox(t)
	claude(4242, "s2", other.path, "idle")

	seq := f.wake("W-0001", "W-0002 libera o rooms.go?", false)
	got := inbox.writes()
	if len(got) != 1 {
		t.Fatalf("inbox got %d writes, want 1: %q", len(got), got)
	}
	if w := other.writes(); len(w) != 0 {
		t.Fatalf("the Claude Code socket was written: %q", w)
	}
	l, _ := parseInbox(t, got[0])
	if l.Type != "user" || l.SessionID != "s2" || l.Message.Role != "user" {
		t.Fatalf("line = %+v", l)
	}
	if !strings.Contains(l.Message.Content, "<cross-session-message from-name=\"cerne channel\">") || !strings.Contains(l.Message.Content, "W-0002 libera o rooms.go?") {
		t.Fatalf("content = %s", l.Message.Content)
	}
	dels := f.settled()
	if len(dels) != 1 || dels[0].Session != "s2" || !slices.Equal(dels[0].Seqs, []int{seq}) || dels[0].Reason != "" {
		t.Fatalf("deliveries = %+v, want s2 shown #%d", dels, seq)
	}
}

// F-0640 crit. 3 and 6: each way the extension cannot be reached, or must not
// be, leaves the target not delivered with its own reason, and the message is
// still due at the next contact point.
func TestChannelWakeCopilotReasons(t *testing.T) {
	deadPID := func(t *testing.T) int {
		cmd := exec.Command("true")
		if err := cmd.Run(); err != nil {
			t.Fatal(err)
		}
		return cmd.Process.Pid
	}
	live := func(t *testing.T) string { return newFakeInbox(t).path }
	for _, tc := range []struct {
		name, reason string
		setup        func(t *testing.T, register func(sess, socket, mode string, pid int))
	}{
		{"no registry", WakeNoExtension, func(*testing.T, func(string, string, string, int)) {}},
		{"dead pid", WakeNoExtension, func(t *testing.T, r func(string, string, string, int)) {
			r("s2", live(t), "manual", deadPID(t))
		}},
		{"pid 0", WakeNoExtension, func(t *testing.T, r func(string, string, string, int)) {
			r("s2", live(t), "manual", 0)
		}},
		{"another session's id", WakeNoExtension, func(t *testing.T, r func(string, string, string, int)) {
			registerAs(t, os.Getenv("COPILOT_HOME"), "s2", "other", live(t), "manual", os.Getpid())
		}},
		{"socket is a symlink", WakeUntrustedSocket, func(t *testing.T, r func(string, string, string, int)) {
			link := filepath.Join(shortDir(t), "l.sock")
			if err := os.Symlink(live(t), link); err != nil {
				t.Fatal(err)
			}
			r("s2", link, "manual", os.Getpid())
		}},
		{"socket is a plain file", WakeUntrustedSocket, func(t *testing.T, r func(string, string, string, int)) {
			p := filepath.Join(shortDir(t), "f.sock")
			if err := os.WriteFile(p, nil, 0o600); err != nil {
				t.Fatal(err)
			}
			r("s2", p, "manual", os.Getpid())
		}},
		{"socket in a directory of another owner", WakeUntrustedSocket, func(t *testing.T, r func(string, string, string, int)) {
			p, err := os.CreateTemp("/tmp", "cwo")
			if err != nil {
				t.Fatal(err)
			}
			path := p.Name()
			p.Close()
			os.Remove(path)
			l, err := net.Listen("unix", path)
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { l.Close(); os.Remove(path) })
			r("s2", path, "manual", os.Getpid())
		}},
		{"socket gone", WakeSocketMissing, func(t *testing.T, r func(string, string, string, int)) {
			r("s2", filepath.Join(shortDir(t), "gone.sock"), "manual", os.Getpid())
		}},
		{"allow-all", WakeBypass, func(t *testing.T, r func(string, string, string, int)) {
			r("s2", live(t), "allow-all", os.Getpid())
		}},
		{"empty mode", WakeUnknownMode, func(t *testing.T, r func(string, string, string, int)) {
			r("s2", live(t), "", os.Getpid())
		}},
		{"unknown mode", WakeUnknownMode, func(t *testing.T, r func(string, string, string, int)) {
			r("s2", live(t), "weird", os.Getpid())
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newChanFixture(t)
			register := fakeCopilotHome(t)
			f.mode("s2", cost.HarnessCopilot, "")
			tc.setup(t, register)
			seq := f.wake("W-0001", "W-0002 olha isso", false)
			dels := f.settled()
			if len(dels) != 1 || len(dels[0].Seqs) != 0 || !slices.Equal(dels[0].Unwoken, []int{seq}) || dels[0].Reason != tc.reason || dels[0].Session != "s2" {
				t.Fatalf("deliveries = %+v, want one %s reason for #%d", dels, tc.reason, seq)
			}
			if out := f.inject("s2", true); !strings.Contains(out, "W-0002 olha isso") {
				t.Fatalf("the message was lost: %q", out)
			}
		})
	}
}
