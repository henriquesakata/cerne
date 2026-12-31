package app

import (
	"cmp"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"

	"github.com/henriquesakata/cerne/internal/domain"
	"github.com/henriquesakata/cerne/internal/index"
	"github.com/henriquesakata/cerne/internal/lint"
	"github.com/henriquesakata/cerne/internal/store"
)

// The block of the linked bases in the task package (F-0765): one note of each,
// apart from the neighbourhood, the best its own index ranks for the card's
// title and spec.

// The cuts of the choice.
const (
	// linkedTerms caps the distinct words of the title and spec asked for.
	linkedTerms = 128
	// linkedLines caps the lines, one a base.
	linkedLines = 5
	// linkedScoreShare: a note below this part of the best score of its base
	// does not take its line. Scores of two indexes are never compared.
	linkedScoreShare = 0.6
	// linkedWords caps the words a line names as its reason.
	linkedWords = 3
)

// byText is the context of a delivery that only the card's text brought: no
// group of cards is cut by it, only the card that answers (F-0765).
const byText = "text"

// LinkedItem is a line of the linked bases' block.
type LinkedItem struct {
	ID         string `json:"id"`
	Base       string `json:"base"`
	Kind       string `json:"kind"`
	Title      string `json:"title"`
	State      string `json:"state"`
	Gist       string `json:"gist,omitempty"`
	Unreviewed bool   `json:"unreviewed,omitempty"`
	Why        string `json:"why"`
}

// baseCandidate is a note of a base that may take a line.
type baseCandidate struct {
	id      string // with the base's name
	base    Base
	note    store.Note
	tag     string // the rarest component it shares with the card
	context string
	terms   []string              // the words asked for
	df      func() map[string]int // in how many titles and gists of the base
	off     bool                  // its about: holds it back from the card (F-0816)
}

// noteHead is the text of a note a reader of its line sees.
func noteHead(n store.Note) string { return n.Title + "\n" + n.Gist }

// item is the candidate as its line: built only for the ones listed, since it
// reads the base.
func (c baseCandidate) item() LinkedItem {
	return LinkedItem{ID: c.id, Base: c.base.Name, Kind: "note", Title: baseLine(c.base.Name, c.note.Title),
		State: string(c.note.State), Gist: baseLine(c.base.Name, c.note.Gist),
		Unreviewed: NoteUnreviewed(c.base.RepoDir, c.note), Why: c.why()}
}

// why names the shared component and the words that matched: those of the title
// or gist first, then the rarest among the base's titles and gists.
func (c baseCandidate) why() string {
	var why []string
	if c.tag != "" {
		why = append(why, "component "+c.tag)
	}
	head := index.TermsIn(noteHead(c.note), c.terms)
	body, _ := os.ReadFile(filepath.Join(c.base.RepoDir, "content", "notes", c.note.ID+".md")) // none: the title's words
	words := index.TermsIn(noteHead(c.note)+"\n"+withoutFrontmatter(string(body)), c.terms)
	if len(words) > 0 {
		df := c.df()
		in := func(w string) int {
			if slices.Contains(head, w) {
				return 0
			}
			return 1
		}
		slices.SortStableFunc(words, func(a, b string) int { return cmp.Or(cmp.Compare(in(a), in(b)), cmp.Compare(df[a], df[b])) })
		why = append(why, "text: "+strings.Join(words[:min(len(words), linkedWords)], ", "))
	}
	return strings.Join(why, ", ")
}

// LinkedNotes is what the linked bases hold for one card.
type LinkedNotes struct {
	// Failed are the bases whose copy could not be searched, as a search says
	// them, for MarkFailedIndexes.
	Failed []BaseGroup

	order, notices []string
	// ranked are the candidates of each base, best first.
	ranked [][]baseCandidate
}

// linkedQuery is what the bases are searched with: the title, the spec and the
// plan (F-0803); with neither, the document of the stage.
func linkedQuery(t task) string {
	names := []string{"spec", "plan"}
	if t.docs["spec"] == "" && t.docs["plan"] == "" {
		names = StageDocs(t.f.State, slices.Collect(maps.Keys(t.docs)))
	}
	query := t.f.Title
	for _, n := range names {
		query += "\n" + withoutFrontmatter(t.docs[n])
	}
	return query
}

