package cli

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/henriquesakata/cerne/internal/app"
	"github.com/henriquesakata/cerne/internal/domain"
	"github.com/henriquesakata/cerne/internal/store"
)

const (
	closeoutLaunch = `{"type":"assistant","message":{"content":[{"type":"tool_use","id":"toolu_A","name":"Agent","input":{"run_in_background":"true"}}]}}`
	closeoutNotify = `{"type":"user","origin":{"kind":"task-notification"},"message":{"content":"<task-notification><tool-use-id>toolu_A</tool-use-id><status>completed</status></task-notification>"}}`
)

// closeoutStop binds sess to a new in-development card id and returns a runner
// of the Stop hook with the given transcript lines (nil: no transcript path)
// plus the closeout marker path.
func closeoutStop(t *testing.T, id, sess string) (run func(transcript string) string, marker string) {
	t.Helper()
	projDir, _, repoDir := setupProject(t)
	now := time.Date(2026, 7, 7, 10, 0, 0, 0, time.UTC)
	if err := store.SaveFeature(repoDir, store.Feature{ID: id, Title: "coisa", State: domain.StateInDevelopment, CreatedAt: now, UpdatedAt: now}); err != nil {
		t.Fatalf("SaveFeature: %v", err)
	}
	cacheDir := filepath.Dir(repoDir)
	if err := app.BindSession(cacheDir, sess, id); err != nil {
		t.Fatalf("BindSession: %v", err)
	}
	return func(transcript string) string {
		t.Helper()
		b, _ := json.Marshal(map[string]any{"session_id": sess, "cwd": projDir, "transcript_path": transcript})
		out, err := execCerneStdin(t, string(b), "hook", "stop-check")
		if err != nil {
			t.Fatalf("hook stop-check: %v\noutput: %s", err, out)
		}
		return out
	}, filepath.Join(cacheDir, stopRemindedSubdir, sess)
}

func closeoutTranscript(t *testing.T, lines ...string) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), "s.jsonl")
	if err := os.WriteFile(p, []byte(strings.Join(lines, "\n")+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	return p
}

// F-0651 crit. 3, 4
func TestStopCloseoutWaitsForBackgroundSubagent(t *testing.T) {
	run, marker := closeoutStop(t, "F-0042", "sess-bg")
	pending := closeoutTranscript(t, closeoutLaunch)
	if out := run(pending); strings.TrimSpace(out) != "" {
		t.Fatalf("subagent running: want silence, got:\n%s", out)
	}
	if _, err := os.Stat(marker); err == nil {
		t.Fatal("subagent running: the marker was written")
	}
	done := closeoutTranscript(t, closeoutLaunch, closeoutNotify)
	if out := run(done); !strings.Contains(out, "F-0042") {
		t.Fatalf("subagent finished: want the reminder, got:\n%s", out)
	}
	if out := run(done); strings.TrimSpace(out) != "" {
		t.Fatalf("repeat: want silence (once), got:\n%s", out)
	}
}

// F-0651 crit. 5
func TestStopCloseoutRemindsWhenTranscriptUnreadable(t *testing.T) {
	run, _ := closeoutStop(t, "F-0042", "sess-bad")
	if out := run(filepath.Join(t.TempDir(), "missing.jsonl")); !strings.Contains(out, "F-0042") {
		t.Fatalf("unreadable transcript: want the reminder, got:\n%s", out)
	}
}

// F-0651 crit. 1, 2
func TestStopCloseoutTextByCardKind(t *testing.T) {
	run, _ := closeoutStop(t, "B-0042", "sess-b")
	out := run("")
	for _, want := range []string{"B-0042", "regression", "result.md", "cerne sync"} {
		if !strings.Contains(out, want) {
			t.Errorf("bug reminder missing %q:\n%s", want, out)
		}
	}
	if strings.Contains(out, "plan") {
		t.Errorf("bug reminder mentions the plan:\n%s", out)
	}
	for _, id := range []string{"F-0042", "T-0042"} {
		checkFeatureText(t, id)
	}
}

func checkFeatureText(t *testing.T, id string) {
	t.Helper()
	run, _ := closeoutStop(t, id, "sess-"+id)
	// F-0771: with nothing sent the generic request gives way to what is missing.
	wantParts(t, run(""), "cerne: feature "+id+" is in development as this turn ends. Before stopping, this is still pending:",
		"result.md was not sent by this session: reflect finished tasks in plan.md, accumulate the evidence in it and run `cerne sync`",
		"result document required", "The board should show real progress, not the last session's snapshot.")
}
