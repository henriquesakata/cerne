package app

import (
	"encoding/json"
	"os"
	"path/filepath"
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
	call("s1", 5, "show", CallUnknownFlag)                                                                     // before the bind, no line between: it opened the binding, F-0001, though it failed (B-0142)
	call("s1", 12, "feature new", "")                                                                          // F-0001
	call("s1", 13, "feature new", CallUnknownFlag)                                                             // F-0001, failed
	call("s1", 14, "lint", CallFindings)                                                                       // F-0001, not a failure
	RecordHook(cache, HookRecord{TS: ccAt(15), Session: "s1", Hook: HookGate, Event: "PostToolUse", Bytes: 1}) // a line before the rebind: the lint opened nothing (B-0142)
	call("s2", 3, "feature new", CallUnknownFlag)                                                              // F-0001, failed
	call("s2", 4, "status", CallUnknownCommand)                                                                // F-0001, failed
	call("s1", 25, "feature new", CallUnknownFlag)                                                             // after the rebind: F-0002
	call("nope", 5, "feature new", CallUnknownFlag)                                                            // a session no card owns
	RecordCall(cache, CallRecord{TS: ccAt(12), Command: "show", OK: false, Class: CallUnknownFlag})            // no session
	got, err := CerneUseOf(cache, repo, "F-0001")
	if err != nil {
		t.Fatal(err)
	}
	want := &cost.CerneUse{Calls: 6, Failed: 4, HookBytes: map[string]int{HookGate: 1},
		FailedByClass:      map[string]int{CallUnknownFlag: 3, CallUnknownCommand: 1},
		FailedByCommand:    map[string]int{"feature new": 2, "status": 1, "show": 1},
		Source:             cost.CerneUseLocal,
		SessionsWithoutLog: 1,
		ByCommand:          map[string]cost.CerneCommand{"show": {Calls: 1}, "feature new": {Calls: 3}, "lint": {Calls: 1}, "status": {Calls: 1}},
		Unmeasured:         6}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("CerneUseOf(F-0001) = %+v, want %+v", got, want)
	}
	if o, _ := CerneUseOf(cache, repo, "F-0002"); o == nil || o.Calls != 1 || o.Failed != 1 {
		t.Fatalf("CerneUseOf(F-0002) = %+v", o)
	}
}

// F-0689 crit. 2: the bytes each hook put in the prompt count on the card the
// session was bound to when the hook spoke, else on the next one it binds (the
// session-start line is written before the bind); after the last binding's
// close, on none.
func TestCerneUseSumsHookBytes(t *testing.T) {
	cache, repo := cerneFixture(t)
	RecordHook(cache, HookRecord{TS: ccAt(1), Session: "s2", Hook: HookSessionStart, Event: "SessionStart", Bytes: 700})
	RecordHook(cache, HookRecord{TS: ccAt(2), Session: "s2", Hook: HookGate, Event: "PostToolUse", Bytes: 50})
	RecordHook(cache, HookRecord{TS: ccAt(3), Session: "s2", Hook: HookGate, Event: "PostToolUse", Bytes: 30})
	RecordHook(cache, HookRecord{TS: ccAt(5), Session: "s1", Hook: HookGate, Event: "PostToolUse", Bytes: 9}) // before the first bind of s1: counts on its first card
	RecordHook(cache, HookRecord{TS: ccAt(21), Session: "s1", Hook: HookStop, Event: "Stop", Bytes: 4})       // F-0002
	got, err := CerneUseOf(cache, repo, "F-0001")
	if err != nil {
		t.Fatal(err)
	}
	if want := map[string]int{HookSessionStart: 700, HookGate: 89}; !reflect.DeepEqual(got.HookBytes, want) {
		t.Fatalf("hook bytes = %v, want %v", got.HookBytes, want)
	}
	if got.Calls != 0 || got.SessionsWithoutLog != 1 { // s1 has lines (outside the card), s3 none
		t.Fatalf("calls %d, without log %d", got.Calls, got.SessionsWithoutLog)
	}
}

