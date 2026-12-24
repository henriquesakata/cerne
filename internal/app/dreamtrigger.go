package app

import (
	"maps"
	"slices"
	"strings"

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
	cards := c.cards[id]
	if cards.Noise == 0 {
		return DreamDropNoNoise
	}
	p.WhenBefore, p.ComponentsBefore = n.When, n.Components
	when, comps := n.When, n.Components
	if r.When != nil {
		norm, err := domain.NormalizeTriggers(r.When)
		if err != nil {
			return DreamDropTrigger
		}
		if !sameItems(norm, when) {
			when = append([]string{}, norm...) // empty, never nil: nil says "stays"
			p.NewWhen = &when
		}
	}
	if r.Components != nil {
		if norm := domain.NormalizeComponents(r.Components); !sameItems(norm, comps) {
			comps = append([]string{}, norm...)
			p.NewComponents = &comps
		}
	}
	if p.NewWhen == nil && p.NewComponents == nil {
		return DreamDropNothing
	}
	if p.NewWhen != nil {
		added := []store.Note{{State: domain.NoteActive, When: when}}
		if len(lint.DeadTriggerFindings(added, nil, slices.Collect(maps.Keys(c.versioned)))) > 0 {
			return DreamDropDeadTrigger
		}
	}
	if p.NewComponents != nil {
		use, err := ComponentUsage(c.repoDir)
		if err != nil || slices.ContainsFunc(comps, func(x string) bool { return use[x] == nil }) {
			return DreamDropComponent
		}
	}
	if takesHelped(cards.Feedback, c.versioned, n.When, when, n.Components, comps) {
		return DreamDropHelped
	}
	return ""
}

func sameItems(a, b []string) bool {
	return slices.Equal(slices.Sorted(slices.Values(a)), slices.Sorted(slices.Values(b)))
}

// takesHelped reports whether the change takes the note out of a context where
// a card said it helped. A command's record does not say which command it was,
// so every bash: trigger must stay. The other channels (link, context, prompt,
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
			if slices.Contains(compsBefore, value) && !slices.Contains(comps, value) {
				return true
			}
		case DeliveryBash:
			if slices.ContainsFunc(whenBefore, func(t string) bool { return strings.HasPrefix(t, "bash:") && !slices.Contains(when, t) }) {
				return true
			}
		case "path": // a file, or the glob that showed it
			if !strings.Contains(value, "*") && lost(value) {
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
