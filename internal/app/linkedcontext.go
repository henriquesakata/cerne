package app

import (
	"cmp"
	"fmt"
	"maps"
	"slices"
	"strings"
	"sync"

	"github.com/henriquesakata/cerne/internal/domain"
	"github.com/henriquesakata/cerne/internal/index"
	"github.com/henriquesakata/cerne/internal/store"
)

// The block of the linked bases in the task package (F-0765): a few of their
// notes, apart from the neighbourhood, chosen by the card's component and by
// its title and problem.

// The cuts of the choice, to be moved after the measure of the spec's
// criterion 11.
const (
	// linkedLines caps the lines of all the bases together.
	linkedLines = 5
	// linkedTextAlone is the part of the text's weight a note that shares no
	// component must cover, with one word that is not broad: the floor of
	// index.SearchCurrent. Higher drops more of the lines by text alone.
	linkedTextAlone = 0.2
	// linkedTextShared is the same part for a note that shares a component:
	// any word will do. Below it the note counts as sharing the component only.
	linkedTextShared = 0.0
	// linkedByComponentAlone fills the places left with notes that share a
	// component and hold no word of the text; false drops that step.
	linkedByComponentAlone = true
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

// baseCandidate is a note of a base that may take a line: step 0 is by text
// and component, 1 by text, 2 by component.
type baseCandidate struct {
	id           string // with the base's name
	base         Base
	note         store.Note
	why, context string
	step         int
}

// item is the candidate as its line: built only for the ones listed, since it
// reads the base.
func (c baseCandidate) item() LinkedItem {
	return LinkedItem{ID: c.id, Base: c.base.Name, Kind: "note", Title: baseLine(c.base.Name, c.note.Title),
		State: string(c.note.State), Gist: baseLine(c.base.Name, c.note.Gist),
		Unreviewed: NoteUnreviewed(c.base.RepoDir, c.note), Why: c.why}
}

// LinkedNotes is what the linked bases hold for one card.
type LinkedNotes struct {
	// Failed are the bases whose copy could not be searched, as a search says
	// them, for MarkFailedIndexes.
	Failed []BaseGroup

	order, notices []string
	candidates     []baseCandidate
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
	query := t.f.Title + "\n" + problemParagraph(t.docs["spec"])
	found := make([][]baseCandidate, len(bases))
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
			found[i] = c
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
		r.candidates = append(r.candidates, found[i]...)
	}
	// The bases come in the configured order, which a stable sort keeps.
	slices.SortStableFunc(r.candidates, func(a, b baseCandidate) int { return cmp.Compare(a.step, b.step) })
	return r
}

// baseLine is text of a base on one line, its ids named: it comes from outside
// the project and cannot pose as a line of the answer.
func baseLine(base, text string) string {
	return domain.QualifyIDs(base, strings.Join(strings.Fields(text), " "))
}

// linkedOf is the candidates of one base: its matches by rank, then those of
// the component alone, the rarest component first. components are the card's,
// compared as they are with the note's: two vocabularies, no mapping.
func linkedOf(b Base, query string, components []string) ([]baseCandidate, error) {
	matches, err := index.MatchActiveNotes(b.IndexPath, query)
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
	line := func(n store.Note, step int, tag string, words []string) baseCandidate {
		context, why := byText, []string{}
		if tag != "" {
			context = "component:" + tag
			why = append(why, "component "+tag)
		}
		if len(words) > 0 {
			why = append(why, "text: "+strings.Join(words[:min(len(words), linkedWords)], ", "))
		}
		return baseCandidate{id: b.Name + ":" + n.ID, base: b, note: n, why: strings.Join(why, ", "), context: context, step: step}
	}
	var out []baseCandidate
	taken := map[string]bool{}
	for _, m := range matches {
		n, ok := byID[m.ID]
		if !ok {
			continue
		}
		switch tag := shared(n); {
		case tag != "" && m.Share >= linkedTextShared:
			out = append(out, line(n, 0, tag, m.Words))
		case tag == "" && m.Narrow && m.Share >= linkedTextAlone:
			out = append(out, line(n, 1, "", m.Words))
		default:
			continue
		}
		taken[m.ID] = true
	}
	if !linkedByComponentAlone {
		return out, nil
	}
	ids := slices.Collect(maps.Keys(byID))
	slices.SortFunc(ids, func(a, b string) int {
		x, y := shared(byID[a]), shared(byID[b])
		return cmp.Or(cmp.Compare(use[x], use[y]), cmp.Compare(x, y), cmp.Compare(a, b))
	})
	for _, id := range ids {
		if tag := shared(byID[id]); tag != "" && !taken[id] {
			out = append(out, line(byID[id], 2, tag, nil))
		}
	}
	return out, nil
}

// Contexts is the context each line would be delivered under, by id: what
// PackNoteCut groups the answers by.
func (r LinkedNotes) Contexts() map[string]string {
	out := map[string]string{}
	for _, c := range r.candidates {
		out[c.id] = c.context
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
	// What the card itself called noise, or a group of cards did for a line its
	// component brought (F-0743).
	var in []baseCandidate
	for _, c := range r.candidates {
		if cut.OwnNoise[c.id] || c.context != byText && cut.Cut[c.id].Noise {
			p.LinkedLeftOut = append(p.LinkedLeftOut, c.id)
			continue
		}
		in = append(in, c)
	}
	// Inside a step: what helped in that component, then the rest, then what
	// was left unread.
	group := func(c baseCandidate) int {
		if cut.Helped[NoteContext{Note: c.id, Context: c.context}] {
			return 0
		}
		if _, rejected := cut.Cut[c.id]; rejected && c.context != byText {
			return 2
		}
		return 1
	}
	slices.SortStableFunc(in, func(a, b baseCandidate) int {
		return cmp.Or(cmp.Compare(a.step, b.step), cmp.Compare(group(a), group(b)))
	})
	var lines []LinkedItem
	for _, c := range in[:min(len(in), linkedLines)] {
		lines = append(lines, c.item())
	}
	keep := func(n int) {
		p.Linked = lines[:n]
		if n < len(lines) {
			if p.Omitted == nil {
				p.Omitted = ringCounts(nil)
			}
			p.Omitted["linked"] = len(lines) - n
		}
	}
	if p.Omitted != nil { // the project's own lines were cut: no room for others
		keep(0)
		return
	}
	for n := len(lines); ; n-- {
		p.Omitted = nil
		if keep(n); n == 0 || len(p.Text()) <= budget*4 {
			return
		}
	}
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
		fmt.Fprintf(&b, "Left out, answered as noise: %s. All of them: cerne context %s --all\n", NamedIDs(p.LinkedLeftOut), p.ID)
	}
	return b.String()
}
