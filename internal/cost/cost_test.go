package cost

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/henriquesakata/cerne/internal/domain"
	"github.com/henriquesakata/cerne/internal/store"
)

var base = time.Date(2026, 11, 1, 10, 0, 0, 0, time.UTC)

// at is base plus n minutes.
func at(n int) time.Time { return base.Add(time.Duration(n) * time.Minute) }

func cc(in, cw, cr, out int64) Counters {
	return Counters{Input: in, CacheCreation: cw, CacheRead: cr, Output: out}
}

// tmsg is one synthetic assistant transcript line.
type tmsg struct {
	ts      time.Time
	id, req string
	model   string
	effort  string // the top-level "effort" Claude Code records beside the message (B-0024)
	agent   string
	from    string  // sessionId stamped on the line when not the file's (a resume copy)
	bare    bool    // no sessionId on the line at all
	cwd     string  // the working directory Claude Code records on the line (F-0687)
	tools   []ttool // tool_use blocks of this line (F-0528); none → a text block
	c       Counters
}

// ttool is one tool_use block of a synthetic assistant line.
type ttool struct {
	id, name string
	input    map[string]any
}

func (m tmsg) line(sess string) string {
	if m.from != "" {
		sess = m.from
	}
	model := m.model
	if model == "" {
		model = "claude-opus-5-5"
	}
	o := map[string]any{
		"type": "assistant", "timestamp": m.ts.Format(time.RFC3339Nano), "sessionId": sess,
		"message": map[string]any{"id": m.id, "model": model, "usage": map[string]any{
			"input_tokens": m.c.Input, "cache_creation_input_tokens": m.c.CacheCreation,
			"cache_read_input_tokens": m.c.CacheRead, "output_tokens": m.c.Output,
		}},
	}
	if m.req != "" {
		o["requestId"] = m.req
	}
	if len(m.tools) > 0 {
		var blocks []any
		for _, t := range m.tools {
			blocks = append(blocks, map[string]any{"type": "tool_use", "id": t.id, "name": t.name, "input": t.input})
		}
		o["message"].(map[string]any)["content"] = blocks
	}
	if m.bare {
		delete(o, "sessionId")
	}
	if m.cwd != "" {
		o["cwd"] = m.cwd
	}
	if m.effort != "" {
		o["effort"] = m.effort
	}
	if m.agent != "" {
		o["isSidechain"], o["agentId"] = true, m.agent
	}
	raw, _ := json.Marshal(o)
	return string(raw)
}

