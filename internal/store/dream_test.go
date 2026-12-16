package store

import (
	"os"
	"path/filepath"
	"testing"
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
