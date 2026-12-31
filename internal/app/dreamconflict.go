package app

import (
	"fmt"
	"regexp"
	"slices"
	"strings"

	"github.com/henriquesakata/cerne/internal/domain"
	"github.com/henriquesakata/cerne/internal/dupmatch"
	"github.com/henriquesakata/cerne/internal/lint"
	"github.com/henriquesakata/cerne/internal/store"
)

// dreamKindConflict is the proposal that asks a person which of two texts that
// contradict each other holds (F-0735).
const dreamKindConflict = "conflict"

// Why the ingestion drops a "conflict" proposal.
const (
	DreamDropSides      = "not-two-sides"
	DreamDropSameSides  = "same-side-twice"
	DreamDropNoNote     = "no-side-is-a-note"
	DreamDropSide       = "side-not-in-force"
	DreamDropNoQuestion = "no-question"
	DreamDropNoSettle   = "no-settle"
	DreamDropNoOther    = "side-without-the-other-text"
	DreamDropNoStake    = "side-without-stake"
	DreamDropLongQuote  = "quote-too-long"
	DreamDropPassages   = "quote-passages"
)

var dreamDecisionID = regexp.MustCompile(`^D-[0-9]+$`)

// dreamSideText is the text in force of one side of a "conflict": an active
// note, what an active decision decides, or an instruction file of the project.
func dreamSideText(repoDir, projDir, id string) (string, bool) {
	switch {
	case dreamNoteID.MatchString(id):
		if !dreamNoteTarget(repoDir, id, true) {
			return "", false
		}
		text, err := dreamNoteText(repoDir, id)
		return text, err == nil
	case dreamDecisionID.MatchString(id):
		return dreamDecisionText(repoDir, id)
	}
	return projectFile(projDir, id) // the backend is shared
}

const (
	dreamQuoteGap = "[…]" // between two passages of a quote that stand apart in its text
	dreamQuoteMax = 600   // a side's quote may carry two sentences, unlike an excerpt
)

// dreamPassages is quote as the pieces text holds: itself, or what the gaps part.
func dreamPassages(text, quote string) []string {
	if strings.Contains(text, quote) {
		return []string{quote}
	}
	parts := strings.Split(quote, dreamQuoteGap)
	for i := range parts {
		parts[i] = strings.TrimSpace(parts[i])
	}
	return parts
}

// dreamPassagesRight reports whether passages follow each other in text, at most
// most of them: a file's quote is one piece, because a person replaces it by hand.
func dreamPassagesRight(text string, passages []string, most int) bool {
	for _, p := range passages {
		_, after, found := strings.Cut(text, p)
		if !found {
			return false
		}
		text = after
	}
	return len(passages) <= most
}

// dreamQuoted reports whether text holds every passage of quote, line endings aside.
func dreamQuoted(text, quote string) bool {
	text = strings.ReplaceAll(text, "\r\n", "\n")
	return !slices.ContainsFunc(dreamPassages(text, quote), func(p string) bool { return p == "" || !strings.Contains(text, p) })
}

