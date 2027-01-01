package app

import (
	"fmt"
	"testing"
	"time"

	"github.com/henriquesakata/cerne/internal/domain"
	"github.com/henriquesakata/cerne/internal/index"
	"github.com/henriquesakata/cerne/internal/project"
	"github.com/henriquesakata/cerne/internal/store"
)

// F-0819 crit. 6, 7: a word of the note's title or gist that the card or the
// prompt has and at most 1 in 20 of the other delivered cards have is a subject
// in common; with no card, no index or under 20 delivered cards every note has one.
func TestSharedSubject(t *testing.T) {
	c := newSimilarFixture(t)
	c.card("F-0001", domain.StateDone, "Worker zero", "Nothing here.", "")
	note := func(id, title, gist string) store.Note {
		return store.Note{ID: id, Title: title, Gist: gist, State: domain.NoteActive}
	}
	rare, byGist := note("N-0001", "Boleto", ""), note("N-0002", "Other", "about the vencimento")
	common, unknown := note("N-0003", "worker", ""), note("N-0004", "xylophone", "")
	asked := note("N-0005", "Narwhal", "")
	notes := []store.Note{rare, byGist, common, unknown, asked}
	cache := project.IndexPathForRepo(c.repo)
	deliveredCards := func(n int) {
		for i := range n {
			title := fmt.Sprintf("Filler%d", i)
			if i < 2 {
				title += " worker"
			}
			c.card(fmt.Sprintf("F-%04d", 200+i), domain.StateDone, title, "Nothing.", "")
		}
		if err := index.Rebuild(c.repo, cache, time.Time{}); err != nil {
			t.Fatal(err)
		}
	}
	deliveredCards(10)
	if sharedSubject(c.repo, notes, []string{"F-0100"}, "") != nil {
		t.Error("under 20 delivered cards, every note has a subject in common")
	}
	deliveredCards(25)
	shares := sharedSubject(c.repo, notes, []string{"F-0100"}, "a narwhal")
	for _, x := range []struct {
		n    store.Note
		want bool
	}{{rare, true}, {byGist, true}, {common, false}, {unknown, false}, {asked, true}} {
		if shares(x.n) != x.want {
			t.Errorf("%s: %v, want %v", x.n.ID, shares(x.n), x.want)
		}
	}
	// Any card in hand may bring the word (F-0819 crit. 7).
	if !sharedSubject(c.repo, notes, []string{"F-0001", "F-0100"}, "")(rare) {
		t.Error("the second card's word does not count")
	}
	if sharedSubject(c.repo, notes, nil, "a narwhal") != nil {
		t.Error("with no card, every note has one")
	}
	if sharedSubject(c.repo+"-none", notes, []string{"F-0100"}, "") != nil {
		t.Error("with no index, every note has one")
	}
}
