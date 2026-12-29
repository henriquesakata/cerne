package cli

import (
	"bytes"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/spf13/cobra"

	"github.com/henriquesakata/cerne/internal/verbs"
)

// F-0781 crit. 1: the line of a command keeps how long it took and the bytes it
// wrote to both streams, one that ends in error included.
func TestCallLogKeepsTimeAndBytes(t *testing.T) {
	projDir, _, repoDir := setupProject(t)
	t.Chdir(projDir)
	root := Root()
	root.AddCommand(verbs.MarkLocal(&cobra.Command{Use: "twostreams", Run: func(cmd *cobra.Command, _ []string) {
		_, _ = io.WriteString(cmd.OutOrStdout(), "12345")
		_, _ = io.WriteString(cmd.ErrOrStderr(), "123")
	}}))
	var out, errOut bytes.Buffer
	root.SetOut(&out)
	root.SetErr(&errOut)
	if err := Execute(root, []string{"twostreams"}); err != nil {
		t.Fatal(err)
	}
	stdout, stderr, err := execRecorded(t, "feature", "show", "F-0001")
	if err == nil {
		t.Fatal("feature show: no error")
	}
	got := callLog(t, filepath.Dir(repoDir))
	if len(got) != 2 {
		t.Fatalf("lines = %+v, want 2", got)
	}
	if out.String() != "12345" || errOut.String() != "123" || got[0].Bytes != 8 || got[0].Millis <= 0 {
		t.Errorf("out=%q err=%q line = %+v, want 8 bytes and a duration", out.String(), errOut.String(), got[0])
	}
	if want := int64(len(stdout) + len(stderr)); want == 0 || got[1].Bytes != want || got[1].Millis <= 0 {
		t.Errorf("failed line = %+v, want %d bytes and a duration", got[1], want)
	}
}

// F-0781 crit. 3: a log that cannot be written changes neither output nor error,
// and the line never holds an argument or an option value.
func TestCallMeasureChangesNothing(t *testing.T) {
	projDir, _, repoDir := setupProject(t)
	t.Chdir(projDir)
	args := []string{"search", "--bogus=SECRETVALUE", "SECRETARG"}
	out, errOut, err := execRecorded(t, args...)
	raw, rerr := os.ReadFile(filepath.Join(filepath.Dir(repoDir), "calllog.ndjson"))
	if rerr != nil || !strings.Contains(string(raw), `"bytes":`) || strings.Contains(string(raw), "SECRET") {
		t.Fatalf("line = %q, %v: want the measure and no value", raw, rerr)
	}
	log := filepath.Join(filepath.Dir(repoDir), "calllog.ndjson")
	if err := os.Remove(log); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(log, 0o500); err != nil { // the log cannot be appended to
		t.Fatal(err)
	}
	out2, errOut2, err2 := execRecorded(t, args...)
	if out2 != out || errOut2 != errOut || err == nil || err2 == nil || err2.Error() != err.Error() || ExitCode(err2) != ExitCode(err) {
		t.Errorf("changed: (%q, %q, %v) then (%q, %q, %v)", out, errOut, err, out2, errOut2, err2)
	}
}

// F-0781 crit. 3: counting does not take the stream away from what looks at it:
// a closed pipe is still survived (B-0161) and a child process still gets the
// file itself, which is how brew finds its terminal.
func TestCountedOutputStaysTheStream(t *testing.T) {
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	old := os.Stdout
	os.Stdout = w
	t.Cleanup(func() { os.Stdout = old; _ = w.Close() })
	root := Root()
	written := countOutput(root)
	if got := forChild(root.OutOrStdout()); got != io.Writer(w) {
		t.Errorf("forChild of a counted file = %T, want the file", got)
	}
	surviveClosedOutput(root)
	_ = r.Close()
	if n, err := root.OutOrStdout().Write([]byte("gone")); n != 4 || err != nil {
		t.Errorf("write to a closed pipe = %d, %v, want it dropped", n, err)
	}
	if written.Load() != 4 {
		t.Errorf("counted = %d, want 4", written.Load())
	}
}

// F-0781 crit. 2: a call through cerne mcp keeps the bytes of the response the
// tool gets back, the answer or the refusal.
func TestCallLogKeepsMCPResponseSize(t *testing.T) {
	projDir, _, repoDir := setupProject(t)
	exec := jsonExec(projDir, false)
	out, err := exec([]string{"status", "--json"}, "")
	if err != nil {
		t.Fatal(err)
	}
	_, refusal := exec([]string{"show", "F-9999", "--json"}, "")
	if refusal == nil {
		t.Fatal("show F-9999: no error")
	}
	got := callLog(t, filepath.Dir(repoDir))
	if len(got) != 2 || len(out) == 0 {
		t.Fatalf("lines = %+v, want 2", got)
	}
	for i, want := range []int{len(out), len(refusal.Error())} {
		if got[i].Channel != "mcp" || got[i].Bytes != int64(want) || got[i].Millis <= 0 {
			t.Errorf("line %d = %+v, want %d bytes and a duration", i, got[i], want)
		}
	}
}

// F-0781 crit. 1, 2: the duration is the clock's difference around the run, at
// least 1 ms, at both places that write the line.
func TestCallLogDurationIsTheRunsClock(t *testing.T) {
	projDir, _, repoDir := setupProject(t)
	t.Chdir(projDir)
	var step time.Duration
	now := time.Date(2026, 12, 29, 9, 0, 0, 0, time.UTC)
	old := callClock
	callClock = func() time.Time { now = now.Add(step); return now }
	t.Cleanup(func() { callClock = old })
	for _, step = range []time.Duration{1500 * time.Millisecond, 0} {
		if _, _, err := execRecorded(t, "brief"); err != nil {
			t.Fatal(err)
		}
		if _, err := jsonExec(projDir, false)([]string{"status", "--json"}, ""); err != nil {
			t.Fatal(err)
		}
	}
	got := callLog(t, filepath.Dir(repoDir))
	if len(got) != 4 || got[0].Millis != 1500 || got[1].Millis != 1500 || got[2].Millis != 1 || got[3].Millis != 1 {
		t.Fatalf("lines = %+v, want 1500, 1500, 1, 1 ms", got)
	}
}
