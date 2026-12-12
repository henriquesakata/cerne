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

var qlT0 = time.Date(2026, 12, 10, 9, 0, 0, 0, time.UTC)

func readQueryLines(t *testing.T, dir string) []QueryRecord {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join(dir, "querylog.ndjson"))
	if err != nil {
		t.Fatal(err)
	}
	var out []QueryRecord
	for _, l := range strings.Split(strings.TrimSpace(string(raw)), "\n") {
		var q QueryRecord
		if json.Unmarshal([]byte(l), &q) == nil {
			out = append(out, q)
		}
	}
	return out
}

// F-0590 crit. 1: one line with the time, command, channel, actor, text, the
// number of results and at most the first three ids.
func TestRecordQueryWritesOneLine(t *testing.T) {
	dir := t.TempDir()
	RecordQuery(dir, qlT0, "search", "mcp", "agent", "deploy no gitea", 5, []string{"N-1", "N-2", "R-3", "D-4"})
	got := readQueryLines(t, dir)
	if len(got) != 1 {
		t.Fatalf("lines = %d, want 1", len(got))
	}
	q := got[0]
	if !q.TS.Equal(qlT0) || q.Command != "search" || q.Channel != "mcp" || q.Actor != "agent" ||
		q.Query != "deploy no gitea" || q.Results != 5 || strings.Join(q.Top, ",") != "N-1,N-2,R-3" {
		t.Fatalf("line = %+v", q)
	}
}

// F-0590 crit. 2: private to the user, like notedelivery.ndjson.
func TestRecordQueryFileIsPrivate(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("no unix modes")
	}
	dir := t.TempDir()
	RecordQuery(dir, qlT0, "ask", "cli", "human", "q", 0, nil)
	if fi, err := os.Stat(filepath.Join(dir, "querylog.ndjson")); err != nil || fi.Mode().Perm() != 0o600 {
		t.Fatalf("mode: %v %v", fi, err)
	}
}

// F-0590 crit. 2: a torn last line does not swallow the next query, and a
// write that cannot happen returns nothing and does not panic.
func TestRecordQueryTornLineAndFailure(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "querylog.ndjson"), []byte(`{"ts":"2026-12-01T00:00:00Z","cmd":"se`), 0o600); err != nil {
		t.Fatal(err)
	}
	RecordQuery(dir, qlT0, "search", "cli", "human", "after torn", 1, nil)
	if got := readQueryLines(t, dir); len(got) != 1 || got[0].Query != "after torn" {
		t.Fatalf("lines = %+v", got)
	}
	RecordQuery(filepath.Join(dir, "missing", "dir"), qlT0, "search", "cli", "human", "q", 0, nil)
}
