package app

import (
	"sync"

	"github.com/henriquesakata/cerne/internal/lint"
	"github.com/henriquesakata/cerne/internal/slug"
	"github.com/henriquesakata/cerne/internal/store"
)

// An ingestion asks the same of the cards for every proposal, inside the
// backend lock (F-0820): each document is read once and each text folded once.

// cardDoc is docsText of one document of a card.
type cardDoc func(id, name string) (string, error)

// subjectReader is what says what a card deals with.
type subjectReader func(card string) (string, error)

// foldedText is a text made ready to be searched for many words: as dealsWith
// compares it, and the key a whole word is looked up in first.
type foldedText struct{ text, key string }

func foldText(s string) foldedText {
	s = slug.Fold(s)
	return foldedText{s, lint.FoldKey(s)}
}

// cardReads is what one ingestion asks of the cards.
type cardReads struct {
	subject   subjectReader
	delivered func() ([]foldedText, error)
}

func newCardReads(repoDir string) cardReads {
	docs := once(func(k [2]string) (string, error) { return docsText(repoDir, k[0], k[1]) })
	doc := func(id, name string) (string, error) { return docs([2]string{id, name}) }
	return cardReads{
		subject:   once(func(id string) (string, error) { return subjectTextFrom(repoDir, id, doc) }),
		delivered: sync.OnceValues(func() ([]foldedText, error) { return deliveredTexts(repoDir, doc) }),
	}
}

// plainDoc and plainSubject read at every call, for who asks once.
func plainDoc(repoDir string) cardDoc {
	return func(id, name string) (string, error) { return docsText(repoDir, id, name) }
}

func plainSubject(repoDir string) subjectReader {
	return func(id string) (string, error) { return subjectText(repoDir, id) }
}

// once is f, each key asked once.
func once[K comparable](f func(K) (string, error)) func(K) (string, error) {
	type read struct {
		text string
		err  error
	}
	seen := map[K]read{}
	return func(k K) (string, error) {
		r, ok := seen[k]
		if !ok {
			r.text, r.err = f(k)
			seen[k] = r
		}
		return r.text, r.err
	}
}

// deliveredTexts is the title and spec of each delivered card, folded.
func deliveredTexts(repoDir string, doc cardDoc) ([]foldedText, error) {
	features, err := store.LoadAllFeatures(repoDir)
	if err != nil {
		return nil, err
	}
	cards := deliveredCards(features)
	texts := make([]foldedText, len(cards))
	for i, c := range cards {
		spec, _ := doc(c.ID, "spec") // an unread spec has no word
		texts[i] = foldText(c.Title + "\n" + spec)
	}
	return texts, nil
}