// writeLines writes raw JSONL lines to <root>/projects/<rel>.
func writeLines(t *testing.T, root, rel string, lines ...string) string {
	t.Helper()
	p := filepath.Join(root, "projects", filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(strings.Join(lines, "\n")+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	return p
}

// writeMain writes sess's main transcript (agent "") or the subagent's file.
func writeSession(t *testing.T, root, sess string, msgs ...tmsg) {
	t.Helper()
	byFile := map[string][]string{}
	for _, m := range msgs {
		rel := "-tmp-p/" + sess + ".jsonl"
		if m.agent != "" {
			rel = "-tmp-p/" + sess + "/subagents/agent-" + m.agent + ".jsonl"
		}
		byFile[rel] = append(byFile[rel], m.line(sess))
	}
	for rel, lines := range byFile {
		writeLines(t, root, rel, lines...)
	}
}

func bindAt(t *testing.T, cache, sess, agent, entity string, ts time.Time) {
	t.Helper()
	if err := AppendBind(cache, Bind{Session: sess, Agent: agent, Entity: entity, Harness: HarnessClaudeCode, TS: ts}); err != nil {
		t.Fatal(err)
	}
}

func saveFeature(t *testing.T, repo, id string, state domain.FeatureState) {
	t.Helper()
	if err := store.SaveFeature(repo, store.Feature{ID: id, Title: "Feature " + id, State: state, CreatedAt: base, UpdatedAt: base}); err != nil {
		t.Fatal(err)
	}
}

// fixture is a cache, a backend clone and a transcript root, all temporary.
func fixture(t *testing.T) Inputs {
	t.Helper()
	root := t.TempDir()
	t.Setenv("CLAUDE_CONFIG_DIR", root)
	return Inputs{CacheDir: t.TempDir(), RepoDir: t.TempDir(), Roots: []string{root}}
}

func compute(t *testing.T, in Inputs, id string) Report {
	t.Helper()
	r, err := Compute(in, id)
	if err != nil {
		t.Fatalf("Compute(%q): %v", id, err)
	}
	return r
}

// TestReadSessionDedupKeepsMaxPerCounter (crit. 3, no double count): the
// streamed chunks of one message (same message.id + requestId) count once,
// with the max per counter (the last chunk carries the real output) and the
// earliest ts; a line without requestId counts on its own; <synthetic> and
// non-assistant lines carrying "usage" are ignored.
func TestReadSessionDedupKeepsMaxPerCounter(t *testing.T) {
	root := t.TempDir()
	p := writeLines(t, root, "-tmp-p/s.jsonl",
		tmsg{ts: at(1), id: "m1", req: "r1", c: cc(3, 5, 7, 1)}.line("s"),
		tmsg{ts: at(2), id: "m1", req: "r1", c: cc(3, 5, 7, 1)}.line("s"),
		tmsg{ts: at(3), id: "m1", req: "r1", c: cc(3, 5, 7, 307)}.line("s"),
		tmsg{ts: at(4), id: "m2", c: cc(1, 0, 0, 2)}.line("s"),
		tmsg{ts: at(5), id: "m3", req: "r3", model: "<synthetic>", c: cc(100, 100, 100, 100)}.line("s"),
		`{"type":"user","timestamp":"2026-11-01T10:06:00Z","toolUseResult":{"usage":{"input_tokens":999,"output_tokens":999}},"message":{"role":"user","content":"x"}}`,
	)
	msgs, _, err := readSession("s", []tfile{{rel: "-tmp-p/s.jsonl", abs: p}})
	if err != nil {
		t.Fatal(err)
	}
	if len(msgs) != 2 {
		t.Fatalf("got %d messages, want 2: %+v", len(msgs), msgs)
	}
	if msgs[0].c != cc(3, 5, 7, 307) || !msgs[0].ts.Equal(at(1)) {
		t.Fatalf("m1 = %+v at %v, want output 307 at the first chunk's ts", msgs[0].c, msgs[0].ts)
	}
	if msgs[1].c != cc(1, 0, 0, 2) {
		t.Fatalf("m2 = %+v", msgs[1].c)
	}
}

// TestAttributeRebindMidSession (crit. 3): a rebind A→B mid-session sends each
// message to the binding in force at its own timestamp; nothing is counted
// twice or dropped.
func TestAttributeRebindMidSession(t *testing.T) {
	in := fixture(t)
	saveFeature(t, in.RepoDir, "F-0001", domain.StateInDevelopment)
	saveFeature(t, in.RepoDir, "F-0002", domain.StateInDevelopment)
	c1, c3, c5 := cc(1, 10, 100, 1000), cc(2, 20, 200, 2000), cc(4, 40, 400, 4000)
	writeSession(t, in.Roots[0], "s",
		tmsg{ts: at(1), id: "m1", req: "r1", c: c1},
		tmsg{ts: at(3), id: "m3", req: "r3", c: c3},
		tmsg{ts: at(5), id: "m5", req: "r5", c: c5})
	bindAt(t, in.CacheDir, "s", "", "F-0001", at(2))
	bindAt(t, in.CacheDir, "s", "", "F-0002", at(4))

	r := compute(t, in, "")
	if r.Entities["F-0001"] != c3 || r.Entities["F-0002"] != c5 || r.Unattributed != c1 {
		t.Fatalf("entities=%+v unattributed=%+v, want F-0001=%v F-0002=%v unattributed=%v", r.Entities, r.Unattributed, c3, c5, c1)
	}
	if sum := r.Entities["F-0001"].add(r.Entities["F-0002"]).add(r.Unattributed); sum != c1.add(c3).add(c5) {
		t.Fatalf("sum %+v != messages %+v", sum, c1.add(c3).add(c5))
	}
	if a := compute(t, in, "F-0001"); a.Counters != c3 || a.Messages != 1 || a.Unattributed != c1 {
		t.Fatalf("F-0001 = %+v", a)
	}
}

// TestAttributeOrphanToUnattributed (crit. 4): messages before any binding of
// their session land in the unattributed bucket, shown in the entity report.
func TestAttributeOrphanToUnattributed(t *testing.T) {
	in := fixture(t)
	saveFeature(t, in.RepoDir, "F-0001", domain.StateInDevelopment)
	writeSession(t, in.Roots[0], "s",
		tmsg{ts: at(1), id: "m1", req: "r1", c: cc(1, 2, 3, 4)},
		tmsg{ts: at(2), id: "m2", req: "r2", c: cc(1, 2, 3, 4)})
	bindAt(t, in.CacheDir, "s", "", "F-0001", at(3))

	r := compute(t, in, "F-0001")
	if r.Counters != (Counters{}) || r.Unattributed != cc(2, 4, 6, 8) || r.Sessions != 1 {
		t.Fatalf("report = %+v, want zero counters, unattributed 2/4/6/8, 1 session", r)
	}
}

// TestAttributeSubagentOwnBinding: a subagent's message follows its own
// binding once it has one, and the main thread's before that; the main thread
// never follows a subagent's binding.
func TestAttributeSubagentOwnBinding(t *testing.T) {
	in := fixture(t)
	saveFeature(t, in.RepoDir, "F-0001", domain.StateInDevelopment)
	saveFeature(t, in.RepoDir, "F-0003", domain.StateInDevelopment)
	x3, x5, m6 := cc(1, 0, 0, 1), cc(0, 2, 0, 2), cc(0, 0, 4, 4)
	writeSession(t, in.Roots[0], "s",
		tmsg{ts: at(3), id: "x3", req: "r", agent: "x", c: x3},
		tmsg{ts: at(5), id: "x5", req: "r", agent: "x", c: x5},
		tmsg{ts: at(6), id: "m6", req: "r", c: m6})
	bindAt(t, in.CacheDir, "s", "", "F-0001", at(1))
	bindAt(t, in.CacheDir, "s", "x", "F-0003", at(4))

	r := compute(t, in, "")
	if r.Entities["F-0001"] != x3.add(m6) || r.Entities["F-0003"] != x5 {
		t.Fatalf("entities = %+v, want F-0001=%v F-0003=%v", r.Entities, x3.add(m6), x5)
	}
}

func closeAt(t *testing.T, repo, id, typ string, ts time.Time) {
	t.Helper()
	ev := domain.NewEvent(id, typ, nil, "agent")
	ev.At = ts
	if err := store.AppendEvent(repo, ev); err != nil {
		t.Fatal(err)
	}
}

// TestAttributeBindingEndsWhenEntityCloses (C1): a binding ends when its entity
// closes — the work done/abandoned, the feature leaving in_development — so a
// later message of the session is unattributed, not charged to the last
// entity. The critic's t1 scenario plus a feature start → complete.
func TestAttributeBindingEndsWhenEntityCloses(t *testing.T) {
	in := fixture(t)
	saveFeature(t, in.RepoDir, "F-0003", domain.StateInDevelopment)
	saveFeature(t, in.RepoDir, "F-0004", domain.StateImplemented)
	if err := store.SaveWork(in.RepoDir, store.Work{ID: "W-0005", Title: "w", State: domain.WorkDone, Refs: []string{"F-0003"}, CreatedAt: base, UpdatedAt: base}); err != nil {
		t.Fatal(err)
	}
	writeSession(t, in.Roots[0], "s",
		tmsg{ts: at(1), id: "before", req: "r", c: cc(1, 0, 0, 0)},
		tmsg{ts: at(3), id: "during", req: "r", c: cc(10, 0, 0, 0)},
		tmsg{ts: at(6), id: "after", req: "r", c: cc(100, 0, 0, 0)})
	bindAt(t, in.CacheDir, "s", "", "W-0005", at(2))
	closeAt(t, in.RepoDir, "W-0005", "work.done", at(5))
	writeSession(t, in.Roots[0], "f",
		tmsg{ts: at(3), id: "dev", req: "r", c: cc(0, 7, 0, 0)},
		tmsg{ts: at(5), id: "done", req: "r", c: cc(0, 70, 0, 0)})
	bindAt(t, in.CacheDir, "f", "", "F-0004", at(2))
	closeAt(t, in.RepoDir, "F-0004", "feature.completed", at(4))

	if r := compute(t, in, "F-0003"); r.Counters != cc(10, 0, 0, 0) || r.Unattributed != cc(101, 0, 0, 0) {
		t.Fatalf("F-0003 = %+v / unattributed %+v, want 10 / 101", r.Counters, r.Unattributed)
	}
	if r := compute(t, in, "F-0004"); r.Counters != cc(0, 7, 0, 0) || r.Unattributed != cc(0, 70, 0, 0) {
		t.Fatalf("F-0004 = %+v / unattributed %+v, want 7 / 70", r.Counters, r.Unattributed)
	}
}

// TestAttributeSubagentKeepsSpawnBinding (C2): a background subagent keeps the
// main-thread binding in force at its first message when the main thread
// rebinds meanwhile; its own binding still wins once it has one.
func TestAttributeSubagentKeepsSpawnBinding(t *testing.T) {
	in := fixture(t)
	for _, id := range []string{"F-0001", "F-0002", "F-0003"} {
		saveFeature(t, in.RepoDir, id, domain.StateInDevelopment)
	}
	x2, x4, x5, m6, x8 := cc(1, 0, 0, 0), cc(2, 0, 0, 0), cc(4, 0, 0, 0), cc(0, 1, 0, 0), cc(0, 0, 1, 0)
	writeSession(t, in.Roots[0], "s",
		tmsg{ts: at(2), id: "x2", req: "r", agent: "x", c: x2},
		tmsg{ts: at(4), id: "x4", req: "r", agent: "x", c: x4},
		tmsg{ts: at(5), id: "x5", req: "r", agent: "x", c: x5},
		tmsg{ts: at(6), id: "m6", req: "r", c: m6},
		tmsg{ts: at(8), id: "x8", req: "r", agent: "x", c: x8})
	bindAt(t, in.CacheDir, "s", "", "F-0001", at(1))
	bindAt(t, in.CacheDir, "s", "", "F-0002", at(3))
	bindAt(t, in.CacheDir, "s", "x", "F-0003", at(7))

	r := compute(t, in, "")
	if r.Entities["F-0001"] != x2.add(x4).add(x5) || r.Entities["F-0002"] != m6 || r.Entities["F-0003"] != x8 {
		t.Fatalf("entities = %+v, want F-0001=%v F-0002=%v F-0003=%v", r.Entities, x2.add(x4).add(x5), m6, x8)
	}
}

// sharedCopyFixture: message m sits in two sessions with no sessionId on the
// lines (a copy cerne cannot tell apart). In "orig" it is attributed to F-0001;
// in "copy" — whose first binding is older, a subagent's — it is outside any
// binding.
func sharedCopyFixture(t *testing.T) (Inputs, Counters) {
	t.Helper()
	in := fixture(t)
	saveFeature(t, in.RepoDir, "F-0001", domain.StateInDevelopment)
	saveFeature(t, in.RepoDir, "F-0309", domain.StateInDevelopment)
	m := tmsg{ts: at(3), id: "m", req: "r", bare: true, c: cc(1, 10, 100, 1000)}
	writeSession(t, in.Roots[0], "orig", m)
	writeSession(t, in.Roots[0], "copy", m, tmsg{ts: at(5), id: "own", req: "r", agent: "y", c: cc(0, 0, 0, 7)})
	bindAt(t, in.CacheDir, "copy", "y", "F-0309", at(1))
	bindAt(t, in.CacheDir, "orig", "", "F-0001", at(2))
	return in, m.c
}

// TestComputeEntityUnattributedExcludesAttributedElsewhere (C8): the entity
// view attributes and dedups across every ledger session like the project
// view, so a copy attributed to another entity is not in its unattributed.
func TestComputeEntityUnattributedExcludesAttributedElsewhere(t *testing.T) {
	in, _ := sharedCopyFixture(t)
	if r := compute(t, in, "F-0309"); r.Unattributed != (Counters{}) || r.Counters != cc(0, 0, 0, 7) {
		t.Fatalf("F-0309 = %+v, unattributed %+v; want only its own message, nothing unattributed", r.Counters, r.Unattributed)
	}
}

// TestComputeSharedCopyCountsOnceAttributed (C11, mutations M3 and M9): a
// message present in two sessions counts once, and on the copy that is
// attributed — even when the unattributed copy's session is read first.
func TestComputeSharedCopyCountsOnceAttributed(t *testing.T) {
	in, m := sharedCopyFixture(t)
	r := compute(t, in, "")
	if r.Entities["F-0001"] != m || r.Unattributed != (Counters{}) || r.Counters != m.add(cc(0, 0, 0, 7)) {
		t.Fatalf("project = entities %+v, unattributed %+v; want m once, on F-0001", r.Entities, r.Unattributed)
	}
}

// TestAttributeBoundaryBelongsToNewBinding (C11, mutation M2): a message at
// exactly a binding's ts already belongs to that binding.
func TestAttributeBoundaryBelongsToNewBinding(t *testing.T) {
	in := fixture(t)
	saveFeature(t, in.RepoDir, "F-0001", domain.StateInDevelopment)
	saveFeature(t, in.RepoDir, "F-0002", domain.StateInDevelopment)
	writeSession(t, in.Roots[0], "s",
		tmsg{ts: at(1), id: "a", req: "r", c: cc(1, 0, 0, 0)},
		tmsg{ts: at(3), id: "b", req: "r", c: cc(0, 1, 0, 0)})
	bindAt(t, in.CacheDir, "s", "", "F-0001", at(1))
	bindAt(t, in.CacheDir, "s", "", "F-0002", at(3))
	if r := compute(t, in, ""); r.Entities["F-0001"] != cc(1, 0, 0, 0) || r.Entities["F-0002"] != cc(0, 1, 0, 0) {
		t.Fatalf("entities = %+v, want each boundary message on the binding starting at its ts", r.Entities)
	}
}

// TestShareWindowWidens: the window is the earliest first and the latest last
// over everything folded in, whatever the fold order (shares come from map
// iteration).
func TestShareWindowWidens(t *testing.T) {
	s := share{First: "2026-11-01T10:05:00Z", Last: "2026-11-01T10:05:00Z"}
	s.widen("2026-11-01T10:01:00Z", "2026-11-01T10:09:00Z")
	s.widen("2026-11-01T10:03:00Z", "2026-11-01T10:04:00Z")
	if s.First != "2026-11-01T10:01:00Z" || s.Last != "2026-11-01T10:09:00Z" {
		t.Fatalf("window = %s → %s", s.First, s.Last)
	}
}

// TestComputeResolvesWorkToFeature: a W- with exactly one feature ref counts
// on that feature; a W- with none stays itself, visible in the project view.
func TestComputeResolvesWorkToFeature(t *testing.T) {
	in := fixture(t)
	saveFeature(t, in.RepoDir, "F-0002", domain.StateInDevelopment)
	for id, refs := range map[string][]string{"W-0001": {"F-0002"}, "W-0003": nil} {
		if err := store.SaveWork(in.RepoDir, store.Work{ID: id, Title: id, State: domain.WorkActive, Refs: refs, CreatedAt: base, UpdatedAt: base}); err != nil {
			t.Fatal(err)
		}
	}
	writeSession(t, in.Roots[0], "s1", tmsg{ts: at(2), id: "a", req: "r", c: cc(1, 1, 1, 1)})
	writeSession(t, in.Roots[0], "s2", tmsg{ts: at(2), id: "b", req: "r", c: cc(2, 2, 2, 2)})
	bindAt(t, in.CacheDir, "s1", "", "W-0001", at(1))
	bindAt(t, in.CacheDir, "s2", "", "W-0003", at(1))

	if r := compute(t, in, "F-0002"); r.Counters != cc(1, 1, 1, 1) || r.Sessions != 1 {
		t.Fatalf("F-0002 = %+v", r)
	}
	r := compute(t, in, "")
	if r.Entities["F-0002"] != cc(1, 1, 1, 1) || r.Entities["W-0003"] != cc(2, 2, 2, 2) {
		t.Fatalf("project entities = %+v", r.Entities)
	}
	if _, ok := r.Entities["W-0001"]; ok {
		t.Fatalf("W-0001 should resolve to F-0002: %+v", r.Entities)
	}
}

// TestComputeMissingTranscriptCounted (crit. 11): a ledger session whose
// transcript is gone is counted, never an error.
func TestComputeMissingTranscriptCounted(t *testing.T) {
	in := fixture(t)
	saveFeature(t, in.RepoDir, "F-0001", domain.StateInDevelopment)
	writeSession(t, in.Roots[0], "s1", tmsg{ts: at(2), id: "a", req: "r", c: cc(1, 1, 1, 1)})
	bindAt(t, in.CacheDir, "s1", "", "F-0001", at(1))
	bindAt(t, in.CacheDir, "s2", "", "F-0001", at(1))

	r := compute(t, in, "F-0001")
	if r.Sessions != 2 || r.SessionsWithoutTranscript != 1 || r.Counters != cc(1, 1, 1, 1) {
		t.Fatalf("report = %+v, want 2 sessions, 1 without transcript", r)
	}
}

// TestComputeSidechainIncludedAndSplit (crit. 12): subagent messages count in
// the entity's total and are reported apart as the sidechain share.
func TestComputeSidechainIncludedAndSplit(t *testing.T) {
	in := fixture(t)
	saveFeature(t, in.RepoDir, "F-0001", domain.StateInDevelopment)
	main, side := cc(1, 2, 3, 4), cc(10, 20, 30, 40)
	writeSession(t, in.Roots[0], "s",
		tmsg{ts: at(2), id: "a", req: "r", c: main},
		tmsg{ts: at(3), id: "b", req: "r", agent: "x", c: side})
	bindAt(t, in.CacheDir, "s", "", "F-0001", at(1))

	r := compute(t, in, "F-0001")
	if r.Counters != main.add(side) || r.Sidechain != side || r.Messages != 2 {
		t.Fatalf("report = %+v, want counters %v sidechain %v", r, main.add(side), side)
	}
	if r.First != at(2).Format(time.RFC3339) || r.Last != at(3).Format(time.RFC3339) {
		t.Fatalf("window = %s → %s", r.First, r.Last)
	}
}

// TestComputeRefusesNonClaudeHarness (crit. 13): a binding recorded under
// another harness refuses the whole scope, naming the supported harness, with
// no partial number.
func TestComputeRefusesNonClaudeHarness(t *testing.T) {
	in := fixture(t)
	saveFeature(t, in.RepoDir, "F-0001", domain.StateInDevelopment)
	writeSession(t, in.Roots[0], "s", tmsg{ts: at(2), id: "a", req: "r", c: cc(1, 1, 1, 1)})
	bindAt(t, in.CacheDir, "s", "", "F-0001", at(1))
	if err := AppendBind(in.CacheDir, Bind{Session: "s2", Entity: "F-0001", Harness: "other", TS: at(1)}); err != nil {
		t.Fatal(err)
	}

	r, err := Compute(in, "F-0001")
	if !errors.Is(err, ErrUnsupportedHarness) || !strings.Contains(err.Error(), "Claude Code") || !strings.Contains(err.Error(), "s2") {
		t.Fatalf("err = %v, want ErrUnsupportedHarness naming Claude Code and s2", err)
	}
	if r.Counters != (Counters{}) || r.Messages != 0 || r.Unattributed != (Counters{}) {
		t.Fatalf("partial report leaked: %+v", r)
	}
}

// TestComputeProjectViewExcludesOtherHarness (C9): the project view leaves out
// and names the sessions bound under another harness instead of failing; an
// entity scope holding one still refuses (crit. 13).
func TestComputeProjectViewExcludesOtherHarness(t *testing.T) {
	in := fixture(t)
	saveFeature(t, in.RepoDir, "F-0001", domain.StateInDevelopment)
	writeSession(t, in.Roots[0], "s", tmsg{ts: at(2), id: "a", req: "r", c: cc(1, 1, 1, 1)})
	bindAt(t, in.CacheDir, "s", "", "F-0001", at(1))
	if err := AppendBind(in.CacheDir, Bind{Session: "s2", Entity: "F-0002", Harness: "other", TS: at(1)}); err != nil {
		t.Fatal(err)
	}
	r := compute(t, in, "")
	if r.Entities["F-0001"] != cc(1, 1, 1, 1) || !reflect.DeepEqual(r.OtherHarness, []string{"s2"}) || r.Sessions != 1 {
		t.Fatalf("project = %+v, want F-0001 counted, s2 excluded and named", r)
	}
	if _, err := Compute(in, "F-0002"); !errors.Is(err, ErrUnsupportedHarness) {
		t.Fatalf("entity scope err = %v, want ErrUnsupportedHarness", err)
	}
}

// TestComputeNoLedgerIsZeroWithReason (crit. 14): no ledger is zero with the
// reason, not an error; a ledger with no line for the entity names it.
func TestComputeNoLedgerIsZeroWithReason(t *testing.T) {
	in := fixture(t)
	r := compute(t, in, "F-0001")
	if r.Counters != (Counters{}) || r.Reason != "no session bound" {
		t.Fatalf("report = %+v, want zero with reason", r)
	}
	bindAt(t, in.CacheDir, "s", "", "F-0002", at(1))
	if r := compute(t, in, "F-0009"); r.Counters != (Counters{}) || !strings.Contains(r.Reason, "F-0009") {
		t.Fatalf("report = %+v, want a reason naming F-0009", r)
	}
}

// TestTranscriptRootUnreadableIsError: a transcript root that exists but cannot
// be listed is an error, never read as "no transcript" (a denied read would
// otherwise look like pruning and print a false zero).
func TestTranscriptRootUnreadableIsError(t *testing.T) {
	if runtime.GOOS == "windows" || os.Geteuid() == 0 {
		t.Skip("chmod 000 does not deny reads here")
	}
	in := fixture(t)
	saveFeature(t, in.RepoDir, "F-0001", domain.StateInDevelopment)
	writeSession(t, in.Roots[0], "s", tmsg{ts: at(2), id: "a", req: "r", c: cc(1, 1, 1, 1)})
	bindAt(t, in.CacheDir, "s", "", "F-0001", at(1))
	projects := filepath.Join(in.Roots[0], "projects")
	if err := os.Chmod(projects, 0); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(projects, 0o755) })

	if _, err := Compute(in, "F-0001"); !errors.Is(err, ErrTranscriptsUnreadable) || !strings.Contains(err.Error(), projects) {
		t.Fatalf("err = %v, want ErrTranscriptsUnreadable naming %s", err, projects)
	}
}

