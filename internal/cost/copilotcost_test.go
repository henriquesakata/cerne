package cost

import (
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/henriquesakata/cerne/internal/domain"
)

// cpAt is the instant n minutes after base, as Copilot writes it.
func cpAt(n int) string { return at(n).Format("2006-01-02T15:04:05.000Z") }

func cpPrompt(n int) string {
	return `{"type":"user.message","timestamp":"` + cpAt(n) + `","data":{"content":""}}`
}

func cpBind(t *testing.T, cache, sess, agent, entity string, ts time.Time, turn bool) {
	t.Helper()
	if err := AppendBind(cache, Bind{Session: sess, Agent: agent, Entity: entity, Harness: HarnessCopilot, Turn: turn, TS: ts}); err != nil {
		t.Fatal(err)
	}
}

// withCopilot writes lines as the Copilot session folder under a fresh home and
// adds the home to in.
func withCopilot(t *testing.T, in *Inputs, folder string, lines ...string) {
	t.Helper()
	root := t.TempDir()
	if len(in.CopilotRoots) > 0 {
		root = in.CopilotRoots[0]
	}
	addCopilotSession(t, root, folder, []byte(strings.Join(lines, "\n")+"\n"), time.Minute)
	in.CopilotRoots = []string{root}
}

func TestComputeReadsCopilotSessions(t *testing.T) { // F-0629 crit. 2
	in := fixture(t)
	saveFeature(t, in.RepoDir, "F-0001", domain.StateInDevelopment)
	saveFeature(t, in.RepoDir, "F-0002", domain.StateInDevelopment)
	writeSession(t, in.Roots[0], "s", tmsg{ts: at(2), id: "a", req: "r", c: cc(1, 2, 3, 4)})
	withCopilot(t, &in, cpFolder, cpCall(cpAt(2), "", "model-main", "user", "u-1", 100, 10, 40, 20, 0, "1"))
	bindAt(t, in.CacheDir, "s", "", "F-0001", at(1))
	cpBind(t, in.CacheDir, cpFolder, "", "F-0001", at(1), false)
	// A copilot binding whose session names a path never becomes one.
	cpBind(t, in.CacheDir, "../x", "", "F-0001", at(1), false)
	for sess, harness := range map[string]string{"o": "other", "c": "cursor"} {
		if err := AppendBind(in.CacheDir, Bind{Session: sess, Entity: "F-0002", Harness: harness, TS: at(1)}); err != nil {
			t.Fatal(err)
		}
	}
	bindAt(t, in.CacheDir, "m", "", "F-0002", at(1))
	cpBind(t, in.CacheDir, "m", "", "F-0002", at(2), false)

	r := compute(t, in, "F-0001")
	if want := cc(1+40, 2+20, 3+40, 4+10); r.Counters != want {
		t.Fatalf("F-0001 counters = %+v, want %+v", r.Counters, want)
	}
	if r.Sessions != 3 || r.SessionsWithoutTranscript != 1 || r.Messages != 2 || r.Copilot == nil || r.Copilot.Sessions != 2 {
		t.Fatalf("F-0001 = sessions %d, without %d, messages %d, copilot %+v", r.Sessions, r.SessionsWithoutTranscript, r.Messages, r.Copilot)
	}
	if _, err := Compute(in, "F-0002"); !errors.Is(err, ErrUnsupportedHarness) {
		t.Fatalf("F-0002 err = %v, want ErrUnsupportedHarness", err)
	}
	p := compute(t, in, "")
	if !reflect.DeepEqual(p.OtherHarness, []string{"c", "m", "o"}) || p.Entities["F-0001"] != r.Counters {
		t.Fatalf("project: other %v, entities %+v", p.OtherHarness, p.Entities)
	}
}

