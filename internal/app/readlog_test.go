package app

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

// F-0602 crit. 2: one line with the time, the id, the channel, the actor and
// the session, in a file private to the user.
func TestRecordReadWritesOneLine(t *testing.T) {
	dir := t.TempDir()
	RecordRead(dir, qlT0, "N-0007", "mcp", "agent", "sess-1")
	RecordRead(dir, qlT0, "F-0001", "cli", "human", "")
	got := readReads(dir)
	if len(got) != 2 || !got[0].TS.Equal(qlT0) || got[0] != (readRecord{got[0].TS, "N-0007", "mcp", "agent", "sess-1"}) ||
		got[1].ID != "F-0001" || got[1].Session != "" {
		t.Fatalf("lines = %+v", got)
	}
	if runtime.GOOS == "windows" {
		return
	}
	if fi, err := os.Stat(filepath.Join(dir, "readlog.ndjson")); err != nil || fi.Mode().Perm() != 0o600 {
		t.Fatalf("mode: %v %v", fi, err)
	}
}

// F-0602 crit. 3: a torn last line is skipped on reading and does not swallow
// the next read; a log that cannot be written returns nothing and does not
// panic.
func TestReadLogTornLineAndFailure(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "readlog.ndjson"), []byte(`{"ts":"2026-12-01T00:00:00Z","id":"N-1"}`+"\n"+`{"ts":"2026-12-01T00:00:00Z","id":"N-`), 0o600); err != nil {
		t.Fatal(err)
	}
	if got := readReads(dir); len(got) != 1 || got[0].ID != "N-1" {
		t.Fatalf("torn: lines = %+v", got)
	}
	RecordRead(dir, qlT0, "N-2", "cli", "agent", "s")
	if got := readReads(dir); len(got) != 2 || got[1].ID != "N-2" {
		t.Fatalf("after torn: lines = %+v", got)
	}
	RecordRead(filepath.Join(dir, "missing", "dir"), qlT0, "N-3", "cli", "agent", "s")
	if got := readReads(filepath.Join(dir, "missing")); got != nil {
		t.Fatalf("missing log = %+v", got)
	}
}
