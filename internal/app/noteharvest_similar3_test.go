package app

import (
	"errors"
	"strings"
	"testing"
)

// F-0576 crit. 7: half or more of the note title's significant words (at least
// two) in the item mark it similar; the listing carries up to three notes,
// the best overlap first, each with title and summary (the gist, else the
// first line of the body).
func TestHarvestSimilarByRatio(t *testing.T) {
	repoDir, projDir, _ := newFeatureBackend(t)
	for _, n := range []struct{ title, body, gist string }{
		{"Cache invalidation must precede rotation", "corpo real da nota", "invalidate first"},
		{"Session rotation job runs nightly", "Rotation runs at night.\nmore", ""},
		{"Timezones", "corpo real da nota", ""},
		{"Billing retries stop attempts", "corpo real da nota", ""},
		{"Session cookies expire fast", "corpo real da nota", ""},
	} {
		if _, err := CreateNote(repoDir, projDir, n.title, n.body, nil, nil, nil, nil, n.gist, nil, false, false); err != nil {
			t.Fatal(err)
		}
	}
	mem := memFixture(t, map[string]string{
		// a paraphrase: 2 of the 4 title words (cache, rotation) are present
		"para.md": "---\ntype: project\n---\nRotation of sessions fails when a stale cache entry survives.\n",
		// shares half the words of a note but tells a different fact
		"other.md": "---\ntype: project\n---\nBilling dashboards refresh every attempts window.\n",
		// one significant word: never by content
		"one.md": "---\ntype: project\n---\nAll timestamps are stored in UTC, timezones are a display concern.\n",
		// no overlap
		"none.md": "---\ntype: project\n---\nThe linter runs in pre-commit.\n",
	})
	cache := t.TempDir()
	got := memItems(t, repoDir, cache, mem)
	if it := got["para.md"]; it.Verdict != "similar" || it.Similar[0].ID != "N-0001" || it.Similar[0].Gist != "invalidate first" {
		t.Errorf("paraphrase: %+v", it)
	}
	if it := got["other.md"]; it.Verdict != "similar" {
		t.Errorf("a different fact sharing half the words is also flagged: %+v", it)
	}
	if it := got["one.md"]; it.Verdict != "propose" {
		t.Errorf("a one-word note title flagged by content: %+v", it)
	}
	if it := got["none.md"]; it.Verdict != "propose" {
		t.Errorf("no overlap: %+v", it)
	}
	// up to three notes, the highest overlap first; the gist falls back to the body's first line
	mem2 := memFixture(t, map[string]string{
		"many.md": "---\ntype: project\n---\nCache invalidation must precede rotation; the session rotation job runs nightly, session cookies expire fast.\n",
	})
	many := memItems(t, repoDir, cache, mem2)["many.md"]
	if len(many.Similar) != 3 {
		t.Fatalf("similar = %d, want 3: %+v", len(many.Similar), many.Similar)
	}
	for _, s := range many.Similar {
		if s.Gist == "" {
			t.Errorf("%s has no summary", s.ID)
		}
	}
	// refusal says how to choose; --force brings a different fact in
	_, err := TakeHarvest(repoDir, projDir, cache, mem, "other.md", HarvestTake{})
	for _, want := range []string{"cerne note errata", "--leave", "--take --force"} {
		if !errors.Is(err, ErrHarvestNotProposed) || !strings.Contains(err.Error(), want) {
			t.Fatalf("refusal lacks %q: %v", want, err)
		}
	}
	if _, err := TakeHarvest(repoDir, projDir, cache, mem, "other.md", HarvestTake{Force: true, Title: "Billing dashboards refresh window"}); err != nil {
		t.Fatalf("forced take of a different fact: %v", err)
	}
}
