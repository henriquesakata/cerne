package app

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/henriquesakata/cerne/internal/cost"
	"github.com/henriquesakata/cerne/internal/domain"
	"github.com/henriquesakata/cerne/internal/lint"
	"github.com/henriquesakata/cerne/internal/project"
	"github.com/henriquesakata/cerne/internal/store"
)

// noteMiss is the evidence, besides noise, that a note's condition is wrong or
// absent (F-0748): the cards that needed it and did not get it, and the ones
// that learned again what it says.
type noteMiss struct{ Missed, Relearned []string }

// missSign is one card that missed a note or learned it again, and when that
// was known: the card's answer, its first delivery or the triage of its
// learnings. A zero at is a card delivered before the log.
type missSign struct {
	note, card string
	at         time.Time
	relearned  bool
}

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
	cited, err := citedMissSigns(repoDir, cacheDir, events)
	if err != nil {
		return nil, err
	}
	return groupMisses(append(eventMissSigns(events), cited...)), nil
}

// eventMissSigns is the misses the events alone say.
func eventMissSigns(events []domain.Event) []missSign {
	var out []missSign
	for card, a := range cardAnswers(events) {
		for _, note := range a.helped {
			if c := a.contexts[note]; len(c) > 0 && !slices.ContainsFunc(c, func(x string) bool { return x != contextSearch }) {
				out = append(out, missSign{note: note, card: card, at: a.at})
			}
		}
	}
	for _, ev := range events {
		if ev.Type != eventLearningsTriaged {
			continue
		}
		for _, note := range canonicalList(ev.Payload["covered_by"]) {
			out = append(out, missSign{note: note, card: ev.EntityID, at: ev.At, relearned: true})
		}
	}
	return out
}

// citedMissSigns is the misses only the documents of the delivered cards say:
// it opens them all, about a second on a large project.
func citedMissSigns(repoDir, cacheDir string, events []domain.Event) ([]missSign, error) {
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
	var out []missSign
	log, answers := readNoteLog(cacheDir), cardAnswers(events)
	_, delivered := completions(events)
	for _, f := range deliveredCards(features) {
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
				out = append(out, missSign{note: note, card: f.ID, at: delivered[f.ID]})
			}
		}
	}
	return out, nil
}

// groupMisses is the cards of signs per note, each once and in order.
func groupMisses(signs []missSign) map[string]noteMiss {
	out := map[string]noteMiss{}
	for _, s := range signs {
		m := out[s.note]
		if s.relearned {
			m.Relearned = append(m.Relearned, s.card)
		} else {
			m.Missed = append(m.Missed, s.card)
		}
		out[s.note] = m
	}
	for note, m := range out {
		slices.Sort(m.Missed)
		slices.Sort(m.Relearned)
		out[note] = noteMiss{slices.Compact(m.Missed), slices.Compact(m.Relearned)}
	}
	return out
}

// deliveredCards are the features that reached implemented or done, epics out.
func deliveredCards(features []store.Feature) []store.Feature {
	var out []store.Feature
	for _, f := range features {
		if (f.State == domain.StateImplemented || f.State == domain.StateDone) && !lint.IsEpic(f.ID, features) {
			out = append(out, f)
		}
	}
	return out
}

// PastCardActions reads, once for every proposal of an ingestion, what the delivered
// cards ran and edited. The paths come relative to the repository. No cards
// when they were not read: the count is unknown, not zero.
func PastCardActions(repoDir, projDir string) (cards []string, acts map[string]cost.Actions) {
	features, err := store.LoadAllFeatures(repoDir)
	if err != nil {
		return nil, nil
	}
	for _, f := range deliveredCards(features) {
		cards = append(cards, f.ID)
	}
	if acts, err = cost.CardActions(cacheOf(repoDir), repoDir, cost.ClaudeRoots(), cards); err != nil {
		return nil, nil
	}
	// git names the checkout by its real path, a session may use the other.
	roots := []string{project.MainCheckout(projDir), projDir}
	for card, a := range acts {
		for i, e := range a.Edits {
			a.Edits[i].Path = repoRel(roots, e)
		}
		acts[card] = a
	}
	return cards, acts
}

// repoRel is the path of e from the root of its checkout: the main one, a
// worktree under it, or else the folder of the session. "" when outside.
// ponytail: a sibling worktree edited from a subfolder keeps the subfolder's
// view; ask git for the root if it matters.
func repoRel(roots []string, e cost.Edit) string {
	p := filepath.ToSlash(e.Path)
	for _, root := range roots {
		if rest, ok := strings.CutPrefix(p, filepath.ToSlash(root)+"/.claude/worktrees/"); ok {
			_, rel, _ := strings.Cut(rest, "/")
			return rel
		}
	}
	for _, root := range append(roots, e.Cwd) {
		if rel, ok := strings.CutPrefix(p, filepath.ToSlash(root)+"/"); ok && root != "" {
			return rel
		}
	}
	return ""
}

// firedIn counts where when would have fired for note; nil when nothing was
// read and for a condition no command nor file calls (always, subject). With an
// about:, a card counts only when it, or what matched, deals with the subject
// (F-0820), as the delivery does (F-0816).
func firedIn(repoDir, note string, when, cards []string, acts map[string]cost.Actions, text subjectReader) *store.DreamFired {
	words := domain.AboutWords(when)
	when = domain.WithoutAbout(when) // it restricts and fires nothing (F-0816)
	if len(cards) == 0 || len(when) == 0 || slices.Contains(when, domain.TriggerAlways) || slices.Contains(when, domain.TriggerSubject) {
		return nil
	}
	var f store.DreamFired
	for _, card := range cards {
		a, ok := acts[card]
		if !ok {
			f.NoRecord++
			continue
		}
		f.Cards++
		if hit := matchedBy(when, a); len(hit) > 0 && (words == nil || dealsWith(words, hit...) || cardDeals(repoDir, card, note, words, text)) {
			f.Matched++
		}
	}
	return &f
}

// subjectReader is what says what a card deals with.
type subjectReader func(card string) (string, error)

// subjectTexts is subjectText, each card read once however many proposals ask.
func subjectTexts(repoDir string) subjectReader {
	type read struct {
		text string
		err  error
	}
	seen := map[string]read{}
	return func(card string) (string, error) {
		r, ok := seen[card]
		if !ok {
			r.text, r.err = subjectText(repoDir, card)
			seen[card] = r
		}
		return r.text, r.err
	}
}

// matchedBy is the commands and files of a that one of when calls for.
func matchedBy(when []string, a cost.Actions) (out []string) {
	for _, c := range a.Commands {
		if slices.ContainsFunc(when, func(t string) bool { return domain.CommandTriggerWords(t, c) > 0 }) {
			out = append(out, c)
		}
	}
	for _, e := range a.Edits {
		if slices.ContainsFunc(when, func(t string) bool { return domain.PathTriggerScore(t, e.Path) > 0 }) {
			out = append(out, e.Path)
		}
	}
	return out
}

// cardDeals reports whether card deals with words or links note. One that
// cannot be read holds nothing back (N-0021).
func cardDeals(repoDir, card, note string, words []string, text subjectReader) bool {
	said, err := text(card)
	if err != nil || dealsWith(words, said) {
		return true
	}
	held := map[string][]string{note: words}
	return dropLinked(repoDir, card, held) != nil || len(held) == 0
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

// DreamMissLines is the evidence of p, one line each.
func DreamMissLines(p store.DreamProposal) []string { return missLines(p.Missed, p.Relearned) }

// cacheOf is the project cache that holds the backend clone repoDir.
func cacheOf(repoDir string) string { return filepath.Dir(repoDir) }
