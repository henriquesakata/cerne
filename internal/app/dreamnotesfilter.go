package app

import (
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode"

	"github.com/henriquesakata/cerne/internal/cost"
	"github.com/henriquesakata/cerne/internal/domain"
	"github.com/henriquesakata/cerne/internal/gitback"
	"github.com/henriquesakata/cerne/internal/project"
	"github.com/henriquesakata/cerne/internal/store"
	"github.com/henriquesakata/cerne/internal/telemetry"
)

// Why the ingestion drops a proposal of the pass over the notes (F-0724),
// besides DreamDropKind, DreamDropTarget and DreamDropText.
const (
	DreamDropNoteChanged = "note-changed-after-the-pass"
	DreamDropNoWhy       = "no-why"
	DreamDropNoReason    = "no-reason"
	DreamDropNoProof     = "no-proof"
	DreamDropFile        = "file-not-versioned"
	DreamDropEntity      = "unknown-entity"
	DreamDropQuote       = "quote-not-found"
	DreamDropShortQuote  = "quote-too-short"
	DreamDropKeeper      = "note-that-stays-leaves"
	DreamDropGist        = "bad-gist"
	DreamDropRemoved     = "no-removed-list"
	DreamDropSecret      = "secret-shaped-text"
	DreamDropAlready     = "already-proposed"
	DreamDropRejected    = "already-rejected"
	// The ones of a "trigger" proposal (F-0732).
	DreamDropNoNoise     = "never-noise" // and has a condition, with no miss nor relearning
	DreamDropNothing     = "nothing-changes"
	DreamDropTrigger     = "invalid-trigger"
	DreamDropDeadTrigger = "trigger-matches-no-file"
	DreamDropComponent   = "unused-component"
	DreamDropHelped      = "drops-a-context-that-helped"
	DreamDropCardsUnread = "cards-not-read"
	DreamDropGlossary    = "breaks-a-glossary-rule"
	DreamDropAbout       = "swaps-out-its-subject"
	// The short pass asks only where a note shows up (F-0801).
	DreamDropNotPlace = "not-a-change-of-place"
)

const (
	dreamWhyInCode   = "in-code"
	dreamWhyOutdated = "outdated"
)

// dreamQuoteMin is the fewest characters, besides spaces, a quote proves
// anything with: "}" is in every file.
const dreamQuoteMin = 12

// RawDreamNote is a proposal of the pass over the notes as the agent answered
// it, before any check. Removed is nil when the answer has no such key.
type RawDreamNote struct {
	RawDreamProposal
	Why     string             `json:"why"`
	Proof   []store.DreamProof `json:"proof"`
	Gist    string             `json:"gist"`
	Removed []string           `json:"removed"`
	// Keeps is what stays as a note in a "runbook" proposal (F-0734).
	Keeps string `json:"keeps"`
	// Note is the note an erratum of a runbook comes from.
	Note string `json:"note"`
	// The question and the sides of a "conflict" proposal (F-0735).
	Question string            `json:"question"`
	Settle   string            `json:"settle"`
	Sides    []store.DreamSide `json:"sides"`
	// Condition is the case that decides, when each side holds in one (F-0740).
	// Not "when": that is the triggers of a "trigger".
	Condition looseString `json:"condition"`
	// What a "check" proposal asks for (F-0736).
	store.DreamCheck
}

// looseString is "" for anything but a string.
type looseString string

func (l *looseString) UnmarshalJSON(data []byte) error {
	var s string
	if json.Unmarshal(data, &s) == nil {
		*l = looseString(s)
	}
	return nil
}

// ParseDreamNotes reads the agent's answer to one part.
func ParseDreamNotes(reply string) ([]RawDreamNote, error) {
	return parseDreamAnswer[RawDreamNote](reply)
}

// dreamNotesCheck is what the proposals of one answer are checked against.
type dreamNotesCheck struct {
	repoDir, projDir string
	pass             DreamNotesPass
	versioned        map[string]bool // the files git ls-files prints
	cards            map[string]NoteCards
	cardsErr         error
	misses           map[string]noteMiss // F-0748
	checks           map[string]dreamCheckCard
	checksErr        error
	// The about: conditions left out of their proposals (F-0820), and the texts
	// of the delivered cards they are weighed against, read once.
	refused   *[]string
	delivered func() ([]string, error)
}