// retroAt appends the bind `cerne cost attribute` writes (F-0384): agent's
// every message counts on entity, as role.
func retroAt(t *testing.T, cache, sess, agent, entity, role string, ts time.Time) {
	t.Helper()
	if err := AppendBind(cache, Bind{Session: sess, Agent: agent, Entity: entity, Harness: HarnessClaudeCode, Role: role, Retro: true, TS: ts}); err != nil {
		t.Fatal(err)
	}
}

// TestAttributeRetroBindCoversWholeAgent (F-0384 crit. 1, 6): a retro bind
// recorded after the subagent finished moves ALL its messages — before the
// record, inherited from the main thread or under its own bind — to the
// entity; the main thread and the other subagents keep theirs, and the sum is
// unchanged: nothing counted twice.
func TestAttributeRetroBindCoversWholeAgent(t *testing.T) {
	in := fixture(t)
	for _, id := range []string{"F-0001", "F-0002", "F-0003"} {
		saveFeature(t, in.RepoDir, id, domain.StateInDevelopment)
	}
	x2, x3, m4, x5, y6 := cc(1, 0, 0, 0), cc(2, 0, 0, 0), cc(0, 1, 0, 0), cc(4, 0, 0, 0), cc(0, 0, 1, 0)
	writeSession(t, in.Roots[0], "s",
		tmsg{ts: at(2), id: "x2", req: "r", agent: "x", c: x2},
		tmsg{ts: at(3), id: "x3", req: "r", agent: "x", c: x3},
		tmsg{ts: at(4), id: "m4", req: "r", c: m4},
		tmsg{ts: at(5), id: "x5", req: "r", agent: "x", c: x5},
		tmsg{ts: at(6), id: "y6", req: "r", agent: "y", c: y6})
	bindAt(t, in.CacheDir, "s", "", "F-0002", at(1))
	bindAt(t, in.CacheDir, "s", "x", "F-0003", at(4))
	retroAt(t, in.CacheDir, "s", "x", "F-0001", "critic", at(10))

	r := compute(t, in, "")
	if r.Entities["F-0001"] != x2.add(x3).add(x5) || r.Entities["F-0002"] != m4.add(y6) || r.Entities["F-0003"] != (Counters{}) {
		t.Fatalf("entities = %+v, want F-0001=%v F-0002=%v F-0003 zero", r.Entities, x2.add(x3).add(x5), m4.add(y6))
	}
	if sum := r.Counters.add(r.Unattributed); sum != x2.add(x3).add(m4).add(x5).add(y6) {
		t.Fatalf("attributed + unattributed = %+v, want every message once", sum)
	}
	if f := compute(t, in, "F-0001"); f.Counters != x2.add(x3).add(x5) || f.Messages != 3 {
		t.Fatalf("F-0001 = %+v, want the three messages of x", f)
	}
}

