package store

import (
	"encoding/json"
	"testing"
)

// F-0732 crit. 1: a trigger proposal tells "no change" (no key) from "take all
// out" (an empty list), and a proposal from before has neither.
func TestDreamProposal_NilAndEmptyNewListsSurviveTheRoundTrip(t *testing.T) {
	dir := t.TempDir()
	in := []DreamProposal{
		{N: 1, Kind: "trigger", NewWhen: &[]string{}, ComponentsBefore: []string{"cli"}, WhenBefore: []string{"bash:go test"}},
		{N: 2, Kind: "trigger", NewComponents: &[]string{"ui"}},
	}
	if err := SaveDreamProposals(dir, in); err != nil {
		t.Fatal(err)
	}
	got, err := LoadDreamProposals(dir)
	if err != nil {
		t.Fatal(err)
	}
	if got[0].NewWhen == nil || len(*got[0].NewWhen) != 0 || got[0].NewComponents != nil || len(got[0].ComponentsBefore) != 1 || len(got[0].WhenBefore) != 1 {
		t.Errorf("1 = %+v", got[0])
	}
	if got[1].NewWhen != nil || got[1].NewComponents == nil || (*got[1].NewComponents)[0] != "ui" {
		t.Errorf("2 = %+v", got[1])
	}
	var old DreamProposal
	if err := json.Unmarshal([]byte(`{"n":3,"kind":"retire","target":"N-0001"}`), &old); err != nil || old.NewWhen != nil || old.NewComponents != nil {
		t.Errorf("old = %+v, %v", old, err)
	}
}
