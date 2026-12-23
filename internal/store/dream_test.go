package store

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

// F-0618 crit. 6, 14
func TestDreamQueuesRoundTripInTheirOwnPlaces(t *testing.T) {
	repo, cache := t.TempDir(), t.TempDir()
	if got, err := LoadDreamProposals(repo); err != nil || len(got) != 0 {
		t.Fatalf("missing queue = %v, %v; want empty", got, err)
	}
	proj := []DreamProposal{{N: 3, Kind: "new", Scope: "project", Text: "b", Status: DreamOpen}, {N: 1, Kind: "errata", Scope: "project", Text: "a", Status: DreamOpen}}
	pers := []DreamProposal{{N: 2, Kind: "new", Scope: "personal", Text: "p", Status: DreamOpen}}
	if err := SaveDreamProposals(repo, proj); err != nil {
		t.Fatal(err)
	}
	if err := SavePersonalDream(cache, pers); err != nil {
		t.Fatal(err)
	}
	got, err := LoadDreamProposals(repo)
	if err != nil || len(got) != 2 || got[0].N != 1 || got[1].N != 3 {
		t.Fatalf("project queue = %+v, %v; want n 1, 3", got, err)
	}
	if got, err := LoadPersonalDream(cache); err != nil || len(got) != 1 || got[0].Text != "p" {
		t.Fatalf("personal queue = %+v, %v", got, err)
	}
	if _, err := os.Stat(filepath.Join(repo, "dream", "proposals.json")); err != nil {
		t.Fatalf("the project queue is not at dream/proposals.json: %v", err)
	}
	if _, err := os.Stat(filepath.Join(cache, "dream-personal.json")); err != nil {
		t.Fatalf("the personal queue is not at dream-personal.json: %v", err)
	}
}

func digestOf(machine, session string, date time.Time) DreamDigest {
	return DreamDigest{Machine: machine, Session: session, Date: date, RanBy: "agent:" + machine, Text: "The person said:\n- hi\n"}
}

// F-0633 crit. 1, 3
func TestDreamDigests_RoundTripByTheDateInTheRecordAndSkipOwnMachine(t *testing.T) {
	repo := t.TempDir()
	day := time.Date(2026, 12, 10, 12, 0, 0, 0, time.UTC)
	for _, d := range []DreamDigest{digestOf("m-aaaaaaaa", "s1", day), digestOf("m-bbbbbbbb", "s2", day), digestOf("m-bbbbbbbb", "old", day.AddDate(0, 0, -30))} {
		if err := SaveDreamDigest(repo, d); err != nil {
			t.Fatal(err)
		}
	}
	// the file time says "old" is fresh: the window must go by the record
	now := time.Now()
	if err := os.Chtimes(filepath.Join(repo, "dream", "digests", "m-bbbbbbbb", "old.json"), now, now); err != nil {
		t.Fatal(err)
	}
	if !HasDreamDigest(repo, "m-aaaaaaaa", "s1") || HasDreamDigest(repo, "m-aaaaaaaa", "nope") {
		t.Fatal("HasDreamDigest does not follow dream/digests/<machine>/<session>.json")
	}
	got, bad, err := LoadDreamDigests(repo, "m-aaaaaaaa", day.AddDate(0, 0, -7), day.AddDate(0, 0, 1))
	if err != nil || len(bad) != 0 || len(got) != 1 || got[0].Session != "s2" || got[0].RanBy != "agent:m-bbbbbbbb" {
		t.Fatalf("digests = %+v, bad %v, %v; want only s2 of the other machine", got, bad, err)
	}
}

// F-0633 crit. 3
func TestDreamDigests_AnUnreadableOrOversizedFileIsLeftOutAndNamed(t *testing.T) {
	repo := t.TempDir()
	day := time.Date(2026, 12, 10, 12, 0, 0, 0, time.UTC)
	if err := SaveDreamDigest(repo, digestOf("m-bbbbbbbb", "ok", day)); err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(repo, "dream", "digests", "m-bbbbbbbb")
	_ = os.WriteFile(filepath.Join(dir, "broken.json"), []byte("{not json"), 0o644)
	_ = os.WriteFile(filepath.Join(dir, "huge.json"), []byte(strings.Repeat("x", DreamDigestMaxBytes+1)), 0o644)
	got, bad, err := LoadDreamDigests(repo, "", day.AddDate(0, 0, -1), day.AddDate(0, 0, 1))
	slices.Sort(bad)
	if err != nil || len(got) != 1 || !(len(bad) == 2 && strings.HasPrefix(bad[0], "m-bbbbbbbb/broken.json (") && strings.HasPrefix(bad[1], "m-bbbbbbbb/huge.json (") && strings.Contains(bad[1], "size cap")) {
		t.Fatalf("got %+v, bad %v, %v; want ok read and the two others named", got, bad, err)
	}
}

