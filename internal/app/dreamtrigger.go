package app

import (
	"fmt"
	"maps"
	"slices"
	"strings"
	"time"

	"github.com/henriquesakata/cerne/internal/domain"
	"github.com/henriquesakata/cerne/internal/lint"
	"github.com/henriquesakata/cerne/internal/store"
)

// dreamKindTrigger is the proposal that changes where a note shows up, by its
// declared triggers and components, and nothing else of it (F-0732).
const dreamKindTrigger = "trigger"

// place checks a "trigger" proposal of note id and fills its lists; the reason
// is "" when it holds. A list the answer did not give, or gave as it is, stays
// nil.
func (c dreamNotesCheck) place(p *store.DreamProposal, r RawDreamNote, id string) string {
	n, err := store.LoadNote(c.repoDir, id)
	if err != nil || !slices.Equal(n.When, c.pass.When[id]) || !slices.Equal(n.Components, c.pass.Components[id]) {
		return DreamDropNoteChanged
	}
	if c.cardsErr != nil {
		return DreamDropCardsUnread // without the answers there is nothing to weigh
	}
	cards, miss := c.cards[id], c.misses[id]
	p.WhenBefore, p.ComponentsBefore = n.When, n.Components
	when, comps := n.When, n.Components
	if r.When != nil {
		to, reason := proposedWhen(n.When, r.When)
		if reason != "" {
			return reason
		}
		if !sameItems(to, when) {
			when = to
			p.NewWhen = &when
		}
	}
	if r.Components != nil {
		norm := domain.NormalizeComponents(r.Components)
		if len(norm) == 0 && len(r.Components) > 0 {
			return DreamDropComponent
		}
		if !sameItems(norm, comps) {
			comps = append([]string{}, norm...)
			p.NewComponents = &comps
		}
	}
	// Without noise, only a condition: for a note that has none, was missed on a
	// card or was learned again (F-0748).
	if cards.Noise == 0 && (p.NewWhen == nil && (r.When != nil || r.Components != nil) || len(domain.WithoutAbout(n.When)) > 0 && len(miss.Missed)+len(miss.Relearned) == 0) {
		return DreamDropNoNoise
	}
	if p.NewWhen == nil && p.NewComponents == nil {
		return DreamDropNothing
	}
	if p.NewWhen != nil {
		// Only what enters: a dead one the note had may live in another repository.
		enters := slices.DeleteFunc(slices.Clone(when), func(t string) bool { return slices.Contains(n.When, t) })
		added := []store.Note{{State: domain.NoteActive, When: enters}}
		if len(lint.DeadTriggerFindings(added, nil, slices.Collect(maps.Keys(c.versioned)))) > 0 {
			return DreamDropDeadTrigger
		}
	}
	if p.NewComponents != nil {
		use, err := ComponentUsage(c.repoDir)
		if err != nil || slices.ContainsFunc(comps, func(x string) bool { return use[x] == nil }) {
			return DreamDropComponent
		}
		// The accept's own rules, on a copy of the note.
		if after := n; setNoteComponents(c.repoDir, &after, comps, false) != nil {
			return DreamDropGlossary // every name is in use: no near-name refusal is left
		}
	}
	if takesHelped(cards.Feedback, c.versioned, n.When, when, n.Components, comps) {
		return DreamDropHelped
	}
	// A condition is proposed with the line the note shows up with, for the one
	// person to accept both.
	if p.NewWhen != nil && len(domain.WithoutAbout(when)) > 0 && n.Gist == "" {
		gist, err := domain.NormalizeGist(r.Gist)
		if err != nil {
			return DreamDropGist
		}
		if RedactSecrets(gist) != gist {
			return DreamDropSecret
		}
		p.Gist = gist
	}
	p.Missed, p.Relearned = miss.Missed, miss.Relearned
	return ""
}

// proposedWhen is the conditions a proposal of raw leaves a note that has:
// those of raw and the about: the note has, the one raw gives left out, since a
// pass never chooses a subject (F-0816). The list is empty, never nil, when it
// clears them: nil says "stays". The reason is "" when it holds.
func proposedWhen(has, raw []string) ([]string, string) {
	norm, err := domain.NormalizeNoteTriggers(raw)
	if err != nil || len(norm) == 0 && len(raw) > 0 { // only [] clears
		return nil, DreamDropTrigger
	}
	to := append([]string{}, domain.WithoutAbout(norm)...)
	if words := domain.AboutWords(has); words != nil {
		if slices.Contains(to, domain.TriggerAlways) || slices.Contains(to, domain.TriggerSubject) {
			return nil, DreamDropAbout
		}
		to = append(to, domain.AboutTrigger(words))
	}
	return to, ""
}

func sameItems(a, b []string) bool {
	return slices.Equal(slices.Sorted(slices.Values(a)), slices.Sorted(slices.Values(b)))
}

