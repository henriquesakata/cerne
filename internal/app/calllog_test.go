package app

import (
	"encoding/json"
	"fmt"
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

// F-0591 crit. 6: the period's calls by command and actor, the agent error
// rate, the most repeated agent errors with count and last time, and the
// human gate hits apart from them.
func TestCallUsage(t *testing.T) {
	dir := t.TempDir()
	now := time.Date(2026, 12, 11, 12, 0, 0, 0, time.UTC)
	since := now.Add(-7 * 24 * time.Hour)
	at := func(h int) time.Time { return now.Add(-time.Duration(h) * time.Hour) }
	rec := func(h int, cmd, actor, class, word, sug string) {
		RecordCall(dir, CallRecord{TS: at(h), Command: cmd, Channel: "cli", Actor: actor, OK: class == "", Class: class, Word: word, Suggestion: sug})
	}
	rec(10*24, "feature", "agent", CallUnknownCommand, "show", "cerne show") // before the period
	rec(50, "brief", "agent", "", "", "")
	rec(40, "brief", "agent", "", "", "")
	rec(30, "feature", "agent", CallUnknownCommand, "show", "cerne show")
	rec(20, "feature", "agent", CallUnknownCommand, "show", "cerne show")
	rec(5, "feature", "agent", CallUnknownCommand, "show", "cerne show")
	rec(4, "search", "agent", CallUnknownFlag, "--bogus", "")
	rec(3, "feature approve", "agent", CallHumanGate, "", "")
	rec(2, "feature approve", "agent", CallHumanGate, "", "")
	rec(1, "status", "human", "", "", "")
	rec(1, "feature", "human", CallUnknownCommand, "shwo", "")
	f, err := os.OpenFile(filepath.Join(dir, "calllog.ndjson"), os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		t.Fatal(err)
	}
	_, _ = f.WriteString(`{"ts":"2026-12`) // a torn last line
	_ = f.Close()

	st := CallUsage(dir, since)
	if st.Total != 10 || st.ByActor != (ActorCount{Agent: 8, Human: 2}) {
		t.Fatalf("total %d, by actor %+v", st.Total, st.ByActor)
	}
	if st.ByCommand["feature"] != (ActorCount{Agent: 3, Human: 1}) || st.ByCommand["brief"] != (ActorCount{Agent: 2}) ||
		st.ByCommand["feature approve"] != (ActorCount{Agent: 2}) || len(st.ByCommand) != 5 {
		t.Fatalf("by command %+v", st.ByCommand)
	}
	if st.AgentErrors != 6 || st.AgentErrorRate != 0.75 {
		t.Fatalf("agent errors %d, rate %v", st.AgentErrors, st.AgentErrorRate)
	}
	want := []CallError{
		{Command: "feature", Class: CallUnknownCommand, Word: "show", Suggestion: "cerne show", Count: 3, Last: at(5)},
		{Command: "search", Class: CallUnknownFlag, Word: "--bogus", Count: 1, Last: at(4)},
	}
	if len(st.TopAgentErrors) != len(want) || st.TopAgentErrors[0] != want[0] || st.TopAgentErrors[1] != want[1] {
		t.Fatalf("top agent errors %+v", st.TopAgentErrors)
	}
	if st.HumanGateHits != 2 || len(st.HumanGate) != 1 ||
		st.HumanGate[0] != (CallError{Command: "feature approve", Class: CallHumanGate, Count: 2, Last: at(2)}) {
		t.Fatalf("human gate %d %+v", st.HumanGateHits, st.HumanGate)
	}
	if st.LogSince == nil || !st.LogSince.Equal(at(10*24)) {
		t.Fatalf("log since %v", st.LogSince)
	}
}

// F-0591 crit. 6: ten errors at most, the most repeated first; an empty log
// answers empty lists, never nil, and no rate.
func TestCallUsageTopTenAndEmpty(t *testing.T) {
	dir := t.TempDir()
	now := time.Now()
	for i := range 12 {
		for range i + 1 {
			RecordCall(dir, CallRecord{TS: now, Command: "feature", Actor: "agent", Class: CallUnknownCommand, Word: fmt.Sprintf("w%02d", i)})
		}
	}
	st := CallUsage(dir, now.Add(-time.Hour))
	if len(st.TopAgentErrors) != 10 || st.TopAgentErrors[0].Word != "w11" || st.TopAgentErrors[9].Word != "w02" {
		t.Fatalf("top %+v", st.TopAgentErrors)
	}
	empty := CallUsage(t.TempDir(), now)
	if empty.TopAgentErrors == nil || empty.HumanGate == nil || empty.ByCommand == nil || empty.AgentErrorRate != 0 || empty.LogSince != nil {
		t.Fatalf("empty = %+v", empty)
	}
}
