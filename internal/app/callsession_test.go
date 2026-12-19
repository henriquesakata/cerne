package app

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"
	"time"
)

var sessNow = time.Date(2026, 12, 18, 12, 0, 0, 0, time.UTC)

// sessLog records calls at sessNow-minutes (negative = before) and reads them back.
type sessLog struct {
	t   *testing.T
	dir string
}

func (l sessLog) rec(sess string, ago time.Duration, cmd, class, word string) {
	l.recAs(sess, "agent", "cli", ago, cmd, class, word)
}

func (l sessLog) recAs(sess, actor, channel string, ago time.Duration, cmd, class, word string) {
	RecordCall(l.dir, CallRecord{TS: sessNow.Add(-ago), Command: cmd, Channel: channel, Actor: actor, OK: class == "", Class: class, Word: word, Session: sess})
}

func (l sessLog) get() CallSessions {
	return CallUsage(l.dir, sessNow.Add(-7*24*time.Hour)).Sessions
}

const minute = time.Minute

// F-0664 crit. 2: a failure that comes again in the same session within 10 minutes.
func TestCallSessionsRepeatedError(t *testing.T) {
	l := sessLog{t, t.TempDir()}
	l.rec("A", 60*minute, "feature", CallUnknownCommand, "show")
	l.rec("A", 58*minute, "status", "", "")
	l.rec("A", 56*minute, "feature", CallUnknownCommand, "show")
	l.rec("A", 52*minute, "feature", CallUnknownCommand, "show")
	l.rec("A", 41*minute, "feature", CallUnknownCommand, "show") // 11 minute after the last: another moment
	l.rec("B", 30*minute, "feature", CallUnknownCommand, "show") // once in B
	l.rec("A", 30*minute, "feature", CallBadArgs, "")            // same path, other class
	l.rec("A", 29*minute, "feature", CallBadArgs, "")
	l.rec("A", 20*minute, "feature", CallUnknownCommand, "lsit") // other word
	l.rec("C", 9*24*60*minute, "feature", CallUnknownCommand, "show")
	l.rec("C", 9*24*60*minute-minute, "feature", CallUnknownCommand, "show") // repeat before the period
	got := l.get().Repeated
	want := []CallError{{Command: "feature", Class: CallUnknownCommand, Word: "show", Count: 3, Last: sessNow.Add(-52 * minute)}, {Command: "feature", Class: CallBadArgs, Count: 2, Last: sessNow.Add(-29 * minute)}}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("repeated = %+v, want %+v", got, want)
	}
}

// F-0664 crit. 2: a human-gate refusal is never a repeated error; a gate-document one still is.
func TestCallSessionsRepeatedLeavesHumanGateOut(t *testing.T) {
	l := sessLog{t, t.TempDir()}
	l.rec("A", 30*minute, "feature approve", CallHumanGate, "")
	l.rec("A", 28*minute, "feature approve", CallHumanGate, "")
	l.rec("A", 26*minute, "feature approve", CallHumanGate, "")
	l.rec("A", 20*minute, "feature start", CallGateDocument, "")
	l.rec("A", 19*minute, "feature start", CallGateDocument, "")
	got := l.get().Repeated
	want := []CallError{{Command: "feature start", Class: CallGateDocument, Count: 2, Last: sessNow.Add(-19 * minute)}}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("repeated = %+v, want %+v", got, want)
	}
}

// F-0664 crit. 2: two sequences, in two sessions or apart in one, add their failures.
func TestCallSessionsRepeatedSumsSequences(t *testing.T) {
	l := sessLog{t, t.TempDir()}
	l.rec("A", 60*minute, "feature", CallBadArgs, "")
	l.rec("A", 58*minute, "feature", CallBadArgs, "")
	l.rec("A", 40*minute, "feature", CallBadArgs, "") // another moment: starts a second sequence
	l.rec("A", 39*minute, "feature", CallBadArgs, "")
	l.rec("B", 30*minute, "feature", CallBadArgs, "")
	l.rec("B", 29*minute, "feature", CallBadArgs, "")
	got := l.get().Repeated
	want := []CallError{{Command: "feature", Class: CallBadArgs, Count: 6, Last: sessNow.Add(-29 * minute)}}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("repeated = %+v, want %+v", got, want)
	}
}