// F-0689 crit. 3, 5: the card has no session, or no log is readable: not
// measured. Logs that exist but hold nothing of the card's sessions, or hold
// them outside its bindings: a measured zero that says the sessions have no
// line, never "not measured" (the stamp is written once).
func TestCerneUseNotMeasuredOnlyWithoutLogsOrSessions(t *testing.T) {
	cache, repo := cerneFixture(t)
	if got, err := CerneUseOf(cache, repo, "F-0001"); err != nil || got != nil {
		t.Fatalf("no log: %+v, %v; want nil", got, err)
	}
	RecordCall(cache, CallRecord{TS: ccAt(1), Session: "elsewhere", Command: "show", OK: true})
	got, err := CerneUseOf(cache, repo, "F-0001")
	if err != nil || got == nil || got.Calls != 0 || got.Failed != 0 || got.SessionsWithoutLog != 3 || got.Source != cost.CerneUseLocal {
		t.Fatalf("logs without a line of the card's sessions: %+v, %v; want a measured zero with 3 sessions without log", got, err)
	}
	RecordCall(cache, CallRecord{TS: ccAt(5), Session: "s1", Command: "show", OK: false, Class: CallUnknownFlag}) // before the bind of s1
	RecordHook(cache, HookRecord{TS: ccAt(7), Session: "s1", Hook: HookGate, Event: "PostToolUse", Bytes: 1})     // a line between the call and the bind: the call opened nothing (B-0142)
	got, _ = CerneUseOf(cache, repo, "F-0001")
	if got == nil || got.Calls != 0 || got.SessionsWithoutLog != 2 {
		t.Fatalf("lines all outside the bindings: %+v; want a measured zero, s2 and s3 without log", got)
	}
	if got, _ := CerneUseOf(cache, repo, "F-0009"); got != nil {
		t.Fatalf("a card with no session: %+v; want nil", got)
	}
}

// F-0689 crit. 3: a log that exists but cannot be read is an error, so the
// stamp can say so; the missing one is no error.
func TestCerneUseReportsAnUnreadableLog(t *testing.T) {
	cache, repo := cerneFixture(t)
	if err := os.Mkdir(filepath.Join(cache, callLogFile), 0o755); err != nil {
		t.Fatal(err)
	}
	if _, err := CerneUseOf(cache, repo, "F-0001"); err == nil {
		t.Fatal("an unreadable call log read as empty")
	}
}

