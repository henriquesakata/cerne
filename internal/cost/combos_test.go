package cost

import (
	"encoding/json"
	"testing"

	"github.com/henriquesakata/cerne/internal/domain"
)

// F-0829 crit. 2: the stamp keeps the tokens of every role, model and effort
// combination, apart from today's fields, and reads them back.
func TestStampKeepsEveryRoleModelEffortCombination(t *testing.T) {
	in := fixture(t)
	saveFeature(t, in.RepoDir, "F-0001", domain.StateImplemented)
	bindAt(t, in.CacheDir, "s1", "", "F-0001", at(1))
	for agent, role := range map[string]string{"b1": "builder", "c1": "critic"} {
		if err := AppendBind(in.CacheDir, Bind{Session: "s1", Agent: agent, Entity: "F-0001", Harness: HarnessClaudeCode, Role: role, Retro: true, TS: at(1)}); err != nil {
			t.Fatal(err)
		}
	}
	const sonnet, opus = "claude-sonnet-5-5", "claude-opus-5-5"
	writeSession(t, in.Roots[0], "s1",
		tmsg{ts: at(2), id: "m0", req: "r0", effort: "high", c: cc(1, 0, 0, 0)},
		// the same model in two roles, at two efforts
		tmsg{ts: at(3), id: "m1", req: "r1", agent: "b1", model: sonnet, effort: "medium", c: cc(10, 0, 0, 0)},
		tmsg{ts: at(4), id: "m2", req: "r2", agent: "c1", model: sonnet, effort: "high", c: cc(20, 0, 0, 0)},
		// one role with two models, one of them at two efforts and with no effort
		tmsg{ts: at(5), id: "m3", req: "r3", agent: "b1", model: opus, effort: "low", c: cc(30, 0, 0, 0)},
		tmsg{ts: at(6), id: "m4", req: "r4", agent: "b1", model: opus, effort: "high", c: cc(40, 0, 0, 0)},
		tmsg{ts: at(7), id: "m5", req: "r5", agent: "b1", model: opus, c: cc(50, 0, 0, 0)},
	)
	r := compute(t, in, "F-0001")
	want := `{"builder":{"` + opus + `":{"high":{"input":40,"cache_creation":0,"cache_read":0,"output":0},` +
		`"low":{"input":30,"cache_creation":0,"cache_read":0,"output":0},"unknown":{"input":50,"cache_creation":0,"cache_read":0,"output":0}},` +
		`"` + sonnet + `":{"medium":{"input":10,"cache_creation":0,"cache_read":0,"output":0}}},` +
		`"critic":{"` + sonnet + `":{"high":{"input":20,"cache_creation":0,"cache_read":0,"output":0}}},` +
		`"main":{"` + opus + `":{"high":{"input":1,"cache_creation":0,"cache_read":0,"output":0}}}}`
	writeResult(t, in.RepoDir, "F-0001", mustStamp(t, resultDoc("F-0001"), r))
	got, _ := StampedReport(in.RepoDir, "F-0001")
	for name, report := range map[string]Report{"transcripts": r, "stamp": got} {
		raw, err := json.Marshal(report.ByRoleModelEffort)
		if err != nil {
			t.Fatal(err)
		}
		if string(raw) != want {
			t.Errorf("%s: combinations = %s\nwant %s", name, raw, want)
		}
		if report.Counters != cc(151, 0, 0, 0) || report.ByRole["builder"] != cc(130, 0, 0, 0) {
			t.Errorf("%s: totals moved: %+v, builder %+v", name, report.Counters, report.ByRole["builder"])
		}
	}
}
