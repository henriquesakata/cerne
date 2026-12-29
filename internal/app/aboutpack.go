package app

import (
	"cmp"
	"errors"
	"maps"
	"slices"
	"strings"
	"sync"

	"github.com/henriquesakata/cerne/internal/domain"
	"github.com/henriquesakata/cerne/internal/index"
	"github.com/henriquesakata/cerne/internal/store"
)

// AboutRequest is what the package of `cerne context --about` is built from.
type AboutRequest struct {
	RepoDir, DBPath string
	Questions       []string
}

// AboutItem is one note, decision or runbook of the package, under the question
// that brought it.
type AboutItem struct {
	ID         string `json:"id"`
	Kind       string `json:"kind"`
	Title      string `json:"title"`
	State      string `json:"state"`
	Summary    string `json:"summary,omitempty"`
	Unreviewed bool   `json:"unreviewed,omitempty"`
	Question   string `json:"question,omitempty"`
	pos        int    // its place in the question's answer
}

// AboutQuestion is one question and what answers it. Elsewhere are its answers
// listed under another question.
type AboutQuestion struct {
	Question   string      `json:"question"`
	Partial    bool        `json:"covered_in_part,omitempty"`
	Unanswered bool        `json:"unanswered,omitempty"`
	Items      []AboutItem `json:"items"`
	Elsewhere  []string    `json:"listed_elsewhere,omitempty"`
}

// AboutCard is a delivered card like what was asked, in one line.
type AboutCard struct {
	ID   string `json:"id"`
	Line string `json:"line"`
}

// AboutPack is what the base knows about some questions, before a card exists.
type AboutPack struct {
	Questions []AboutQuestion `json:"questions"`
	Cards     []AboutCard     `json:"cards,omitempty"`
}

// The cuts of the package.
const (
	// aboutItems caps the answers of one question.
	aboutItems = 5
	// aboutGroup is how much of the group in force is asked for, so that the
	// kinds the package leaves out take none of the aboutItems places.
	aboutGroup = 20
	// aboutListed is how much of a search's list is read for delivered cards.
	aboutListed = 50
)

// aboutKinds are the kinds that answer a question: what the project follows.
var aboutKinds = []string{"note", "decision", "runbook"}

// aboutFound is what the search says for one question: what is in force and
// the list the cards are picked from.
type aboutFound struct{ items, listed []index.EntityResult }

// AboutContext builds the package from the cached clone and index as they are:
// no network, no model.
func AboutContext(r AboutRequest) (AboutPack, error) {
	questions := distinctLines(r.Questions)
	found := make([]aboutFound, len(questions))
	errs := make([]error, len(questions))
	var wg sync.WaitGroup
	for i, q := range questions {
		wg.Add(1)
		go func() {
			defer wg.Done()
			found[i], errs[i] = aboutSearch(r.RepoDir, r.DBPath, q)
		}()
	}
	wg.Wait()
	if err := errors.Join(errs...); err != nil {
		return AboutPack{}, err
	}
	return AboutPack{Questions: aboutQuestions(r.RepoDir, questions, found), Cards: aboutCards(r.RepoDir, found)}, nil
}

// distinctLines is each text on one line, the repeated ones once.
func distinctLines(texts []string) []string {
	var out []string
	for _, t := range texts {
		if t = plainLine(t); !slices.Contains(out, t) {
			out = append(out, t)
		}
	}
	return out
}

// aboutSearch answers one question as cerne search does.
func aboutSearch(repoDir, dbPath, question string) (aboutFound, error) {
	alt, _ := ExpandWithGlossary(repoDir, question)
	group, err := currentGroup(dbPath, question, alt, aboutGroup)
	if err != nil {
		return aboutFound{}, err
	}
	group = slices.DeleteFunc(group, func(r index.EntityResult) bool { return !slices.Contains(aboutKinds, r.Kind) })
	answer, err := SearchLive(repoDir, dbPath, question, aboutListed, false)
	if err != nil {
		return aboutFound{}, err
	}
	return aboutFound{group[:min(len(group), aboutItems)], answer.Results}, nil
}

