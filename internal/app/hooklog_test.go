package app

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/henriquesakata/cerne/internal/telemetry"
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

// F-0668 crit. 4: a log that cannot be written is dropped silently: no panic,
// nothing written anywhere else, and the log works again once it can be
// written (the hook's own answer is pinned at the cli level, in
// TestHookLogFailureKeepsAnswer).
func TestRecordHookFailsSilently(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, hookLogFile)
	if err := os.Mkdir(path, 0o700); err != nil {
		t.Fatal(err)
	}
	func() {
		defer func() {
			if r := recover(); r != nil {
				t.Fatalf("RecordHook panicked on an unwritable log: %v", r)
			}
		}()
		RecordHook(dir, HookRecord{Hook: HookStop, Event: "Stop", Bytes: 5})
	}()
	if es, _ := os.ReadDir(dir); len(es) != 1 || es[0].Name() != hookLogFile || !es[0].IsDir() {
		t.Fatalf("the cache dir changed: %v", es)
	}
	if es, _ := os.ReadDir(path); len(es) != 0 {
		t.Fatalf("dir = %v", es)
	}
	// A cache dir that does not exist is not created for a log.
	missing := filepath.Join(dir, "missing")
	RecordHook(missing, HookRecord{Hook: HookStop, Event: "Stop", Bytes: 5})
	if _, err := os.Stat(missing); !os.IsNotExist(err) {
		t.Fatalf("missing cache dir was created: %v", err)
	}
	// Once the log can be written again the next record lands.
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	RecordHook(dir, HookRecord{Hook: HookStop, Event: "Stop", Bytes: 5})
	if raw, err := os.ReadFile(path); err != nil || strings.Count(string(raw), "\n") != 1 {
		t.Fatalf("log = %q, %v", raw, err)
	}
}

// F-0668 crit. 1: the record has no free-text field. Every string it can carry
// is named here (the session id, the hook name, the event name, note ids, the
// cerne version); a new string field fails this until someone decides it is not
// text. The measures (F-0805) hold numbers, and phases by their fixed names.
func TestHookRecordHasNoTextField(t *testing.T) {
	allowed := map[string]bool{"HookRecord.Session": true, "HookRecord.Hook": true, "HookRecord.Event": true, "HookRecord.Notes": true,
		"HookRecord.Version": true, "Measures.Phases": true}
	known := []reflect.Type{reflect.TypeOf(HookRecord{}), reflect.TypeOf(HookParts{}), reflect.TypeOf(telemetry.Measures{}), reflect.TypeOf(telemetry.IndexMeasure{})}
	for _, ty := range known {
		for i := 0; i < ty.NumField(); i++ {
			f := ty.Field(i)
			ft := f.Type
			if ft.Kind() == reflect.Pointer {
				ft = ft.Elem()
			}
			switch ft.Kind() {
			case reflect.Int, reflect.Int64, reflect.Bool:
			case reflect.Struct:
				if ft != reflect.TypeOf(time.Time{}) && !slices.Contains(known, ft) {
					t.Fatalf("%s.%s has type %v: is it text?", ty.Name(), f.Name, f.Type)
				}
			default: // string, []string, map...
				if !allowed[ty.Name()+"."+f.Name] {
					t.Fatalf("%s.%s has type %v and is not in the allow-list of ids and names", ty.Name(), f.Name, f.Type)
				}
			}
		}
	}
}

var hlT0 = time.Date(2026, 12, 19, 12, 0, 0, 0, time.UTC)

func hl(dir, sess, hook string, bytes int, parts *HookParts, at time.Time) {
	RecordHook(dir, HookRecord{TS: at, Session: sess, Hook: hook, Event: "X", Bytes: bytes, Parts: parts})
}

