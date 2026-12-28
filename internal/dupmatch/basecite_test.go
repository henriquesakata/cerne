package dupmatch

import "testing"

// F-0766 crit. 1: plat:N-0001 and N-0001 are two ids in two titles.
func TestSimilarTitlesKeepBaseIDsApart(t *testing.T) {
	if SimilarTitles("Follow plat:N-0001 in the upload", "Follow N-0001 in the upload") {
		t.Error("similar")
	}
	if !SimilarTitles("Follow plat:N-0001 in the upload", "follow plat:N-0001 in the upload") {
		t.Error("not similar")
	}
}

// F-0766 crit. 1: a base id is not also the project's id of the same number.
func TestSimilarTitlesDoNotCountABaseIDTwice(t *testing.T) {
	if SimilarTitles("Follow plat:N-0001 in the upload", "Follow plat:N-0001 and N-0001 in the upload") {
		t.Error("similar")
	}
}
