package cli

import (
	"bytes"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/henriquesakata/cerne/internal/app"
	"github.com/henriquesakata/cerne/internal/version"
)

// stepClock makes every reading of the command clock step later than the one
// before.
func stepClock(t *testing.T, step *time.Duration) {
	t.Helper()
	now := time.Date(2026, 12, 30, 9, 0, 0, 0, time.UTC)
	old := callClock
	callClock = func() time.Time { now = now.Add(*step); return now }
	t.Cleanup(func() { callClock = old })
}

// execHook runs a hook through Execute, as the binary does.
func execHook(t *testing.T, stdin string, args ...string) string {
	t.Helper()
	root := Root()
	out := &bytes.Buffer{}
	root.SetIn(strings.NewReader(stdin))
	root.SetOut(out)
	root.SetErr(out)
	if err := Execute(root, args); err != nil {
		t.Fatalf("%v: %v\n%s", args, err, out)
	}
	return out.String()
}

// F-0805 crit. 3: a line of the hook log says how long the hook took until it
// handed over its text; a run of 1 s or more that handed over nothing is
// logged too, at its end, and a faster one is not.
func TestHookLogKeepsDuration(t *testing.T) {
	projDir, repoDir := toolNotesProject(t, []string{"Gotcha do go build", "bash:go"})
	noSSH(t)
	t.Chdir(projDir)
	var step time.Duration
	stepClock(t, &step)
	cache := filepath.Dir(repoDir)

	step = 40 * time.Millisecond
	if out := execHook(t, bashJSON(t, "s1", projDir, "go build ./..."), "hook", "tool-notes"); out == "" {
		t.Fatal("tool-notes delivered nothing")
	}
	_, recs := readHookLog(t, cache)
	if len(recs) != 1 || recs[0].Millis != 40 || recs[0].Bytes == 0 {
		t.Fatalf("delivery line = %+v, want 40 ms", recs)
	}
	// F-0805 crit. 4: where the time went and in which version, as a call says.
	if recs[0].Measures == nil || recs[0].Measures.CPUMs == nil || recs[0].Version != version.Short() {
		t.Errorf("delivery line = %+v, want measures and the version", recs[0])
	}

	step = 999 * time.Millisecond
	execHook(t, bashJSON(t, "s1", projDir, "ls"), "hook", "tool-notes")
	if _, recs = readHookLog(t, cache); len(recs) != 1 {
		t.Fatalf("a run under 1 s with nothing was logged: %+v", recs)
	}

	step = time.Second
	if out := execHook(t, bashJSON(t, "s1", projDir, "ls"), "hook", "tool-notes"); out != "" {
		t.Fatalf("ls delivered %q", out)
	}
	_, recs = readHookLog(t, cache)
	if len(recs) != 2 || recs[1].Hook != app.HookToolNotes || recs[1].Millis != 1000 || recs[1].Bytes != 0 {
		t.Fatalf("slow run with nothing = %+v, want a 0-byte tool-notes line of 1000 ms", recs)
	}
	if recs[1].Measures == nil || recs[1].Version == "" {
		t.Errorf("slow run with nothing = %+v, want measures and the version", recs[1])
	}

	// Not a hook run: cerne hook install and the detached refresh.
	execHook(t, "", "hook", "refresh-clone")
	if _, recs = readHookLog(t, cache); len(recs) != 2 {
		t.Fatalf("a detached refresh was logged: %+v", recs)
	}
}