// F-0668 crit. 2: bytes are summed per (hook, session); the median and the
// maximum run over the sessions the hook spoke in, the total over every line.
func TestHookUsagePerSession(t *testing.T) {
	dir := t.TempDir()
	hl(dir, "s0", HookSessionStart, 999, nil, hlT0.Add(-40*24*time.Hour)) // before since, but starts the log
	hl(dir, "s1", HookSessionStart, 100, nil, hlT0)
	hl(dir, "s1", HookSessionStart, 50, nil, hlT0) // a compaction: a second start in the same session
	hl(dir, "s2", HookSessionStart, 300, nil, hlT0)
	hl(dir, "s3", HookSessionStart, 200, nil, hlT0)
	hl(dir, "s1", HookToolNotes, 10, nil, hlT0)
	hl(dir, "s2", HookToolNotes, 30, nil, hlT0)
	hl(dir, "", HookToolNotes, 40, nil, hlT0)
	got := HookUsage(dir, hlT0.Add(-7*24*time.Hour))
	want := []HookStat{
		{Name: HookSessionStart, Sessions: 3, Median: 200, Max: 300, Total: 650},
		{Name: HookToolNotes, Sessions: 2, Median: 20, Max: 30, Total: 80, NoSession: 1},
	}
	if len(got.Hooks) != 2 || got.Hooks[0] != want[0] || got.Hooks[1] != want[1] {
		t.Fatalf("hooks = %+v, want %+v", got.Hooks, want)
	}
	if got.Sessions != 3 || got.Median != 200 || got.Max != 330 || got.Total != 730 || got.NoSession != 1 {
		t.Fatalf("top = %+v", got)
	}
	if got.LogSince == nil || !got.LogSince.Equal(hlT0.Add(-40*24*time.Hour)) {
		t.Fatalf("log since = %v", got.LogSince)
	}
}

// F-0668 crit. 3: the start block is split by part, in a fixed order, a part
// with nothing is left out; with no log the lists are [] and not null.
func TestHookUsageSessionStartParts(t *testing.T) {
	dir := t.TempDir()
	hl(dir, "s1", HookSessionStart, 150, &HookParts{Rules: 100, Work: 30, Other: 20}, hlT0)
	hl(dir, "s1", HookSessionStart, 60, &HookParts{Work: 40, Other: 20}, hlT0)
	hl(dir, "s2", HookSessionStart, 210, &HookParts{Rules: 200, Guide: 10}, hlT0)
	hl(dir, "s3", HookToolNotes, 5, &HookParts{Rules: 5}, hlT0) // parts only count on session-start
	got := HookUsage(dir, hlT0.Add(-time.Hour)).Parts
	want := []HookStat{
		{Name: "rules", Sessions: 2, Median: 150, Max: 200, Total: 300},
		{Name: "work", Sessions: 1, Median: 70, Max: 70, Total: 70},
		{Name: "guide", Sessions: 1, Median: 10, Max: 10, Total: 10},
		{Name: "other", Sessions: 1, Median: 40, Max: 40, Total: 40},
	}
	if len(got) != len(want) {
		t.Fatalf("parts = %+v, want %+v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("parts[%d] = %+v, want %+v", i, got[i], want[i])
		}
	}
	empty, err := json.Marshal(HookUsage(t.TempDir(), hlT0))
	if err != nil || !strings.Contains(string(empty), `"hooks":[]`) || !strings.Contains(string(empty), `"parts":[]`) || !strings.Contains(string(empty), `"log_since":null`) {
		t.Fatalf("empty = %s (%v)", empty, err)
	}
}

// F-0668 crit. 2: a hook whose lines all lack a session has no session to take
// a median of: the median and maximum are 0 and the lines count as no_session.
func TestHookUsageWithoutSessions(t *testing.T) {
	dir := t.TempDir()
	hl(dir, "", HookToolNotes, 40, nil, hlT0)
	hl(dir, "", HookToolNotes, 20, nil, hlT0)
	got := HookUsage(dir, hlT0.Add(-time.Hour))
	want := HookStat{Name: HookToolNotes, Total: 60, NoSession: 2}
	if len(got.Hooks) != 1 || got.Hooks[0] != want {
		t.Fatalf("hooks = %+v, want %+v", got.Hooks, want)
	}
	if got.Sessions != 0 || got.Median != 0 || got.Max != 0 || got.Total != 60 || got.NoSession != 2 {
		t.Fatalf("top = %+v", got)
	}
}
