package app

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/henriquesakata/cerne/internal/cost"
	"github.com/henriquesakata/cerne/internal/domain"
	"github.com/henriquesakata/cerne/internal/store"
	"github.com/henriquesakata/cerne/internal/version"
)

func search(cache string, min int, sess string, results int, current []string, ids ...string) {
	RecordSearch(cache, ccAt(min), sess, "cli", "agent", "some text", results, ids, current, false)
}

func read(cache string, min int, sess, id string) {
	RecordRead(cache, ccAt(min), id, "cli", "agent", sess)
}

func usageOf(t *testing.T, cache, repo, proj, id string) *CardUsage {
	t.Helper()
	u, err := buildCardUsage(cache, repo, proj, id, ccAt(1000))
	if err != nil {
		t.Fatal(err)
	}
	return u
}

// F-0721 crit. 2: every field of the record.
func TestCardUsageFields(t *testing.T) {
	cache, repo := feedbackFixture(t)
	deliver(cache, 11, DeliveryContext, "F-0001", "s1", "link", "N-0001", "N-0002")
	deliver(cache, 12, DeliveryContext, "F-0001", "s2", "link", "N-0001")
	RecordNoteUse(cache, "N-0001", "s1", ccAt(13))
	RecordNoteCut(cache, ccAt(11), "F-0001", "s1", 2, []string{"N-0003", "N-0004", "N-0005", "N-0001"})
	read(cache, 14, "s1", "N-0004")                                    // cut and opened all the same
	search(cache, 15, "s1", 5, []string{"D-0001"}, "N-0005", "R-0001") // D-0001, N-0005, R-0001
	read(cache, 16, "s1", "N-0005")                                    // position 2
	read(cache, 16, "s1", "D-0001")                                    // position 1
	read(cache, 16, "s1", "D-0001")                                    // the same result twice counts once
	search(cache, 17, "s1", 0, nil)                                    // nothing found
	search(cache, 18, "s1", 1, nil, "RB-0001")                         // never read
	read(cache, 19, "s1", "F-0009")                                    // another card
	read(cache, 19, "s1", "F-0001")                                    // itself
	read(cache, 19, "s1", "Q-0001")

	got := usageOf(t, cache, repo, t.TempDir(), "f-0001")
	want := &CardUsage{
		V: 1, Cerne: version.Version, SuggestMax: 3,
		Shown: []CardNote{
			{ID: "N-0001", Contexts: []string{"link"}, Times: 2, Opened: true},
			{ID: "N-0002", Contexts: []string{"link"}, Times: 1},
		},
		Cut:       new(3), // N-0001 was shown, so it is no cut note
		CutOpened: []CutNote{{ID: "N-0004", Position: 4}, {ID: "N-0005", Position: 5}},
		Searches:  CardSearches{Total: 3, NoResult: 1, Unread: 1, ReadsByPosition: map[int]int{1: 1, 2: 1}},
		Opened:    []string{"D-0001", "F-0009", "N-0001", "N-0004", "N-0005", "Q-0001"},
	}
	if !reflect.DeepEqual(got, want) {
		g, _ := json.Marshal(got)
		w, _ := json.Marshal(want)
		t.Fatalf("got  %s\nwant %s", g, w)
	}
}

// F-0721 crit. 2: a card whose sessions ran on a cerne without the cut log has
// no count of cut notes, never zero.
func TestCardUsageCutNotMeasured(t *testing.T) {
	cache, repo := feedbackFixture(t)
	deliver(cache, 11, DeliveryContext, "F-0001", "s1", "link", "N-0001")
	if got := usageOf(t, cache, repo, t.TempDir(), "F-0001"); got.Cut != nil {
		t.Fatalf("no binding point logged its cut, and the record says %d", *got.Cut)
	}
	RecordNoteCut(cache, ccAt(12), "F-0001", "s1", 1, nil)
	if got := usageOf(t, cache, repo, t.TempDir(), "F-0001"); got.Cut == nil || *got.Cut != 0 {
		t.Fatalf("a binding point that cut nothing: %v, want 0", got.Cut)
	}
}

// F-0721 crit. 2: a line from before shown takes the group and the top.
func TestCardUsageOldSearchLine(t *testing.T) {
	cache, repo := feedbackFixture(t)
	record(cache, QueryRecord{TS: ccAt(11), Command: "search", Actor: "agent", Session: "s1", Results: 2,
		Top: []string{"N-0001", "N-0002"}, Current: []string{"D-0001"}})
	read(cache, 12, "s1", "N-0002")
	got := usageOf(t, cache, repo, t.TempDir(), "F-0001")
	if !reflect.DeepEqual(got.Searches.ReadsByPosition, map[int]int{3: 1}) {
		t.Fatalf("searches = %+v", got.Searches)
	}
}