// takesHelped reports whether the change takes the note out of a context where
// a card said it helped. An older command's record does not say which command it
// was, so every bash: trigger must stay. The other channels (link, context, prompt,
// search) do not say what brought the note, and hold nothing back.
func takesHelped(feedback []ContextFeedback, files map[string]bool, whenBefore, when, compsBefore, comps []string) bool {
	covers := func(triggers []string, file string) bool {
		return slices.ContainsFunc(triggers, func(t string) bool { return domain.PathTriggerScore(t, file) > 0 })
	}
	lost := func(file string) bool { return covers(whenBefore, file) && !covers(when, file) }
	for _, f := range feedback {
		if f.Helped == 0 {
			continue
		}
		kind, value, _ := strings.Cut(f.Context, ":")
		switch kind {
		case "component":
			// A note only for its subject no longer comes by a component.
			if slices.Contains(when, domain.TriggerSubject) && !slices.Contains(whenBefore, domain.TriggerSubject) {
				return true
			}
			// A name the note no longer has was renamed or retagged since, and
			// nothing says which component it is now: none may leave.
			removes := slices.ContainsFunc(compsBefore, func(x string) bool { return !slices.Contains(comps, x) })
			if removes && !slices.Contains(comps, value) {
				return true
			}
		case DeliveryBash:
			if slices.ContainsFunc(whenBefore, func(t string) bool { return strings.HasPrefix(t, "bash:") && !slices.Contains(when, t) }) {
				return true
			}
		case "path", DeliveryEdit: // a file, or the glob that showed it
			// A glob the triggers covered needs one that covers the glob itself:
			// today's files are not all it will ever show the note for.
			if lost(value) {
				return true
			}
			for file := range files {
				if domain.MatchGlob(value, file) && lost(file) {
					return true
				}
			}
		}
	}
	return false
}

// samePlaceChange reports whether two proposals give the same new lists; true
// for the kinds that give none.
func samePlaceChange(a, b store.DreamProposal) bool {
	same := func(x, y *[]string) bool {
		return (x == nil) == (y == nil) && (x == nil || sameItems(*x, *y))
	}
	return same(a.NewWhen, b.NewWhen) && same(a.NewComponents, b.NewComponents)
}

// dreamPlaceChange is the new lists of a "trigger" proposal in words, "" for
// another kind: the request tells them, so a different change stays open.
func dreamPlaceChange(p store.DreamProposal) string {
	var out []string
	if p.NewWhen != nil {
		out = append(out, "triggers: "+orNone(strings.Join(*p.NewWhen, ", ")))
	}
	if p.NewComponents != nil {
		out = append(out, "components: "+orNone(strings.Join(*p.NewComponents, ", ")))
	}
	if len(out) == 0 {
		return ""
	}
	return " (" + strings.ReplaceAll(strings.Join(out, "; "), "(none)", "none") + ")"
}

// moveTakesHelped is takesHelped against the answers of now: a card may have
// said the note helped after the ingest. Unread answers say nothing here;
// moveNote refuses them.
func moveTakesHelped(repoDir, projDir string, p store.DreamProposal) bool {
	cards, err := noteCardCounts(repoDir)
	if err != nil {
		return false
	}
	when, comps := p.WhenBefore, p.ComponentsBefore
	var files map[string]bool // read only for a move of triggers
	if p.NewWhen != nil {
		when = *p.NewWhen
		files, _ = versionedFiles(projDir) // no git: the glob itself is still checked
	}
	if p.NewComponents != nil {
		comps = *p.NewComponents
	}
	return takesHelped(cards[p.Target].Feedback, files, p.WhenBefore, when, p.ComponentsBefore, comps)
}

// moveNote changes the triggers and components of an accepted "trigger"
// proposal in one commit, as 'note when' and 'note retag' would. check runs
// inside the backend lock.
func moveNote(repoDir, projDir string, p store.DreamProposal, check func() error) error {
	return mutateAndSnapshot(repoDir, projDir, true, func() (string, error) {
		if err := check(); err != nil {
			return "", err
		}
		if p.NewWhen == nil && p.NewComponents == nil {
			return "", fmt.Errorf("%w: proposal %s carries no new list, as after an older cerne rewrote the queue; nothing was changed — reject it with 'cerne dream reject %s'", ErrDreamStale, DreamLabel(p), DreamLabel(p))
		}
		if _, err := noteCardCounts(repoDir); err != nil {
			return "", fmt.Errorf("reading the cards' answers: %w", err)
		}
		n, err := store.LoadNote(repoDir, p.Target)
		if err != nil {
			return "", err
		}
		var events []domain.Event
		if p.NewComponents != nil {
			before := n.Components
			if err := setNoteComponents(repoDir, &n, *p.NewComponents, false); err != nil {
				return "", err
			}
			events = append(events, noteRetaggedEvent(n, before))
		}
		if p.NewWhen != nil {
			if n.When, err = domain.NormalizeNoteTriggers(*p.NewWhen); err != nil {
				return "", err
			}
			events = append(events, noteWhenEvent(n))
		}
		if p.Gist != "" && n.Gist == "" {
			n.Gist = p.Gist
			events = append(events, domain.NewEvent(n.ID, "note.gist", map[string]string{"gist": n.Gist}, EventActor()))
		}
		n.UpdatedAt = time.Now().UTC()
		if err := store.SaveNote(repoDir, n); err != nil {
			return "", err
		}
		for _, ev := range events {
			if err := store.AppendEvent(repoDir, ev); err != nil {
				return "", err
			}
		}
		return "cerne: move " + p.Target, nil
	})
}