// conflict checks a "conflict" proposal and fills it; the reason is "" when it
// holds. Target takes only the sides that are notes, so that what guards the
// notes of a proposal guards these.
func (c dreamNotesCheck) conflict(p *store.DreamProposal, r RawDreamNote) string {
	if len(r.Sides) != 2 {
		return DreamDropSides
	}
	for i := range r.Sides {
		r.Sides[i].ID = strings.TrimSpace(r.Sides[i].ID)
	}
	if r.Sides[0].ID == r.Sides[1].ID {
		return DreamDropSameSides
	}
	p.Title, p.Question = "", RedactSecrets(oneLine(r.Question))
	p.Settle = RedactSecrets(oneLine(r.Settle))
	switch {
	case p.Question == "":
		return DreamDropNoQuestion
	case p.Reason == "":
		return DreamDropNoReason
	case p.Settle == "":
		return DreamDropNoSettle
	}
	var notes []string
	for _, s := range r.Sides {
		isNote := dreamNoteID.MatchString(s.ID)
		text, ok := dreamSideText(c.repoDir, c.projDir, s.ID)
		if !isNote && !dreamDecisionID.MatchString(s.ID) { // only a file the request showed
			ok = ok && slices.Contains(c.pass.Instructions, s.ID) && c.versioned[s.ID]
		}
		if !ok {
			return DreamDropSide
		}
		quote := strings.ReplaceAll(strings.TrimSpace(s.Quote), "\r\n", "\n")
		passages, most := dreamPassages(text, quote), 1
		if isNote || dreamDecisionID.MatchString(s.ID) {
			most = 2
		}
		switch {
		case quote == "":
			return DreamDropQuote
		case RedactSecrets(quote) != quote:
			return DreamDropSecret
		case slices.ContainsFunc(passages, func(p string) bool { return quoteLen(p) < dreamQuoteMin }):
			return DreamDropShortQuote
		case !dreamQuoted(text, quote):
			return DreamDropQuote
		case !dreamPassagesRight(strings.ReplaceAll(text, "\r\n", "\n"), passages, most):
			return DreamDropPassages
		case len([]rune(quote)) > dreamQuoteMax: // a cut quote would no longer be in its text
			return DreamDropLongQuote
		}
		p.Sides = append(p.Sides, store.DreamSide{ID: s.ID, Quote: quote})
		if isNote {
			if !c.mark(*p, s.ID) {
				return DreamDropNoteChanged
			}
			notes = append(notes, s.ID)
		}
	}
	if len(notes) == 0 {
		return DreamDropNoNote
	}
	slices.Sort(notes)
	p.Target = strings.Join(notes, ",")
	for i, s := range r.Sides {
		loser := r.Sides[1-i].ID
		into := &p.Sides[i]
		if into.Stake = RedactSecrets(oneLine(s.Stake)); into.Stake == "" {
			return DreamDropNoStake
		}
		if into.Other = strings.TrimSpace(s.Other); into.Other == "" {
			return DreamDropNoOther
		}
		if !dreamNoteID.MatchString(loser) { // a line a person writes: cerne changes nothing there
			if RedactSecrets(into.Other) != into.Other {
				return DreamDropSecret
			}
			continue
		}
		var as store.DreamProposal
		raw := RawDreamNote{Gist: s.Gist, Removed: s.Removed}
		raw.Text = into.Other
		if reason := c.newText(&as, raw, []string{loser}); reason != "" {
			return reason
		}
		into.Gist, into.Removed = as.Gist, as.Removed
	}
	c.eachCase(p, r)
	return ""
}

// eachCase takes the fourth answer (F-0740), all or nothing: the condition and
// each side's own text under the rules of the text that would replace it. With
// anything missing or hidden the contradiction is queued with three answers.
func (c dreamNotesCheck) eachCase(p *store.DreamProposal, r RawDreamNote) {
	when := oneLine(string(r.Condition))
	if when == "" || RedactSecrets(when) != when {
		return
	}
	var own [2]*store.DreamOwn
	for i, s := range r.Sides {
		if s.Own == nil {
			return
		}
		text := strings.TrimSpace(s.Own.Text)
		if !dreamNoteID.MatchString(s.ID) {
			was, _ := dreamSideText(c.repoDir, c.projDir, s.ID)
			if text == "" || RedactSecrets(text) != text || strings.Contains(text, redacted) && !strings.Contains(was, redacted) {
				return
			}
			own[i] = &store.DreamOwn{Text: text}
			continue
		}
		var as store.DreamProposal
		raw := RawDreamNote{Gist: s.Own.Gist, Removed: s.Own.Removed}
		raw.Text = text
		now, _ := dreamNoteText(c.repoDir, s.ID) // with its errata
		body, _ := store.LoadNoteContent(c.repoDir, s.ID)
		if c.newText(&as, raw, []string{s.ID}) != "" || slices.Contains([]string{flatSpaces(now), flatSpaces(withoutFrontmatter(body))}, flatSpaces(as.Text)) {
			return // a copy of the note says no case
		}
		own[i] = &store.DreamOwn{Text: as.Text, Gist: as.Gist, Removed: as.Removed}
	}
	if flatSpaces(own[0].Text) == flatSpaces(own[1].Text) {
		return
	}
	p.When, p.Sides[0].Own, p.Sides[1].Own = when, own[0], own[1]
}

// dreamSideIDs is who the two sides of a "conflict" are, in either order.
func dreamSideIDs(p store.DreamProposal) []string {
	var ids []string
	for _, s := range p.Sides {
		ids = append(ids, s.ID)
	}
	slices.Sort(ids)
	return ids
}

// dreamQuoteWithin reports whether every passage of a is in one of b.
func dreamQuoteWithin(a, b string) bool {
	in := strings.Split(flatSpaces(b), dreamQuoteGap)
	return !slices.ContainsFunc(strings.Split(flatSpaces(a), dreamQuoteGap), func(p string) bool {
		return !slices.ContainsFunc(in, func(q string) bool { return strings.Contains(q, strings.TrimSpace(p)) })
	})
}

func flatSpaces(s string) string { return strings.Join(strings.Fields(s), " ") }

