package app

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"
)

// F-0665 crit. 1: a call that found problems is counted apart: out of the
// agent errors, the rate, the top errors and the repeated errors, and never
// from a human.
func TestCallUsageFindingsApart(t *testing.T) {
	l := sessLog{t, t.TempDir()}
	week := 7 * 24 * 60 * minute
	l.rec("s1", week+5*minute, "lint", CallFindings, "") // before the period: out of AgentFindings
	l.rec("s1", 60*minute, "lint", CallFindings, "")     // inside it: never a repeat of the line above
	l.rec("s1", 59*minute, "lint", CallFindings, "")
	l.rec("s1", 55*minute, "lint", CallFindings, "")
	l.rec("s1", 53*minute, "feature approve", CallFindings, "")
	l.rec("s1", 50*minute, "show", CallNotFound, "")
	l.rec("s1", 47*minute, "show", CallNotFound, "")
	l.rec("s1", 40*minute, "brief", "", "")
	l.rec("s1", 39*minute, "brief", "", "")
	l.rec("s1", 38*minute, "brief", "", "")
	l.recAs("", "human", "cli", 30*minute, "lint", CallFindings, "")

	st := CallUsage(l.dir, sessNow.Add(-7*24*minute*60))
	if st.AgentFindings != 4 {
		t.Fatalf("AgentFindings = %d, want 4 (the human line and the one before the period stay out)", st.AgentFindings)
	}
	if st.AgentErrors != 2 || st.ByActor.Agent != 9 || st.AgentErrorRate != 2.0/9 {
		t.Fatalf("errors %d of %d, rate %v: want 2 of 9", st.AgentErrors, st.ByActor.Agent, st.AgentErrorRate)
	}
	if want := []CallError{{Command: "show", Class: CallNotFound, Count: 2, Last: sessNow.Add(-47 * minute)}}; !reflect.DeepEqual(st.TopAgentErrors, want) {
		t.Fatalf("top = %+v, want %+v", st.TopAgentErrors, want)
	}
	if want := []CallError{{Command: "show", Class: CallNotFound, Count: 2, Last: sessNow.Add(-47 * minute)}}; !reflect.DeepEqual(st.Sessions.Repeated, want) {
		t.Fatalf("repeated = %+v, want %+v", st.Sessions.Repeated, want)
	}
	if len(st.Sessions.AfterRefusal) != 0 {
		t.Fatalf("after refusal = %+v, want none", st.Sessions.AfterRefusal)
	}
	raw, _ := json.Marshal(st)
	if !strings.Contains(string(raw), `"agent_findings":4`) {
		t.Fatalf("json lacks agent_findings: %s", raw)
	}
}

// F-0665 crit. 4: a findings line can be the call that followed a gate
// refusal, but it never counts as a repeated error.
func TestCallSessionsFindingsAfterRefusal(t *testing.T) {
	l := sessLog{t, t.TempDir()}
	l.rec("s1", 50*minute, "feature approve", CallHumanGate, "")
	l.rec("s1", 49*minute, "lint", CallFindings, "")
	l.rec("s1", 48*minute, "lint", CallFindings, "")
	got := l.get()
	if want := []AfterRefusal{{"feature approve", CallHumanGate, "lint", 1, sessNow.Add(-50 * minute)}}; !reflect.DeepEqual(got.AfterRefusal, want) {
		t.Fatalf("after refusal = %+v, want %+v", got.AfterRefusal, want)
	}
	if len(got.Repeated) != 0 {
		t.Fatalf("repeated = %+v, want none", got.Repeated)
	}
}
