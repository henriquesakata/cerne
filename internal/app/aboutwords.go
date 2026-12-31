package app

import (
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
	"time"

	"github.com/henriquesakata/cerne/internal/domain"
	"github.com/henriquesakata/cerne/internal/gitback"
	"github.com/henriquesakata/cerne/internal/store"
)

// Who writes an about: condition (F-0816): the answer about a card's notes,
// and the person, for every note of a subject.

var (
	// ErrAboutCommon is a subject word that too many delivered cards use.
	ErrAboutCommon = errors.New("common subject word")
	// ErrAboutOnCard is a subject word the answering card itself has.
	ErrAboutOnCard = errors.New("subject word on the card")
	// ErrAboutNote is a note that takes no about: from this command.
	ErrAboutNote = errors.New("the note takes no about")
)

const (
	// aboutCommonPercent of the delivered cards is the most a subject word may
	// be in, told only once aboutCommonCards of them exist.
	aboutCommonPercent = 15
	aboutCommonCards   = 20
)

// checkCommonSubject refuses a word in the title or spec of too many delivered
// cards: it would hide the note from few of them.
func checkCommonSubject(repoDir string, words []string) error {
	features, err := store.LoadAllFeatures(repoDir)
	if err != nil {
		return err
	}
	cards := deliveredCards(features)
	if len(cards) < aboutCommonCards {
		return nil
	}
	texts := make([]string, len(cards))
	for i, c := range cards {
		spec, _ := docsText(repoDir, c.ID, "spec") // an unread spec has no word
		texts[i] = c.Title + "\n" + spec
	}
	var refusals []error
	for _, w := range words {
		n := 0
		for _, t := range texts {
			if dealsWith([]string{w}, t) {
				n++
			}
		}
		if n*100 > len(cards)*aboutCommonPercent {
			refusals = append(refusals, fmt.Errorf("%w: %q is in %d of the %d delivered cards, more than %d%%", ErrAboutCommon, w, n, len(cards), aboutCommonPercent))
		}
	}
	return errors.Join(refusals...)
}

// checkNewSubject refuses an agent the common words an about: condition gains.
func checkNewSubject(repoDir string, before, after []string) error {
	had := domain.AboutWords(before)
	gained := slices.DeleteFunc(slices.Clone(domain.AboutWords(after)), func(w string) bool { return slices.Contains(had, w) })
	if len(gained) == 0 || !AgentEnv() {
		return nil
	}
	return checkCommonSubject(repoDir, gained)
}

// RecordNoteFeedbackAbout is RecordNoteFeedback that also puts the subject
// words of about on notes it calls noise, in the same commit (F-0816). The
// notes it changed come back. The change carries the instant of the answer, so
// that noise does not count to reject the note.
func RecordNoteFeedbackAbout(repoDir, projDir, cacheDir, id string, helped, noise []string, about map[string][]string, now time.Time) (nHelped, nNoise int, changed []string, err error) {
	id = domain.CanonicalID(id)
	helped, noise = canonicalNotes(helped), canonicalNotes(noise)
	err = MutateAndSnapshot(repoDir, projDir, func() (string, error) {
		changed = nil
		cited, citeErr := citedContexts(repoDir, cacheDir, id, helped, noise)
		notes, aboutErr := subjectChanges(repoDir, id, noise, about)
		if err := errors.Join(citeErr, aboutErr); err != nil {
			return "", err
		}
		ev, err := feedbackEvent(id, helped, noise, cited, EventActor(), now)
		if err != nil {
			return "", err
		}
		if err := store.AppendEvent(repoDir, ev); err != nil {
			return "", err
		}
		for _, n := range notes {
			if err := saveNoteWhen(repoDir, n, ev.At, ""); err != nil {
				return "", err
			}
			changed = append(changed, n.ID)
		}
		return "cerne: note feedback on " + id, nil
	})
	return len(helped), len(noise), changed, err
}

// saveNoteWhen writes the new conditions of n at the instant at, with the
// person's words for them when there are.
func saveNoteWhen(repoDir string, n store.Note, at time.Time, onBehalf string) error {
	n.UpdatedAt = at
	if err := store.SaveNote(repoDir, n); err != nil {
		return err
	}
	ev := noteWhenEvent(n)
	ev.At = at
	if onBehalf != "" {
		ev.Payload["on_behalf"] = onBehalf
	}
	return store.AppendEvent(repoDir, ev)
}

// subjectChanges are the notes about puts words on for an answer of card, with
// their new conditions; a note that has them all is left out. Every refusal is
// reported, and any one leaves no note to write.
func subjectChanges(repoDir, card string, noise []string, about map[string][]string) ([]store.Note, error) {
	var out []store.Note
	var refusals []error
	for _, key := range slices.Sorted(maps.Keys(about)) {
		id := domain.CanonicalID(key)
		if !slices.Contains(noise, id) || !strings.HasPrefix(id, "N-") {
			refusals = append(refusals, fmt.Errorf("%w: %s — it takes a note of this project that is in --noise", ErrAboutNote, key))
			continue
		}
		n, changed, err := subjectChange(repoDir, card, id, about[key])
		if err != nil {
			refusals = append(refusals, err)
		} else if changed {
			out = append(out, n)
		}
	}
	return out, errors.Join(refusals...)
}