// dreamSameContradiction reports whether p quotes what old quoted, both between
// the same two sides: a text says many things, so the pair alone does not name a
// contradiction. A note against a decision or a file is told by what the other
// quotes; two notes by both quotes. One quote holding every
// passage of the other is the same.
func dreamSameContradiction(old, p store.DreamProposal) bool {
	if !slices.Equal(dreamSideIDs(old), dreamSideIDs(p)) {
		return false
	}
	twoNotes := !slices.ContainsFunc(p.Sides, func(s store.DreamSide) bool { return !dreamNoteID.MatchString(s.ID) })
	for _, s := range p.Sides {
		if !twoNotes && dreamNoteID.MatchString(s.ID) {
			continue
		}
		i := slices.IndexFunc(old.Sides, func(o store.DreamSide) bool { return o.ID == s.ID })
		if a, b := old.Sides[i].Quote, s.Quote; !dreamQuoteWithin(a, b) && !dreamQuoteWithin(b, a) {
			return false
		}
	}
	return true
}

// dreamConflictStands reports whether the contradiction p already asked about
// is between the same texts: its notes as they are in hashes and what it quoted
// elsewhere still there. Accepted ones too: when the side that lost was a
// decision or a file, nothing changed.
func dreamConflictStands(repoDir, projDir string, p store.DreamProposal, hashes map[string]string) bool {
	for _, s := range p.Sides {
		if dreamNoteID.MatchString(s.ID) {
			if h := hashes[s.ID]; h == "" || h != p.NoteHashes[s.ID] {
				return false
			}
			continue
		}
		if text, ok := dreamSideText(repoDir, projDir, s.ID); !ok || !dreamQuoted(flatSpaces(text), flatSpaces(s.Quote)) {
			return false
		}
	}
	return len(p.Sides) > 0
}

// dreamKeepBoth is the answer that each side holds in its case (F-0740).
const dreamKeepBoth = "both"

// DreamHasEachCase reports whether p offers that answer, "each in its case".
func DreamHasEachCase(p store.DreamProposal) bool {
	written := func(s store.DreamSide) bool { return s.Own != nil && s.Own.Text != "" }
	return p.When != "" && len(p.Sides) == 2 && written(p.Sides[0]) && written(p.Sides[1])
}

// dreamKept is the side of p that keep names and the one that loses to it.
// Without one of the two it refuses, showing both.
func dreamKept(p store.DreamProposal, keep string) (winner, loser store.DreamSide, err error) {
	ref := DreamLabel(p)
	if len(p.Sides) != 2 {
		return winner, loser, fmt.Errorf("%w: proposal %s carries no two sides, as after an older cerne rewrote the queue; nothing was changed — reject it with 'cerne dream reject %s'", ErrDreamStale, ref, ref)
	}
	a, b := p.Sides[0], p.Sides[1]
	switch keep {
	case a.ID:
		return a, b, nil
	case b.ID:
		return b, a, nil
	}
	each := ""
	if DreamHasEachCase(p) {
		each = fmt.Sprintf(", or, when each holds in its case, 'cerne dream accept %s --keep %s'", ref, dreamKeepBoth)
	}
	return winner, loser, fmt.Errorf("%w: proposal %s is a contradiction: %s\n  %s says: \"%s\"\n  %s says: \"%s\"\nnothing was changed — run 'cerne dream accept %s --keep %s' or 'cerne dream accept %s --keep %s'%s, or, when there is no contradiction, 'cerne dream reject %s --reason \"both hold\"'",
		ErrDreamKeep, ref, p.Question, a.ID, flatSpaces(a.Quote), b.ID, flatSpaces(b.Quote), ref, a.ID, ref, b.ID, each, ref)
}

// dreamQuoteLine is the line of the instruction file where the quote starts, 0
// when it is not there.
func dreamQuoteLine(repoDir, projDir string, s store.DreamSide) int {
	text, _ := dreamSideText(repoDir, projDir, s.ID)
	text = strings.ReplaceAll(text, "\r\n", "\n")
	before, _, found := strings.Cut(text, dreamPassages(text, s.Quote)[0])
	if !found {
		return 0
	}
	return strings.Count(before, "\n") + 1
}

// dreamConflictEdit is what a person does about the side that lost when it is
// not a note: cerne changes neither a decision nor an instruction file.
func dreamConflictEdit(repoDir, projDir string, winner, loser store.DreamSide) string {
	if dreamDecisionID.MatchString(loser.ID) {
		return fmt.Sprintf("%s was not changed: a decision has its own cycle. %s If it no longer holds, record what holds now with 'cerne decision new' and run 'cerne decision supersede %s --by D-NNNN --reason \"%s holds\"'. What it would say:\n%s",
			loser.ID, dreamYours, loser.ID, winner.ID, winner.Other)
	}
	return fmt.Sprintf("%s was not changed: from line %d on, replace \"%s\" with the text below, and commit it yourself. %s\n%s",
		loser.ID, dreamQuoteLine(repoDir, projDir, loser), flatSpaces(loser.Quote), dreamYours, winner.Other)
}

