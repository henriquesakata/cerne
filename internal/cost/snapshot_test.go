package cost

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"testing"
	"time"

	"github.com/henriquesakata/cerne/internal/domain"
	"github.com/henriquesakata/cerne/internal/store"
)

func harvest(t *testing.T, in Inputs, sess, transcript string, now time.Time) {
	t.Helper()
	if err := Harvest(in, sess, transcript, now); err != nil {
		t.Fatalf("Harvest: %v", err)
	}
}

// readSnap decodes <cache>/cost/<id>.json.
func readSnap(t *testing.T, cache, id string) snapshot {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join(cache, "cost", id+".json"))
	if err != nil {
		t.Fatalf("snapshot %s: %v", id, err)
	}
	var s snapshot
	if err := json.Unmarshal(raw, &s); err != nil {
		t.Fatalf("snapshot %s: %v", id, err)
	}
	return s
}

func sessDir(in Inputs, parts ...string) string {
	return filepath.Join(append([]string{in.Roots[0], "projects", "-tmp-p"}, parts...)...)
}

// prune deletes sess's transcripts (main and subagents).
func prune(t *testing.T, in Inputs, sess string) {
	t.Helper()
	if err := os.Remove(sessDir(in, sess+".jsonl")); err != nil && !os.IsNotExist(err) {
		t.Fatal(err)
	}
	if err := os.RemoveAll(sessDir(in, sess)); err != nil {
		t.Fatal(err)
	}
}

// TestHarvestSurvivesPrunedTranscript (clarification + crit. 11): a harvested
// snapshot keeps the cost of a session whose transcripts are then pruned.
func TestHarvestSurvivesPrunedTranscript(t *testing.T) {
	in := fixture(t)
	saveFeature(t, in.RepoDir, "F-0002", domain.StateInDevelopment)
	writeSession(t, in.Roots[0], "s",
		tmsg{ts: at(2), id: "a", req: "r", c: cc(1, 2, 3, 4)},
		tmsg{ts: at(3), id: "b", req: "r", agent: "x", model: "claude-sonnet-5", c: cc(10, 20, 30, 40)})
	bindAt(t, in.CacheDir, "s", "", "F-0002", at(1))
	before := compute(t, in, "F-0002")

	harvest(t, in, "s", sessDir(in, "s.jsonl"), time.Now())
	if _, err := os.Stat(filepath.Join(in.CacheDir, "cost", "F-0002.json")); err != nil {
		t.Fatalf("no snapshot: %v", err)
	}
	prune(t, in, "s")

	after := compute(t, in, "F-0002")
	if after.Counters != before.Counters || after.Sidechain != before.Sidechain || !reflect.DeepEqual(after.ByModel, before.ByModel) ||
		after.Messages != before.Messages || after.First != before.First || after.Last != before.Last {
		t.Fatalf("pruned:\n%+v\nwant the live numbers:\n%+v", after, before)
	}
	if after.SessionsWithoutTranscript != 1 || after.SessionsRecovered != 1 {
		t.Fatalf("without=%d recovered=%d, want 1/1", after.SessionsWithoutTranscript, after.SessionsRecovered)
	}
}

// TestHarvestReplacesPerSessionFile: a re-harvest replaces the file's entry
// with the grown transcript — never adds to it.
func TestHarvestReplacesPerSessionFile(t *testing.T) {
	in := fixture(t)
	saveFeature(t, in.RepoDir, "F-0002", domain.StateInDevelopment)
	a, b := tmsg{ts: at(2), id: "a", req: "r", c: cc(1, 1, 1, 1)}, tmsg{ts: at(3), id: "b", req: "r", c: cc(2, 2, 2, 2)}
	writeSession(t, in.Roots[0], "s", a)
	bindAt(t, in.CacheDir, "s", "", "F-0002", at(1))
	harvest(t, in, "s", "", time.Now().Add(-time.Hour))
	writeSession(t, in.Roots[0], "s", a, b)
	harvest(t, in, "s", "", time.Now())

	if f := readSnap(t, in.CacheDir, "F-0002").Sessions["s"].Files["-tmp-p/s.jsonl"]; f == nil || f.Messages != 2 {
		t.Fatalf("snapshot entry = %+v, want 2 messages", f)
	}
	prune(t, in, "s")
	if r := compute(t, in, "F-0002"); r.Counters != cc(3, 3, 3, 3) || r.Messages != 2 {
		t.Fatalf("report = %+v, want a+b once", r)
	}
}

