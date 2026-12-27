package app

import (
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"github.com/henriquesakata/cerne/internal/doclang"
	"github.com/henriquesakata/cerne/internal/domain"
	"github.com/henriquesakata/cerne/internal/lint"
	"github.com/henriquesakata/cerne/internal/store"
)

// dreamKindCheck is the proposal that turns a rule a machine could confirm,
// today only written in a note, into a card for the check (F-0736).
const dreamKindCheck = "check"

// Why the ingestion drops a "check" proposal.
const (
	DreamDropNoField      = "check-missing-a-field"
	DreamDropHow          = "not-test-lint-or-hook"
	DreamDropPlace        = "place-not-versioned"
	DreamDropSameExamples = "same-example-twice"
	DreamDropNoFlow       = "feature-flow-off"
	DreamDropCardOpen     = "card-of-a-check-open"
	DreamDropCheckWaits   = "waits-for-the-check" // an in-code retirement while the card is open
)

// dreamCheckDrop is why k cannot be asked for, "" when it can. The ingestion
// and the accept ask the same: the place may be gone since the pass.
func dreamCheckDrop(projDir string, versioned map[string]bool, k store.DreamCheck) string {
	for _, v := range []string{k.Rule, k.How, k.Where, k.Message} {
		if strings.TrimSpace(v) == "" {
			return DreamDropNoField
		}
	}
	// A comment line heads cases, it is none: a side of comments is empty.
	if len(doclang.DreamExampleGroups(k.Passes)) == 0 || len(doclang.DreamExampleGroups(k.Fails)) == 0 {
		return DreamDropNoField
	}
	switch {
	case !slices.Contains([]string{"test", "lint", "hook"}, k.How):
		return DreamDropHow
	case !dreamCheckPlace(projDir, versioned, k.Where):
		return DreamDropPlace
	case dreamSharedCase(k.Passes, k.Fails):
		return DreamDropSameExamples
	}
	return ""
}

// dreamSharedCase reports whether a case is one of both a and b, under the
// same comment lines or none: the same code in two files is two cases.
func dreamSharedCase(a, b string) bool {
	cases := map[[2]string]bool{}
	for _, g := range doclang.DreamExampleGroups(a) {
		for _, c := range g.Cases {
			cases[[2]string{flatSpaces(g.Head), flatSpaces(c)}] = true
		}
	}
	return slices.ContainsFunc(doclang.DreamExampleGroups(b), func(g doclang.DreamCaseGroup) bool {
		return slices.ContainsFunc(g.Cases, func(c string) bool { return cases[[2]string{flatSpaces(g.Head), flatSpaces(c)}] })
	})
}

// dreamCheckPlace reports whether where is a versioned file of the project, or
// a folder that holds some, with no link on the way. The root is no place.
func dreamCheckPlace(projDir string, versioned map[string]bool, where string) bool {
	if strings.HasPrefix(where, ".docs/") || where == ".docs" || !filepath.IsLocal(where) {
		return false
	}
	if versioned[where] {
		_, ok := projectFile(projDir, where)
		return ok
	}
	if !slices.ContainsFunc(slices.Collect(maps.Keys(versioned)), func(f string) bool { return strings.HasPrefix(f, where+"/") }) {
		return false
	}
	root, err := filepath.EvalSymlinks(projDir)
	if err != nil {
		return false
	}
	path := filepath.Join(root, filepath.FromSlash(where))
	real, err := filepath.EvalSymlinks(path)
	if err != nil || real != path {
		return false
	}
	fi, err := os.Lstat(path)
	return err == nil && fi.IsDir()
}

// check fills a "check" proposal of note id; the reason is "" when it holds.
// The words of the note that state the rule are what tells one check of it
// from another.
func (c dreamNotesCheck) check(p *store.DreamProposal, r RawDreamNote, id string) string {
	clean := func(s string) string {
		return RedactSecrets(strings.TrimSpace(strings.ReplaceAll(s, "\r\n", "\n")))
	}
	k := store.DreamCheck{
		Rule: oneLine(clean(r.Rule)), How: strings.TrimSpace(r.How), Warns: r.Warns, Where: strings.TrimRight(strings.TrimSpace(r.Where), "/"),
		Message: oneLine(clean(r.Message)),
		// An example is code: its indentation is part of it.
		Passes: dreamExample(r.Passes), Fails: dreamExample(r.Fails),
	}
	if reason := dreamCheckDrop(c.projDir, c.versioned, k); reason != "" {
		return reason
	}
	if len(r.Proof) == 0 {
		return DreamDropNoProof
	}
	for _, e := range r.Proof {
		e, reason := c.proof(e, false)
		switch {
		case reason != "":
			return reason
		case e.Note != id:
			return DreamDropNoProof
		}
		p.Proof = append(p.Proof, e)
	}
	p.Check = &k
	return ""
}