// RankLinkedNotes reads each base for card id, no lock and no network; notices
// are those of OpenBases. No base and no notice, or an id that is no task,
// is nothing.
func RankLinkedNotes(repoDir, id string, bases []Base, notices []string) LinkedNotes {
	var r LinkedNotes
	if len(bases) == 0 && len(notices) == 0 {
		return r
	}
	t, err := loadTask(repoDir, id)
	if err != nil {
		return r
	}
	query := linkedQuery(t)
	text, textErr := subjectText(repoDir, id)
	// off is what the base's own about: holds back, but a note the card or its
	// epic links.
	links := query + "\n" + t.epicDocs["spec"] + "\n" + t.epicDocs["plan"]
	off := func(c baseCandidate) bool {
		words := subjectWords(c.note)
		return words != nil && textErr == nil && !dealsWith(words, text) && !lint.WholeWord(c.id)(links)
	}
	r.ranked = make([][]baseCandidate, len(bases))
	failed := make([]*BaseGroup, len(bases))
	var wg sync.WaitGroup
	for i, b := range bases {
		r.order = append(r.order, b.Name)
		if b.RepoDir == "" {
			continue
		}
		wg.Add(1)
		go func() {
			defer wg.Done()
			c, err := linkedOf(b, query, t.f.Components)
			if err != nil {
				failed[i] = &BaseGroup{Base: b.Name, Failed: true, IndexFailed: indexFailure(err),
					Notice: fmt.Sprintf("base %s was not consulted: its copy could not be searched: %s", b.Name, baseLine(b.Name, err.Error()))}
			}
			for j := range c {
				c[j].off = off(c[j])
			}
			r.ranked[i] = c
		}()
	}
	wg.Wait()
	if len(bases) == 0 {
		r.notices = notices
	}
	for i, b := range bases {
		if b.Notice != "" {
			r.notices = append(r.notices, b.Notice)
		}
		if failed[i] != nil {
			r.Failed = append(r.Failed, *failed[i])
		}
	}
	return r
}

// baseLineMax caps the characters of a title or gist of a base.
const baseLineMax = 300

// plainLine is text from outside the project on one line: no control character,
// line separator or bidi control, so it cannot pose as, or rewrite, a line of
// the answer.
func plainLine(text string) string {
	return strings.Join(strings.Fields(strings.Map(func(r rune) rune {
		if nameBreaking(r) {
			return ' '
		}
		return r
	}, text)), " ")
}

// baseLine is plainLine of a base's text, clipped, its ids named.
func baseLine(base, text string) string {
	return domain.QualifyIDs(base, clippedLine(text))
}

// clippedLine is plainLine cut at baseLineMax.
func clippedLine(text string) string {
	text = plainLine(text)
	if r := []rune(text); len(r) > baseLineMax {
		text = string(r[:baseLineMax]) + "…"
	}
	return text
}

// linkedOf is the candidates of one base, best first: the active notes its
// index ranks for query, the list's components applied before the cut by
// score. components are the card's, compared as they are with the note's: two
// vocabularies, no mapping.
func linkedOf(b Base, query string, components []string) ([]baseCandidate, error) {
	ranked, terms, err := index.RankNotes(b.IndexPath, query, linkedTerms)
	if err != nil {
		return nil, err
	}
	notes, err := store.LoadAllNotes(b.RepoDir)
	if err != nil {
		return nil, err
	}
	byID, use := map[string]store.Note{}, map[string]int{}
	for _, n := range notes {
		if n.State != domain.NoteActive || len(b.Components) > 0 && !slices.ContainsFunc(n.Components, func(c string) bool { return slices.Contains(b.Components, c) }) {
			continue
		}
		if name, _, ok := domain.SplitQualifiedID(b.Name + ":" + n.ID); !ok || name != b.Name {
			continue // no id of a note, whatever the file says
		}
		byID[n.ID] = n
		for _, c := range n.Components {
			use[c]++
		}
	}
	df := sync.OnceValue(func() map[string]int {
		out := map[string]int{}
		for _, n := range byID {
			for _, w := range index.TermsIn(noteHead(n), terms) {
				out[w]++
			}
		}
		return out
	})
	// shared is the rarest component n shares with the card; "" for a note
	// only for its subject, which a component does not bring.
	shared := func(n store.Note) string {
		tag := ""
		if slices.Contains(n.When, domain.TriggerSubject) {
			return tag
		}
		for _, c := range n.Components {
			if slices.Contains(components, c) && (tag == "" || use[c] < use[tag] || use[c] == use[tag] && c < tag) {
				tag = c
			}
		}
		return tag
	}
	var out []baseCandidate
	best := 0.0
	for _, hit := range ranked {
		n, ok := byID[hit.ID]
		if !ok {
			continue
		}
		if best == 0 {
			best = hit.Score
		}
		if hit.Score < linkedScoreShare*best {
			break
		}
		c := baseCandidate{id: b.Name + ":" + n.ID, base: b, note: n, tag: shared(n), context: byText, terms: terms, df: df}
		if c.tag != "" {
			c.context = "component:" + c.tag
		}
		out = append(out, c)
	}
	return out, nil
}

// firstOfEach is the line of each base, its first candidate, in the configured
// order and until linkedLines.
func firstOfEach(bases [][]baseCandidate) []baseCandidate {
	var out []baseCandidate
	for _, b := range bases {
		if len(b) > 0 && len(out) < linkedLines {
			out = append(out, b[0])
		}
	}
	return out
}