// TestAttributeLastRetroWins: between two retro binds of one agent, the later
// governs all its messages.
func TestAttributeLastRetroWins(t *testing.T) {
	in := fixture(t)
	saveFeature(t, in.RepoDir, "F-0001", domain.StateInDevelopment)
	saveFeature(t, in.RepoDir, "F-0002", domain.StateInDevelopment)
	x2 := cc(1, 2, 3, 4)
	writeSession(t, in.Roots[0], "s", tmsg{ts: at(2), id: "x2", req: "r", agent: "x", c: x2})
	retroAt(t, in.CacheDir, "s", "x", "F-0001", "critic", at(10))
	retroAt(t, in.CacheDir, "s", "x", "F-0002", "judge", at(11))

	if r := compute(t, in, ""); r.Entities["F-0002"] != x2 || r.Entities["F-0001"] != (Counters{}) {
		t.Fatalf("entities = %+v, want all of x on F-0002", r.Entities)
	}
}

// writeMeta writes the .meta.json Claude Code keeps beside a subagent's
// transcript — only agentType is read.
func writeMeta(t *testing.T, root, sess, agent, agentType string) {
	t.Helper()
	writeLines(t, root, "-tmp-p/"+sess+"/subagents/agent-"+agent+".meta.json",
		`{"agentType":"`+agentType+`","description":"d","model":"claude-opus-5-5","spawnDepth":1}`)
}

