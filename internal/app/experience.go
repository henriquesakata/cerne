package app

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"slices"
	"strings"
	"time"

	"github.com/henriquesakata/cerne/internal/domain"
	"github.com/henriquesakata/cerne/internal/gitback"
	"github.com/henriquesakata/cerne/internal/index"
	"github.com/henriquesakata/cerne/internal/lint"
	"github.com/henriquesakata/cerne/internal/restmpl"
	"github.com/henriquesakata/cerne/internal/store"
)

// ExperienceText is the experience document of a delivered card: everything its
// Precedent holds, texts whole, then the learnings of its result (F-0720); ""
// when nothing was measured (F-0697). It is the text the search index holds,
// never stored in the backend.
func ExperienceText(p Precedent, learnings string) string {
	if p.Rework == nil && p.Critic == nil && p.Rounds == nil && p.CerneFailures == nil && len(p.Notes) == 0 {
		return ""
	}
	if learnings == "" {
		return p.render(0)
	}
	return p.render(0) + "  learnings:\n    " + strings.ReplaceAll(learnings, "\n", "\n    ") + "\n"
}

// learningsOf is the learnings section of the card's result, "" when it has
// none or cannot be read.
func learningsOf(repoDir, id string) string {
	raw, _ := os.ReadFile(FeatureDocPath(repoDir, id, "result.md"))
	return restmpl.LearningsText(string(raw))
}

func init() {
	index.DeliveredCard = func(repoDir string) func(store.Feature) index.Card {
		events, err := store.ReadEvents(repoDir)
		if err != nil { // fail open: no events, no experiences
			return func(store.Feature) index.Card { return index.Card{} }
		}
		facts, notes, answers := newEventFacts(events), activeNotes(repoDir), cardAnswers(events)
		return func(f store.Feature) index.Card {
			docs := realDocs(repoDir, f.ID)
			card := cardTraits(facts, f.ID, docs)
			card.Words, card.Served = similarWords(f.Title, docs["spec"]), servedNotes(docs, answers[f.ID])
			p, err := precedentIn(repoDir, f.ID, facts, notes)
			if err != nil { // a card that cannot be read has no experience
				return card
			}
			card.Experience = ExperienceText(p, learningsOf(repoDir, f.ID))
			p.Notes = nil // the reader adds the ones of its moment
			card.Precedent, _ = json.Marshal(p)
			return card
		}
	}
}

// changedBlobs reads what updateIndex compares, through one git process
// (F-0805): the event logs at both commits, and the features and notes as old
// had them.
func changedBlobs(repoDir, old, head string, changed []string) (map[string][]byte, error) {
	var specs []string
	for _, p := range changed {
		switch {
		case isEventLog(p):
			specs = append(specs, old+":"+p, head+":"+p)
		case entityID(p, "features") != "", entityID(p, "notes") != "":
			specs = append(specs, old+":"+p)
		}
	}
	data, err := gitback.ReadBlobs(repoDir, specs)
	if err != nil {
		return nil, err
	}
	blobs := make(map[string][]byte, len(specs))
	for i, spec := range specs {
		blobs[spec] = data[i]
	}
	return blobs, nil
}

func isEventLog(p string) bool {
	return strings.HasPrefix(p, "events/") && strings.HasSuffix(p, ".ndjson")
}

// entityID is the id of the entity file p of the kind, "" when p is not one.
func entityID(p, kind string) string {
	rest, ok := strings.CutPrefix(p, "entities/"+kind+"/")
	if id, isJSON := strings.CutSuffix(rest, ".json"); ok && isJSON {
		return id
	}
	return ""
}

// eventEntityIDs are the entities of the events appended to the log between
// the commits old and head: the log is append-only NDJSON, so an event a card's
// experience is made of (a critic pass) changes no file of the card (F-0697).
// rewritten says a line of old is gone from head: someone repaired or edited
// the log, and what was computed from it may be wrong for any card (F-0800).
// Fail open: an unreadable file contributes nothing and the index keeps what
// the paths named.
func eventEntityIDs(blobs map[string][]byte, old, head string, changed []string) (ids []string, rewritten bool) {
	for _, p := range changed {
		if !isEventLog(p) {
			continue
		}
		before, after := blobs[old+":"+p], blobs[head+":"+p]
		if after == nil {
			continue
		}
		seen := map[string]bool{}
		for _, l := range strings.Split(string(before), "\n") {
			if l = strings.TrimSpace(l); l != "" {
				seen[l] = true
			}
		}
		for _, l := range strings.Split(string(after), "\n") {
			if l = strings.TrimSpace(l); l == "" || seen[l] {
				delete(seen, l)
				continue
			}
			if ev, err := domain.UnmarshalNDJSON([]byte(l)); err == nil && domain.IsFeatureID(ev.EntityID) {
				ids = append(ids, ev.EntityID)
			}
		}
		rewritten = rewritten || len(seen) > 0
	}
	return ids, rewritten
}

// ExperienceItem is one delivered card in the Experiências screen: the numbers
// of its experience, nil where the backend measured nothing (F-0697).
type ExperienceItem struct {
	ID           string    `json:"id"`
	Title        string    `json:"title"`
	Level        string    `json:"level,omitempty"`
	State        string    `json:"state"`
	Components   []string  `json:"components"`
	CompletedAt  time.Time `json:"completed_at"`
	Rework       *int      `json:"rework"`
	CriticMajors *int      `json:"critic_majors"`
	RoundsLost   *int      `json:"rounds_lost"`
	LastLoss     string    `json:"last_loss,omitempty"` // the judge's sentence of the last lost round
}