// F-0664 crit. 3: each group carries the time of its latest refusal, newest group first.
func TestCallSessionsAfterRefusalLastAndOrder(t *testing.T) {
	l := sessLog{t, t.TempDir()}
	l.rec("A", 50*minute, "feature approve", CallHumanGate, "")
	l.rec("A", 49*minute, "feature spec", "", "")
	l.rec("B", 40*minute, "feature approve", CallHumanGate, "")
	l.rec("B", 39*minute, "feature spec", "", "")
	l.rec("C", 20*minute, "feature start", CallGateDocument, "")
	l.rec("C", 19*minute, "status", "", "")
	got := l.get().AfterRefusal
	want := []AfterRefusal{
		{"feature start", CallGateDocument, "status", 1, sessNow.Add(-20 * minute)},
		{"feature approve", CallHumanGate, "feature spec", 2, sessNow.Add(-40 * minute)},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("after refusal = %+v\nwant %+v", got, want)
	}
}

// F-0664 crit. 3: the call after a gate refusal, grouped and counted.
func TestCallSessionsAfterRefusal(t *testing.T) {
	l := sessLog{t, t.TempDir()}
	l.rec("A", 50*minute, "feature approve", CallHumanGate, "")
	l.rec("A", 40*minute, "feature spec", "", "")
	l.rec("B", 50*minute, "feature approve", CallHumanGate, "")
	l.rec("B", 49*minute, "feature approve", CallHumanGate, "")
	l.rec("C", 50*minute, "feature start", CallGateDocument, "")
	l.rec("D", 50*minute, "feature approve", CallHumanGate, "")
	l.rec("D", 5*minute, "feature spec", "", "")
	l.recAs("", "agent", "cli", 50*minute, "feature approve", CallHumanGate, "") // no session: out
	l.rec("E", 50*minute, "feature approve", CallHumanGate, "")
	l.rec("E", 49*minute, "feature", CallUnknownCommand, "show") // the next call is a failure, in its typed form
	got := l.get().AfterRefusal
	at50, at49 := sessNow.Add(-50*minute), sessNow.Add(-49*minute)
	want := []AfterRefusal{
		{"feature approve", CallHumanGate, "", 1, at49}, // B's second refusal is the last call; newest first
		{"feature approve", CallHumanGate, "feature spec", 2, at50},
		{"feature approve", CallHumanGate, "feature approve", 1, at50},
		{"feature approve", CallHumanGate, "feature show", 1, at50},
		{"feature start", CallGateDocument, "", 1, at50},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("after refusal = %+v\nwant %+v", got, want)
	}
}

// F-0664 crit. 4: the share of sessions that began with next or context.
func TestCallSessionsStarts(t *testing.T) {
	l := sessLog{t, t.TempDir()}
	l.rec("A", 50*minute, "next", "", "")
	l.rec("B", 50*minute, "context", "", "")
	l.rec("C", 50*minute, "status", "", "")
	l.rec("D", 50*minute, "status", "", "")
	l.recAs("M", "agent", "mcp", 50*minute, "next", "", "")
	l.rec("E", 9*24*60*minute, "next", "", "") // began before the period
	l.rec("E", 10*minute, "status", "", "")
	l.rec("F", 9*24*60*minute, "next", "", "") // nothing in the period
	l.rec("A", 10*minute, "status", "", "")
	got := l.get()
	if got.Sessions != 6 || got.StartedRight != 4 || !reflect.DeepEqual(got.OtherStarts, []CallCount{{"status", 2}}) {
		t.Fatalf("starts = %+v", got)
	}
}