// TestComputeByRole (F-0384 crit. 3, 4): each attributed message counts under
// a role — its bind's role; else, for a subagent, its agentType (dev →
// builder, code-reviewer → critic, any other or none → other); else main. The
// roles add up to the total.
func TestComputeByRole(t *testing.T) {
	in := fixture(t)
	saveFeature(t, in.RepoDir, "F-0001", domain.StateInDevelopment)
	m, d, c, g, n, j, k := cc(1, 0, 0, 0), cc(2, 0, 0, 0), cc(4, 0, 0, 0), cc(0, 1, 0, 0), cc(0, 2, 0, 0), cc(0, 0, 1, 0), cc(0, 0, 2, 0)
	writeSession(t, in.Roots[0], "s",
		tmsg{ts: at(2), id: "m", req: "r", c: m},
		tmsg{ts: at(3), id: "d", req: "r", agent: "d", c: d},
		tmsg{ts: at(3), id: "c", req: "r", agent: "c", c: c},
		tmsg{ts: at(3), id: "g", req: "r", agent: "g", c: g},
		tmsg{ts: at(3), id: "n", req: "r", agent: "n", c: n},
		tmsg{ts: at(3), id: "j", req: "r", agent: "j", c: j},
		tmsg{ts: at(3), id: "k", req: "r", agent: "k", c: k})
	writeMeta(t, in.Roots[0], "s", "d", "dev")
	writeMeta(t, in.Roots[0], "s", "c", "code-reviewer")
	writeMeta(t, in.Roots[0], "s", "g", "general-purpose")
	writeMeta(t, in.Roots[0], "s", "j", "code-reviewer")
	writeMeta(t, in.Roots[0], "s", "k", "dev")
	bindAt(t, in.CacheDir, "s", "", "F-0001", at(1))
	retroAt(t, in.CacheDir, "s", "j", "F-0001", "judge", at(10))
	retroAt(t, in.CacheDir, "s", "k", "F-0001", "", at(10))

	r := compute(t, in, "F-0001")
	want := map[string]Counters{"main": m, "builder": d.add(k), "critic": c, "other": g.add(n), "judge": j}
	if !reflect.DeepEqual(r.ByRole, want) {
		t.Fatalf("ByRole = %+v, want %+v", r.ByRole, want)
	}
	if got := r.Roles(); !reflect.DeepEqual(got, []string{"builder", "critic", "judge", "main", "other"}) {
		t.Fatalf("Roles() = %v", got)
	}
}