// TestHarvestKeepsPrunedFileEntry: a file pruned between harvests keeps its
// entry; the files re-read are updated.
func TestHarvestKeepsPrunedFileEntry(t *testing.T) {
	in := fixture(t)
	saveFeature(t, in.RepoDir, "F-0002", domain.StateInDevelopment)
	a, b, c := tmsg{ts: at(2), id: "a", req: "r", c: cc(1, 0, 0, 0)},
		tmsg{ts: at(3), id: "b", req: "r", agent: "x", c: cc(0, 1, 0, 0)},
		tmsg{ts: at(4), id: "c", req: "r", c: cc(0, 0, 1, 0)}
	writeSession(t, in.Roots[0], "s", a, b)
	bindAt(t, in.CacheDir, "s", "", "F-0002", at(1))
	harvest(t, in, "s", "", time.Now().Add(-time.Hour))
	if err := os.RemoveAll(sessDir(in, "s")); err != nil {
		t.Fatal(err)
	}
	writeSession(t, in.Roots[0], "s", a, c)
	harvest(t, in, "s", "", time.Now())

	files := readSnap(t, in.CacheDir, "F-0002").Sessions["s"].Files
	if sub := files["-tmp-p/s/subagents/agent-x.jsonl"]; sub == nil || sub.Messages != 1 {
		t.Fatalf("pruned subagent entry = %+v, want kept with 1 message", sub)
	}
	if m := files["-tmp-p/s.jsonl"]; m == nil || m.Messages != 2 {
		t.Fatalf("main entry = %+v, want 2 messages", m)
	}
	prune(t, in, "s")
	if r := compute(t, in, "F-0002"); r.Counters != cc(1, 1, 1, 0) || r.Sidechain != cc(0, 1, 0, 0) {
		t.Fatalf("report = %+v, want a+b+c with b as sidechain", r)
	}
}

// TestHarvestSkipsClosedFeature: no snapshot for a feature past
// TitleEditable, for a session outside the ledger, or under another harness.
func TestHarvestSkipsClosedFeature(t *testing.T) {
	in := fixture(t)
	saveFeature(t, in.RepoDir, "F-0002", domain.StateImplemented)
	saveFeature(t, in.RepoDir, "F-0003", domain.StateInDevelopment)
	writeSession(t, in.Roots[0], "s", tmsg{ts: at(2), id: "a", req: "r", c: cc(1, 1, 1, 1)})
	writeSession(t, in.Roots[0], "s3", tmsg{ts: at(2), id: "b", req: "r", c: cc(1, 1, 1, 1)})
	bindAt(t, in.CacheDir, "s", "", "F-0002", at(1))
	if err := AppendBind(in.CacheDir, Bind{Session: "s3", Entity: "F-0003", Harness: "other", TS: at(1)}); err != nil {
		t.Fatal(err)
	}
	for _, sess := range []string{"s", "nobody", "s3"} {
		harvest(t, in, sess, "", time.Now())
	}
	if entries, _ := os.ReadDir(filepath.Join(in.CacheDir, "cost")); len(entries) != 0 {
		t.Fatalf("snapshots written: %v", entries)
	}
}