// F-0664 crit. 5: lines with no session count apart and feed none of the items.
func TestCallSessionsLeaveOutLinesWithoutSession(t *testing.T) {
	l := sessLog{t, t.TempDir()}
	l.rec("", 50*minute, "feature", CallUnknownCommand, "show")
	l.rec("", 49*minute, "feature", CallUnknownCommand, "show")
	l.rec("", 48*minute, "feature approve", CallHumanGate, "")
	l.rec("", 9*24*60*minute, "status", "", "") // before the period
	l.recAs("", "human", "cli", 47*minute, "status", "", "")
	got := l.get()
	if got.NoSession != 3 || got.Sessions != 0 || len(got.Repeated) != 0 || len(got.AfterRefusal) != 0 || len(got.OtherStarts) != 0 {
		t.Fatalf("got %+v", got)
	}
	old := t.TempDir()
	RecordCall(old, CallRecord{TS: sessNow.Add(-time.Hour), Command: "brief", Actor: "human", OK: true})
	b, err := json.Marshal(CallUsage(old, sessNow.Add(-24*time.Hour)).Sessions)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(b), "null") {
		t.Fatalf("empty json has null: %s", b)
	}
}

// recSugg records an agent failure that carries a suggestion.
func (l sessLog) recSugg(sess string, ago time.Duration, cmd, word, sugg string) {
	RecordCall(l.dir, CallRecord{TS: sessNow.Add(-ago), Command: cmd, Channel: "cli", Actor: "agent", Class: CallUnknownCommand, Word: word, Suggestion: sugg, Session: sess})
}

// F-0664 crit. 2: the same failure logged with two suggestions is one row.
func TestCallSessionsRepeatedIgnoresSuggestion(t *testing.T) {
	l := sessLog{t, t.TempDir()}
	l.recSugg("A", 30*minute, "feature", "show", "cerne show")
	l.recSugg("A", 28*minute, "feature", "show", "cerne show")
	l.recSugg("A", 26*minute, "feature", "show", "cerne feature spec")
	got := l.get().Repeated
	want := []CallError{{Command: "feature", Class: CallUnknownCommand, Word: "show", Suggestion: "cerne feature spec", Count: 3, Last: sessNow.Add(-26 * minute)}}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("repeated = %+v, want %+v", got, want)
	}
}

// F-0664 crit. 2, 3, 4: human lines never feed the session items.
func TestCallSessionsIgnoreHumanLines(t *testing.T) {
	l := sessLog{t, t.TempDir()}
	l.recAs("A", "human", "cli", 50*minute, "feature", CallUnknownCommand, "show")
	l.recAs("A", "human", "cli", 49*minute, "feature", CallUnknownCommand, "show")
	l.recAs("A", "human", "cli", 48*minute, "feature approve", CallHumanGate, "")
	l.recAs("H", "human", "cli", 47*minute, "status", "", "")
	got := l.get()
	if got.Sessions != 0 || got.StartedRight != 0 || len(got.Repeated) != 0 || len(got.AfterRefusal) != 0 || len(got.OtherStarts) != 0 {
		t.Fatalf("got %+v", got)
	}
}

// F-0664 crit. 2, 4: a repeat exactly at the window counts; a failed next starts right.
func TestCallSessionsWindowEdgeAndFailedStart(t *testing.T) {
	l := sessLog{t, t.TempDir()}
	l.rec("A", 30*minute, "feature", CallUnknownCommand, "show")
	l.rec("A", 20*minute, "feature", CallUnknownCommand, "show") // exactly 10 minutes
	l.rec("B", 30*minute, "next", CallBadArgs, "")
	got := l.get()
	if len(got.Repeated) != 1 || got.Repeated[0].Count != 2 {
		t.Fatalf("repeated = %+v", got.Repeated)
	}
	if got.Sessions != 2 || got.StartedRight != 1 || !reflect.DeepEqual(got.OtherStarts, []CallCount{{"feature show", 1}}) {
		t.Fatalf("starts = %+v", got)
	}
}