// dreamFence is a line that only opens or closes a code block.
var dreamFence = regexp.MustCompile("^\\s*(```+|~~~+)\\s*[^`\\s]*\\s*$")

// dreamExample is an example of an answer as the proposal keeps it. A card and
// a screen read one case per line, so a fence around it would be a case.
func dreamExample(s string) string {
	lines := strings.Split(RedactSecrets(strings.ReplaceAll(s, "\r\n", "\n")), "\n")
	return trimBlankLines(strings.Join(slices.DeleteFunc(lines, dreamFence.MatchString), "\n"))
}

// trimBlankLines is s without the blank lines around it.
func trimBlankLines(s string) string {
	lines := strings.Split(s, "\n")
	blank := func(l string) bool { return strings.TrimSpace(l) == "" }
	for len(lines) > 0 && blank(lines[0]) {
		lines = lines[1:]
	}
	for len(lines) > 0 && blank(lines[len(lines)-1]) {
		lines = lines[:len(lines)-1]
	}
	return strings.Join(lines, "\n")
}

// dreamSameCheck reports whether a and b are about the same words of a note:
// the rule is reworded from pass to pass, the note's sentence is not.
func dreamSameCheck(a, b store.DreamProposal) bool {
	return slices.ContainsFunc(a.Proof, func(x store.DreamProof) bool {
		return slices.ContainsFunc(b.Proof, func(y store.DreamProof) bool {
			u, v := flatSpaces(x.Text), flatSpaces(y.Text)
			return strings.Contains(u, v) || strings.Contains(v, u)
		})
	})
}

// acceptDreamCheck opens the candidate card that asks for the check of p, links
// the note to it and closes the proposal, all in one commit. The note does not
// change: it is what protects the rule until the card is done. The person who
// accepts is who asked for the card, and module and capability are the ones they
// say, if any.
func acceptDreamCheck(repoDir, projDir string, p store.DreamProposal, module, capability string, check func() error) (string, error) {
	if err := RequireFeatureFlow(projDir); err != nil {
		return "", fmt.Errorf("%w; nothing was changed", err)
	}
	by := docAuthor(projDir) // outside the backend lock (F-0621)
	ref := DreamLabel(p)
	refuse := func(why string) error {
		return fmt.Errorf("%w: %s; nothing was changed — reject it with 'cerne dream reject %s'", ErrDreamStale, why, ref)
	}
	var card store.Feature
	err := mutateAndSnapshot(repoDir, projDir, true, func() (string, error) {
		if err := check(); err != nil {
			return "", err
		}
		// An older cerne that rewrites the queue drops the check.
		if p.Check == nil || len(p.Proof) == 0 || p.NoteHashes[p.Target] == "" {
			return "", refuse("proposal " + ref + " lost a field, as after an older cerne rewrote the queue")
		}
		versioned, err := versionedFiles(projDir)
		if err != nil {
			return "", err
		}
		k := *p.Check
		if drop := dreamCheckDrop(projDir, versioned, k); drop != "" {
			return "", refuse("the card cannot be opened (" + drop + ")")
		}
		note, err := store.LoadNote(repoDir, p.Target)
		if err != nil {
			return "", err
		}
		proj, err := store.LoadProject(repoDir)
		if err != nil {
			return "", err
		}
		if module == "" {
			module = dreamCheckModule(repoDir, proj.Modules, note, k.Where)
		}
		capabilities, active, err := dreamCheckCapability(repoDir, note)
		if err != nil {
			return "", err
		}
		if capability != "" {
			capabilities = []string{capability}
		}
		// Both answers are asked for at once: one refusal, one command.
		var asks []string
		flags := ""
		if module == "" && len(proj.Modules) > 1 {
			asks, flags = append(asks, "which module the card is of ("+strings.Join(proj.Modules, ", ")+")"), " --module <module>"
		}
		if len(capabilities) == 0 && len(active) > 0 {
			asks, flags = append(asks, "which capability it is of (pick the node in 'cerne capability list --tree')"), flags+" --capability C-…"
		}
		if len(asks) > 0 {
			return "", fmt.Errorf("nothing says %s: accept it with 'cerne dream accept %s%s'; nothing was changed", strings.Join(asks, " nor "), ref, flags)
		}
		facets := note.Facets
		if lint.Untagged(note.Facets, note.Components) {
			facets = []string{"code"} // a check is code, and an untagged card waits for a tag
		}
		body := doclang.DreamCheckCard(store.DocsLanguage(repoDir), doclang.DreamCheck{
			Note: note.ID, Quote: oneLine(p.Proof[0].Text), Rule: k.Rule, How: k.How, Where: k.Where,
			Message: k.Message, Passes: k.Passes, Fails: k.Fails, Warns: k.Warns, Limits: oneLine(p.Reason),
		})
		n, err := prepareFeature("F", firstNonEmpty(p.Title, dreamTitle(k.Rule)), module, "", facets, note.Components, body, false, "", "")
		if err != nil {
			return "", err
		}
		n.capabilities = capabilities
		n.origin, n.author, n.light = "human", by, !projectGates(projDir).GauntletEnabled()
		if card, _, err = n.mint(repoDir); err != nil {
			return "", err
		}
		if _, _, _, err := linkNoteLocked(repoDir, note.ID, []string{card.ID}, nil); err != nil {
			return "", err
		}
		return writeDreamDecision(repoDir, p, store.DreamAccepted, "", card.ID, nil)
	})
	return card.ID, err
}

