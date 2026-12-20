package app

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/henriquesakata/cerne/internal/cost"
	"github.com/henriquesakata/cerne/internal/domain"
	"github.com/henriquesakata/cerne/internal/store"
)

var ccT0 = time.Date(2026, 12, 11, 9, 0, 0, 0, time.UTC)

func ccAt(min int) time.Time { return ccT0.Add(time.Duration(min) * time.Minute) }

// cerneFixture binds session s1 to F-0001 from +10m and to F-0002 from +20m,
// s2 to F-0001 from +0m and s3 (no log line anywhere) to F-0001.
func cerneFixture(t *testing.T) (cache, repo string) {
	t.Helper()
	cache, repo = t.TempDir(), t.TempDir()
	for _, id := range []string{"F-0001", "F-0002"} {
		if err := store.SaveFeature(repo, store.Feature{ID: id, Title: id, State: domain.StateInDevelopment, CreatedAt: ccT0, UpdatedAt: ccT0}); err != nil {
			t.Fatal(err)
		}
	}
	bind := func(sess, e string, min int) {
		if err := cost.AppendBind(cache, cost.Bind{Session: sess, Entity: e, Harness: cost.HarnessClaudeCode, TS: ccAt(min)}); err != nil {
			t.Fatal(err)
		}
	}
	bind("s1", "F-0001", 10)
	bind("s1", "F-0002", 20)
	bind("s2", "F-0001", 0)
	bind("s3", "F-0001", 0)
	return cache, repo
}

// F-0689 crit. 1, 3: a call counts on the card its session was bound to at the
// call's instant — before the bind, in the window, after the rebind, another
// session's, a session's with no bind — a findings exit is no failure, and a
// card session with no line in either log is counted apart.
func TestCerneUseCountsCallsInTheBindingWindow(t *testing.T) {
	cache, repo := cerneFixture(t)
	call := func(sess string, min int, cmd, class string) {
		RecordCall(cache, CallRecord{TS: ccAt(min), Session: sess, Command: cmd, Actor: "agent", OK: class == "", Class: class})
	}
	call("s1", 5, "show", CallUnknownFlag)                                                          // before the bind: no card
	call("s1", 12, "feature new", "")                                                               // F-0001
	call("s1", 13, "feature new", CallUnknownFlag)                                                  // F-0001, failed
	call("s1", 14, "lint", CallFindings)                                                            // F-0001, not a failure
	call("s2", 3, "feature new", CallUnknownFlag)                                                   // F-0001, failed
	call("s2", 4, "status", CallUnknownCommand)                                                     // F-0001, failed
	call("s1", 25, "feature new", CallUnknownFlag)                                                  // after the rebind: F-0002
	call("nope", 5, "feature new", CallUnknownFlag)                                                 // a session no card owns
	RecordCall(cache, CallRecord{TS: ccAt(12), Command: "show", OK: false, Class: CallUnknownFlag}) // no session
	got, err := CerneUseOf(cache, repo, "F-0001")
	if err != nil {
		t.Fatal(err)
	}
	want := &cost.CerneUse{Calls: 5, Failed: 3,
		FailedByClass:      map[string]int{CallUnknownFlag: 2, CallUnknownCommand: 1},
		FailedByCommand:    map[string]int{"feature new": 2, "status": 1},
		Source:             cost.CerneUseLocal,
		SessionsWithoutLog: 1}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("CerneUseOf(F-0001) = %+v, want %+v", got, want)
	}
	if o, _ := CerneUseOf(cache, repo, "F-0002"); o == nil || o.Calls != 1 || o.Failed != 1 {
		t.Fatalf("CerneUseOf(F-0002) = %+v", o)
	}
}

