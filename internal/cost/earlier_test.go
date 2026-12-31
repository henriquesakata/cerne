package cost

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/henriquesakata/cerne/internal/domain"
)

// earlierBind is a repeated `work start --earlier-turns`: no Turn, so only the
// earlier claim moves anything.
func earlierBind(t *testing.T, cache, sess, agent, entity, harness string, n int) {
	t.Helper()
	if err := AppendBind(cache, Bind{Session: sess, Agent: agent, Entity: entity, Harness: harness, Earlier: true, TS: at(n)}); err != nil {
		t.Fatal(err)
	}
}

// earlierScenario: an unowned turn (m1), a turn on F-0001 (m10) that completes,
// an unowned reply after the close (m100), another unowned turn (m1000) with a
// subagent that outlives the next bind (a1, a2), then the turn that opens
// F-0002 (m10000, m100000).
func earlierScenario(t *testing.T) Inputs {
	in := fixture(t)
	saveFeature(t, in.RepoDir, "F-0001", domain.StateInDevelopment)
	saveFeature(t, in.RepoDir, "F-0002", domain.StateInDevelopment)
	in1 := func(n int, id string, v int64) string {
		return tmsg{ts: at(n), id: id, req: "r", c: cc(v, 0, 0, 0)}.line("s")
	}
	writeLines(t, in.Roots[0], "-tmp-p/s.jsonl",
		userLine("s", at(0), "one", nil),
		in1(1, "m1", 1),
		userLine("s", at(2), "two", nil),
		in1(4, "m10", 10),
		in1(6, "m100", 100),
		userLine("s", at(7), "three", nil),
		in1(8, "m1000", 1000),
		userLine("s", at(9), "register it", nil),
		in1(10, "m10000", 10000),
		in1(12, "m100000", 100000))
	writeLines(t, in.Roots[0], "-tmp-p/s/subagents/agent-x.jsonl",
		tmsg{ts: at(8), id: "a1", req: "r", agent: "x", c: cc(0, 1, 0, 0)}.line("s"),
		tmsg{ts: at(13), id: "a2", req: "r", agent: "x", c: cc(0, 10, 0, 0)}.line("s"))
	turnBind(t, in.CacheDir, "s", "F-0001", at(3), true)
	closeAt(t, in.RepoDir, "F-0001", "feature.completed", at(5))
	return in
}

// The flag takes every turn no card or work owns, tokens of the subagents they
// launched included, and nothing another card holds; asking twice, a harvest
// and a later `cost attribute` count nothing twice.
func TestEarlierTurnsTakesUnownedTurns(t *testing.T) { // B-0191
	in := earlierScenario(t)
	turnBind(t, in.CacheDir, "s", "F-0002", at(11), true)
	without := compute(t, in, "")
	if without.Entities["F-0001"] != cc(10, 0, 0, 0) || without.Entities["F-0002"] != cc(110000, 0, 0, 0) || without.Unattributed != cc(1101, 11, 0, 0) {
		t.Fatalf("without the flag: %+v, unattributed %+v", without.Entities, without.Unattributed)
	}

	for _, rel := range []string{"s.jsonl", "s/subagents/agent-x.jsonl"} { // unchanged since the harvest
		if err := os.Chtimes(filepath.Join(in.Roots[0], "projects", "-tmp-p", rel), at(5), at(5)); err != nil {
			t.Fatal(err)
		}
	}
	harvest(t, in, "s", "", at(13))
	earlierBind(t, in.CacheDir, "s", "", "F-0002", HarnessClaudeCode, 14)
	earlierBind(t, in.CacheDir, "s", "", "F-0002", HarnessClaudeCode, 15)
	harvest(t, in, "s", "", at(40))
	all := compute(t, in, "")
	if all.Entities["F-0001"] != cc(10, 0, 0, 0) || all.Entities["F-0002"] != cc(111101, 11, 0, 0) || all.Unattributed != (Counters{}) {
		t.Fatalf("with the flag: %+v, unattributed %+v", all.Entities, all.Unattributed)
	}
	var snap Counters
	for _, f := range readSnap(t, in.CacheDir, "F-0002").Sessions["s"].Files {
		for _, b := range f.Buckets {
			snap = snap.add(b.Counters)
		}
	}
	if snap != all.Entities["F-0002"] {
		t.Fatalf("snapshot F-0002 = %+v, want %+v", snap, all.Entities["F-0002"])
	}

	saveFeature(t, in.RepoDir, "F-0003", domain.StateInDevelopment)
	if err := Attribute(in, "s", "x", "F-0003", "other", at(50)); err != nil {
		t.Fatal(err)
	}
	moved := compute(t, in, "").Entities
	if moved["F-0002"] != cc(111101, 0, 0, 0) || moved["F-0003"] != cc(0, 11, 0, 0) {
		t.Fatalf("after attribute: %+v", moved)
	}
}

