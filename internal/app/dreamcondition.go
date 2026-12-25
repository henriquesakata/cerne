package app

import (
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/henriquesakata/cerne/internal/cost"
	"github.com/henriquesakata/cerne/internal/domain"
	"github.com/henriquesakata/cerne/internal/lint"
	"github.com/henriquesakata/cerne/internal/store"
)

// noteMiss is the evidence, besides noise, that a note's condition is wrong or
// absent (F-0748): the cards that needed it and did not get it, and the ones
// that learned again what it says.
type noteMiss struct{ Missed, Relearned []string }

// noteMisses is the noteMiss of every note that has one. A card missed a note
// when its answer says the note helped and only a search brought it, or when
// its delivered result cites the note, in force when the card started, its
// spec and plan do not, and nothing records that it arrived. cacheDir holds
// this machine's delivery log: a card worked elsewhere has no record here.
func noteMisses(repoDir, cacheDir string) (map[string]noteMiss, error) {
	events, err := store.ReadEvents(repoDir)
	if err != nil {
		return nil, err
	}
	out := map[string]noteMiss{}
	miss := func(note, card string) {
		m := out[note]
		m.Missed = append(m.Missed, card)
		out[note] = m
	}
	answers := cardAnswers(events)
	for card, a := range answers {
		for _, note := range a.helped {
			if c := a.contexts[note]; len(c) > 0 && !slices.ContainsFunc(c, func(x string) bool { return x != "search" }) {
				miss(note, card)
			}
		}
	}
	for _, ev := range events {
		if ev.Type != eventLearningsTriaged {
			continue
		}
		for _, note := range canonicalList(ev.Payload["covered_by"]) {
			m := out[note]
			m.Relearned = append(m.Relearned, ev.EntityID)
			out[note] = m
		}
	}
	notes, err := store.LoadAllNotes(repoDir)
	if err != nil {
		return nil, err
	}
	var ids []string
	for _, n := range notes {
		if n.State == domain.NoteActive {
			ids = append(ids, n.ID)
		}
	}
	features, err := store.LoadAllFeatures(repoDir)
	if err != nil {
		return nil, err
	}
	binder, err := cost.NewBinder(cacheDir, repoDir)
	if err != nil {
		return nil, err
	}
	log := readNoteLog(cacheDir)
	for _, f := range features {
		if f.State != domain.StateImplemented && f.State != domain.StateDone || lint.IsEpic(f.ID, features) {
			continue
		}
		doc := func(name string) []byte {
			raw, _ := os.ReadFile(FeatureDocPath(repoDir, f.ID, name)) // none yet cites nothing
			return raw
		}
		cited := citedIDs(doc("result.md"), ids)
		if len(cited) == 0 {
			continue
		}
		planned := citedIDs(slices.Concat(doc("spec.md"), []byte("\n"), doc("plan.md")), ids)
		// ponytail: the whole delivery log per card with a candidate.
		shown := shownTo(binder, log, f.ID, binder.Sessions(f.ID))
		for _, note := range cited {
			_, answered := answers[f.ID].contexts[note]
			if !answered && shown[note] == nil && !slices.Contains(planned, note) && checkCoveredBy(repoDir, f.ID, note, events) == nil {
				miss(note, f.ID)
			}
		}
	}
	for note, m := range out {
		slices.Sort(m.Missed)
		slices.Sort(m.Relearned)
		out[note] = noteMiss{slices.Compact(m.Missed), slices.Compact(m.Relearned)}
	}
	return out, nil
}

// missLines is m as the review request and 'cerne dream pending' write it.
func missLines(missed, relearned []string) []string {
	var out []string
	if len(missed) > 0 {
		out = append(out, "Missed on: "+strings.Join(missed, ", ")+" (it was needed and did not arrive)")
	}
	if len(relearned) > 0 {
		out = append(out, "Learned again by: "+strings.Join(relearned, ", "))
	}
	return out
}

// cacheOf is the project cache that holds the backend clone repoDir.
func cacheOf(repoDir string) string { return filepath.Dir(repoDir) }