// TestComputeByEffort (B-0024): the effort Claude Code records on each
// assistant line is a measured breakdown like the model — the main thread's
// and each subagent's own — and the share no line names is "unknown".
func TestComputeByEffort(t *testing.T) {
	in := fixture(t)
	saveFeature(t, in.RepoDir, "F-0001", domain.StateInDevelopment)
	tl, dev, old := cc(1, 0, 0, 0), cc(0, 2, 0, 0), cc(0, 0, 4, 0)
	writeSession(t, in.Roots[0], "s",
		tmsg{ts: at(2), id: "m", req: "r", effort: "xhigh", c: tl},
		tmsg{ts: at(3), id: "d", req: "r", agent: "d", model: "claude-sonnet-5-5", effort: "medium", c: dev},
		tmsg{ts: at(4), id: "o", req: "r", c: old})
	bindAt(t, in.CacheDir, "s", "", "F-0001", at(1))

	r := compute(t, in, "F-0001")
	want := map[string]Counters{"xhigh": tl, "medium": dev, "unknown": old}
	if !reflect.DeepEqual(r.ByEffort, want) {
		t.Fatalf("ByEffort = %+v, want %+v", r.ByEffort, want)
	}
	// Which model ran at which effort: the pairing the flat breakdown loses.
	pairs := map[string][]string{"claude-opus-5-5": {"xhigh"}, "claude-sonnet-5-5": {"medium"}}
	if !reflect.DeepEqual(r.ModelEfforts, pairs) {
		t.Fatalf("ModelEfforts = %+v, want %+v", r.ModelEfforts, pairs)
	}
}