// holder is the card that holds note id, "" when none does. With the log
// unread, any note may be held.
func (c dreamNotesCheck) holder(id string) string {
	if c.checksErr != nil {
		return "cards not read"
	}
	return c.checks[id].open
}

// versionedFiles is what git ls-files prints in projDir.
func versionedFiles(projDir string) (map[string]bool, error) {
	defer telemetry.Git()()
	raw, err := exec.Command("git", gitback.CheckoutArgs("-C", projDir, "ls-files", "-z")...).Output()
	if err != nil {
		return nil, fmt.Errorf("listing the versioned files of %s: %w", projDir, err)
	}
	out := map[string]bool{}
	for _, f := range strings.Split(string(raw), "\x00") {
		if f != "" {
			out[f] = true
		}
	}
	return out, nil
}

// newDreamNotesCheck reads, once, what the proposals of an answer are checked
// against; only an unlisted project is an error.
func newDreamNotesCheck(repoDir, projDir string, pass DreamNotesPass) (dreamNotesCheck, error) {
	files, err := versionedFiles(projDir)
	if err != nil {
		return dreamNotesCheck{}, err
	}
	c := dreamNotesCheck{repoDir: repoDir, projDir: projDir, pass: pass, versioned: files, refused: new([]string),
		delivered: sync.OnceValues(func() ([]string, error) { return deliveredTexts(repoDir) })}
	c.cards, c.cardsErr = noteCardCounts(repoDir)
	if c.cardsErr == nil {
		c.misses, c.cardsErr = noteMisses(repoDir, cacheOf(repoDir))
	}
	c.checks, c.checksErr = dreamCheckCards(repoDir)
	return c, nil
}

// FilterDreamNotes keeps the proposals whose evidence holds and returns the
// targets of the others by reason (the DreamDrop constants). cerne does not
// judge whether a note is useless: it checks that what the agent quotes exists,
// that no note leaves for one that leaves too, and that a person did not decide
// the same already. It writes nothing.
func FilterDreamNotes(repoDir, projDir string, pass DreamNotesPass, queue []store.DreamProposal, raw []RawDreamNote) ([]store.DreamProposal, map[string][]string, []string, error) {
	c, err := newDreamNotesCheck(repoDir, projDir, pass)
	if err != nil {
		return nil, nil, nil, err
	}
	dropped := map[string][]string{}
	drop := func(reason, target string) {
		dropped[reason] = append(dropped[reason], ClipExcerpt(oneLine(target)))
	}
	var checked []store.DreamProposal
	// What an earlier ingestion queued counts too: the parts come in one by one.
	leaving, stays := map[string]bool{}, map[string]bool{}
	for _, o := range queue {
		if _, stale := DreamStale(repoDir, projDir, o); o.From != store.DreamFromNotes || o.Status != store.DreamOpen || stale != "" || o.Kind == dreamKindTrigger || o.Kind == dreamKindConflict || o.Kind == dreamKindCheck {
			continue
		}
		for _, id := range dreamTargets(o) {
			leaving[id] = true
		}
		if o.Why == dreamWhyDuplicate && len(o.Proof) > 0 {
			stays[o.Proof[0].Note] = true
		}
	}
	for _, r := range raw {
		p, reason := c.proposal(r)
		if reason == "" {
			reason = dreamNotesRepeated(repoDir, projDir, p, slices.Concat(queue, checked))
		}
		// A trigger moves the note, a conflict only asks and a check only opens a
		// card: none takes one out.
		moves := p.Kind == dreamKindTrigger || p.Kind == dreamKindConflict || p.Kind == dreamKindCheck
		if reason == "" && !moves && p.Why != dreamWhyDuplicate && slices.ContainsFunc(dreamTargets(p), func(id string) bool { return stays[id] }) {
			reason = DreamDropKeeper
		}
		if reason == DreamDropCardOpen || reason == DreamDropCheckWaits {
			r.Target += " (" + c.holder(p.Target) + ")"
		}
		if reason != "" {
			for _, s := range r.Sides { // a conflict has no target of its own
				r.Target = strings.TrimPrefix(r.Target+","+s.ID, ",")
			}
			drop(reason, r.Target)
			continue
		}
		checked = append(checked, p)
		if !moves && p.Why != dreamWhyDuplicate {
			for _, id := range dreamTargets(p) {
				leaving[id] = true
			}
		}
	}
	// Only now is every note that leaves by its own evidence known.
	var kept []store.DreamProposal
	for _, p := range checked {
		if p.Why == dreamWhyDuplicate {
			keeper := p.Proof[0].Note
			if leaving[keeper] || stays[p.Target] {
				drop(DreamDropKeeper, p.Target)
				continue
			}
			leaving[p.Target], stays[keeper] = true, true
		}
		kept = append(kept, p)
	}
	return kept, dropped, *c.refused, nil
}