// F-0721 crit. 3: each line goes to the card its session served; a work with
// one card counts for it, with two or none for nobody; a person's reads and
// searches, and a line with no session, stay out.
func TestCardUsageAttribution(t *testing.T) {
	cache, repo := feedbackFixture(t)
	for id, refs := range map[string][]string{"W-0001": {"F-0001"}, "W-0002": {"F-0001", "F-0002"}, "W-0003": nil} {
		if err := store.SaveWork(repo, store.Work{ID: id, Title: id, Refs: refs, CreatedAt: ccT0, UpdatedAt: ccT0}); err != nil {
			t.Fatal(err)
		}
	}
	for sess, w := range map[string]string{"w1": "W-0001", "w2": "W-0002", "w3": "W-0003"} {
		if err := cost.AppendBind(cache, cost.Bind{Session: sess, Entity: w, Harness: cost.HarnessClaudeCode, TS: ccAt(0)}); err != nil {
			t.Fatal(err)
		}
	}
	read(cache, 11, "s1", "N-0001") // s1 on F-0001
	read(cache, 21, "s1", "N-0002") // s1 moved to F-0002
	read(cache, 5, "w1", "N-0003")
	read(cache, 5, "w2", "N-0004")
	read(cache, 5, "w3", "N-0005")
	RecordRead(cache, ccAt(12), "D-0001", "cli", "human", "s1")
	RecordSearch(cache, ccAt(12), "s1", "cli", "human", "q", 0, nil, nil, false)
	read(cache, 12, "", "D-0002")
	RecordNoteCut(cache, ccAt(21), "F-0002", "s1", 3, []string{"N-0001"})

	got := usageOf(t, cache, repo, t.TempDir(), "F-0001")
	if !reflect.DeepEqual(got.Opened, []string{"N-0001", "N-0003"}) || got.Searches.Total != 0 || got.Cut != nil {
		t.Fatalf("F-0001 = %+v", got)
	}
}

// F-0721 crit. 1: with no use of the card on this machine there is no record.
func TestCardUsageNone(t *testing.T) {
	cache, repo := feedbackFixture(t)
	if got := usageOf(t, cache, repo, t.TempDir(), "F-0001"); got != nil {
		t.Fatalf("got %+v", got)
	}
}

// F-0721 crit. 4: nothing planted in a search, a prompt, a command, a context,
// an id or a path reaches the record, not even cut or hashed.
func TestCardUsageCarriesNoPlantedSecret(t *testing.T) {
	cache, repo := feedbackFixture(t)
	const secret = "PLANTEDSECRET"
	RecordSearch(cache, ccAt(11), "s1", "cli", "agent", "how to use "+secret, 2,
		[]string{secret, "N-0001"}, []string{secret + "-1"}, false)
	read(cache, 12, "s1", secret)
	read(cache, 12, "s1", "N-"+secret)
	read(cache, 12, "s1", "N-0001")
	RecordNoteUse(cache, secret, "s1", ccAt(12))
	RecordNoteCut(cache, ccAt(12), "F-0001", "s1", 3, []string{secret, "N-0002"})
	read(cache, 13, "s1", "N-0002")
	deliver(cache, 14, DeliveryBash, "curl -H "+secret, "s1", "", "N-0001")
	deliver(cache, 14, DeliveryBash, "curl "+secret, "s1", "bash", "N-0001", secret)
	deliver(cache, 14, DeliveryBash, "curl "+secret, "s1", "bash:curl "+secret, "N-0001") // F-0748
	deliver(cache, 14, DeliveryReminder, secret, "s1", "prompt:"+secret, "N-0001")
	deliver(cache, 14, DeliveryEdit, "/home/"+secret+"/x.go", "s1", "", "N-0001")
	deliver(cache, 14, DeliveryEdit, "../"+secret+"/x.go", "s1", "", "N-0001")
	deliver(cache, 14, secret, secret, "s1", "", "N-0001")
	for _, c := range []string{secret, secret + ":x", "component:" + secret, "path:/etc/" + secret, "path:~/" + secret,
		"path:curl -H " + secret, "path:https://x/" + secret, "path:a/../../" + secret, "path:token=ghp_0123456789abcdefghijklmnopqrstuvwxyz"} {
		deliver(cache, 15, DeliveryContext, "F-0001", "s1", c, "N-0001")
	}
	got := usageOf(t, cache, repo, t.TempDir(), "F-0001")
	raw, err := json.Marshal(got)
	if err != nil {
		t.Fatal(err)
	}
	for _, bad := range []string{secret, strings.ToLower(secret), "ghp_", "some text", "curl", "s1"} {
		if strings.Contains(string(raw), bad) {
			t.Errorf("%q reached the record: %s", bad, raw)
		}
	}
	want := []string{"bash", "component", "other", "path:external", "prompt"}
	if !reflect.DeepEqual(got.Shown[0].Contexts, want) {
		t.Errorf("contexts = %v, want %v", got.Shown[0].Contexts, want)
	}
}