// F-0633 crit. 5
func TestDreamDigests_DeleteOneOrAllOfAMachineAndRefuseAPathAsAnId(t *testing.T) {
	repo := t.TempDir()
	day := time.Date(2026, 12, 10, 12, 0, 0, 0, time.UTC)
	for _, d := range []DreamDigest{digestOf("m-aaaaaaaa", "s1", day), digestOf("m-aaaaaaaa", "s2", day), digestOf("m-bbbbbbbb", "s3", day)} {
		_ = SaveDreamDigest(repo, d)
	}
	if gone, err := DeleteDreamDigests(repo, "m-aaaaaaaa", "s1"); err != nil || !slices.Equal(gone, []string{"s1"}) {
		t.Fatalf("delete one = %v, %v", gone, err)
	}
	if gone, err := DeleteDreamDigests(repo, "m-aaaaaaaa", ""); err != nil || !slices.Equal(gone, []string{"s2"}) {
		t.Fatalf("delete all = %v, %v; want the s2 left", gone, err)
	}
	if !HasDreamDigest(repo, "m-bbbbbbbb", "s3") {
		t.Fatal("deleting a machine's digests touched another machine")
	}
	if _, err := DeleteDreamDigests(repo, "m-aaaaaaaa", "../../x"); !errors.Is(err, ErrDreamDigestID) {
		t.Fatalf("a path as the session id: %v, want ErrDreamDigestID", err)
	}
	if err := SaveDreamDigest(repo, digestOf("..", "s", day)); !errors.Is(err, ErrDreamDigestID) {
		t.Fatalf("'..' as the machine: %v, want ErrDreamDigestID", err)
	}
}

// F-0633 crit. 3
func TestDreamDigests_ASymlinkIsNeverFollowed(t *testing.T) {
	repo := t.TempDir()
	day := time.Date(2026, 12, 10, 12, 0, 0, 0, time.UTC)
	secret := filepath.Join(t.TempDir(), "elsewhere.json")
	if err := os.WriteFile(secret, []byte(`{"machine":"m-bbbbbbbb","session":"link","date":"2026-12-10T12:00:00Z","text":"a local file read through a link"}`), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := SaveDreamDigest(repo, digestOf("m-bbbbbbbb", "ok", day)); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(secret, filepath.Join(repo, "dream", "digests", "m-bbbbbbbb", "link.json")); err != nil {
		t.Skip("no symlinks here:", err)
	}
	elsewhere := t.TempDir()
	if err := os.Symlink(elsewhere, filepath.Join(repo, "dream", "digests", "m-cccccccc")); err != nil {
		t.Fatal(err)
	}
	got, bad, err := LoadDreamDigests(repo, "", day.AddDate(0, 0, -1), day.AddDate(0, 0, 1))
	if err != nil || len(got) != 1 || got[0].Session != "ok" || len(bad) != 2 {
		t.Fatalf("got %+v, bad %v, %v; want only ok read and the two links named", got, bad, err)
	}
	for _, b := range bad {
		if !strings.Contains(b, "regular") {
			t.Errorf("left out without its reason: %q", b)
		}
	}
}

// F-0633 crit. 3
func TestDreamDigests_OnlyTheShapeOfAMachinePseudonymIsRead(t *testing.T) {
	repo := t.TempDir()
	day := time.Date(2026, 12, 10, 12, 0, 0, 0, time.UTC)
	for _, m := range []string{"m-0a1b2c3d", "ana-macbook", "m-0a1b2c3z", "m-0a1b2c3d4"} {
		if err := SaveDreamDigest(repo, digestOf(m, "s1", day)); err != nil {
			t.Fatal(err)
		}
	}
	got, bad, err := LoadDreamDigests(repo, "", day.AddDate(0, 0, -1), day.AddDate(0, 0, 1))
	if err != nil || len(got) != 1 || got[0].Machine != "m-0a1b2c3d" || len(bad) != 3 {
		t.Fatalf("got %+v, bad %v, %v; want only m-0a1b2c3d read and 3 named", got, bad, err)
	}
	for _, b := range bad {
		if !strings.Contains(b, "machine id") {
			t.Errorf("left out without its reason: %q", b)
		}
	}
}

// F-0724 crit. 5, 6: a queue written before the pass over the notes reads the
// same and gains no field when it is written again; a notes proposal keeps its
// proof, what it drops, its gist and the marks of the notes.
func TestDreamProposal_NotesFieldsRoundTripAndOldQueuesStayAsTheyWere(t *testing.T) {
	repo := t.TempDir()
	old := `[
  {
    "n": 1,
    "kind": "retire",
    "scope": "project",
    "target": "N-0001",
    "text": "x",
    "reason": "r",
    "count": 3,
    "sessions": [
      "s1"
    ],
    "excerpts": [],
    "status": "open",
    "created_at": "2026-12-01T00:00:00Z"
  }
]`
	path := filepath.Join(repo, "dream", "proposals.json")
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(old), 0o644); err != nil {
		t.Fatal(err)
	}
	list, err := LoadDreamProposals(repo)
	if err != nil || len(list) != 1 || list[0].From != "" {
		t.Fatalf("old queue = %+v, %v", list, err)
	}
	if err := SaveDreamProposals(repo, list); err != nil {
		t.Fatal(err)
	}
	if got, _ := os.ReadFile(path); strings.TrimSpace(string(got)) != old {
		t.Fatalf("an old queue changed when written again:\n%s", got)
	}
	p := DreamProposal{N: 2, Kind: "retire", From: DreamFromNotes, Why: "in-code", Gist: "g", Removed: []string{"a"},
		Proof: []DreamProof{{File: "a.go", Text: "func a()"}}, NoteHashes: map[string]string{"N-0001": "h"}}
	if err := SaveDreamProposals(repo, append(list, p)); err != nil {
		t.Fatal(err)
	}
	list, _ = LoadDreamProposals(repo)
	if g := list[1]; g.From != "notes" || g.Why != "in-code" || g.Gist != "g" || len(g.Removed) != 1 || g.Proof[0].Text != "func a()" || g.NoteHashes["N-0001"] != "h" {
		t.Fatalf("notes proposal = %+v", g)
	}
}
