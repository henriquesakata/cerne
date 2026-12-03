package store

import (
	"reflect"
	"testing"
	"time"
)

// F-0548 crit. 1: a research entity saves, loads and gets Q- ids.
func TestResearchRoundTripAndIDs(t *testing.T) {
	dir := t.TempDir()
	if id, err := NextID(dir, "Q"); err != nil || id != "Q-0001" {
		t.Fatalf("NextID(Q) = %q, %v; want Q-0001", id, err)
	}
	want := Research{
		ID: "Q-0001", Title: "What hurts in SDD?",
		Follows:    []ResearchLink{{ID: "Q-0000", Relation: "confirms"}},
		Informs:    []string{"I-0016"},
		Facets:     []string{"process"},
		Components: []string{"research"},
		CreatedAt:  time.Date(2026, 12, 3, 10, 0, 0, 0, time.UTC),
		CreatedBy:  "agent:x",
	}
	if err := SaveResearch(dir, want); err != nil {
		t.Fatal(err)
	}
	got, err := LoadResearch(dir, "Q-0001")
	if err != nil || !reflect.DeepEqual(got, want) {
		t.Fatalf("LoadResearch = %+v, %v; want %+v", got, err, want)
	}
	all, err := LoadAllResearch(dir)
	if err != nil || len(all) != 1 {
		t.Fatalf("LoadAllResearch = %v, %v", all, err)
	}
	if id, _ := NextID(dir, "Q"); id != "Q-0002" {
		t.Errorf("NextID after save = %q, want Q-0002", id)
	}
	if !EntityExists(dir, "Q-0001") || EntityExists(dir, "Q-0009") {
		t.Error("EntityExists must see Q-0001 and not Q-0009")
	}
	m, kind, err := LoadMeta(dir, "Q-0001")
	if err != nil || kind != "research" || m.Title != want.Title {
		t.Errorf("LoadMeta = %+v %q %v", m, kind, err)
	}
}
