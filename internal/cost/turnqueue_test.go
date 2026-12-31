package cost

import (
	"testing"
	"time"

	"github.com/henriquesakata/cerne/internal/domain"
)

// queueFixture is a session that works through two cards in one human turn
// (B-0188): the prompt at 0, F-0001 started at 1, a subagent x launched at 3
// that still runs at 14, a task notice at 10 (promptSource system, as the real
// one: it is not a prompt), a subagent y launched at 11 and F-0002 started at
// 12. closed, when not zero, is when F-0001 completed.
func queueFixture(t *testing.T, closed time.Time) Inputs {
	t.Helper()
	in := fixture(t)
	saveFeature(t, in.RepoDir, "F-0001", domain.StateInDevelopment)
	saveFeature(t, in.RepoDir, "F-0002", domain.StateInDevelopment)
	if !closed.IsZero() {
		closeAt(t, in.RepoDir, "F-0001", "feature.completed", closed)
	}
	writeLines(t, in.Roots[0], "-tmp-p/s.jsonl",
		userLine("s", at(0), "do both cards", nil),
		tmsg{ts: at(2), id: "m2", req: "r", c: cc(1, 0, 0, 0)}.line("s"),
		tmsg{ts: at(8), id: "m8", req: "r", c: cc(10, 0, 0, 0)}.line("s"),
		userLine("s", at(10), "<task-notification>done</task-notification>", map[string]any{"promptSource": "system"}),
		tmsg{ts: at(11), id: "m11", req: "r", c: cc(100, 0, 0, 0)}.line("s"),
		tmsg{ts: at(13), id: "m13", req: "r", c: cc(1000, 0, 0, 0)}.line("s"))
	writeLines(t, in.Roots[0], "-tmp-p/s/subagents/agent-x.jsonl",
		tmsg{ts: at(3), id: "x3", req: "r", agent: "x", c: cc(0, 1, 0, 0)}.line("s"),
		tmsg{ts: at(7), id: "x7", req: "r", agent: "x", c: cc(0, 10, 0, 0)}.line("s"),
		tmsg{ts: at(14), id: "x14", req: "r", agent: "x", c: cc(0, 100, 0, 0)}.line("s"))
	writeLines(t, in.Roots[0], "-tmp-p/s/subagents/agent-y.jsonl",
		tmsg{ts: at(11), id: "y11", req: "r", agent: "y", c: cc(0, 0, 1, 0)}.line("s"),
		tmsg{ts: at(15), id: "y15", req: "r", agent: "y", c: cc(0, 0, 10, 0)}.line("s"))
	turnBind(t, in.CacheDir, "s", "F-0001", at(1), true)
	turnBind(t, in.CacheDir, "s", "F-0002", at(12), true)
	return in
}

// TestQueueSubagentStaysOnTheOpenCard: a subagent launched with a card open
// counts on it although the session starts another in the same human turn,
// until the first card closes. The main thread still goes to the new card.
func TestQueueSubagentStaysOnTheOpenCard(t *testing.T) { // B-0188 crit. 1, 3
	ents := compute(t, queueFixture(t, time.Time{}), "").Entities
	if ents["F-0001"] != cc(0, 111, 11, 0) || ents["F-0002"] != cc(1111, 0, 0, 0) {
		t.Fatalf("F-0001 open: entities = %+v, want both subagents on F-0001 and the main thread on F-0002", ents)
	}
	// F-0001 closes at 13, after F-0002 started: x14 and y15 count on neither.
	ents = compute(t, queueFixture(t, at(13)), "").Entities
	if ents["F-0001"] != cc(0, 11, 1, 0) || ents["F-0002"] != cc(1111, 0, 0, 0) {
		t.Fatalf("F-0001 closed later: entities = %+v, want its subagents only until the close", ents)
	}
}