// dreamNotesRepeated is why p is not queued again: the same action on the same
// notes, with the same text, waits for a person or was rejected by one.
func dreamNotesRepeated(repoDir, projDir string, p store.DreamProposal, others []store.DreamProposal) string {
	for _, o := range others {
		// An erratum of a runbook changes no note: the one it came from stays as it
		// was, so once proposed, whatever the words and the decision, it does not
		// come back for that text.
		src := dreamSourceNote(p)
		switch {
		case src != "" && o.Kind == p.Kind && o.Target == p.Target && o.NoteHashes[src] == p.NoteHashes[src]:
			if o.Status == store.DreamRejected {
				return DreamDropRejected
			}
			return DreamDropAlready
		}
		if p.Kind == dreamKindCheck { // these words of this note, or of one that took its place
			// A decided check of the note p's replaced stands whatever the new text.
			heir := false
			if o.Kind == p.Kind && o.Target != p.Target && o.Status != store.DreamOpen {
				events, _ := store.ReadEvents(repoDir) // unread: the holder keeps every note
				heir = slices.Contains(noteHeirs(events)(o.Target), p.Target)
			}
			if o.Kind != p.Kind || !dreamSameCheck(o, p) || !heir && (o.Target != p.Target || !dreamNotesStands(repoDir, projDir, o, p.NoteHashes)) {
				continue
			}
		} else if p.Kind == dreamKindConflict { // these words of this pair, in either order
			if o.Kind != p.Kind || !dreamSameContradiction(o, p) || !dreamNotesStands(repoDir, projDir, o, p.NoteHashes) {
				continue
			}
		} else if o.Kind != p.Kind || !slices.Equal(dreamTargets(o), dreamTargets(p)) || !samePlaceChange(o, p) || !dreamNotesStands(repoDir, projDir, o, p.NoteHashes) {
			continue
		}
		if o.Status == store.DreamRejected {
			return DreamDropRejected
		}
		return DreamDropAlready
	}
	if dreamTitleWaits(repoDir, projDir, p, others) {
		return DreamDropAlready
	}
	return ""
}