// subjectChange is note id with words added to its about: condition.
func subjectChange(repoDir, card, id string, words []string) (store.Note, bool, error) {
	n, err := store.LoadNote(repoDir, id)
	if err != nil {
		return n, false, fmt.Errorf("note %s: %w", id, err)
	}
	if n.State != domain.NoteActive || slices.Contains(n.When, domain.TriggerAlways) || slices.Contains(n.When, domain.TriggerSubject) ||
		slices.Contains(n.Components, domain.GlossaryComponent) {
		return n, false, fmt.Errorf("%w: %s is superseded, holds always or only for its subject, or is a glossary term", ErrAboutNote, id)
	}
	given, err := domain.NormalizeNoteTriggers([]string{domain.AboutTrigger(words)})
	if err != nil {
		return n, false, err
	}
	had := domain.AboutWords(n.When)
	words = slices.DeleteFunc(domain.AboutWords(given), func(w string) bool { return slices.Contains(had, w) })
	if len(words) == 0 {
		return n, false, nil
	}
	text, err := subjectText(repoDir, card)
	if err != nil {
		return n, false, err
	}
	for _, w := range words {
		if dealsWith([]string{w}, text) {
			return n, false, fmt.Errorf("%w: %q is in %s, so the note would still show in it", ErrAboutOnCard, w, card)
		}
	}
	if err := checkCommonSubject(repoDir, words); err != nil {
		return n, false, err
	}
	when, err := withSubject(n.When, words)
	n.When = when
	return n, true, err
}

// withSubject is when with words added to its about: condition.
func withSubject(when, words []string) ([]string, error) {
	all := append(slices.Clone(domain.AboutWords(when)), words...)
	return domain.NormalizeNoteTriggers(append(domain.WithoutAbout(when), domain.AboutTrigger(all)))
}

// SubjectNote is a note that speaks of a subject and has no about: yet, with
// the cards it helped and was noise in. Out says why it takes none, "" when it
// does.
type SubjectNote struct {
	ID, Title     string
	Helped, Noise int
	Out           string
}

// NotesOfSubject are the active notes with one of words in their title, gist or
// components and no about: condition: the ones that take it, and apart the ones
// that do not, each with why. It writes nothing.
func NotesOfSubject(repoDir string, words []string) (take, left []SubjectNote, err error) {
	notes, err := store.LoadAllNotes(repoDir)
	if err != nil {
		return nil, nil, err
	}
	cards, err := noteCardCounts(repoDir)
	if err != nil {
		return nil, nil, err
	}
	for _, n := range notes {
		if n.State != domain.NoteActive || domain.AboutWords(n.When) != nil ||
			!dealsWith(words, n.Title, n.Gist, strings.Join(n.Components, " ")) {
			continue
		}
		c := cards[n.ID]
		s := SubjectNote{ID: n.ID, Title: n.Title, Helped: c.Helped, Noise: c.Noise, Out: keptFromSubject(repoDir, n, words, c.HelpedCards)}
		if s.Out == "" {
			take = append(take, s)
		} else {
			left = append(left, s)
		}
	}
	return take, left, nil
}

// keptFromSubject says why note n takes no about: of words, "" when it does. A
// card it helped that cannot be read counts as off the subject.
func keptFromSubject(repoDir string, n store.Note, words, helped []string) string {
	switch {
	case slices.Contains(n.When, domain.TriggerAlways):
		return "holds in every card"
	case slices.Contains(n.When, domain.TriggerSubject):
		return "is only for who looks for its subject"
	case slices.Contains(n.Components, domain.GlossaryComponent):
		return "is a glossary term"
	}
	for _, card := range helped {
		if text, err := subjectText(repoDir, card); err != nil || !dealsWith(words, text) {
			return "helped " + card + ", which does not deal with the subject"
		}
	}
	return ""
}

// ApplySubject puts about: words on every note NotesOfSubject lists now, less
// except, in one commit, and returns them. It is the person's act: an agent
// passes onBehalf, the person's words, which each note's event keeps.
func ApplySubject(repoDir, projDir string, words, except []string, onBehalf string) ([]string, error) {
	onBehalf = strings.TrimSpace(onBehalf)
	if onBehalf == "" && AgentEnv() {
		return nil, fmt.Errorf("%w: putting about: on every note of a subject is the person's call — ask them, and pass their words with --on-behalf", ErrHumanGate)
	}
	except = canonicalNotes(except)
	var changed []string
	err := MutateAndSnapshot(repoDir, projDir, func() (string, error) {
		changed = nil
		take, _, err := NotesOfSubject(repoDir, words)
		if err != nil {
			return "", err
		}
		at := time.Now().UTC()
		for _, s := range take {
			if slices.Contains(except, s.ID) {
				continue
			}
			n, err := store.LoadNote(repoDir, s.ID)
			if err != nil {
				return "", err
			}
			if n.When, err = withSubject(n.When, words); err != nil {
				return "", err
			}
			if err := saveNoteWhen(repoDir, n, at, onBehalf); err != nil {
				return "", err
			}
			changed = append(changed, n.ID)
		}
		return "cerne: about " + strings.Join(words, ","), nil
	})
	if errors.Is(err, gitback.ErrNothingToCommit) { // no note to change
		err = nil
	}
	return changed, err
}