// TestQueueSubagentStaysAcrossAPrompt: a human prompt between the two starts
// changes nothing for the subagent, which keeps the card open at its launch (C2
// has no exception for it); the main thread's turn goes to the new card.
func TestQueueSubagentStaysAcrossAPrompt(t *testing.T) { // B-0188 crit. 1, 3
	in := fixture(t)
	saveFeature(t, in.RepoDir, "F-0001", domain.StateInDevelopment)
	saveFeature(t, in.RepoDir, "F-0002", domain.StateInDevelopment)
	writeLines(t, in.Roots[0], "-tmp-p/s.jsonl",
		tmsg{ts: at(1), id: "m1", req: "r", c: cc(1, 0, 0, 0)}.line("s"),
		userLine("s", at(2), "now the other card", nil),
		tmsg{ts: at(3), id: "m3", req: "r", c: cc(10, 0, 0, 0)}.line("s"))
	writeLines(t, in.Roots[0], "-tmp-p/s/subagents/agent-x.jsonl",
		tmsg{ts: at(4), id: "x4", req: "r", agent: "x", c: cc(0, 1, 0, 0)}.line("s"))
	turnBind(t, in.CacheDir, "s", "F-0001", at(0), true)
	turnBind(t, in.CacheDir, "s", "F-0002", at(5), true)
	ents := compute(t, in, "").Entities
	if ents["F-0001"] != cc(1, 1, 0, 0) || ents["F-0002"] != cc(10, 0, 0, 0) {
		t.Fatalf("entities = %+v, want the subagent on F-0001 and m3 on F-0002", ents)
	}
}

// TestQueueClaimStopsAtThePreviousClose: the second card's claim never reaches
// before the close of the first; what ran after the close, a subagent
// included, is the turn that led to the second card.
func TestQueueClaimStopsAtThePreviousClose(t *testing.T) { // B-0188 crit. 2, 3
	ents := compute(t, queueFixture(t, at(9)), "").Entities
	if ents["F-0001"] != cc(11, 11, 0, 0) || ents["F-0002"] != cc(1100, 0, 11, 0) {
		t.Fatalf("entities = %+v, want m2+m8+x3+x7 on F-0001 and m11+m13+y on F-0002", ents)
	}
}

// TestQueueTimeFollowsTheTokens: the active time, of the main thread and of the
// subagents, splits where the tokens do.
func TestQueueTimeFollowsTheTokens(t *testing.T) { // B-0188 crit. 4
	type split struct{ main, sub int64 }
	for _, c := range []struct {
		name          string
		closed        time.Time
		first, second split
	}{
		// x 3→14 and y 11→15 on the first; main 0→8 and 10→13 on the second (8→10
		// is the wait for the notice).
		{"open", time.Time{}, split{0, 15 * mn}, split{11 * mn, 0}},
		// main 0→8 and x 3→7 on the first; main 10→13 and y 11→15 on the second.
		{"closed", at(9), split{8 * mn, 4 * mn}, split{3 * mn, 4 * mn}},
	} {
		in := queueFixture(t, c.closed)
		for id, want := range map[string]split{"F-0001": c.first, "F-0002": c.second} {
			tm := timingOf(t, in, id)
			got := split{main: tm.ActiveSeconds}
			if tm.Sidechain != nil {
				got.sub = tm.Sidechain.ActiveSeconds
			}
			if got != want {
				t.Errorf("%s: %s active main and subagents = %+v, want %+v", c.name, id, got, want)
			}
		}
	}
}

// TestQueueBackfillSeesOneCard: a critic that ran whole under the first card is
// not ambiguous because the second card's claim reaches back over it.
func TestQueueBackfillSeesOneCard(t *testing.T) { // B-0188 crit. 1
	in := fixture(t)
	big := cc(1000, 1000, 1000, 1000)
	anchored(t, in, "F-0001", domain.StateImplemented, big, nil)
	anchored(t, in, "F-0002", domain.StateImplemented, big, nil)
	writeLines(t, in.Roots[0], "-tmp-p/s.jsonl",
		userLine("s", at(0), "do both cards", nil),
		tmsg{ts: at(2), id: "m2", req: "r", c: cc(1, 0, 0, 0)}.line("s"))
	subagent(t, in, "s", "c", "Ataque:\n"+diffFence, "", 5, cc(2, 0, 0, 2))
	turnBind(t, in.CacheDir, "s", "F-0001", at(1), true)
	turnBind(t, in.CacheDir, "s", "F-0002", at(12), true)
	r, err := BackfillRoles(in, time.Time{})
	if err != nil {
		t.Fatal(err)
	}
	if len(r.Ambiguous) != 0 || len(r.Features) != 1 || r.Features[0].ID != "F-0001" || r.Features[0].Critic != cc(2, 0, 0, 2) {
		t.Fatalf("features = %+v, ambiguous = %+v, want the critic on F-0001 alone", r.Features, r.Ambiguous)
	}
}