// F-0689 crit. 1: the shape of a real session (a release run). The call log
// stamps a command when it ends: `feature start` precedes the binding its
// hook writes by ~70 ms, the close event of `feature complete` is written
// inside it, and `work start` binds a W- that refs the card.
func TestCerneUseCountsTheOpeningAndTheClosingCommand(t *testing.T) {
	cache, repo := t.TempDir(), t.TempDir()
	for _, id := range []string{"F-0001", "F-0002"} {
		if err := store.SaveFeature(repo, store.Feature{ID: id, Title: id, State: domain.StateInDevelopment, CreatedAt: ccT0, UpdatedAt: ccT0}); err != nil {
			t.Fatal(err)
		}
	}
	if err := store.SaveWork(repo, store.Work{ID: "W-0003", Title: "w", State: domain.WorkActive, Refs: []string{"F-0001"}, CreatedAt: ccT0, UpdatedAt: ccT0}); err != nil {
		t.Fatal(err)
	}
	at := func(s float64) time.Time { return ccT0.Add(time.Duration(s * float64(time.Second))) }
	bind := func(sess, e string, s float64) {
		if err := cost.AppendBind(cache, cost.Bind{Session: sess, Entity: e, Harness: cost.HarnessClaudeCode, TS: at(s)}); err != nil {
			t.Fatal(err)
		}
	}
	call := func(sess string, s float64, cmd string, ok bool) {
		class := ""
		if !ok {
			class = CallNotFound
		}
		RecordCall(cache, CallRecord{TS: at(s), Session: sess, Command: cmd, Actor: "agent", OK: ok, Class: class})
	}
	call("a", 12.866, "feature start", true)
	bind("a", "F-0001", 12.939)
	call("a", 14.5, "show", false)
	call("b", 28.2, "feature start", true)
	bind("b", "F-0002", 28.373)
	call("b", 30, "show", false)
	call("b", 42.1, "push", true)
	if err := store.AppendEvent(repo, func() domain.Event {
		e := domain.NewEvent("F-0002", "feature.completed", nil, "agent")
		e.At = at(43)
		return e
	}()); err != nil {
		t.Fatal(err)
	}
	call("b", 45.29, "feature complete", true)
	call("c", 56.01, "work start", true)
	bind("c", "W-0003", 56.084)
	call("c", 58, "show", false)
	call("c", 60, "feature complete", true) // F-0001 is not closed in events here: an ordinary call
	one, _ := CerneUseOf(cache, repo, "F-0001")
	two, _ := CerneUseOf(cache, repo, "F-0002")
	if one == nil || one.Calls != 5 || one.Failed != 2 || two == nil || two.Calls != 4 || two.Failed != 1 {
		t.Fatalf("F-0001 %+v, F-0002 %+v; want 5/2 and 4/1 (start, calls and close-out included)", one, two)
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

// F-0689 crit. 6: a wrong subcommand under a group is logged under the group;
// the key is never the typed word.
func TestCerneUseKeysAWrongSubcommandByTheGroup(t *testing.T) {
	cache, repo := cerneFixture(t)
	RecordCall(cache, CallRecord{TS: ccAt(3), Session: "s2", Command: "feature", Actor: "agent", Class: CallUnknownCommand, Word: "complet-F0689", Suggestion: "feature complete"})
	got, _ := CerneUseOf(cache, repo, "F-0001")
	raw, _ := json.Marshal(got)
	if got == nil || !reflect.DeepEqual(got.FailedByCommand, map[string]int{"feature": 1}) || strings.Contains(string(raw), "complet-F0689") {
		t.Fatalf("got %s", raw)
	}
}

// F-0692 crit. 5: the notes delivered to a card's sessions and the ones used
// afterwards, by the hooks' rule (the binding at the line's instant, else the
// session's next card); no delivery log, or one without a use line, leaves the
// numbers out instead of at zero.
func TestCerneUseCountsNotesDeliveredAndUsed(t *testing.T) {
	cache, repo := cerneFixture(t)
	RecordCall(cache, CallRecord{TS: ccAt(12), Session: "s1", Command: "show", OK: true})
	if got, _ := CerneUseOf(cache, repo, "F-0001"); got.NotesDelivered != nil || got.NotesUsed != nil {
		t.Fatalf("no delivery log: %+v", got)
	}
	RecordNoteDeliveries(cache, ccAt(1), DeliveryEdit, "a.go", "s2", []string{"N-0001", "N-0002"}) // F-0001
	RecordNoteDeliveries(cache, ccAt(5), DeliveryContext, "F-0001", "s1", []string{"N-0001"})     // before the bind: F-0001
	RecordNoteDeliveries(cache, ccAt(22), DeliveryEdit, "a.go", "s1", []string{"N-0003"})         // F-0002
	RecordNoteDeliveries(cache, ccAt(2), DeliveryEdit, "a.go", "other", []string{"N-0009"})       // no card
	got, _ := CerneUseOf(cache, repo, "F-0001")
	if got.NotesDelivered == nil || *got.NotesDelivered != 3 || got.NotesUsed != nil {
		t.Fatalf("delivered without a use line: %+v", got)
	}
	RecordNoteUse(cache, "N-0001", "s2", ccAt(3)) // used on F-0001
	RecordNoteUse(cache, "N-0003", "s1", ccAt(23))
	got, _ = CerneUseOf(cache, repo, "F-0001")
	if got.NotesDelivered == nil || *got.NotesDelivered != 3 || got.NotesUsed == nil || *got.NotesUsed != 1 {
		t.Fatalf("F-0001 = %+v", got)
	}
	two, _ := CerneUseOf(cache, repo, "F-0002")
	if two.NotesDelivered == nil || *two.NotesDelivered != 1 || two.NotesUsed == nil || *two.NotesUsed != 1 {
		t.Fatalf("F-0002 = %+v", two)
	}
}

// F-0692 crit. 5: an anchor stamped before the fields reads, and the fields
// are absent from the JSON when not measured.
func TestCerneUseOldAnchorReadsAndOmitsUnmeasuredNotes(t *testing.T) {
	var u cost.CerneUse
	if err := json.Unmarshal([]byte(`{"calls":1,"failed":0,"source":"local-logs","sessions_without_log":0}`), &u); err != nil || u.NotesDelivered != nil {
		t.Fatalf("%+v %v", u, err)
	}
	raw, _ := json.Marshal(u)
	if strings.Contains(string(raw), "notes_") {
		t.Fatalf("unmeasured notes in the JSON: %s", raw)
	}
}

// F-0692 crit. 5: a log holding only use lines has no delivery to count: the
// notes stay "not measured", never zero.
func TestCerneUseOnlyUseLinesIsNotMeasured(t *testing.T) {
	cache, repo := cerneFixture(t)
	RecordCall(cache, CallRecord{TS: ccAt(12), Session: "s1", Command: "show", OK: true})
	RecordNoteUse(cache, "N-0001", "s1", ccAt(3))
	if got, _ := CerneUseOf(cache, repo, "F-0001"); got.NotesDelivered != nil || got.NotesUsed != nil {
		t.Fatalf("only use lines must read as not measured: %+v", got)
	}
}

// F-0826 crit. 7: what reads a card's own lines of the local logs skips the
// other sessions' without decoding them, and answers the same.
func TestCardLogsSkipOtherSessionsUndecoded(t *testing.T) {
	cache, repo := cerneFixture(t)
	lines := func(file string, n int, line string) {
		t.Helper()
		f, err := os.OpenFile(filepath.Join(cache, file), os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
		if err != nil {
			t.Fatal(err)
		}
		defer f.Close()
		if _, err := f.WriteString(strings.Repeat(line+"\n", n)); err != nil {
			t.Fatal(err)
		}
	}
	// lines no byte says are another session's are read as before
	lines(callLogFile, 1, `{"ts":"2026-12-11T09:12:00Z","cmd":"show","ok":true, "session" : "s1"}`)
	lines(callLogFile, 1, `{"ts":"2026-12-11T09:13:00Z","cmd":"lint","ok":true,"session":"s\u0031"}`)
	RecordCall(cache, CallRecord{TS: ccAt(14), Session: "s1", Command: "push", OK: true})
	RecordHook(cache, HookRecord{TS: ccAt(15), Session: "s1", Hook: HookGate, Event: "PostToolUse", Bytes: 7})
	RecordNoteDeliveries(cache, ccAt(16), DeliveryEdit, "a.go", "s1", []string{"N-0001"})
	RecordNoteUse(cache, "N-0001", "s1", ccAt(17))
	read := func() (*cost.CerneUse, []ShownNote) {
		u, err := CerneUseOf(cache, repo, "F-0001")
		if err != nil {
			t.Fatal(err)
		}
		shown, err := ShownNotes(cache, repo, "F-0001")
		if err != nil {
			t.Fatal(err)
		}
		return u, shown
	}
	use, shown := read()
	if use.Calls != 3 || use.HookBytes[HookGate] != 7 || *use.NotesDelivered != 1 || *use.NotesUsed != 1 || len(shown) != 1 || !shown[0].Read {
		t.Fatalf("the card's own lines: %+v %+v", use, shown)
	}
	before := testing.AllocsPerRun(1, func() { read() })
	lines(callLogFile, 3000, `{"ts":"2026-12-11T09:12:00Z","cmd":"show","ok":true,"session":"other"}`)
	lines(hookLogFile, 3000, `{"ts":"2026-12-11T09:12:00Z","session":"other","hook":"gate","event":"PostToolUse","bytes":5}`)
	lines(deliveryFile, 3000, `{"ts":"2026-12-11T09:12:00Z","note":"N-0002","channel":"edit","session":"other"}`)
	if after := testing.AllocsPerRun(1, func() { read() }); after > before+1000 {
		t.Errorf("%.0f allocations with 9000 lines of another session, %.0f without", after, before)
	}
	if u, s := read(); !reflect.DeepEqual(u, use) || !reflect.DeepEqual(s, shown) {
		t.Errorf("with the lines of another session: %+v %+v, want %+v %+v", u, s, use, shown)
	}
}