// proposal checks one element of the answer; the reason is "" when it holds.
func (c dreamNotesCheck) proposal(r RawDreamNote) (store.DreamProposal, string) {
	p := store.DreamProposal{Kind: r.Kind, Scope: "project", From: store.DreamFromNotes, Status: store.DreamOpen,
		Title: RedactSecrets(oneLine(r.Title)), Reason: RedactSecrets(strings.TrimSpace(r.Reason)), NoteHashes: map[string]string{},
		Sessions: []string{}, Excerpts: []store.DreamExcerpt{}} // a reader of the sessions' proposals finds empty lists
	ids := strings.Fields(strings.ReplaceAll(r.Target, ",", " "))
	p.Target = strings.Join(ids, ",")
	if c.pass.Due && r.Kind != dreamKindTrigger {
		return p, DreamDropNotPlace
	}
	switch r.Kind {
	case dreamKindConflict:
		return p, c.conflict(&p, r)
	case "errata": // of a runbook that already covers the case: the note stays as it is
		return p, c.runbookErrata(&p, r, ids)
	case "retire", "supersede", dreamKindTrigger, dreamKindRunbook, dreamKindCheck:
		if len(ids) != 1 {
			return p, DreamDropTarget
		}
	case "merge":
		if len(ids) < 2 || len(slices.Compact(dreamTargets(p))) != len(ids) {
			return p, DreamDropTarget
		}
	default:
		return p, DreamDropKind
	}
	for _, id := range ids {
		if !dreamNoteTarget(c.repoDir, id, true) {
			return p, DreamDropTarget
		}
		if !c.mark(p, id) {
			return p, DreamDropNoteChanged
		}
	}
	if p.Reason == "" {
		return p, DreamDropNoReason
	}
	if r.Kind == dreamKindTrigger {
		p.Title = "" // it renames nothing: the note's own title says which
		return p, c.place(&p, r, ids[0])
	}
	if r.Kind == dreamKindCheck {
		if !project.FeaturesEnabled(c.projDir) { // a check is a card
			return p, DreamDropNoFlow
		}
		if c.holder(ids[0]) != "" {
			return p, DreamDropCardOpen
		}
		return p, c.check(&p, r, ids[0])
	}
	if r.Kind == dreamKindRunbook {
		if reason := c.runbook(&p, r, ids); reason != "" {
			return p, reason
		}
	} else if r.Kind == "retire" {
		if p.Why = strings.TrimSpace(r.Why); !slices.Contains([]string{dreamWhyInCode, dreamWhyOutdated, dreamWhyDuplicate}, p.Why) {
			return p, DreamDropNoWhy
		}
		if p.Why == dreamWhyInCode && c.holder(ids[0]) != "" {
			return p, DreamDropCheckWaits
		}
	} else if reason := c.newText(&p, r, ids); reason != "" {
		return p, reason
	}
	for _, e := range r.Proof {
		e, reason := c.proof(e, p.Why == dreamWhyDuplicate)
		if reason != "" {
			return p, reason
		}
		if e.Note != "" && !c.mark(p, e.Note) {
			return p, DreamDropNoteChanged
		}
		p.Proof = append(p.Proof, e)
	}
	return p, c.enough(&p, ids)
}

// runbookErrata checks an erratum of a runbook and fills its text.
func (c dreamNotesCheck) runbookErrata(p *store.DreamProposal, r RawDreamNote, ids []string) string {
	if !dreamRunbookErrata(*p) {
		return DreamDropKind // a note's erratum is not of this pass
	}
	if len(ids) != 1 || !dreamActiveRunbook(c.repoDir, ids[0]) {
		return DreamDropTarget
	}
	p.Title, p.Text = "", strings.TrimSpace(r.Text)
	switch {
	case p.Reason == "":
		return DreamDropNoReason
	case p.Text == "":
		return DreamDropText
	case RedactSecrets(p.Text) != p.Text || strings.Contains(p.Text, redacted):
		return DreamDropSecret
	}
	src := strings.TrimSpace(r.Note) // the note does not change: it is what tells this erratum apart
	if !dreamNoteTarget(c.repoDir, src, true) {
		return DreamDropTarget
	}
	if !c.mark(*p, src) {
		return DreamDropNoteChanged
	}
	return ""
}

// mark records the text of note id as the pass read it; false when it is not
// that any more.
func (c dreamNotesCheck) mark(p store.DreamProposal, id string) bool {
	h, err := store.ReviewContentHash(c.repoDir, "note", id)
	p.NoteHashes[id] = h
	return err == nil && h == c.pass.Hashes[id]
}

// newText checks the note a merge or a shortening writes. A text shaped like a
// secret, or holding what cerne hid from the request, would overwrite the real
// one: it is dropped, never redacted.
func (c dreamNotesCheck) newText(p *store.DreamProposal, r RawDreamNote, ids []string) string {
	p.Text = strings.TrimSpace(r.Text)
	if p.Text == "" {
		return DreamDropText
	}
	gist, err := domain.NormalizeGist(r.Gist)
	if err != nil {
		return DreamDropGist
	}
	p.Gist = gist
	if r.Removed == nil {
		return DreamDropRemoved
	}
	p.Removed = dreamRemoved(r.Removed)
	if c.hidesText(p.Text, gist, ids) {
		return DreamDropSecret
	}
	return ""
}