// TestComputeNoEffortRecordedHasNoEffortView: transcripts from before Claude
// Code recorded the effort leave the breakdown empty, never all "unknown".
func TestComputeNoEffortRecordedHasNoEffortView(t *testing.T) {
	in := fixture(t)
	saveFeature(t, in.RepoDir, "F-0001", domain.StateInDevelopment)
	writeSession(t, in.Roots[0], "s", tmsg{ts: at(2), id: "m", req: "r", c: cc(1, 1, 1, 1)})
	bindAt(t, in.CacheDir, "s", "", "F-0001", at(1))

	if r := compute(t, in, "F-0001"); r.ByEffort != nil {
		t.Fatalf("ByEffort = %+v, want nil", r.ByEffort)
	}
}

// TestComputeMainOnlyHasNoRoleView: a cost made on the main thread alone has
// nothing to break down — Roles() is empty, so no block is printed.
func TestComputeMainOnlyHasNoRoleView(t *testing.T) {
	in := fixture(t)
	saveFeature(t, in.RepoDir, "F-0001", domain.StateInDevelopment)
	writeSession(t, in.Roots[0], "s", tmsg{ts: at(2), id: "m", req: "r", c: cc(1, 1, 1, 1)})
	bindAt(t, in.CacheDir, "s", "", "F-0001", at(1))

	r := compute(t, in, "F-0001")
	if !reflect.DeepEqual(r.ByRole, map[string]Counters{"main": cc(1, 1, 1, 1)}) || r.Roles() != nil {
		t.Fatalf("ByRole = %+v, Roles() = %v, want main only and no role view", r.ByRole, r.Roles())
	}
}

func turnBind(t *testing.T, cache, sess, entity string, ts time.Time, turn bool) {
	t.Helper()
	if err := AppendBind(cache, Bind{Session: sess, Entity: entity, Harness: HarnessClaudeCode, Turn: turn, TS: ts}); err != nil {
		t.Fatal(err)
	}
}

