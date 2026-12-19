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

// F-0668 crit. 1, 4: one line with time, session, hook, event, bytes, parts
// and note ids, nothing else (never the text), private (0600); no bytes, no line.
func TestRecordHookKeepsNoText(t *testing.T) {
	dir := t.TempDir()
	ts := time.Date(2026, 12, 19, 9, 0, 0, 0, time.FixedZone("BRT", -3*3600))
	RecordHook(dir, HookRecord{TS: ts, Session: "s1", Hook: HookSessionStart, Event: "SessionStart", Bytes: 120,
		Parts: &HookParts{Rules: 100, Guide: 20}, Notes: []string{"N-0001"}})
	RecordHook(dir, HookRecord{Session: "s1", Hook: HookStop, Event: "Stop", Bytes: 0})
	RecordHook(dir, HookRecord{Session: "s1", Hook: "", Event: "Stop", Bytes: 5})
	path := filepath.Join(dir, hookLogFile)
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(strings.TrimSpace(string(raw)), "\n")
	if len(lines) != 1 {
		t.Fatalf("lines = %q, want 1", lines)
	}
	var m map[string]json.RawMessage
	if err := json.Unmarshal([]byte(lines[0]), &m); err != nil {
		t.Fatal(err)
	}
	for k := range m {
		switch k {
		case "ts", "session", "hook", "event", "bytes", "parts", "notes":
		default:
			t.Fatalf("unexpected key %q", k)
		}
	}
	var rec HookRecord
	if err := json.Unmarshal([]byte(lines[0]), &rec); err != nil {
		t.Fatal(err)
	}
	if rec.TS.Location() != time.UTC || !rec.TS.Equal(ts) || rec.Bytes != 120 || rec.Parts.Rules != 100 || rec.Notes[0] != "N-0001" {
		t.Fatalf("rec = %+v", rec)
	}
	if runtime.GOOS != "windows" {
		if fi, err := os.Stat(path); err != nil || fi.Mode().Perm() != 0o600 {
			t.Fatalf("mode: %v %v", fi, err)
		}
	}
}

// F-0668 crit. 4: a log that cannot be written is dropped without a panic.
func TestRecordHookFailsSilently(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, hookLogFile)
	if err := os.Mkdir(path, 0o700); err != nil {
		t.Fatal(err)
	}
	RecordHook(dir, HookRecord{Hook: HookStop, Event: "Stop", Bytes: 5})
	if es, _ := os.ReadDir(path); len(es) != 0 {
		t.Fatalf("dir = %v", es)
	}
}