// F-0689 crit. 2: the bytes each hook put in the prompt count on the card the
// session was bound to when the hook spoke.
func TestCerneUseSumsHookBytes(t *testing.T) {
	cache, repo := cerneFixture(t)
	RecordHook(cache, HookRecord{TS: ccAt(1), Session: "s2", Hook: HookSessionStart, Event: "SessionStart", Bytes: 700})
	RecordHook(cache, HookRecord{TS: ccAt(2), Session: "s2", Hook: HookGate, Event: "PostToolUse", Bytes: 50})
	RecordHook(cache, HookRecord{TS: ccAt(3), Session: "s2", Hook: HookGate, Event: "PostToolUse", Bytes: 30})
	RecordHook(cache, HookRecord{TS: ccAt(5), Session: "s1", Hook: HookGate, Event: "PostToolUse", Bytes: 9}) // before the bind
	RecordHook(cache, HookRecord{TS: ccAt(21), Session: "s1", Hook: HookStop, Event: "Stop", Bytes: 4})       // F-0002
	got, err := CerneUseOf(cache, repo, "F-0001")
	if err != nil {
		t.Fatal(err)
	}
	if want := map[string]int{HookSessionStart: 700, HookGate: 80}; !reflect.DeepEqual(got.HookBytes, want) {
		t.Fatalf("hook bytes = %v, want %v", got.HookBytes, want)
	}
	if got.Calls != 0 || got.SessionsWithoutLog != 1 { // s1 has lines (outside the card), s3 none
		t.Fatalf("calls %d, without log %d", got.Calls, got.SessionsWithoutLog)
	}
}

// F-0689 crit. 5: no line of the card's sessions in the logs — none, or none
// there — reads as not measured, never as a zero.
func TestCerneUseNothingIsNotMeasured(t *testing.T) {
	cache, repo := cerneFixture(t)
	if got, err := CerneUseOf(cache, repo, "F-0001"); err != nil || got != nil {
		t.Fatalf("no log: %+v, %v; want nil", got, err)
	}
	RecordCall(cache, CallRecord{TS: ccAt(1), Session: "elsewhere", Command: "show", OK: true})
	if got, _ := CerneUseOf(cache, repo, "F-0001"); got != nil {
		t.Fatalf("another machine's session only: %+v; want nil", got)
	}
}

// F-0689 crit. 6: a flag, the typed word and the suggestion of a call never
// reach the result, nor its JSON.
func TestCerneUseCarriesNoContent(t *testing.T) {
	cache, repo := cerneFixture(t)
	RecordCall(cache, CallRecord{TS: ccAt(3), Session: "s2", Command: "feature new", Actor: "agent", Class: CallUnknownFlag,
		Flags: []string{"FLAG-F0689"}, Word: "WORD-F0689", Suggestion: "SUGGEST-F0689"})
	RecordHook(cache, HookRecord{TS: ccAt(3), Session: "s2", Hook: HookGate, Event: "PostToolUse", Bytes: 9, Notes: []string{"N-NOTE-F0689"}})
	got, _ := CerneUseOf(cache, repo, "F-0001")
	if got == nil || got.Failed != 1 {
		t.Fatalf("got %+v", got)
	}
	raw, _ := json.Marshal(got)
	for _, m := range []string{"FLAG-F0689", "WORD-F0689", "SUGGEST-F0689", "N-NOTE-F0689"} {
		if strings.Contains(string(raw), m) {
			t.Fatalf("%s leaked into %s", m, raw)
		}
	}
}

// F-0689 crit. 1, 6: an unknown top-level word is logged with an empty command;
// it stays an empty key in the failures by command, and the typed word is not
// the key nor anywhere else, JSON round trip included.
func TestCerneUseKeepsTheUnknownCommandEmpty(t *testing.T) {
	cache, repo := cerneFixture(t)
	RecordCall(cache, CallRecord{TS: ccAt(3), Session: "s2", Command: "", Actor: "agent", Class: CallUnknownCommand, Word: "stauts-F0689", Suggestion: "status"})
	got, _ := CerneUseOf(cache, repo, "F-0001")
	if got == nil || !reflect.DeepEqual(got.FailedByCommand, map[string]int{"": 1}) {
		t.Fatalf("got %+v, want one failure under the empty command", got)
	}
	raw, _ := json.Marshal(got)
	var back cost.CerneUse
	if err := json.Unmarshal(raw, &back); err != nil || !reflect.DeepEqual(back.FailedByCommand, got.FailedByCommand) || strings.Contains(string(raw), "stauts-F0689") {
		t.Fatalf("round trip %s -> %+v, %v", raw, back, err)
	}
}