// turnScenario: F-0001 works, a prompt at 0, replies at 1 and 2, then the
// session binds F-0002 at 3 (a Turn or not) and replies at 4.
func turnScenario(t *testing.T, turn bool) (Inputs, map[string]Counters) {
	in := fixture(t)
	saveFeature(t, in.RepoDir, "F-0001", domain.StateInDevelopment)
	saveFeature(t, in.RepoDir, "F-0002", domain.StateInDevelopment)
	writeLines(t, in.Roots[0], "-tmp-p/s.jsonl",
		tmsg{ts: at(-3), id: "m0", req: "r", c: cc(1, 0, 0, 0)}.line("s"),
		userLine("s", at(0), "do the thing", nil),
		tmsg{ts: at(1), id: "m1", req: "r", c: cc(0, 1, 0, 0)}.line("s"),
		tmsg{ts: at(2), id: "m2", req: "r", c: cc(0, 0, 1, 0)}.line("s"),
		tmsg{ts: at(4), id: "m4", req: "r", c: cc(0, 0, 0, 1)}.line("s"))
	turnBind(t, in.CacheDir, "s", "F-0001", at(-5), true)
	turnBind(t, in.CacheDir, "s", "F-0002", at(3), turn)
	return in, compute(t, in, "").Entities
}

// TestTurnBindPullsBackToPrompt (F-0528 crit. 9): the bind that switches the
// entity claims the turn since the last human prompt, tokens included; a
// ledger line without Turn keeps the old rule.
func TestTurnBindPullsBackToPrompt(t *testing.T) { // F-0528 crit. 9
	_, ents := turnScenario(t, true)
	if ents["F-0001"] != cc(1, 0, 0, 0) || ents["F-0002"] != cc(0, 1, 1, 1) {
		t.Fatalf("Turn: entities = %+v, want F-0001 only m0, F-0002 m1+m2+m4", ents)
	}
	_, ents = turnScenario(t, false)
	if ents["F-0001"] != cc(1, 1, 1, 0) || ents["F-0002"] != cc(0, 0, 0, 1) {
		t.Fatalf("no Turn: entities = %+v, want the pre-F-0528 split", ents)
	}
}

// TestTurnBindPullsBackToHumanPrompt (F-0528 crit. 9): the claim reaches the
// last HUMAN prompt; another session's message and a task notice in between
// wake the session but are not the request that led to the card (critic,
// round 1).
func TestTurnBindPullsBackToHumanPrompt(t *testing.T) { // F-0528 crit. 9
	in := fixture(t)
	saveFeature(t, in.RepoDir, "F-0001", domain.StateInDevelopment)
	saveFeature(t, in.RepoDir, "F-0002", domain.StateInDevelopment)
	writeLines(t, in.Roots[0], "-tmp-p/s.jsonl",
		tmsg{ts: at(-3), id: "m0", req: "r", c: cc(1, 0, 0, 0)}.line("s"),
		userLine("s", at(0), "do the thing", nil),
		tmsg{ts: at(1), id: "m1", req: "r", c: cc(0, 1, 0, 0)}.line("s"),
		userLine("s", at(2), "Another Claude session sent a message", map[string]any{"isMeta": true, "promptSource": "system"}),
		userLine("s", at(2).Add(time.Second), "<task-notification>done</task-notification>", map[string]any{"promptSource": "system"}),
		tmsg{ts: at(3), id: "m3", req: "r", c: cc(0, 0, 1, 0)}.line("s"),
		tmsg{ts: at(5), id: "m5", req: "r", c: cc(0, 0, 0, 1)}.line("s"))
	turnBind(t, in.CacheDir, "s", "F-0001", at(-5), true)
	turnBind(t, in.CacheDir, "s", "F-0002", at(4), true)
	ents := compute(t, in, "").Entities
	if ents["F-0001"] != cc(1, 0, 0, 0) || ents["F-0002"] != cc(0, 1, 1, 1) {
		t.Fatalf("entities = %+v, want F-0001 only m0, F-0002 m1+m3+m5", ents)
	}
}

// TestTurnBindCappedByPreviousBind (F-0528 crit. 9): an earlier bind inside
// the same turn limits the pull-back.
func TestTurnBindCappedByPreviousBind(t *testing.T) { // F-0528 crit. 9
	in := fixture(t)
	for _, id := range []string{"F-0001", "F-0002", "F-0003"} {
		saveFeature(t, in.RepoDir, id, domain.StateInDevelopment)
	}
	writeLines(t, in.Roots[0], "-tmp-p/s.jsonl",
		userLine("s", at(0), "go", nil),
		tmsg{ts: at(1), id: "m1", req: "r", c: cc(1, 0, 0, 0)}.line("s"),
		tmsg{ts: at(3), id: "m3", req: "r", c: cc(0, 1, 0, 0)}.line("s"),
		tmsg{ts: at(5), id: "m5", req: "r", c: cc(0, 0, 1, 0)}.line("s"))
	turnBind(t, in.CacheDir, "s", "F-0001", at(-5), true)
	turnBind(t, in.CacheDir, "s", "F-0003", at(2), false)
	turnBind(t, in.CacheDir, "s", "F-0002", at(4), true)
	ents := compute(t, in, "").Entities
	// m1 stays on F-0001; m3 (after the F-0003 bind at 2) is pulled to F-0002.
	if ents["F-0001"] != cc(1, 0, 0, 0) || ents["F-0002"] != cc(0, 1, 1, 0) || ents["F-0003"] != (Counters{}) {
		t.Fatalf("entities = %+v", ents)
	}
}