// Contexts is the context each line would be delivered under, by id: what
// PackNoteCut groups the answers by.
func (r LinkedNotes) Contexts() map[string]string {
	out := map[string]string{}
	for _, base := range r.ranked {
		for _, c := range base {
			out[c.id] = c.context
		}
	}
	return out
}

// onSubject is the candidates of each base without the ones their about: holds
// back (F-0816); all is every one.
func (r LinkedNotes) onSubject(all bool) [][]baseCandidate {
	out := make([][]baseCandidate, len(r.ranked))
	for i, base := range r.ranked {
		out[i] = slices.DeleteFunc(slices.Clone(base), func(c baseCandidate) bool { return c.off && !all })
	}
	return out
}

// addLinked puts the block in p, after fit cut the project's own lines: it
// takes only the room they left, so it goes first and costs them nothing.
func (p *TaskPack) addLinked(cut PackCut, budget int) {
	r := cut.Linked
	if r == nil {
		return
	}
	p.LinkedOrder, p.LinkedNotices = r.order, slices.Clone(r.notices)
	for _, g := range r.Failed {
		p.LinkedNotices = append(p.LinkedNotices, g.Notice)
	}
	// Noise: what the card itself called so, or a group of cards did for a
	// line its component brought (F-0743).
	noise := func(c baseCandidate) bool {
		return cut.OwnNoise[c.id] || c.context != byText && cut.Cut[c.id].Noise
	}
	// The base's line goes to what helped in that component, else to the best
	// ranked, and to one left unread only when there is no other.
	group := func(c baseCandidate) int {
		if cut.Helped[NoteContext{Note: c.id, Context: c.context}] {
			return 0
		}
		if _, rejected := cut.Cut[c.id]; rejected && c.context != byText {
			return 2
		}
		return 1
	}
	ranked, kept := r.onSubject(cut.All), [][]baseCandidate{}
	for _, base := range ranked {
		in := slices.DeleteFunc(slices.Clone(base), noise)
		slices.SortStableFunc(in, func(a, b baseCandidate) int { return cmp.Compare(group(a), group(b)) })
		kept = append(kept, in)
	}
	items := func(of []baseCandidate) []LinkedItem {
		var out []LinkedItem
		for _, c := range of {
			out = append(out, c.item())
		}
		return out
	}
	if p.Omitted != nil { // the project's own lines were cut: no room for others
		if n := len(firstOfEach(kept)); n > 0 {
			p.Omitted["linked"] = n
		}
		return
	}
	// fit puts in the block the lines the budget has room for, and says how many.
	fit := func(lines []LinkedItem) int {
		for n := len(lines); ; n-- {
			p.Omitted, p.Linked = nil, lines[:n]
			if n < len(lines) {
				p.Omitted = ringCounts(nil)
				p.Omitted["linked"] = len(lines) - n
			}
			if n == 0 || len(p.Text()) <= budget*4 {
				return n
			}
		}
	}
	// Left out is what the answers took: a note off its subject is not named.
	all, in := firstOfEach(ranked), firstOfEach(kept)
	passed := func(c baseCandidate) bool {
		return !slices.ContainsFunc(in, func(k baseCandidate) bool { return k.id == c.id })
	}
	if slices.ContainsFunc(all, passed) {
		var ids []string
		for _, c := range all[:fit(items(all))] {
			if passed(c) {
				ids = append(ids, c.id)
			}
		}
		p.LinkedLeftOut = ids
	}
	fit(items(in))
}

// linkedText is the block as Text prints it; "" with no base to speak of.
func (p TaskPack) linkedText() string {
	if len(p.Linked)+len(p.LinkedNotices)+len(p.LinkedLeftOut) == 0 {
		return ""
	}
	var b strings.Builder
	b.WriteString("\n## linked bases (the project's rule holds first")
	if len(p.LinkedOrder) > 0 {
		b.WriteString(", then the bases in this order: " + strings.Join(p.LinkedOrder, ", "))
	}
	b.WriteString("; read one: cerne show <id>)\n")
	for _, it := range p.Linked {
		b.WriteString(it.ID + "  " + it.Title)
		if it.Unreviewed {
			b.WriteString(UnreviewedMark)
		}
		if it.Gist != "" {
			b.WriteString(" — " + it.Gist)
		}
		b.WriteString("  · " + it.Why + "\n")
	}
	for _, n := range p.LinkedNotices {
		b.WriteString(n + "\n")
	}
	if len(p.LinkedLeftOut) > 0 {
		fmt.Fprintf(&b, "Left out by earlier answers and reads: %s. All of them: cerne context %s --all\n", NamedIDs(p.LinkedLeftOut), p.ID)
	}
	return b.String()
}