func dreamRemoved(raw []string) []string {
	var out []string
	for _, x := range raw {
		if x = oneLine(x); x != "" {
			out = append(out, RedactSecrets(x))
		}
	}
	return out
}

// hidesText reports whether a new body of the notes ids, with its gist, is
// shaped like a secret or holds what cerne hid from the request.
func (c dreamNotesCheck) hidesText(text, gist string, ids []string) bool {
	if RedactSecrets(text) != text || RedactSecrets(gist) != gist {
		return true
	}
	return strings.Contains(text, redacted) && !slices.ContainsFunc(ids, func(id string) bool {
		old, _ := dreamNoteText(c.repoDir, id)
		return strings.Contains(old, redacted)
	})
}

// proof checks that one piece of evidence is where it says, literally. bare
// lets a note be named with nothing quoted.
func (c dreamNotesCheck) proof(e store.DreamProof, bare bool) (store.DreamProof, string) {
	e.File, e.Entity, e.Note, e.Text = strings.TrimSpace(e.File), strings.TrimSpace(e.Entity), strings.TrimSpace(e.Note), strings.TrimSpace(e.Text)
	if e.Note == "" && dreamNoteID.MatchString(e.Entity) {
		e.Entity, e.Note = "", e.Entity
	}
	var text string
	switch {
	case e.File != "" && e.Entity == "" && e.Note == "":
		var ok bool
		if text, ok = c.file(e.File); !ok {
			return e, DreamDropFile
		}
	case e.Entity != "" && e.File == "" && e.Note == "":
		var ok bool
		if text, ok = dreamEntityText(c.repoDir, e.Entity); !ok {
			return e, DreamDropEntity
		}
	case e.Note != "" && e.File == "" && e.Entity == "":
		if !dreamNoteTarget(c.repoDir, e.Note, true) {
			return e, DreamDropEntity
		}
		if bare && e.Text == "" {
			return e, ""
		}
		text, _ = dreamNoteText(c.repoDir, e.Note)
	default:
		return e, DreamDropNoProof
	}
	quote := strings.ReplaceAll(e.Text, "\r\n", "\n")
	switch {
	case quote == "":
		return e, DreamDropNoProof
	case RedactSecrets(quote) != quote:
		return e, DreamDropSecret
	case quoteLen(quote) < dreamQuoteMin:
		return e, DreamDropShortQuote
	case !strings.Contains(strings.ReplaceAll(text, "\r\n", "\n"), quote):
		return e, DreamDropQuote
	}
	e.Text = ClipExcerpt(quote)
	return e, ""
}

func quoteLen(s string) int {
	n := 0
	for _, r := range s {
		if !unicode.IsSpace(r) {
			n++
		}
	}
	return n
}

// enough reports what evidence is missing for the kind and the why of p, and
// puts the note that stays first in a repeated one's.
func (c dreamNotesCheck) enough(p *store.DreamProposal, ids []string) string {
	has := func(f func(store.DreamProof) bool) bool { return slices.ContainsFunc(p.Proof, f) }
	other := func(e store.DreamProof) bool { return e.Note != "" && e.Note != p.Target }
	ok := true
	switch {
	case p.Why == dreamWhyInCode:
		ok = has(func(e store.DreamProof) bool { return e.File != "" })
	case p.Why == dreamWhyOutdated:
		ok = has(func(e store.DreamProof) bool { return e.Note == p.Target }) &&
			has(func(e store.DreamProof) bool { return e.File != "" || e.Entity != "" || other(e) })
	case p.Why == dreamWhyDuplicate:
		i := slices.IndexFunc(p.Proof, other)
		if i < 0 {
			return DreamDropNoProof
		}
		keeper := p.Proof[i]
		p.Proof = slices.Insert(slices.Delete(p.Proof, i, i+1), 0, keeper)
	case p.Kind == "merge":
		for _, id := range ids {
			ok = ok && has(func(e store.DreamProof) bool { return e.Note == id })
		}
	}
	if !ok {
		return DreamDropNoProof
	}
	return ""
}

