package app

import (
	"reflect"
	"testing"
)

// F-0805 crit. 3: a slow run that handed over nothing is kept in the log and
// is no delivery: no session, median nor byte of the hook usage comes from it.
func TestHookUsageSkipsEmptyRuns(t *testing.T) {
	dir := t.TempDir()
	hl(dir, "s1", HookToolNotes, 100, nil, hlT0)
	RecordHook(dir, HookRecord{TS: hlT0, Session: "s2", Hook: HookGate, Millis: 1500})
	raw, err := logLines(dir + "/" + hookLogFile)
	if err != nil || len(raw) != 3 { // two lines and the final newline
		t.Fatalf("lines = %q, %v, want the empty run kept", raw, err)
	}
	st := HookUsage(dir, hlT0)
	if st.Sessions != 1 || st.Median != 100 || st.Total != 100 || len(st.Hooks) != 1 {
		t.Errorf("usage = %+v, want only the delivery", st)
	}
	RecordHook(dir, HookRecord{TS: hlT0, Hook: HookGate, Millis: 999}) // too fast to keep
	if again, _ := logLines(dir + "/" + hookLogFile); len(again) != 3 {
		t.Errorf("lines = %q, want no line for a fast empty run", again)
	}
}

// F-0805 crit. 3: an empty run counts on no card, and is no neighbour that
// decides which card a call belongs to.
func TestCerneUseSkipsEmptyRuns(t *testing.T) {
	cache, repo := cerneFixture(t)
	RecordHook(cache, HookRecord{TS: ccAt(2), Session: "s2", Hook: HookGate, Event: "PostToolUse", Bytes: 50})
	RecordHook(cache, HookRecord{TS: ccAt(3), Session: "s2", Hook: HookStop, Millis: 2000})
	got, err := CerneUseOf(cache, repo, "F-0001")
	if err != nil {
		t.Fatal(err)
	}
	if want := map[string]int{HookGate: 50}; !reflect.DeepEqual(got.HookBytes, want) {
		t.Errorf("hook bytes = %v, want %v", got.HookBytes, want)
	}
}