// dreamCheckModule is the module of the card: the only one, the one a component
// of the note or a folder of the place is named after, the one of the cards the
// note informs when they agree (B-0169), or none.
func dreamCheckModule(repoDir string, modules []string, note store.Note, where string) string {
	if len(modules) == 1 {
		return modules[0]
	}
	for _, name := range append(slices.Clone(note.Components), strings.Split(where, "/")...) {
		if slices.Contains(modules, name) {
			return name
		}
	}
	found := ""
	for _, id := range note.Informs {
		f, err := store.LoadFeature(repoDir, id)
		if err != nil || !slices.Contains(modules, f.Module) {
			continue // no card, or one that says nothing
		}
		if found != "" && found != f.Module {
			return ""
		}
		found = f.Module
	}
	return found
}

// dreamCheckModules is the modules the person picks from to accept p, nil when
// p needs no answer (B-0169).
func dreamCheckModules(repoDir string, p store.DreamProposal) []string {
	if p.Kind != dreamKindCheck || p.Check == nil {
		return nil
	}
	proj, err := store.LoadProject(repoDir)
	if err != nil || len(proj.Modules) < 2 {
		return nil
	}
	note, err := store.LoadNote(repoDir, p.Target)
	if err != nil || dreamCheckModule(repoDir, proj.Modules, note, p.Check.Where) != "" {
		return nil
	}
	return proj.Modules
}

// dreamCheckCapability is the active capabilities of the project and the ones of
// the card: the only one there is, or the ones every card the note informs has
// in common, none when they share none (B-0170).
func dreamCheckCapability(repoDir string, note store.Note) (found []string, active []store.Capability, err error) {
	all, err := store.LoadAllCapabilities(repoDir)
	if err != nil {
		return nil, nil, err
	}
	active = slices.DeleteFunc(all, func(c store.Capability) bool { return c.State != domain.CapabilityActive })
	if len(active) == 1 {
		return []string{active[0].ID}, active, nil
	}
	said := false
	for _, id := range note.Informs {
		f, err := store.LoadFeature(repoDir, id)
		if err != nil || len(f.Capabilities) == 0 {
			continue // no card, or one that says nothing
		}
		if !said {
			found, said = f.Capabilities, true
			continue
		}
		found = slices.DeleteFunc(found, func(id string) bool { return !slices.Contains(f.Capabilities, id) })
	}
	return found, active, nil
}

// DreamCapability is one capability the person picks from: its id and its
// titles from the root down, since two nodes may have the same title.
type DreamCapability struct {
	ID   string `json:"id"`
	Path string `json:"path"`
}