func TestComputeCopilotAttribution(t *testing.T) { // F-0629 crit. 5, 6
	const dev, rev = "aaaaaaaa-0000-4000-8000-000000000001", "aaaaaaaa-0000-4000-8000-000000000002"
	in := fixture(t)
	for _, id := range []string{"F-0001", "F-0002", "F-0003"} {
		saveFeature(t, in.RepoDir, id, domain.StateInDevelopment)
	}
	sub := func(typ, agent, data string, n int) string {
		return `{"type":"` + typ + `","agentId":"` + agent + `","timestamp":"` + cpAt(n) + `","data":` + data + `}`
	}
	withCopilot(t, &in, cpFolder,
		`{"type":"session.model_change","timestamp":"`+cpAt(0)+`","data":{"newModel":"model-main","reasoningEffort":"high"}}`,
		cpCall(cpAt(1)+"", "", "model-main", "user", "m1", 1, 1, 0, 0, 0, "1"), // F-0001 (bound at 1)
		sub("subagent.started", dev, `{"agentName":"dev"}`, 2),
		cpCall(cpAt(2), dev, "model-sub", "sub-agent", "d1", 2, 2, 0, 0, 0, "1"), // its own bind: F-0003, builder
		sub("subagent.started", rev, `{"agentName":"code-reviewer"}`, 2),
		cpCall(cpAt(3), rev, "model-sub", "sub-agent", "r1", 3, 3, 0, 0, 0, "1"), // inherits F-0001, critic
		cpCall(cpAt(4), "", "model-main", "user", "m2", 4, 4, 0, 0, 0, "1"),      // F-0001
		cpPrompt(5), // the prompt F-0002's Turn bind pulls back to
		cpCall(cpAt(6), "", "model-main", "user", "m3", 5, 5, 0, 0, 0, "1"), // F-0002, claimed since the prompt
		cpCall(cpAt(9), "", "model-main", "user", "m4", 6, 6, 0, 0, 0, "1"), // after F-0002 completed
		cpCall("not a time", "", "model-main", "user", "m5", 7, 7, 0, 0, 0, "1"),
	)
	cpBind(t, in.CacheDir, cpFolder, "", "F-0001", at(1), false)
	cpBind(t, in.CacheDir, cpFolder, dev, "F-0003", at(2), false)
	cpBind(t, in.CacheDir, cpFolder, "", "F-0002", at(7), true)
	closeAt(t, in.RepoDir, "F-0002", "feature.completed", at(8))

	one := compute(t, in, "F-0001")
	if want := cc(1+3+4, 0, 0, 1+3+4); one.Counters != want {
		t.Fatalf("F-0001 = %+v, want %+v", one.Counters, want)
	}
	if one.ByRole["main"] != cc(5, 0, 0, 5) || one.ByRole["critic"] != cc(3, 0, 0, 3) {
		t.Fatalf("F-0001 roles = %+v", one.ByRole)
	}
	// The subagent has no effort: it falls on the unknown share of by_effort.
	if one.ByEffort["high"] != cc(5, 0, 0, 5) || one.ByEffort["unknown"] != cc(3, 0, 0, 3) {
		t.Fatalf("F-0001 efforts = %+v", one.ByEffort)
	}
	if two := compute(t, in, "F-0002"); two.Counters != cc(5, 0, 0, 5) {
		t.Fatalf("F-0002 = %+v", two.Counters)
	}
	three := compute(t, in, "F-0003")
	if three.Counters != cc(2, 0, 0, 2) || three.ByRole["builder"] != cc(2, 0, 0, 2) {
		t.Fatalf("F-0003 = %+v", three)
	}
	// The call after the close and the one with no readable instant stay
	// unattributed: counted, never dropped.
	if two := compute(t, in, "F-0002"); two.Unattributed != cc(6+7, 0, 0, 6+7) {
		t.Fatalf("unattributed = %+v", two.Unattributed)
	}
}

func TestComputeCopilotPremium(t *testing.T) { // F-0629 crit. 7
	build := func(withCost bool) Report {
		in := fixture(t)
		saveFeature(t, in.RepoDir, "F-0001", domain.StateInDevelopment)
		call := func(n int, agent, model, initiator, id, cost string) string {
			l := cpCall(cpAt(n), agent, model, initiator, id, 10, 1, 0, 0, 0, cost)
			if !withCost {
				l = strings.NewReplacer(`"cost":`+cost+`,`, "", `"initiator":"`+initiator+`",`, "").Replace(l)
			}
			return l
		}
		withCopilot(t, &in, cpFolder,
			call(1, "", "model-a", "user", "p1", "15"),
			call(2, "", "model-b", "user", "p2", "1"),
			call(3, "", "model-a", "user", "p3", "15"),
			call(4, "", "model-a", "agent", "p4", "15"),
			call(5, "x", "model-b", "sub-agent", "p5", "1"),
			call(30, "", "model-b", "user", "p6", "0.5"), // after the bind's close: unattributed
		)
		cpBind(t, in.CacheDir, cpFolder, "", "F-0001", at(1), false)
		closeAt(t, in.RepoDir, "F-0001", "feature.completed", at(20))
		return compute(t, in, "F-0001")
	}
	r, bare := build(true), build(false)
	c := r.Copilot
	if c == nil || c.PremiumRequests != 31 || !reflect.DeepEqual(c.ByModel, map[string]float64{"model-a": 30, "model-b": 1}) || c.Unattributed != 0.5 {
		t.Fatalf("copilot = %+v", c)
	}
	if bare.Copilot == nil || bare.Copilot.PremiumRequests != 0 {
		t.Fatalf("without cost fields: %+v", bare.Copilot)
	}
	if r.Counters != bare.Counters || !reflect.DeepEqual(r.ByModel, bare.ByModel) || !reflect.DeepEqual(r.ByRole, bare.ByRole) ||
		!reflect.DeepEqual(r.ByEffort, bare.ByEffort) || r.Unattributed != bare.Unattributed {
		t.Fatalf("premium moved the tokens:\n%+v\n%+v", r, bare)
	}
}

