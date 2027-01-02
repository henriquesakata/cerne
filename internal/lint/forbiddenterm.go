package lint

import (
	"fmt"
	"strings"

	"github.com/henriquesakata/cerne/internal/domain"
	"github.com/henriquesakata/cerne/internal/mdlink"
	"github.com/henriquesakata/cerne/internal/store"
)

// RuleForbiddenTerm flags a live document that uses, as a whole word outside
// code, a word a glossary note forbids (F-0550). Advisory: it names the
// project's term and the note that defines it.
const RuleForbiddenTerm = "forbidden-term"

// glossaryTerm is one active glossary note with its forbidden words compiled.
type glossaryTerm struct {
	id, term string
	words    []forbidWord
}

type forbidWord struct {
	text string
	rx   word
}

// glossaryTerms compiles the forbidden words of every active glossary note.
func glossaryTerms(notes []store.Note) []glossaryTerm {
	var out []glossaryTerm
	for _, n := range notes {
		if n.State != domain.NoteActive || len(n.Forbid) == 0 || !hasComponent(n.Components, domain.GlossaryComponent) {
			continue
		}
		g := glossaryTerm{id: n.ID, term: n.Title}
		for _, w := range n.Forbid {
			g.words = append(g.words, forbidWord{text: w, rx: newWord(w)})
		}
		out = append(out, g)
	}
	return out
}

// WholeWordFolded is WholeWord for a text whose FoldKey the caller keeps, to
// search one text for many words (F-0820).
func WholeWordFolded(s string) func(text, key string) bool { return newWord(s).match }

// FoldKey is the key of text WholeWordFolded takes.
func FoldKey(text string) string { return foldKey(text) }

// WholeWord returns a matcher for s as a whole word, case-insensitive: the one
// the lint uses, for the task package's glossary ring (F-0550).
func WholeWord(s string) func(text string) bool {
	w := newWord(s)
	return func(text string) bool { return w.match(text, foldKey(text)) }
}

func hasComponent(comps []string, c string) bool {
	for _, x := range comps {
		if x == c {
			return true
		}
	}
	return false
}

// forbidFindings reports the forbidden words the document uses outside code,
// one finding per (document, word). References (third-party text) and errata
// (append-only) are not scanned, and a glossary note is not accused by the
// words it forbids itself.
func forbidFindings(d scannedDoc, text string, terms []glossaryTerm) []Finding {
	if len(terms) == 0 || strings.HasPrefix(d.rel, "content/references/") || strings.HasPrefix(d.rel, "content/errata/") {
		return nil
	}
	masked := maskCode(text)
	folded := foldKey(masked)
	var out []Finding
	for _, g := range terms {
		if g.id == d.entity {
			continue
		}
		for _, w := range g.words {
			if !w.rx.match(masked, folded) {
				continue
			}
			seen := map[int]bool{}
			for _, loc := range w.rx.rx.FindAllStringIndex(masked, -1) {
				line := 1 + strings.Count(masked[:loc[0]], "\n")
				if seen[line] { // the same word twice on a line is one finding
					continue
				}
				seen[line] = true
				out = append(out, Finding{
					Rule:   RuleForbiddenTerm,
					Entity: d.entity,
					File:   d.rel,
					Line:   line,
					Detail: fmt.Sprintf("uses %q — the project's term is %q (%s); replace it, or quote it as code", w.text, g.term, g.id),
				})
			}
		}
	}
	return out
}

// maskCode blanks the code of a markdown text, keeping its line breaks: a
// fenced block (opened by a line IsFenceDelim accepts, closed by the next such
// line, or the end of the text when it never closes) and an inline span (a run
// of N backticks up to the next run of N, on the same line). A backtick run
// with no partner stays text.
func maskCode(text string) string {
	lines := strings.Split(text, "\n")
	inFence := false
	for i, line := range lines {
		switch {
		case mdlink.IsFenceDelim(line):
			inFence = !inFence
			lines[i] = blank(line)
		case inFence:
			lines[i] = blank(line)
		default:
			lines[i] = maskInline(line)
		}
	}
	return strings.Join(lines, "\n")
}

func blank(s string) string { return strings.Repeat(" ", len([]rune(s))) }

// maskInline blanks the code spans of one line.
func maskInline(line string) string {
	r := []rune(line)
	for i := 0; i < len(r); {
		if r[i] != '`' {
			i++
			continue
		}
		n := runLen(r, i)
		end := -1
		for j := i + n; j < len(r); {
			if r[j] != '`' {
				j++
				continue
			}
			m := runLen(r, j)
			if m == n {
				end = j + m
				break
			}
			j += m
		}
		if end < 0 {
			i += n // an unpaired run is text
			continue
		}
		for k := i; k < end; k++ {
			r[k] = ' '
		}
		i = end
	}
	return string(r)
}

// runLen is the length of the backtick run starting at r[i].
func runLen(r []rune, i int) int {
	n := 0
	for i+n < len(r) && r[i+n] == '`' {
		n++
	}
	return n
}
