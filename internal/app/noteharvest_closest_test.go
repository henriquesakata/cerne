package app

import "testing"

// F-0576 crit. 10: a proposed item lists the two notes the cerne search finds for
// its title and body, even when no title word is shared.
func TestHarvestClosestNotesBySearch(t *testing.T) {
	repoDir, projDir, _ := newFeatureBackend(t)
	for _, n := range []struct{ title, body, gist string }{
		{"Lease tokens never expire by themselves", "Pooled cursor handles stay allocated until the janitor releases them. Always release the handle in a finally block after a job aborts.", "Release handles in finally."},
		{"Linter runs in pre-commit", "The linter is wired as a pre-commit hook and nowhere else.", ""},
		{"Billing rounds half up", "Invoice totals round half up to the cent.", ""},
	} {
		if _, err := CreateNote(repoDir, projDir, n.title, n.body, nil, nil, nil, nil, n.gist, nil, false, false); err != nil {
			t.Fatal(err)
		}
	}
	mem := memFixture(t, map[string]string{
		// the same lesson told by its symptom: no word of the note title is in it
		"para.md": "---\ntype: project\n---\nWhen a batch job crashes the pooled handle stays allocated and nothing frees it on its own; release the handle in a finally block.\n",
		// an unrelated subject
		"other.md": "---\ntype: project\n---\nDashboard colors follow the brand palette of the marketing site.\n",
		// shares the subject of a note by title: marked similar, no closest block
		"sim.md": "---\ndescription: Linter runs in pre-commit\ntype: project\n---\nRun it before pushing.\n",
	})
	got := memItems(t, repoDir, t.TempDir(), mem)
	p := got["para.md"]
	if p.Verdict != "propose" || len(p.Closest) == 0 || p.Closest[0].Title != "Lease tokens never expire by themselves" || p.Closest[0].Gist != "Release handles in finally." {
		t.Fatalf("paraphrase: %+v", p)
	}
	if len(p.Closest) > 2 {
		t.Errorf("closest = %d, want at most 2", len(p.Closest))
	}
	if o := got["other.md"]; o.Verdict != "propose" || len(o.Closest) != 0 {
		t.Errorf("unrelated item: %+v", o)
	}
	if s := got["sim.md"]; s.Verdict != "similar" || len(s.Closest) != 0 {
		t.Errorf("similar item: %+v", s)
	}
}
