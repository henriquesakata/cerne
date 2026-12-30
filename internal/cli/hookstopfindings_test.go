package cli

import (
	"encoding/json"
	"fmt"
	"path/filepath"
	"strings"
	"testing"

	"github.com/henriquesakata/cerne/internal/app"
)

// toolCalls is n Read calls, a turn of investigation without the web.
func toolCalls(n int) []string {
	var lines []string
	for i := range n {
		lines = append(lines, webCall(fmt.Sprintf("t%d", i), "Read"))
	}
	return lines
}

// findingsProject is a project with W-0001 active and bound to sess.
func findingsProject(t *testing.T, sess string) (projDir, repoDir string) {
	t.Helper()
	projDir, _, repoDir = setupProject(t)
	if out, err := execCerne(t, "work", "start", "Investigar falta de memória", "--dir", projDir); err != nil {
		t.Fatalf("work start: %v\n%s", err, out)
	}
	if err := app.BindSession(filepath.Dir(repoDir), sess, "W-0001"); err != nil {
		t.Fatal(err)
	}
	return projDir, repoDir
}

// F-0635 crit. 2: a turn of minFindingCalls tool calls in a session bound to a
// W- with an empty log is told to log its findings, in the one envelope it
// shares with the closeout; once per (session, W-).
// F-0648 crit. 9: unchanged for Claude Code.
// F-0707 crit. 10: unchanged for Claude Code.
func TestHookStopCheckRemindsToLogFindings(t *testing.T) {
	projDir, _ := findingsProject(t, "sess-find")
	tr := stopTranscript(t, toolCalls(minFindingCalls), nil)
	out, err := execCerneStdin(t, stopWithTranscript(t, "sess-find", projDir, tr), "hook", "stop-check")
	if err != nil {
		t.Fatalf("hook stop-check: %v\n%s", err, out)
	}
	if n := strings.Count(strings.TrimSpace(out), "\n"); n != 0 {
		t.Fatalf("want one envelope, got %d lines:\n%s", n+1, out)
	}
	var env stopContext
	if err := json.Unmarshal([]byte(out), &env); err != nil || env.HookSpecificOutput.HookEventName != "Stop" {
		t.Fatalf("not a Stop envelope: %q, %v", out, err)
	}
	ctx := env.HookSpecificOutput.AdditionalContext
	for _, want := range []string{`cerne work log W-0001 "<finding>"`, "--informs W-0001", "--note"} {
		if strings.Count(ctx, want) < 1 {
			t.Errorf("reminder lacks %q:\n%s", want, ctx)
		}
	}
	for _, once := range []string{"is still active as this turn ends", "cerne work log W-0001"} {
		if n := strings.Count(ctx, once); n != 1 {
			t.Errorf("%q appears %d times, want 1:\n%s", once, n, ctx)
		}
	}
	out, err = execCerneStdin(t, stopWithTranscript(t, "sess-find", projDir, tr), "hook", "stop-check")
	if err != nil || strings.Contains(out, "work log") {
		t.Fatalf("second stop of the session = %q, %v; want no findings reminder", out, err)
	}
}

// F-0635 crit. 2: no reminder with a log entry, below minFindingCalls, unbound,
// bound to a feature, or with hooks.work_reminder off.
func TestHookStopCheckFindingsReminderSilence(t *testing.T) {
	projDir, repoDir := findingsProject(t, "sess-few")
	enough := stopTranscript(t, toolCalls(minFindingCalls), nil)
	few := stopTranscript(t, toolCalls(minFindingCalls-1), nil)
	silent := func(name, sess, tr string) {
		t.Helper()
		out, err := execCerneStdin(t, stopWithTranscript(t, sess, projDir, tr), "hook", "stop-check")
		if err != nil || strings.Contains(out, "work log") {
			t.Errorf("%s: %q, %v; want no findings reminder", name, out, err)
		}
	}
	silent("below the threshold", "sess-few", few)
	silent("unbound", "sess-unbound", enough)

	if out, err := execCerne(t, "feature", "new", "Uma feature", "--context", "por quê", "--origin", "agent", "--dir", projDir); err != nil {
		t.Fatalf("feature new: %v\n%s", err, out)
	}
	if err := app.BindSession(filepath.Dir(repoDir), "sess-feature", "F-0001"); err != nil {
		t.Fatal(err)
	}
	silent("bound to a feature", "sess-feature", enough)

	if err := app.BindSession(filepath.Dir(repoDir), "sess-logged", "W-0001"); err != nil {
		t.Fatal(err)
	}
	if out, err := execCerne(t, "work", "log", "W-0001", "o OOM vem do cache sem teto", "--dir", projDir); err != nil {
		t.Fatalf("work log: %v\n%s", err, out)
	}
	silent("log has an entry", "sess-logged", enough)

	if out, err := execCerne(t, "work", "start", "Investigar a fila parada", "--dir", projDir); err != nil {
		t.Fatalf("work start: %v\n%s", err, out)
	}
	if err := app.BindSession(filepath.Dir(repoDir), "sess-off", "W-0002"); err != nil {
		t.Fatal(err)
	}
	offWorkReminder(t, projDir)
	silent("work_reminder off", "sess-off", enough)
}

// F-0635 crit. 2: the ration is per (session, W-): a session moved to another
// empty work is reminded about it, and moved back is not reminded again.
func TestHookStopCheckFindingsReminderPerSessionAndWork(t *testing.T) {
	projDir, repoDir := findingsProject(t, "sess-move")
	if out, err := execCerne(t, "work", "start", "Investigar a fila parada", "--dir", projDir); err != nil {
		t.Fatalf("work start: %v\n%s", err, out)
	}
	tr := stopTranscript(t, toolCalls(minFindingCalls), nil)
	for i, step := range []struct {
		work string
		want bool
	}{{"W-0001", true}, {"W-0002", true}, {"W-0001", false}} {
		if err := app.BindSession(filepath.Dir(repoDir), "sess-move", step.work); err != nil {
			t.Fatal(err)
		}
		out, err := execCerneStdin(t, stopWithTranscript(t, "sess-move", projDir, tr), "hook", "stop-check")
		if got := strings.Contains(out, "cerne work log "+step.work); err != nil || got != step.want {
			t.Errorf("step %d (%s): reminded = %v, want %v (%v)\n%s", i, step.work, got, step.want, err, out)
		}
	}
}

// F-0809 crit. 7: in a knowledge project this work reminder too waits for a
// turn that edited a file.
func TestHookStopCheckFindingsReminderKnowledge(t *testing.T) {
	projDir, _ := findingsProject(t, "sess-kb")
	markKnowledge(t, projDir)
	stop := func(calls []string) string {
		t.Helper()
		out, err := execCerneStdin(t, stopWithTranscript(t, "sess-kb", projDir, stopTranscript(t, calls, nil)), "hook", "stop-check")
		if err != nil {
			t.Fatalf("hook stop-check: %v\n%s", err, out)
		}
		return out
	}
	if out := stop(toolCalls(minFindingCalls)); strings.Contains(out, "work log") {
		t.Errorf("a turn with no edit was told to log its findings:\n%s", out)
	}
	if out := stop(append(toolCalls(minFindingCalls), webCall("e1", "Edit"))); !strings.Contains(out, "work log") {
		t.Errorf("a turn with an edit got no reminder:\n%s", out)
	}
}