func (c dreamNotesCheck) file(name string) (string, bool) {
	if !c.versioned[name] || strings.HasPrefix(name, ".docs/") {
		return "", false
	}
	return projectFile(c.projDir, name)
}

// projectFile is the text of the regular file name of the project, with no link
// on the way to it: what a path read from the shared backend may open.
func projectFile(projDir, name string) (string, bool) {
	root, err := filepath.EvalSymlinks(projDir)
	if err != nil || !filepath.IsLocal(name) {
		return "", false
	}
	path := filepath.Join(root, filepath.FromSlash(name))
	if real, err := filepath.EvalSymlinks(path); err != nil || real != path {
		return "", false
	}
	if fi, err := os.Lstat(path); err != nil || !fi.Mode().IsRegular() {
		return "", false
	}
	data, err := os.ReadFile(path)
	return string(data), err == nil
}

// dreamEntityDirs maps the prefix of an entity with one document onto its folder.
var dreamEntityDirs = map[string]string{"D": "decisions", "R": "references", "RB": "runbooks", "Q": "research"}

var dreamEntityID = regexp.MustCompile(`^([A-Z]{1,2})-[0-9]{1,6}$`)

// dreamEntityText is everything cerne holds in writing about an entity: a
// card's spec, plan and result, or the one document of the others, and the
// errata. false when it has none.
func dreamEntityText(repoDir, id string) (string, bool) {
	m := dreamEntityID.FindStringSubmatch(id)
	if m == nil {
		return "", false
	}
	var paths []string
	if domain.IsFeatureID(id) {
		for _, doc := range []string{"spec.md", "plan.md", "result.md"} {
			paths = append(paths, FeatureDocPath(repoDir, id, doc))
		}
	} else if dir := dreamEntityDirs[m[1]]; dir != "" {
		paths = append(paths, filepath.Join(repoDir, "content", dir, id+".md"))
	}
	var parts []string
	for _, p := range paths {
		if data, err := os.ReadFile(p); err == nil {
			parts = append(parts, string(data))
		}
	}
	if len(parts) == 0 {
		return "", false
	}
	errata, _ := store.LoadErrata(repoDir, id)
	return strings.Join(append(parts, errata), "\n\n"), true
}

// DreamNotesIngest is what an ingestion of the pass over the notes did.
type DreamNotesIngest struct {
	Received     int
	Queued       []store.DreamProposal
	Dropped      map[string][]string // reason -> the targets
	LeftOut      []DreamLeftOut
	LeftOutTotal int
	// Refused is the about: conditions left out of their proposals, and why
	// (F-0820); Unanswered the notes of a short pass the answer said nothing of.
	Refused, Unanswered []string
}

// payload is what the event of the collection says.
func (res DreamNotesIngest) payload(pass DreamNotesPass, answered []int, now time.Time) map[string]string {
	counts := map[string]int{}
	for reason, targets := range res.Dropped {
		counts[reason] = len(targets)
	}
	payload := map[string]string{
		"notes": strconv.Itoa(len(pass.Hashes)), "parts": strconv.Itoa(pass.Parts), "answered": strconv.Itoa(len(answered)),
		"received": strconv.Itoa(res.Received), "accepted": strconv.Itoa(len(res.Queued)), "dropped": DreamDroppedText(counts), "left_out": strconv.Itoa(res.LeftOutTotal),
		"notes_read": strings.Join(pass.read(answered), ","), // for another machine to know (F-0801)
	}
	if pass.Due {
		payload["due"] = "true"
	}
	payload["created_at"] = now.UTC().Format(time.RFC3339Nano) // the proposals of this collection carry it
	conflicts := 0
	for _, p := range res.Queued {
		if p.Kind == dreamKindConflict {
			conflicts++
		}
	}
	if conflicts > 0 {
		payload["conflicts"] = strconv.Itoa(conflicts)
	}
	return payload
}

