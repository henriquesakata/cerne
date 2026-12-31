package cli

import (
	"math"
	"unicode/utf8"
)

// startPart is one piece of a session start as it stands: its text, and how to
// make it smaller. render gives it in at most room characters, or the least it
// can be.
type startPart struct {
	text   string
	render func(room int) string
}

// partOf is the piece render makes, whole until something has to give way.
func partOf(render func(room int) string) startPart {
	return startPart{render(math.MaxInt), render}
}

// formsOf is a piece with fixed forms, the longest first.
func formsOf(forms ...string) startPart {
	return partOf(func(room int) string {
		for _, f := range forms {
			if utf8.RuneCountInString(f) <= room {
				return f
			}
		}
		return forms[len(forms)-1]
	})
}

// after is render behind prefix, which counts in the room; no prefix for an
// empty piece.
func after(prefix string, render func(int) string) func(int) string {
	return func(room int) string {
		if s := render(room - utf8.RuneCountInString(prefix)); s != "" {
			return prefix + s
		}
		return ""
	}
}

// fitStart makes a session start fit, deciding once over its real pieces
// (B-0190): beside used characters, each piece gives way in the order given —
// the first to give way first — until the whole is within sessionStartRunes.
func fitStart(used int, order ...*startPart) {
	total := used
	for _, p := range order {
		total += utf8.RuneCountInString(p.text)
	}
	for _, p := range order {
		if total <= sessionStartRunes {
			return
		}
		if p.render == nil {
			continue
		}
		was := utf8.RuneCountInString(p.text)
		p.text = p.render(max(0, was-(total-sessionStartRunes)))
		total += utf8.RuneCountInString(p.text) - was
	}
}