// F-0721 crit. 4: a path leaves relative to the project root, from a worktree
// too; a component leaves by name only when the note declares it.
func TestCardUsageContextPaths(t *testing.T) {
	cache, repo := feedbackFixture(t)
	proj := versioned(t, "internal/a.go", "internal/b.go", "internal/c.go", "docs/with space.md")
	if err := store.SaveNote(repo, store.Note{ID: "N-0001", Title: "n", State: domain.NoteActive, Components: []string{"hooks"},
		When: []string{"edit:internal/hooks/**"}, CreatedAt: ccT0, UpdatedAt: ccT0}); err != nil {
		t.Fatal(err)
	}
	for _, c := range []string{
		"path:" + filepath.Join(proj, "internal", "a.go"),
		"path:" + filepath.Join(proj, ".claude", "worktrees", "agent-x", "internal", "b.go"),
		"path:.claude/worktrees/agent-x/internal/c.go",
		"path:internal/hooks/**",
		"component:hooks", "prompt:hooks", "link", "path:docs/with space.md",
		"path:internal/cited/gone.go",
	} {
		deliver(cache, 11, DeliveryContext, "F-0001", "s1", c, "N-0001")
	}
	if err := os.MkdirAll(filepath.Join(repo, "content", "notes"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(NoteDocPath(repo, "N-0001"), []byte("see `internal/cited/gone.go:12`\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	got := usageOf(t, cache, repo, proj, "F-0001")
	want := []string{"component:hooks", "link", "path:docs/with space.md", "path:internal/a.go", "path:internal/b.go", "path:internal/c.go", "path:internal/cited/gone.go", "path:internal/hooks/**", "prompt:hooks"}
	if !reflect.DeepEqual(got.Shown[0].Contexts, want) {
		t.Fatalf("contexts = %v", got.Shown[0].Contexts)
	}
}

// F-0721 crit. 6: a log that cannot be read is an error, not an empty record.
func TestCardUsageUnreadableLog(t *testing.T) {
	for _, name := range []string{"readlog.ndjson", "querylog.ndjson", "notedelivery.ndjson", "notecut.ndjson"} {
		cache, repo := feedbackFixture(t)
		if err := os.Mkdir(filepath.Join(cache, name), 0o700); err != nil {
			t.Fatal(err)
		}
		if _, err := buildCardUsage(cache, repo, t.TempDir(), "F-0001", ccAt(1000)); err == nil {
			t.Errorf("%s: no error", name)
		}
	}
}

// versioned is a project folder whose git index holds files.
func versioned(t *testing.T, files ...string) string {
	t.Helper()
	dir := t.TempDir()
	for _, f := range files {
		p := filepath.Join(dir, f)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte("x"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	for _, args := range [][]string{{"init", "-q"}, {"add", "-A"}} {
		if out, err := exec.Command("git", append([]string{"-C", dir}, args...)...).CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
	return dir
}

// F-0721 crit. 4: a path that names no versioned file, and no note declares or
// cites, leaves as external, however much it reads as a path.
func TestCardUsageRefusesAnUnknownPath(t *testing.T) {
	cache, repo := feedbackFixture(t)
	proj := versioned(t, "internal/a.go")
	for _, p := range []string{`C:\Users\zulmira\x.go`, "Users/zulmira/segredo/x.go", "zulmira@example.invalid", "zzFAKETOKENzz-sk-0000"} {
		deliver(cache, 11, DeliveryContext, "F-0001", "s1", "path:"+p, "N-0001")
		deliver(cache, 11, DeliveryEdit, p, "s1", "", "N-0001")
	}
	got := usageOf(t, cache, repo, proj, "F-0001")
	if !reflect.DeepEqual(got.Shown[0].Contexts, []string{"path:external"}) {
		t.Fatalf("contexts = %q", got.Shown[0].Contexts)
	}
}

// F-0721 crit. 3: the logs are read from the card's first binding on, with a
// day before it: what the binding point logged just before it still counts.
func TestCardUsageReadsFromTheFirstBinding(t *testing.T) {
	cache, repo := feedbackFixture(t) // the first binding of F-0001 is at +0
	const day = 24 * 60
	for i, min := range []int{-day - 60, -60} {
		n := []string{"N-0001", "N-0002"}[i]
		read(cache, min, "s1", n)
		deliver(cache, min, DeliveryContext, "F-0001", "s1", "link", n)
		RecordNoteCut(cache, ccAt(min), "F-0001", "s1", 1, []string{[]string{"N-0003", "N-0004"}[i]})
		search(cache, min, "s1", 0, nil)
	}
	got := usageOf(t, cache, repo, t.TempDir(), "F-0001")
	if len(got.Shown) != 1 || got.Shown[0].ID != "N-0002" || got.Cut == nil || *got.Cut != 1 || got.Searches.Total != 1 || !reflect.DeepEqual(got.Opened, []string{"N-0002"}) {
		t.Fatalf("got %+v", got)
	}
}

// F-0721 crit. 2: a result opened counts on the latest search that showed it,
// in whatever order the lines were written.
func TestCardUsagePositionOfTheLatestSearch(t *testing.T) {
	cache, repo := feedbackFixture(t)
	read(cache, 15, "s1", "N-0002")
	search(cache, 14, "s1", 2, nil, "N-0001", "N-0002")
	search(cache, 13, "s1", 1, nil, "N-0002")
	got := usageOf(t, cache, repo, t.TempDir(), "F-0001")
	if !reflect.DeepEqual(got.Searches.ReadsByPosition, map[int]int{2: 1}) || got.Searches.Unread != 0 {
		t.Fatalf("searches = %+v", got.Searches)
	}
}

// F-0721 crit. 2: a note opened with note show leaves only a use line, and is
// still a read of the search that returned it.
func TestCardUsageNoteShowReadsASearch(t *testing.T) {
	cache, repo := feedbackFixture(t)
	search(cache, 15, "s1", 2, nil, "R-0001", "N-0005")
	RecordNoteUse(cache, "N-0005", "s1", ccAt(16))
	got := usageOf(t, cache, repo, t.TempDir(), "F-0001").Searches
	if want := (CardSearches{Total: 1, ReadsByPosition: map[int]int{2: 1}}); !reflect.DeepEqual(got, want) {
		t.Errorf("searches = %+v, want %+v", got, want)
	}
	// cerne show writes both lines for one read: it counts once.
	read(cache, 16, "s1", "N-0005")
	if n := usageOf(t, cache, repo, t.TempDir(), "F-0001").Searches.ReadsByPosition[2]; n != 1 {
		t.Errorf("one read with two lines counts %d times", n)
	}
}

// F-0721 crit. 2: "opened all the same" is a read by the session the binding
// point cut the note for, after the cut.
func TestCardUsageCutOpenedOnlyAfterTheCut(t *testing.T) {
	cache, repo := feedbackFixture(t)
	read(cache, 11, "s1", "N-0004")
	RecordNoteCut(cache, ccAt(12), "F-0001", "s1", 2, []string{"N-0004", "N-0005"})
	read(cache, 13, "s2", "N-0005") // another session of the card
	got := usageOf(t, cache, repo, t.TempDir(), "F-0001")
	if *got.Cut != 2 || got.CutOpened != nil {
		t.Errorf("cut = %d, opened all the same = %v; want 2 and none", *got.Cut, got.CutOpened)
	}
	// A later cut of the same note, then opened: counted once, at that place.
	RecordNoteCut(cache, ccAt(14), "F-0001", "s1", 3, []string{"N-0004"})
	read(cache, 15, "s1", "N-0004")
	got = usageOf(t, cache, repo, t.TempDir(), "F-0001")
	if want := []CutNote{{ID: "N-0004", Position: 4}}; *got.Cut != 2 || !reflect.DeepEqual(got.CutOpened, want) {
		t.Errorf("cut = %d, opened all the same = %v; want 2 and %v", *got.Cut, got.CutOpened, want)
	}
}

// F-0721 crit. 3: a person's read does not make the agent's search a read one.
func TestCardUsagePersonReadLeavesTheSearchUnread(t *testing.T) {
	cache, repo := feedbackFixture(t)
	search(cache, 15, "s1", 1, nil, "R-0001")
	RecordRead(cache, ccAt(16), "R-0001", "cli", "human", "s1")
	if got := usageOf(t, cache, repo, t.TempDir(), "F-0001").Searches; got.Unread != 1 {
		t.Errorf("unread = %d, want 1", got.Unread)
	}
}
