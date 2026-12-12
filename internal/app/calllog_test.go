package app

import (
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

var clT0 = time.Date(2026, 12, 11, 9, 0, 0, 0, time.FixedZone("BRT", -3*3600))

func readCallLines(t *testing.T, dir string) []CallRecord {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join(dir, "calllog.ndjson"))
	if err != nil {
		t.Fatal(err)
	}
	var out []CallRecord
	for _, l := range strings.Split(strings.TrimSpace(string(raw)), "\n") {
		var c CallRecord
		if err := json.Unmarshal([]byte(l), &c); err != nil {
			t.Fatalf("line %q: %v", l, err)
		}
		out = append(out, c)
	}
	return out
}

// F-0591 crit. 1: one line per call, with the time (UTC), the command path,
// channel, actor, whether it worked and, failed, the class; crit. 5: 0600.
func TestRecordCallAppendsLine(t *testing.T) {
	dir := t.TempDir()
	RecordCall(dir, CallRecord{TS: clT0, Command: "feature new", Channel: "cli", Actor: "agent", OK: true, Flags: []string{"parent"}})
	RecordCall(dir, CallRecord{TS: clT0, Command: "feature", Channel: "mcp", Actor: "human", Class: CallUnknownCommand, Word: "show", Suggestion: "cerne show"})
	got := readCallLines(t, dir)
	if len(got) != 2 {
		t.Fatalf("lines = %+v, want 2", got)
	}
	a, b := got[0], got[1]
	if !a.TS.Equal(clT0) || a.TS.Location() != time.UTC || a.Command != "feature new" || a.Channel != "cli" || a.Actor != "agent" ||
		!a.OK || a.Class != "" || strings.Join(a.Flags, ",") != "parent" {
		t.Fatalf("first = %+v", a)
	}
	if b.OK || b.Class != "unknown-command" || b.Word != "show" || b.Suggestion != "cerne show" || b.Channel != "mcp" {
		t.Fatalf("second = %+v", b)
	}
	if runtime.GOOS != "windows" {
		if fi, err := os.Stat(filepath.Join(dir, "calllog.ndjson")); err != nil || fi.Mode().Perm() != 0o600 {
			t.Fatalf("mode: %v %v", fi, err)
		}
	}
}

// F-0591 crit. 5: a log that cannot be written is dropped without a panic, and
// a missing cache is not created.
func TestRecordCallSwallowsFailure(t *testing.T) {
	missing := filepath.Join(t.TempDir(), "no-such-cache")
	RecordCall(missing, CallRecord{TS: clT0, Command: "status", OK: true})
	if _, err := os.Stat(missing); !os.IsNotExist(err) {
		t.Fatalf("cache created: %v", err)
	}
	dir := t.TempDir()
	if err := os.Mkdir(filepath.Join(dir, "calllog.ndjson"), 0o755); err != nil {
		t.Fatal(err)
	}
	RecordCall(dir, CallRecord{TS: clT0, Command: "status", OK: true})
}
