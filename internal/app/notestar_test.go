package app

import (
	"testing"
)

// F-0824 crit. 8: a star is worth 6 in the average, a help stays 5 and noise 1,
// and the star weighs as one answer.
func TestAStarIsWorthSix(t *testing.T) {
	for name, c := range map[string]struct {
		r    noteRating
		want float64
	}{
		"help":           {noteRating{Helped: 1}, (3.5*2 + 5) / 3},
		"star":           {noteRating{Helped: 1, Starred: 1}, (3.5*2 + 6) / 3},
		"one of the two": {noteRating{Helped: 2, Starred: 1}, (3.5*2 + 11) / 4},
	} {
		if got, n := c.r.average(); got != c.want || n != c.r.Helped {
			t.Errorf("%s: %v of %d, want %v of %d", name, got, n, c.want, c.r.Helped)
		}
	}
}

// F-0824 crit. 8: the ratings read the star of each delivered card's answer,
// and an answer of before it is a plain help.
func TestRatingsCountTheStars(t *testing.T) {
	cache, repo, proj := feedbackBackend(t)
	if _, _, _, err := RecordNoteFeedback(repo, proj, cache, "F-0001", []string{"N-0001"}, nil, "", nil, ccAt(30), "N-0002"); err != nil {
		t.Fatal(err)
	}
	if _, _, _, err := RecordNoteFeedback(repo, proj, cache, "F-0003", []string{"N-0001", "N-0002"}, nil, "", nil, ccAt(31)); err != nil {
		t.Fatal(err)
	}
	all, err := countRatings(repo, rejectedAt)
	if err != nil {
		t.Fatal(err)
	}
	if r := all["N-0002"]; r.Helped != 2 || r.Starred != 1 {
		t.Errorf("N-0002 = %+v", r)
	}
	if r := all["N-0001"]; r.Helped != 2 || r.Starred != 0 {
		t.Errorf("N-0001 = %+v", r)
	}
}