// ExperiencesReport is the list the screen shows: the newest `Items` of `Total`.
type ExperiencesReport struct {
	Items []ExperienceItem `json:"items"`
	Total int              `json:"total"`
	// Lessons is the lessons page of the component asked for (F-0752).
	Lessons *LessonsPage `json:"lessons,omitempty"`
}

// Experiences lists the cards with an experience document in the index at
// dbPath, newest delivery first, those matching q (searched in the experiences
// only) and the component when given; only the first limit are read in full.
func Experiences(repoDir, dbPath, q, component string, limit int) (ExperiencesReport, error) {
	ids, err := index.ExperienceIDs(dbPath, q)
	if err != nil {
		return ExperiencesReport{}, err
	}
	events, err := store.ReadEvents(repoDir)
	if err != nil {
		return ExperiencesReport{}, err
	}
	facts := newEventFacts(events)
	type dated struct {
		f  store.Feature
		at time.Time
	}
	var cards []dated
	for _, id := range ids {
		f, err := store.LoadFeature(repoDir, id)
		if err != nil || component != "" && !slices.Contains(f.Components, component) {
			continue
		}
		at := facts.completed[id]
		if at.IsZero() {
			at = f.UpdatedAt
		}
		cards = append(cards, dated{f, at})
	}
	slices.SortFunc(cards, func(a, b dated) int {
		if c := b.at.Compare(a.at); c != 0 {
			return c
		}
		return strings.Compare(b.f.ID, a.f.ID)
	})
	rep := ExperiencesReport{Items: []ExperienceItem{}, Total: len(cards)}
	if page, ok := LessonsPageOf(repoDir, component); ok {
		rep.Lessons = &page
	}
	notes := activeNotes(repoDir)
	for _, c := range cards[:min(len(cards), limit)] {
		if p, err := precedentIn(repoDir, c.f.ID, facts, notes); err == nil {
			rep.Items = append(rep.Items, experienceItem(p, c.f, c.at))
		}
	}
	return rep, nil
}

func experienceItem(p Precedent, f store.Feature, at time.Time) ExperienceItem {
	it := ExperienceItem{ID: p.ID, Title: p.Title, Level: p.Level, State: p.State, Components: cmpOrEmpty(f.Components), CompletedAt: at}
	if p.Rework != nil {
		it.Rework = &p.Rework.Total
	}
	if p.Critic != nil {
		it.CriticMajors = &p.Critic.Majors
	}
	if p.Rounds != nil {
		lost := 0
		for _, r := range p.Rounds {
			if r.Outcome == "loss" {
				lost++
				it.LastLoss = r.Judge
			}
		}
		it.RoundsLost = &lost
	}
	return it
}

func cmpOrEmpty(l []string) []string {
	if l == nil {
		return []string{}
	}
	return l
}

// ExperienceDetail is one card's experience whole: its item and the document
// the index holds.
type ExperienceDetail struct {
	ExperienceItem
	Text string `json:"text"`
}

// ExperienceOf is the whole experience of the delivered card id, ErrNoExperience
// when it has none (not delivered, an epic, or nothing measured).
func ExperienceOf(repoDir, id string) (ExperienceDetail, error) {
	f, err := store.LoadFeature(repoDir, id)
	if err != nil {
		return ExperienceDetail{}, err
	}
	all, err := store.LoadAllFeatures(repoDir)
	if err != nil {
		return ExperienceDetail{}, err
	}
	p, err := PrecedentOf(repoDir, id)
	if err != nil || lint.IsEpic(id, all) || f.State != domain.StateImplemented && f.State != domain.StateDone || ExperienceText(p, "") == "" {
		return ExperienceDetail{}, fmt.Errorf("%w: %s", ErrNoExperience, id)
	}
	events, _ := store.ReadEvents(repoDir)
	at := newEventFacts(events).completed[id]
	if at.IsZero() {
		at = f.UpdatedAt
	}
	return ExperienceDetail{experienceItem(p, f, at), ExperienceText(p, learningsOf(repoDir, id))}, nil
}

// ErrNoExperience is returned for a card with no experience document.
var ErrNoExperience = errors.New("no experience")

// parentIDs are the parents, before and after, of the features whose entity
// file changed: a card gains or loses its epic role when a child is created,
// reparented or removed, and only the child's file changes (F-0697). Fail open.
func parentIDs(repoDir string, blobs map[string][]byte, old string, changed []string) []string {
	var ids []string
	for _, p := range changed {
		id := entityID(p, "features")
		if id == "" {
			continue
		}
		if f, err := store.LoadFeature(repoDir, id); err == nil && f.Parent != "" {
			ids = append(ids, f.Parent)
		}
		var before struct {
			Parent string `json:"parent"`
		}
		if json.Unmarshal(blobs[old+":"+p], &before) == nil && before.Parent != "" {
			ids = append(ids, before.Parent)
		}
	}
	return ids
}

// informedIDs are the cards the changed notes inform, before and after: a
// delivered card's experience holds the titles of those notes, and only the
// note's file changes (F-0805). Fail open.
func informedIDs(repoDir string, blobs map[string][]byte, old string, changed []string) []string {
	var ids []string
	for _, p := range changed {
		id := entityID(p, "notes")
		if id == "" {
			continue
		}
		if n, err := store.LoadNote(repoDir, id); err == nil {
			ids = append(ids, n.Informs...)
		}
		var before struct {
			Informs []string `json:"informs"`
		}
		if json.Unmarshal(blobs[old+":"+p], &before) == nil {
			ids = append(ids, before.Informs...)
		}
	}
	return ids
}