// dreamDecisionRecord is the commands that put text, a whole new decision, in
// the place of decision id; nil when text is only a fragment: a "# "
// title and a Decision section with text make it whole (F-0740).
func dreamDecisionRecord(repoDir, id, text string, rename func(string) string) []string {
	first, rest, _ := strings.Cut(strings.TrimSpace(text), "\n")
	title, ok := strings.CutPrefix(strings.TrimSpace(first), "# ")
	if decides, _ := lint.DecisionSection(rest); !ok || decides == "" {
		return nil
	}
	record := "cerne decision new"
	// A title a shell would expand or cut, or that reads as a flag, stays out: the
	// heading of the file is the title then.
	if !strings.ContainsAny(title, "\"$`\\!") && !strings.HasPrefix(title, "-") {
		record += ` "` + title + `"`
	}
	record += " --file <file>"
	// The tags and links of the old one, or it leaves the context of the tasks
	// that one served. A link that no longer resolves would refuse the command.
	old, _ := store.LoadDecision(repoDir, id)
	var informs []string
	for _, to := range old.Informs {
		if ok, err := validateInforms(repoDir, []string{rename(to)}); err == nil {
			informs = append(informs, ok...)
		}
	}
	for _, f := range []struct {
		flag   string
		values []string
	}{{"--facet", old.Facets}, {"--component", old.Components}, {"--informs", informs}} {
		if len(f.values) > 0 {
			record += " " + f.flag + " " + strings.Join(f.values, ",")
		}
	}
	// The old one is still live, so the guard would refuse it; --force only when
	// nothing else is like the new title.
	all, _ := store.LoadAllDecisions(repoDir)
	var like []string
	for _, o := range all {
		if o.State == domain.DecisionActive && dupmatch.SimilarTitles(title, o.Title) {
			like = append(like, o.ID)
		}
	}
	if slices.Equal(like, []string{id}) {
		record += " --force"
	}
	return []string{record, "cerne decision supersede " + id + ` --by D-NNNN --reason "each in its case"`}
}

// dreamEachEdit is what a person does about the side of "each in its case" that
// is not a note and is to say text, with the commands that do it for a
// decision. They come only with the accept: run before it, they would make the
// proposal stale.
func dreamEachEdit(repoDir, projDir string, s store.DreamSide, text string, rename func(string) string) (string, []string) {
	const until = "Until you do, the old text still contradicts the new note."
	if !dreamDecisionID.MatchString(s.ID) {
		return fmt.Sprintf("%s says this with your edit: from line %d on, replace \"%s\" with the text below, and commit it yourself. %s %s\n%s",
			s.ID, dreamQuoteLine(repoDir, projDir, s), flatSpaces(s.Quote), until, dreamYours, text), nil
	}
	how := "Save the text below to a file and run these, with the id the first one prints in place of D-NNNN:"
	cmds := dreamDecisionRecord(repoDir, s.ID, text, rename)
	if cmds == nil {
		how = "The text is only a part. First record the new decision with 'cerne decision new' and then run:"
		cmds = []string{"cerne decision supersede " + s.ID + ` --by D-NNNN --reason "each in its case"`}
	}
	return fmt.Sprintf("%s gives way to a new decision, which you record. %s %s Compare with 'cerne show %s' before recording. %s\n  %s\n%s",
		s.ID, until, dreamYours, s.ID, how, strings.Join(cmds, "\n  "), text), cmds
}

// dreamYours closes the proposal's part: the same texts are not asked about again.
const dreamYours = "The edit is yours: cerne does not make it, and this proposal will not remind you again."

// seeDreamSide reads what is shown of one side.
func seeDreamSide(repoDir, projDir string, s store.DreamSide) DreamSideSeen {
	var seen DreamSideSeen
	switch {
	case dreamNoteID.MatchString(s.ID):
		n, _ := store.LoadNote(repoDir, s.ID) // a deleted note is shown by its id alone
		seen.Title = n.Title
		seen.Current, _ = dreamNoteText(repoDir, s.ID)
	case dreamDecisionID.MatchString(s.ID):
		d, _ := store.LoadDecision(repoDir, s.ID)
		seen.Title = d.Title
	default:
		seen.Line = dreamQuoteLine(repoDir, projDir, s)
	}
	return seen
}