// A card still open keeps what it had before the bind that asks for the
// earlier turns: only its own turn moves, as without the flag (F-0528 crit. 9).
func TestEarlierTurnsLeavesAnOpenCard(t *testing.T) { // B-0191
	in := fixture(t)
	saveFeature(t, in.RepoDir, "F-0001", domain.StateInDevelopment)
	saveFeature(t, in.RepoDir, "F-0002", domain.StateInDevelopment)
	writeLines(t, in.Roots[0], "-tmp-p/s.jsonl",
		userLine("s", at(0), "one", nil),
		tmsg{ts: at(1), id: "m1", req: "r", c: cc(1, 0, 0, 0)}.line("s"),
		userLine("s", at(2), "two", nil),
		tmsg{ts: at(4), id: "m4", req: "r", c: cc(10, 0, 0, 0)}.line("s"),
		userLine("s", at(5), "three", nil),
		tmsg{ts: at(6), id: "m6", req: "r", c: cc(100, 0, 0, 0)}.line("s"))
	turnBind(t, in.CacheDir, "s", "F-0001", at(3), false)
	if err := AppendBind(in.CacheDir, Bind{Session: "s", Entity: "F-0002", Harness: HarnessClaudeCode, Turn: true, Earlier: true, TS: at(7)}); err != nil {
		t.Fatal(err)
	}
	ents := compute(t, in, "").Entities
	// m1 had no owner; m4 is F-0001's; m6 is the turn that asked for F-0002.
	if ents["F-0001"] != cc(10, 0, 0, 0) || ents["F-0002"] != cc(101, 0, 0, 0) {
		t.Fatalf("entities = %+v", ents)
	}
}

// Copilot and Codex get the same reminder: the same bind takes their earlier
// turns too.
func TestEarlierTurnsCopilotAndCodex(t *testing.T) { // B-0191
	in := fixture(t)
	saveFeature(t, in.RepoDir, "F-0001", domain.StateInDevelopment)
	withCopilot(t, &in, cpFolder,
		cpPrompt(0),
		cpCall(cpAt(1), "", "model-main", "user", "u1", 1, 0, 0, 0, 0, "1"),
		cpPrompt(2),
		cpCall(cpAt(3), "", "model-main", "user", "u2", 10, 0, 0, 0, 0, "1"))
	earlierBind(t, in.CacheDir, cpFolder, "", "F-0001", HarnessCopilot, 4)
	if r := compute(t, in, "F-0001"); r.Counters != cc(11, 0, 0, 0) {
		t.Fatalf("copilot = %+v", r.Counters)
	}

	cx := codexInputs(t)
	// The bind sits after r1 and r2 of the fixture rollout: both had no owner.
	if err := AppendBind(cx.CacheDir, Bind{Session: cxNormal, Entity: "F-0001", Harness: HarnessCodex, Earlier: true, TS: cxAt(3)}); err != nil {
		t.Fatal(err)
	}
	r := compute(t, cx, "F-0001")
	if want := cc(60+50+50+40, 0, 40+150+250+10, 10+20+30+5); r.Counters != want || r.Unattributed != (Counters{}) {
		t.Fatalf("codex = %+v, unattributed %+v, want the whole rollout", r.Counters, r.Unattributed)
	}
}

// The role backfill follows the same rule: a judge of an earlier turn counts on
// the card that took the turn, not on the one that had closed before it.
func TestEarlierTurnsBackfillRoles(t *testing.T) { // B-0191
	in := fixture(t)
	big := cc(1000, 0, 0, 1000)
	saveFeature(t, in.RepoDir, "F-0001", domain.StateInDevelopment)
	anchored(t, in, "F-0002", domain.StateImplemented, big, nil)
	mainMsg(t, in, "s")
	bindAt(t, in.CacheDir, "s", "", "F-0001", at(1))
	closeAt(t, in.RepoDir, "F-0001", "feature.completed", at(2))
	subagent(t, in, "s", "j", "Leia /tmp/a.md", "ok\nVEREDITO: A", 5, cc(8, 0, 0, 8))
	earlierBind(t, in.CacheDir, "s", "", "F-0002", HarnessClaudeCode, 20)

	b, err := BackfillRoles(in, base)
	if err != nil {
		t.Fatal(err)
	}
	if len(b.Features) != 1 || b.Features[0].ID != "F-0002" || b.Features[0].Judge != cc(8, 0, 0, 8) || len(b.Ambiguous) != 0 || len(b.Partial) != 0 {
		t.Fatalf("backfill = %+v", b)
	}
}