// aboutQuestions lists each document once, under the question that placed it
// best (the first on a tie), the questions covered only in part last.
func aboutQuestions(repoDir string, questions []string, found []aboutFound) []AboutQuestion {
	type place struct{ pos, question int }
	best := map[string]place{}
	for q, f := range found {
		for pos, r := range f.items {
			if cur, ok := best[r.EntityID]; !ok || pos < cur.pos {
				best[r.EntityID] = place{pos, q}
			}
		}
	}
	out := make([]AboutQuestion, len(questions))
	for q, f := range found {
		a := AboutQuestion{Question: questions[q], Items: []AboutItem{}, Unanswered: len(f.items) == 0,
			Partial: len(f.items) > 0 && !index.CoversQuery(f.items)}
		for pos, r := range f.items {
			if best[r.EntityID].question != q {
				a.Elsewhere = append(a.Elsewhere, r.EntityID)
				continue
			}
			it := aboutItem(repoDir, r)
			it.Question, it.pos = a.Question, pos
			a.Items = append(a.Items, it)
		}
		out[q] = a
	}
	slices.SortStableFunc(out, func(a, b AboutQuestion) int {
		switch {
		case a.Partial == b.Partial:
			return 0
		case a.Partial:
			return 1
		}
		return -1
	})
	return out
}

// searchMarks takes the match marks out of a search's snippet.
var searchMarks = strings.NewReplacer("«", "", "»", "")

// aboutItem is a search result as a line of the package: a note's gist, else
// the snippet. Never a body (D-0011).
func aboutItem(repoDir string, r index.EntityResult) AboutItem {
	it := AboutItem{ID: r.EntityID, Kind: r.Kind, Title: plainLine(r.Title), State: r.State,
		Summary: plainLine(searchMarks.Replace(r.Snippet))}
	if r.Kind != "note" {
		return it
	}
	if n, err := store.LoadNote(repoDir, r.EntityID); err == nil {
		if n.Gist != "" {
			it.Summary = plainLine(n.Gist)
		}
		it.Unreviewed = NoteUnreviewed(repoDir, n)
	}
	return it
}

// aboutCards is up to precedentMax delivered cards among what the searches
// list: those more questions find first, then the best placed. No epic. It
// fails open: with no cards read, the package goes on without them.
func aboutCards(repoDir string, found []aboutFound) []AboutCard {
	feats, err := store.LoadAllFeatures(repoDir)
	if err != nil {
		return nil
	}
	delivered, parents := map[string]bool{}, map[string]bool{}
	for _, f := range feats {
		parents[f.Parent] = true
		delivered[f.ID] = f.State == domain.StateImplemented || f.State == domain.StateDone
	}
	type hit struct {
		id           string
		times, place int
	}
	hits := map[string]*hit{}
	for _, f := range found {
		for place, r := range f.listed {
			if !delivered[r.EntityID] || parents[r.EntityID] {
				continue
			}
			h := hits[r.EntityID]
			if h == nil {
				h = &hit{id: r.EntityID, place: place}
				hits[r.EntityID] = h
			}
			h.times, h.place = h.times+1, min(h.place, place)
		}
	}
	ranked := slices.SortedFunc(maps.Values(hits), func(a, b *hit) int {
		return cmp.Or(cmp.Compare(b.times, a.times), cmp.Compare(a.place, b.place), strings.Compare(a.id, b.id))
	})
	events, _ := store.ReadEvents(repoDir) // none: the measures say not measured
	facts, notes := newEventFacts(events), activeNotes(repoDir)
	var out []AboutCard
	for _, h := range ranked {
		if p, err := precedentIn(repoDir, h.id, facts, notes); err == nil && len(out) < precedentMax {
			out = append(out, AboutCard{ID: p.ID, Line: plainLine(p.Line())})
		}
	}
	return out
}

// Text is the package as `cerne context --about` prints it.
func (p AboutPack) Text() string {
	var b strings.Builder
	b.WriteString("what the base knows about these questions (read one: cerne show <id>)\n")
	for _, q := range p.Questions {
		q.write(&b)
	}
	if len(p.Cards) > 0 {
		b.WriteString("\n## delivered cards like this (read one: cerne show <id>)\n")
		for _, c := range p.Cards {
			b.WriteString(c.Line + "\n")
		}
	}
	return b.String()
}

// write prints one question and its answers.
func (q AboutQuestion) write(b *strings.Builder) {
	b.WriteString("\n## " + q.Question)
	if q.Partial {
		b.WriteString("  (covered only in part)")
	}
	b.WriteString("\n")
	if q.Unanswered {
		b.WriteString("Nothing in force answers this question: the project has not recorded it.\n")
	}
	for _, it := range q.Items {
		b.WriteString(it.line() + "\n")
	}
	if len(q.Items) == 0 && len(q.Elsewhere) > 0 {
		b.WriteString("Listed under another question: " + strings.Join(q.Elsewhere, ", ") + "\n")
	}
}

// line is the item as the package prints it.
func (it AboutItem) line() string {
	s := it.ID + "  " + it.Kind + "  " + it.Title
	if it.Unreviewed {
		s += UnreviewedMark
	}
	if it.Summary != "" {
		s += " — " + it.Summary
	}
	return s
}