// dueAnswered is which notes of read a short pass answered: a queued proposal
// gives it a condition, or one a person refused before did, or the answer left
// it out saying why. silent are the ones it has no proposal nor reason for.
func dueAnswered(read []string, answer []RawDreamNote, kept []store.DreamProposal, dropped map[string][]string) (got, silent []string) {
	answered, said := map[string]bool{}, map[string]bool{}
	for _, p := range kept {
		if p.NewWhen != nil && len(domain.WithoutAbout(*p.NewWhen)) > 0 {
			answered[p.Target] = true
		}
	}
	for _, r := range answer {
		why := strings.TrimSpace(r.Reason) != ""
		for _, id := range canonicalList(r.Target) {
			said[id] = said[id] || !r.leftOut() || why
			refused := len(domain.WithoutAbout(r.When)) > 0 && slices.Contains(dropped[DreamDropRejected], ClipExcerpt(oneLine(r.Target)))
			if r.leftOut() && why || !r.leftOut() && refused {
				answered[id] = true
			}
		}
	}
	for _, id := range read {
		if answered[id] {
			got = append(got, id)
		}
		if !said[id] {
			silent = append(silent, id)
		}
	}
	return got, silent
}

// IngestDreamNotes filters the answer against the pass and queues what passes
// in the project's queue, in one backend commit with a dream.notes_ingested
// event: its own, so this pass never silences the reminder of the sessions'
// one. answered is the parts the answer covers. No note changes.
func IngestDreamNotes(repoDir, projDir string, pass DreamNotesPass, answered []int, answer []RawDreamNote, run DreamRun, now time.Time) (DreamNotesIngest, error) {
	var res DreamNotesIngest
	var raw []RawDreamNote
	var base []RawDreamProposal
	for _, r := range answer {
		base = append(base, r.RawDreamProposal)
		if !r.leftOut() {
			raw = append(raw, r)
		}
	}
	_, leftOut, leftOutTotal := splitDreamLeftOut(base)
	// The transcripts are read once, outside the backend lock (F-0748).
	var cards []string
	var acts map[string]cost.Actions
	if slices.ContainsFunc(raw, func(r RawDreamNote) bool { return r.Kind == dreamKindTrigger && len(r.When) > 0 }) {
		cards, acts = PastCardActions(repoDir, projDir)
	}
	err := MutateAndSnapshot(repoDir, projDir, func() (string, error) {
		queue, err := store.LoadDreamProposals(repoDir)
		if err != nil {
			return "", err
		}
		kept, dropped, refused, err := FilterDreamNotes(repoDir, projDir, pass, queue, raw)
		if err != nil {
			return "", err
		}
		n := 0
		for _, p := range queue {
			n = max(n, p.N)
		}
		texts := subjectTexts(repoDir)
		for i := range kept {
			kept[i].N, kept[i].CreatedAt = n+1+i, now.UTC()
			if w := kept[i].NewWhen; w != nil {
				kept[i].Fired = firedIn(repoDir, kept[i].Target, *w, cards, acts, texts)
			}
		}
		res = DreamNotesIngest{Received: len(raw), Queued: kept, Dropped: dropped, LeftOut: leftOut, LeftOutTotal: leftOutTotal, Refused: refused}
		if len(kept) > 0 {
			if err := store.SaveDreamProposals(repoDir, append(queue, kept...)); err != nil {
				return "", err
			}
		}
		payload := res.payload(pass, answered, now)
		if pass.Due { // which were answered, for the queue of the ones without a condition (F-0820)
			var got []string
			got, res.Unanswered = dueAnswered(pass.read(answered), answer, kept, dropped)
			payload["notes_answered"] = strings.Join(got, ",")
		}
		run.payload(payload)
		if err := store.AppendEvent(repoDir, domain.NewEvent("dream", "dream.notes_ingested", payload, EventActor())); err != nil {
			return "", err
		}
		return "cerne: dream pass over the notes", nil
	})
	return res, err
}
