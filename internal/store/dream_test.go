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
	if err != nil || len(got) != 1 || !slices.Equal(bad, []string{"m-bbbbbbbb/broken.json", "m-bbbbbbbb/huge.json"}) {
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
