package app

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"

	"github.com/henriquesakata/cerne/internal/cost"
)

// timedLog writes the calls, all of session s1 while it was bound to F-0001,
// and returns what the card sums.
func timedLog(t *testing.T, calls ...CallRecord) *cost.CerneUse {
	t.Helper()
	cache, repo := cerneFixture(t)
	for i, c := range calls {
		c.TS, c.Session, c.Actor, c.OK = ccAt(12+i), "s1", "agent", true
		RecordCall(cache, c)
	}
	// a line after the last call, before the rebind: no call opened it (B-0142)
	RecordHook(cache, HookRecord{TS: ccAt(19), Session: "s1", Hook: HookGate, Event: "PostToolUse", Bytes: 1})
	got, err := CerneUseOf(cache, repo, "F-0001")
	if err != nil {
		t.Fatal(err)
	}
	return got
}

func spent(ms, bytes int64) *cost.CerneSpent { return &cost.CerneSpent{Millis: ms, Bytes: bytes} }

// F-0781 crit. 4: the card sums calls, time and bytes by command, and the two totals.
func TestCerneUseSumsTimeAndBytesByCommand(t *testing.T) {
	got := timedLog(t,
		CallRecord{Command: "show", Millis: 100, Bytes: 1000},
		CallRecord{Command: "show", Millis: 50},
		CallRecord{Command: "lint", Millis: 12000, Bytes: 81000},
		CallRecord{Command: "status", Millis: 5, Bytes: 7},
	)
	want := map[string]cost.CerneCommand{
		"show":   {Calls: 2, CerneSpent: spent(150, 1000)},
		"lint":   {Calls: 1, CerneSpent: spent(12000, 81000)},
		"status": {Calls: 1, CerneSpent: spent(5, 7)},
	}
	if !reflect.DeepEqual(got.ByCommand, want) || !reflect.DeepEqual(got.Total, spent(12155, 82007)) || got.Unmeasured != 0 {
		t.Fatalf("by command = %+v, total = %+v, unmeasured = %d", got.ByCommand, got.Total, got.Unmeasured)
	}
	raw, _ := json.Marshal(got)
	var back cost.CerneUse
	if err := json.Unmarshal(raw, &back); err != nil || !reflect.DeepEqual(back.ByCommand, want) {
		t.Fatalf("%s reads back as %+v, %v", raw, back.ByCommand, err)
	}
}

// F-0781 crit. 5: a command that runs until someone stops it is in no time
// total nor row, though it still is a call of the card.
func TestCerneUseLeavesEndlessCommandsOut(t *testing.T) {
	got := timedLog(t,
		CallRecord{Command: "show", Millis: 100, Bytes: 10},
		CallRecord{Command: "feature wait", Millis: 3_600_000, Bytes: 90},
		CallRecord{Command: "room watch", Millis: 60_000},
		CallRecord{Command: "ui"}, // an old line: not an unmeasured call either
	)
	if got.Calls != 4 || len(got.ByCommand) != 1 || !reflect.DeepEqual(got.Total, spent(100, 10)) || got.Unmeasured != 0 {
		t.Fatalf("calls = %d, by command = %+v, total = %+v, unmeasured = %d", got.Calls, got.ByCommand, got.Total, got.Unmeasured)
	}
}

// F-0781 crit. 6: old lines alone have no time nor size, never zero; with some
// measured, the others are counted as left out.
func TestCerneUseCountsUnmeasuredCalls(t *testing.T) {
	old := timedLog(t, CallRecord{Command: "show"}, CallRecord{Command: "lint"})
	raw, _ := json.Marshal(old)
	if old.Total != nil || old.Unmeasured != 2 || old.ByCommand["show"].CerneSpent != nil ||
		strings.Contains(string(raw), `"ms"`) || strings.Contains(string(raw), `"total"`) {
		t.Fatalf("old lines = %s", raw)
	}
	mixed := timedLog(t, CallRecord{Command: "show"}, CallRecord{Command: "show", Millis: 4, Bytes: 9}, CallRecord{Command: "lint"})
	want := map[string]cost.CerneCommand{"show": {Calls: 2, CerneSpent: spent(4, 9)}, "lint": {Calls: 1}}
	if !reflect.DeepEqual(mixed.ByCommand, want) || !reflect.DeepEqual(mixed.Total, spent(4, 9)) || mixed.Unmeasured != 2 {
		t.Fatalf("mixed = %+v, total = %+v, unmeasured = %d", mixed.ByCommand, mixed.Total, mixed.Unmeasured)
	}
}

// F-0781 crit. 1: the log's other reader takes an old line and a new one alike.
func TestCallUsageReadsOldAndNewLines(t *testing.T) {
	dir := t.TempDir()
	RecordCall(dir, CallRecord{TS: ccAt(1), Command: "show", Actor: "agent", OK: true})
	RecordCall(dir, CallRecord{TS: ccAt(2), Command: "show", Actor: "agent", OK: true, Millis: 3, Bytes: 5})
	if st := CallUsage(dir, ccAt(0)); st.ByCommand["show"].Agent != 2 {
		t.Fatalf("by command = %+v", st.ByCommand)
	}
}

// F-0781 crit. 4, 6: what a background process took and wrote is not the card's,
// and is no unmeasured call either.
func TestCerneUseLeavesBackgroundCallsOut(t *testing.T) {
	got := timedLog(t,
		CallRecord{Command: "compile", Millis: 100, Bytes: 10},
		CallRecord{Command: "compile", Millis: 900_000, Bytes: 5000, Background: true},
		CallRecord{Command: "update", Background: true},
	)
	want := map[string]cost.CerneCommand{"compile": {Calls: 1, CerneSpent: spent(100, 10)}}
	if got.Calls != 3 || !reflect.DeepEqual(got.ByCommand, want) || !reflect.DeepEqual(got.Total, spent(100, 10)) || got.Unmeasured != 0 {
		t.Fatalf("calls = %d, by command = %+v, total = %+v, unmeasured = %d", got.Calls, got.ByCommand, got.Total, got.Unmeasured)
	}
}

// F-0781 crit. 5: room read answers at once unless told to wait, so only then
// is it out; feature wait is out however it was called.
func TestCerneUseCountsOneShotRoomRead(t *testing.T) {
	got := timedLog(t,
		CallRecord{Command: "room read", Millis: 20, Bytes: 900, Flags: []string{"since"}},
		CallRecord{Command: "room read", Millis: 600_000, Bytes: 1, Flags: []string{"follow"}},
		CallRecord{Command: "room read", Millis: 600_000, Bytes: 1, Flags: []string{"once", "since"}},
		CallRecord{Command: "feature wait", Millis: 600_000, Flags: []string{"for"}},
	)
	want := map[string]cost.CerneCommand{"room read": {Calls: 1, CerneSpent: spent(20, 900)}}
	if !reflect.DeepEqual(got.ByCommand, want) || !reflect.DeepEqual(got.Total, spent(20, 900)) {
		t.Fatalf("by command = %+v, total = %+v", got.ByCommand, got.Total)
	}
}
