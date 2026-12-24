package app

import (
	"strings"
	"testing"
	"time"

	"github.com/henriquesakata/cerne/internal/store"
)

// F-0736 crit. 1, 2: the request of the pass over the notes offers "check" with
// every field of it, and says what does not qualify.
func TestBuildDreamNotes_OffersTheCheckKind(t *testing.T) {
	repo, proj, cache := notesProject(t, map[string]string{"a.go": "package a\n"})
	seedNotes(t, repo, proj, store.Note{ID: "N-0001", Title: "Alpha", Reason: "alpha body"})
	_, parts, err := BuildDreamNotes(repo, proj, cache, "", notesFile, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		"- check: ", `"rule": `, `"how": "test", "lint" or "hook"`, `"where": `, `"message": `, `"passes" and "fails": `,
		`{"kind": "check", "target": "N-0001", "title": "", "rule": "", "how": "test|lint|hook", "where": "path/from/the/root", "message": "", "passes": "", "fails": "", "proof": [{"note": "N-0001", "text": ""}], "reason": ""}`,
		"a rule of judgement", "a fact about an external system", "a procedure, something executed step by step", "could only fail after the push",
		"already enforces: that is \"retire\"", "In doubt, stay silent",
	} {
		if !strings.Contains(parts[0], want) {
			t.Errorf("the request lacks %q", want)
		}
	}
}
