package cli

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/henriquesakata/cerne/internal/gitback"
)

// scriptOutput is what the script before F-0805 printed for the payload: the
// bytes of its three processes, composed as it composed them.
func scriptOutput(t *testing.T, projDir, sess string) string {
	t.Helper()
	payload := sessionPayload(sess, projDir, "")
	in, _ := scriptText(t, projDir, payload)
	t.Setenv("CERNE_HOOK_PAYLOAD", payload)
	out, err := execCerneStdin(t, in, "hook", "envelope", "--event", "SubagentStart")
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("CERNE_HOOK_PAYLOAD", "")
	return out
}

func claudeSubagent(t *testing.T, stdin string) string {
	t.Helper()
	out, err := execCerneStdin(t, stdin, "hook", "subagent-context", "--format", "claude")
	if err != nil {
		t.Fatalf("subagent-context: %v\n%s", err, out)
	}
	return out
}

// refreshSpawns records the detached refreshes instead of starting them.
func refreshSpawns(t *testing.T) *[]string {
	t.Helper()
	spawned := &[]string{}
	old := startSessionRefresh
	startSessionRefresh = func(_, repoDir string) error { *spawned = append(*spawned, repoDir); return nil }
	t.Cleanup(func() { startSessionRefresh = old })
	return spawned
}

// F-0805 crit. 20: one process gives, byte for byte, what the script's three
// gave for the same local copy, judging included.
func TestHookSubagentContextClaudeEqualsTheScript(t *testing.T) {
	for _, throughWork := range []bool{false, true} {
		projDir, repoDir := blindFixture(t, throughWork)
		refreshSpawns(t)
		check := func(when, sess string) {
			t.Helper()
			want := scriptOutput(t, projDir, sess)
			if got := claudeSubagent(t, sessionPayload(sess, projDir, "")); got != want || got == "" {
				t.Errorf("work=%v, %s:\n%s\nwant:\n%s", throughWork, when, got, want)
			}
		}
		check("bound session", "sess-a")
		check("unbound session", "sess-free")
		openPack(t, projDir, repoDir)
		check("judging", "sess-a")
	}
}

// F-0805 crit. 20: the hook goes to no remote; a copy due a refresh gets it
// from a detached process, and a fresh one starts none.
func TestHookSubagentContextRefreshesDetached(t *testing.T) {
	projDir, repoDir := blindFixture(t, false)
	spawned := refreshSpawns(t)
	claude := sessionPayload("sess-a", projDir, "")
	copilot := copilotJSON(t, map[string]any{"sessionId": "sess-a", "cwd": projDir, "agentId": "sub-1", "parentAgentId": "sess-a"})
	want := claudeSubagent(t, claude)
	if len(*spawned) != 0 {
		t.Fatalf("a copy synced moments ago was refreshed: %v", *spawned)
	}

	url, err := exec.Command("git", "-C", repoDir, "remote", "get-url", "origin").Output()
	if err != nil {
		t.Fatal(err)
	}
	gone := strings.TrimSpace(string(url))
	if err := os.Rename(gone, gone+".away"); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(filepath.Join(repoDir, ".git", "cerne-synced")); err != nil {
		t.Fatal(err)
	}
	gitback.ResetSyncMarks()
	if got := claudeSubagent(t, claude); got != want || got == "" {
		t.Errorf("with the remote out of reach:\n%s\nwant:\n%s", got, want)
	}
	if len(*spawned) != 1 || (*spawned)[0] != repoDir {
		t.Errorf("detached refreshes: %v, want one of %s", *spawned, repoDir)
	}
	t.Setenv("COPILOT_CLI", "1")
	if out, err := execCerneStdin(t, copilot, "hook", "subagent-context", "--format", "copilot"); err != nil || out == "" {
		t.Errorf("copilot with the remote out of reach: %q, %v", out, err)
	}
}

// F-0805 crit. 20: no local copy, another backend's copy or no project is
// silence and success, and nothing is cloned.
func TestHookSubagentContextEmptyAndSuccessful(t *testing.T) {
	projDir, repoDir := blindFixture(t, false)
	spawned := refreshSpawns(t)
	payload := sessionPayload("sess-a", projDir, "")

	if got := claudeSubagent(t, sessionPayload("sess-a", t.TempDir(), "")); got != "" {
		t.Errorf("no project: %q", got)
	}
	t.Chdir(projDir)
	bad := claudeSubagent(t, "{not json")
	if !strings.Contains(bad, "cerne project rules") || !strings.Contains(bad, judgeOther) {
		t.Errorf("an unreadable payload still gets the rules and the list, as the script did: %q", bad)
	}

	gitRun(t, repoDir, "remote", "set-url", "origin", t.TempDir())
	if got := claudeSubagent(t, payload); got != "" {
		t.Errorf("another backend's copy: %q", got)
	}
	if err := os.RemoveAll(repoDir); err != nil {
		t.Fatal(err)
	}
	if got := claudeSubagent(t, payload); got != "" {
		t.Errorf("no local copy: %q", got)
	}
	if _, err := os.Stat(repoDir); !os.IsNotExist(err) {
		t.Errorf("the hook cloned the base: %v", err)
	}
	if len(*spawned) != 0 {
		t.Errorf("refreshes started: %v", *spawned)
	}
}