// dreamCheckCapabilities is the capabilities the person picks from to accept p,
// in the order of the tree, nil when p needs no answer (B-0170).
func dreamCheckCapabilities(repoDir string, p store.DreamProposal) []DreamCapability {
	if p.Kind != dreamKindCheck || p.Check == nil {
		return nil
	}
	note, err := store.LoadNote(repoDir, p.Target)
	if err != nil {
		return nil
	}
	found, active, err := dreamCheckCapability(repoDir, note)
	if err != nil || len(found) > 0 {
		return nil
	}
	byID := map[string]store.Capability{}
	for _, c := range active {
		byID[c.ID] = c
	}
	var out []DreamCapability
	for _, c := range active {
		path, seen := c.Title, map[string]bool{c.ID: true}
		for up, ok := byID[c.Parent]; ok && !seen[up.ID]; up, ok = byID[up.Parent] {
			path, seen[up.ID] = up.Title+" › "+path, true
		}
		out = append(out, DreamCapability{ID: c.ID, Path: path})
	}
	slices.SortFunc(out, func(a, b DreamCapability) int { return strings.Compare(a.Path, b.Path) })
	return out
}

// DreamStaleCheck: the card of a check of the note is not done yet, and the
// note is what protects the rule until then. The note of DreamStale is the card.
const DreamStaleCheck = "check-open"

// DreamStaleNoFlow: a check is a card, and the feature flow is off. The
// proposal holds again once it is on.
const DreamStaleNoFlow = "flow-off"

// dreamCheckCard is the cards the accepted checks of one note opened: the one
// still open, and else the delivered one, "" when there is none. A card that was
// rejected or superseded counts as none. err: the card open names could not be
// read, so it is taken as open.
type dreamCheckCard struct {
	open, done string
	err        error
}

// dreamCheckCards reads them, per note, from the accept events: a queue an
// older cerne rewrote may have lost what the event keeps. A card holds its note
// and the ones that took its place. The error is the event log's: with it,
// nobody knows which note is held.
func dreamCheckCards(repoDir string) (map[string]dreamCheckCard, error) {
	out := map[string]dreamCheckCard{}
	events, err := store.ReadEvents(repoDir)
	if err != nil {
		return out, err
	}
	heirs := noteHeirs(events)
	for _, e := range events {
		if e.Type != "dream.accepted" || e.Payload["kind"] != dreamKindCheck {
			continue
		}
		f, err := store.LoadFeature(repoDir, e.EntityID)
		if errors.Is(err, store.ErrNotFound) {
			continue // a card that is gone asks for nothing
		}
		for _, id := range heirs(e.Payload["target"]) {
			c := out[id]
			if err != nil { // the rule is not lost for a card that did not open
				c.open, c.err = e.EntityID, err
				out[id] = c
				continue
			}
			switch f.State {
			case domain.StateDone:
				c.done = f.ID
			case domain.StateRejected, domain.StateSuperseded:
			default:
				c.open = f.ID
			}
			out[id] = c
		}
	}
	return out, nil
}

// noteHeirs reads which note took the place of which and returns, for a note,
// itself and its successors in order. A runbook that took a note's place ends
// the chain, and a loop does too.
func noteHeirs(events []domain.Event) func(id string) []string {
	next := map[string]string{}
	for _, e := range events {
		if e.Type == "note.superseded" && dreamNoteID.MatchString(e.Payload["by"]) {
			next[e.EntityID] = e.Payload["by"]
		}
	}
	return func(id string) []string {
		var ids []string
		for ; id != "" && !slices.Contains(ids, id); id = next[id] {
			ids = append(ids, id)
		}
		return ids
	}
}

// dreamCheckHeld reports whether a card of a check can hold p back: a second
// check of a note, or its retirement as in-code.
func dreamCheckHeld(p store.DreamProposal) bool {
	return p.Kind == dreamKindCheck || p.Kind == "retire" && p.Why == dreamWhyInCode
}

// dreamCheckWaits is the open card p waits for, "" when it waits for none.
func dreamCheckWaits(repoDir string, p store.DreamProposal) string {
	if !dreamCheckHeld(p) {
		return ""
	}
	cards, _ := dreamCheckCards(repoDir) // an unread log refuses at the accept
	return cards[p.Target].open
}

// dreamCheckUnread is why the accept of p cannot tell whether a card holds it.
func dreamCheckUnread(repoDir string, p store.DreamProposal) error {
	if !dreamCheckHeld(p) {
		return nil
	}
	cards, err := dreamCheckCards(repoDir)
	if err == nil {
		err = cards[p.Target].err
	}
	return err
}