func TestComputeCopilotSurfacesChecks(t *testing.T) { // F-0629 crit. 8, 10
	in := fixture(t)
	saveFeature(t, in.RepoDir, "F-0001", domain.StateInDevelopment)
	saveFeature(t, in.RepoDir, "F-0002", domain.StateInDevelopment)
	start := func(v string) string {
		return `{"type":"session.start","timestamp":"` + cpAt(0) + `","data":{"copilotVersion":"` + v + `"}}`
	}
	call := cpCall(cpAt(2), "", "model-main", "user", "", 1, 1, 0, 0, 0, "1")
	withCopilot(t, &in, "s-ok", start("1.0.128"), call)
	withCopilot(t, &in, "s-new", start("9.9.9"), call)
	withCopilot(t, &in, "s-new2", start("9.9.9"), call)
	withCopilot(t, &in, "s-none", call)
	withCopilot(t, &in, "s-bad", start("1.0.128"), call, `{"type":"session.usage_checkpoint","timestamp":"`+cpAt(3)+`","data":{"totalPremiumRequests":9}}`)
	withCopilot(t, &in, "s-unread", start("1.0.128"), `{"type":"session.shutdown","timestamp":"`+cpAt(3)+`","data":{"totalPremiumRequests":1,"modelMetrics":{"model-main":{"usage":{"inputTokens":1,"outputTokens":1,"cacheReadTokens":0,"cacheWriteTokens":0}}}}}`)
	withCopilot(t, &in, "s-other-card", start("8.8.8"), call) // not this card's: not named
	if err := os.MkdirAll(filepath.Join(in.CopilotRoots[0], "session-state", "s-empty"), 0o755); err != nil {
		t.Fatal(err)
	}
	for _, s := range []string{"s-ok", "s-new", "s-new2", "s-none", "s-bad", "s-unread", "s-empty"} {
		cpBind(t, in.CacheDir, s, "", "F-0001", at(1), false)
	}
	cpBind(t, in.CacheDir, "s-other-card", "", "F-0002", at(1), false)

	r := compute(t, in, "F-0001")
	c := r.Copilot
	if c == nil || c.Sessions != 7 || r.SessionsWithoutTranscript != 1 {
		t.Fatalf("copilot = %+v, without transcript %d", c, r.SessionsWithoutTranscript)
	}
	if !reflect.DeepEqual(c.UnverifiedVersions, []string{"9.9.9", "unknown"}) || !reflect.DeepEqual(c.Mismatch, []string{"s-bad"}) || !reflect.DeepEqual(c.Unread, []string{"s-unread"}) {
		t.Fatalf("checks = %+v", c)
	}
	// The numbers shown are the ones read per call: five sessions with one
	// call each (s-unread counts nothing).
	if r.Counters != cc(5, 0, 0, 5) || c.PremiumRequests != 5 {
		t.Fatalf("counters = %+v, premium %v", r.Counters, c.PremiumRequests)
	}
}

func TestComputeCopilotNotTimed(t *testing.T) { // F-0629 crit. 11
	build := func(claude, copilot bool) Report {
		in := fixture(t)
		saveFeature(t, in.RepoDir, "F-0001", domain.StateInDevelopment)
		if claude {
			writeSession(t, in.Roots[0], "s", tmsg{ts: at(2), id: "a", req: "r", c: cc(1, 1, 1, 1)}, tmsg{ts: at(3), id: "b", req: "r2", c: cc(1, 1, 1, 1)})
			bindAt(t, in.CacheDir, "s", "", "F-0001", at(1))
		}
		if copilot {
			withCopilot(t, &in, cpFolder, cpPrompt(1), cpCall(cpAt(2), "", "model-main", "user", "u-1", 10, 1, 0, 0, 0, "1"), cpCall(cpAt(4), "", "model-main", "user", "u-2", 10, 1, 0, 0, 0, "1"))
			cpBind(t, in.CacheDir, cpFolder, "", "F-0001", at(1), false)
		}
		return compute(t, in, "F-0001")
	}
	if r := build(false, true); r.Timing != nil || r.Messages != 2 {
		t.Fatalf("copilot only: timing %+v, messages %d", r.Timing, r.Messages)
	}
	alone, both := build(true, false), build(true, true)
	if alone.Timing == nil || !reflect.DeepEqual(alone.Timing, both.Timing) {
		t.Fatalf("timing changed with Copilot beside it:\n%+v\n%+v", alone.Timing, both.Timing)
	}
}