// TestHarvestSkipsUnchangedFiles: a file untouched since the session's last
// harvest is not re-read.
func TestHarvestSkipsUnchangedFiles(t *testing.T) {
	in := fixture(t)
	saveFeature(t, in.RepoDir, "F-0002", domain.StateInDevelopment)
	writeSession(t, in.Roots[0], "s",
		tmsg{ts: at(2), id: "a", req: "r", c: cc(1, 1, 1, 1)},
		tmsg{ts: at(3), id: "b", req: "r", agent: "x", c: cc(2, 2, 2, 2)})
	bindAt(t, in.CacheDir, "s", "", "F-0002", at(1))
	first := time.Now()
	harvest(t, in, "s", "", first)
	before := readSnap(t, in.CacheDir, "F-0002").Sessions["s"].Files

	old := first.Add(-time.Hour)
	sub := sessDir(in, "s", "subagents", "agent-x.jsonl")
	if err := os.WriteFile(sub, []byte("garbage\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	for _, p := range []string{sub, sessDir(in, "s.jsonl")} {
		if err := os.Chtimes(p, old, old); err != nil {
			t.Fatal(err)
		}
	}
	harvest(t, in, "s", "", time.Now())
	if after := readSnap(t, in.CacheDir, "F-0002").Sessions["s"].Files; !reflect.DeepEqual(after, before) {
		t.Fatalf("unchanged files re-read:\n%+v\nwant\n%+v", after, before)
	}
}

// TestComputeLiveWinsUnlessSnapshotHasMore: per file, the snapshot replaces
// the live read only when it saw more messages; never both summed.
func TestComputeLiveWinsUnlessSnapshotHasMore(t *testing.T) {
	in := fixture(t)
	saveFeature(t, in.RepoDir, "F-0002", domain.StateInDevelopment)
	a, b, c := tmsg{ts: at(2), id: "a", req: "r", c: cc(1, 0, 0, 0)},
		tmsg{ts: at(3), id: "b", req: "r", c: cc(0, 1, 0, 0)},
		tmsg{ts: at(4), id: "c", req: "r", c: cc(0, 0, 1, 0)}
	writeSession(t, in.Roots[0], "s", a, b, c)
	bindAt(t, in.CacheDir, "s", "", "F-0002", at(1))
	harvest(t, in, "s", "", time.Now())

	writeSession(t, in.Roots[0], "s", a, b)
	if r := compute(t, in, "F-0002"); r.Counters != cc(1, 1, 1, 0) || r.SessionsRecovered != 0 {
		t.Fatalf("snapshot with more messages lost: %+v", r)
	}
	c.c = cc(0, 0, 5, 0)
	writeSession(t, in.Roots[0], "s", a, b, c)
	if r := compute(t, in, "F-0002"); r.Counters != cc(1, 1, 5, 0) {
		t.Fatalf("live with as many messages lost: %+v", r)
	}
}

// TestResumeCopiesNotRecountedAfterPrune (C6): a resumed session's file
// repeats the original's messages under the original's sessionId; once the
// original is pruned and recovered from its snapshot, the copies must not
// count again (as unattributed or otherwise) — each line counts only in the
// session that produced it.
func TestResumeCopiesNotRecountedAfterPrune(t *testing.T) {
	in := fixture(t)
	saveFeature(t, in.RepoDir, "F-0001", domain.StateInDevelopment)
	saveFeature(t, in.RepoDir, "F-0002", domain.StateInDevelopment)
	m1, m2 := tmsg{ts: at(2), id: "m1", req: "r", c: cc(1, 10, 100, 1000)}, tmsg{ts: at(3), id: "m2", req: "r", c: cc(2, 20, 200, 2000)}
	writeSession(t, in.Roots[0], "orig", m1, m2)
	c1, c2 := m1, m2
	c1.from, c2.from = "orig", "orig"
	m3 := tmsg{ts: at(20), id: "m3", req: "r", c: cc(4, 40, 400, 4000)}
	writeSession(t, in.Roots[0], "resume", c1, c2, m3)
	bindAt(t, in.CacheDir, "orig", "", "F-0001", at(1))
	bindAt(t, in.CacheDir, "resume", "", "F-0002", at(10))
	live := compute(t, in, "")

	harvest(t, in, "orig", "", time.Now())
	prune(t, in, "orig")
	r := compute(t, in, "")
	want := m1.c.add(m2.c).add(m3.c)
	if got := r.Counters.add(r.Unattributed); got != want || r.Unattributed != (Counters{}) {
		t.Fatalf("pruned total = %+v (unattributed %+v), want %+v once", got, r.Unattributed, want)
	}
	if r.Entities["F-0001"] != live.Entities["F-0001"] || r.Entities["F-0002"] != m3.c {
		t.Fatalf("entities = %+v, live were %+v", r.Entities, live.Entities)
	}
}

// TestHarvestRereadsAfterRetroBind (F-0384 crit. 6): a retro bind rewrites the
// attribution of messages already harvested, so the next harvest re-reads the
// whole session even where the files are unchanged — else the entity the
// subagent inherited keeps it in its snapshot and both count it.
func TestHarvestRereadsAfterRetroBind(t *testing.T) {
	in := fixture(t)
	saveFeature(t, in.RepoDir, "F-0001", domain.StateInDevelopment)
	saveFeature(t, in.RepoDir, "F-0002", domain.StateInDevelopment)
	m2, x4 := cc(1, 0, 0, 0), cc(0, 1, 0, 0)
	writeSession(t, in.Roots[0], "s",
		tmsg{ts: at(2), id: "m2", req: "r", c: m2},
		tmsg{ts: at(4), id: "x4", req: "r", agent: "x", c: x4})
	for _, p := range []string{sessDir(in, "s.jsonl"), sessDir(in, "s", "subagents", "agent-x.jsonl")} {
		if err := os.Chtimes(p, at(5), at(5)); err != nil {
			t.Fatal(err)
		}
	}
	bindAt(t, in.CacheDir, "s", "", "F-0001", at(1))
	bindAt(t, in.CacheDir, "s", "", "F-0002", at(3))
	harvest(t, in, "s", "", at(20))
	retroAt(t, in.CacheDir, "s", "x", "F-0001", "critic", at(30))
	harvest(t, in, "s", "", at(40))

	if r := compute(t, in, ""); r.Entities["F-0001"] != m2.add(x4) || r.Entities["F-0002"] != (Counters{}) {
		t.Fatalf("live: entities = %+v, want x on F-0001 only", r.Entities)
	}
	prune(t, in, "s")
	if r := compute(t, in, ""); r.Entities["F-0001"] != m2.add(x4) || r.Entities["F-0002"] != (Counters{}) {
		t.Fatalf("from snapshots: entities = %+v, want x on F-0001 only", r.Entities)
	}
}

// TestHarvestRereadsOnceAfterRetroBind (F-0384 critic L1): the harvest that
// `cost attribute` runs at the bind's own instant re-reads the session; the
// next one, with nothing new, goes back to reading only the changed files.
func TestHarvestRereadsOnceAfterRetroBind(t *testing.T) {
	in := fixture(t)
	saveFeature(t, in.RepoDir, "F-0001", domain.StateInDevelopment)
	writeSession(t, in.Roots[0], "s",
		tmsg{ts: at(2), id: "m2", req: "r", c: cc(1, 0, 0, 0)},
		tmsg{ts: at(4), id: "x4", req: "r", agent: "x", c: cc(0, 1, 0, 0)})
	sub := sessDir(in, "s", "subagents", "agent-x.jsonl")
	old := func() {
		for _, p := range []string{sessDir(in, "s.jsonl"), sub} {
			if err := os.Chtimes(p, at(5), at(5)); err != nil {
				t.Fatal(err)
			}
		}
	}
	old()
	bindAt(t, in.CacheDir, "s", "", "F-0001", at(1))
	harvest(t, in, "s", "", at(20))
	retroAt(t, in.CacheDir, "s", "x", "F-0001", "critic", at(30))
	harvest(t, in, "s", "", at(30)) // attribute's own harvest
	before := readSnap(t, in.CacheDir, "F-0001").Sessions["s"].Files

	if err := os.WriteFile(sub, []byte("garbage\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	old()
	harvest(t, in, "s", "", at(40))
	if after := readSnap(t, in.CacheDir, "F-0001").Sessions["s"].Files; !reflect.DeepEqual(after, before) {
		t.Fatalf("an already-harvested retro bind forced another full re-read:\n%+v\nwant\n%+v", after, before)
	}
}

// TestHarvestRereadsAfterTurnBind (F-0528 crit. 9): a Turn bind since the last
// harvest pulls messages already harvested onto another entity, so the next
// harvest re-reads the whole session even where the files are unchanged.
func TestHarvestRereadsAfterTurnBind(t *testing.T) { // F-0528 crit. 9
	in := fixture(t)
	saveFeature(t, in.RepoDir, "F-0001", domain.StateInDevelopment)
	saveFeature(t, in.RepoDir, "F-0002", domain.StateInDevelopment)
	p := writeLines(t, in.Roots[0], "-tmp-p/s.jsonl",
		tmsg{ts: at(-3), id: "m0", req: "r", c: cc(1, 0, 0, 0)}.line("s"),
		userLine("s", at(0), "a", nil),
		tmsg{ts: at(1), id: "m1", req: "r", c: cc(0, 1, 0, 0)}.line("s"),
		tmsg{ts: at(4), id: "m4", req: "r", c: cc(0, 0, 1, 0)}.line("s"),
		userLine("s", at(25), "b", nil),
		tmsg{ts: at(26), id: "m26", req: "r", c: cc(0, 0, 0, 1)}.line("s"))
	if err := os.Chtimes(p, at(5), at(5)); err != nil {
		t.Fatal(err)
	}
	turnBind(t, in.CacheDir, "s", "F-0001", at(-5), true)
	turnBind(t, in.CacheDir, "s", "F-0002", at(3), false)
	harvest(t, in, "s", "", at(20))
	turnBind(t, in.CacheDir, "s", "F-0001", at(30), true)
	harvest(t, in, "s", "", at(40))

	msgs := func(id string) int {
		if f := readSnap(t, in.CacheDir, id).Sessions["s"].Files["-tmp-p/s.jsonl"]; f != nil {
			return f.Messages
		}
		return 0
	}
	if msgs("F-0001") != 3 || msgs("F-0002") != 1 {
		t.Fatalf("snapshots: F-0001 %d, F-0002 %d messages, want 3 (m0, m1, m26) and 1", msgs("F-0001"), msgs("F-0002"))
	}
}

func saveWork(t *testing.T, repo, id string, state domain.WorkState, refs ...string) {
	t.Helper()
	if err := store.SaveWork(repo, store.Work{ID: id, Title: "Work " + id, State: state, Refs: refs, CreatedAt: base, UpdatedAt: base}); err != nil {
		t.Fatal(err)
	}
}

// F-0614 crit. 4: an active work whose cost stays on itself gets a snapshot,
// a closed one or one counted on a feature does not, and the snapshot is read
// once the transcript is gone.
func TestHarvestCoversAnActiveWorkWithItsOwnCost(t *testing.T) {
	in := fixture(t)
	saveFeature(t, in.RepoDir, "F-0002", domain.StateInDevelopment)
	saveWork(t, in.RepoDir, "W-0001", domain.WorkActive)
	saveWork(t, in.RepoDir, "W-0002", domain.WorkDone)
	saveWork(t, in.RepoDir, "W-0003", domain.WorkActive, "F-0002")
	for i, id := range []string{"W-0001", "W-0002", "W-0003"} {
		sess := "s" + string(rune('a'+i))
		writeSession(t, in.Roots[0], sess, tmsg{ts: at(2), id: "m" + sess, req: "r" + sess, c: cc(1, 2, 3, 4)})
		bindAt(t, in.CacheDir, sess, "", id, at(1))
		harvest(t, in, sess, sessDir(in, sess+".jsonl"), time.Now())
	}
	entries, _ := os.ReadDir(filepath.Join(in.CacheDir, "cost"))
	var names []string
	for _, e := range entries {
		names = append(names, e.Name())
	}
	// W-0003 counts on F-0002, so it lands in the feature's snapshot.
	if !reflect.DeepEqual(names, []string{"F-0002.json", "W-0001.json"}) {
		t.Fatalf("snapshots = %v, want F-0002.json and W-0001.json only", names)
	}
	prune(t, in, "sa")
	r := compute(t, in, "W-0001")
	if r.Counters != cc(1, 2, 3, 4) || r.SessionsRecovered != 1 {
		t.Fatalf("after prune: %+v recovered=%d, want the snapshot's counters", r.Counters, r.SessionsRecovered)
	}
}
