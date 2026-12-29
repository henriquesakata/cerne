package app

import (
	"cmp"
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/henriquesakata/cerne/internal/domain"
	"github.com/henriquesakata/cerne/internal/lint"
	"github.com/henriquesakata/cerne/internal/project"
	"github.com/henriquesakata/cerne/internal/store"
)

var (
	// ErrDreamUnknown: no proposal has that number.
	ErrDreamUnknown = errors.New("no such dream proposal")
	// ErrDreamDecided: the proposal was already accepted or rejected.
	ErrDreamDecided = errors.New("dream proposal already decided")
	// ErrDreamLineGone: the instruction file no longer holds the quoted line.
	ErrDreamLineGone = errors.New("the quoted line is no longer in the instruction file")
	// ErrDreamStale: a note the proposal depends on is not what the pass read.
	ErrDreamStale = errors.New("stale dream proposal")
	// ErrDreamKeep: a contradiction is accepted by saying which side holds, and
	// no other proposal takes a side (F-0735).
	ErrDreamKeep = errors.New("which side holds")
)

// Why a proposal is stale (F-0724): the note left, or its text changed.
const (
	DreamStaleInactive = "inactive"
	DreamStaleChanged  = "changed"
	DreamStaleHelped   = "helped" // a card since said it helped where the move takes it from
)

// dreamWhyDuplicate is the Why of a retirement of the pass over the notes when
// an active note already says the same.
const dreamWhyDuplicate = "duplicate"

// DreamStale is the first thing p stands on that is no longer what the pass
// read, with why: a note it changes or quotes, or an entity whose text lost the
// quote (its state is not looked at). A proposal of the sessions recorded no
// text, so only a note it would take out and that already left counts (B-0166).
// Both are "" while p holds. Nothing is stored: it is worked out on every read
// (F-0724).
func DreamStale(repoDir, projDir string, p store.DreamProposal) (id, why string) {
	if p.From != store.DreamFromNotes && slices.Contains([]string{"supersede", "merge", "retire"}, p.Kind) {
		for _, id := range dreamTargets(p) {
			if !dreamNoteTarget(repoDir, id, true) {
				return id, DreamStaleInactive
			}
		}
	}
	if dreamRunbookErrata(p) && !dreamActiveRunbook(repoDir, p.Target) {
		return p.Target, DreamStaleInactive
	}
	if p.Kind == dreamKindLessons && lessonsStale(repoDir, p) {
		return lessonsID(p.Target), DreamStaleChanged
	}
	for _, id := range slices.Sorted(maps.Keys(p.NoteHashes)) {
		if n, err := store.LoadNote(repoDir, id); err != nil || n.State != domain.NoteActive {
			return id, DreamStaleInactive
		}
		if h, err := store.ReviewContentHash(repoDir, "note", id); err != nil || h != p.NoteHashes[id] {
			return id, DreamStaleChanged
		}
	}
	if p.Kind == dreamKindTrigger {
		if n, err := store.LoadNote(repoDir, p.Target); err != nil || !slices.Equal(n.When, p.WhenBefore) || !slices.Equal(n.Components, p.ComponentsBefore) {
			return p.Target, DreamStaleChanged
		}
		if moveTakesHelped(repoDir, projDir, p) {
			return p.Target, DreamStaleHelped
		}
	}
	if p.Kind == dreamKindConflict {
		for _, s := range p.Sides {
			if dreamNoteID.MatchString(s.ID) {
				continue // its hash was checked above
			}
			text, ok := dreamSideText(repoDir, projDir, s.ID)
			if !ok {
				return s.ID, DreamStaleInactive
			}
			if !dreamQuoted(text, s.Quote) {
				return s.ID, DreamStaleChanged
			}
		}
	}
	if p.Kind == dreamKindCheck && !project.FeaturesEnabled(projDir) {
		return p.Target, DreamStaleNoFlow
	}
	if card := dreamCheckWaits(repoDir, p); card != "" {
		return card, DreamStaleCheck
	}
	for _, e := range p.Proof {
		if e.Entity == "" {
			continue
		}
		if text, ok := dreamEntityText(repoDir, e.Entity); !ok || !strings.Contains(strings.ReplaceAll(text, "\r\n", "\n"), e.Text) {
			return e.Entity, DreamStaleChanged
		}
	}
	return "", ""
}

// DreamStaleText is why in words, for the command line and the refusal.
func DreamStaleText(note, why string) string {
	switch why {
	case DreamStaleInactive:
		return note + " is no longer active"
	case DreamStaleCheck:
		return "the check of " + note + " is not done: until then the note is what protects the rule"
	case DreamStaleNoFlow:
		return "the feature flow is off: a check is a card"
	case DreamStaleHelped:
		return note + " has since helped in a context the move drops"
	}
	return note + " changed after the pass"
}

// dreamStillOpen is an error unless list still holds p as open: somebody may
// have decided it since it was read.
func dreamStillOpen(list []store.DreamProposal, p store.DreamProposal) error {
	for _, q := range list {
		if q.N != p.N {
			continue
		}
		if q.Status != store.DreamOpen {
			return fmt.Errorf("%w: %s is %s; nothing was changed", ErrDreamDecided, DreamLabel(p), q.Status)
		}
		return nil
	}
	return fmt.Errorf("%w: %s", ErrDreamUnknown, DreamLabel(p))
}

// checkDreamStale is what the write of an accept runs inside the backend lock,
// on the backend's latest state: the proposal is still open and still holds. A
// personal one writes nothing there.
func checkDreamStale(repoDir, projDir string, p store.DreamProposal) func() error {
	return func() error {
		if p.Scope != "personal" {
			list, err := store.LoadDreamProposals(repoDir)
			if err != nil {
				return err
			}
			if err := dreamStillOpen(list, p); err != nil {
				return err
			}
		}
		if err := dreamCheckUnread(repoDir, p); err != nil {
			return fmt.Errorf("%w: the cards of the checks could not be read (%v); nothing was changed — run 'cerne pull' and accept it again", ErrDreamStale, err)
		}
		if note, why := DreamStale(repoDir, projDir, p); why == DreamStaleCheck {
			// The proposal holds again once the card is done: not one to reject.
			return fmt.Errorf("%w: %s; nothing was changed — accept it after %s is done, or once that card is rejected", ErrDreamStale, DreamStaleText(note, why), note)
		} else if why == DreamStaleNoFlow { // turned off since the accept began
			return fmt.Errorf("%w; nothing was changed", ErrFeaturesDisabled)
		} else if why != "" {
			return fmt.Errorf("%w: %s; nothing was changed — reject it with 'cerne dream reject %s'", ErrDreamStale, DreamStaleText(note, why), DreamLabel(p))
		}
		return nil
	}
}

// CheckHumanDreamDecision refuses an agent actor on accepting or rejecting a
// dream proposal: changing the notes from what the sessions showed is a
// person's call (F-0618). Passes when no agent is declared.
func CheckHumanDreamDecision() error {
	if isAgentActor(actorEnv()) {
		return fmt.Errorf("%w: accepting or rejecting a dream proposal is a human act — ask a human to run it in their own terminal%s", ErrHumanGate, humanEscape)
	}
	return nil
}

// ParseDreamRef reads a proposal reference: "4" (or "#4") is number 4 of the
// project's queue, "p4" number 4 of this machine's personal one. The two queues
// number apart: the backend does not know the personal ones.
func ParseDreamRef(ref string) (n int, personal bool, err error) {
	s := strings.TrimPrefix(strings.TrimSpace(ref), "#")
	if rest, ok := strings.CutPrefix(s, "p"); ok {
		s, personal = rest, true
	}
	if n, err = strconv.Atoi(s); err != nil || n < 1 {
		return 0, false, fmt.Errorf("%q is not a proposal number: use 4 for the project's queue or p4 for the personal one (see 'cerne dream pending')", ref)
	}
	return n, personal, nil
}

// DreamLabel is the reference of a proposal as `cerne dream pending` prints it:
// 4 for the project's queue, p4 for the personal one.
func DreamLabel(p store.DreamProposal) string {
	if p.Scope == "personal" {
		return "p" + strconv.Itoa(p.N)
	}
	return strconv.Itoa(p.N)
}

// dreamQueues is every proposal, open or decided: the project's, then this
// machine's personal ones.
func dreamQueues(repoDir, cacheDir string) ([]store.DreamProposal, error) {
	proj, err := store.LoadDreamProposals(repoDir)
	if err != nil {
		return nil, err
	}
	pers, err := store.LoadPersonalDream(cacheDir)
	if err != nil {
		return nil, err
	}
	return append(proj, pers...), nil
}

// DreamPending is the open proposals of both queues, by number.
func DreamPending(repoDir, cacheDir string) ([]store.DreamProposal, error) {
	all, err := dreamQueues(repoDir, cacheDir)
	return openDreams(all), err
}

// openDreams is the ones of all that wait for a decision.
func openDreams(all []store.DreamProposal) []store.DreamProposal {
	var open []store.DreamProposal
	for _, p := range all {
		if p.Status == store.DreamOpen {
			open = append(open, p)
		}
	}
	// the project's queue first, then this machine's; each by its own number
	slices.SortStableFunc(open, func(a, b store.DreamProposal) int {
		if pa, pb := a.Scope == "personal", b.Scope == "personal"; pa != pb {
			if pa {
				return 1
			}
			return -1
		}
		return a.N - b.N
	})
	return open
}

// DreamAccepted is what accepting a proposal did.
type DreamAccepted struct {
	Proposal  store.DreamProposal
	ID        string // the note created, changed or retired, or the runbook
	Note      string // a runbook of a note that mixed: the shorter note it left (F-0734)
	Diff      string // an instruction proposal: the change made to the file
	Keep      string // a contradiction: the side that holds, and Lost the other
	Lost      string
	Also      string   // the second note of "each in its case" (F-0740)
	Record    []string // and the commands that record a new decision, after it
	Edit      string   // a contradiction a decision or a file lost: what the person changes there (F-0735)
	MemoryDir string   // a personal proposal: where the agent's memory lives, "" when not found
}

// findOpenDream is proposal n of either queue; personal says which. A
// proposal already decided is ErrDreamDecided.
func findOpenDream(repoDir, cacheDir, ref string) (p store.DreamProposal, personal bool, err error) {
	n, personal, err := ParseDreamRef(ref)
	if err != nil {
		return p, false, err
	}
	var list []store.DreamProposal
	if personal {
		list, err = store.LoadPersonalDream(cacheDir)
	} else {
		list, err = store.LoadDreamProposals(repoDir)
	}
	if err != nil {
		return p, personal, err
	}
	for _, q := range list {
		if q.N != n {
			continue
		}
		if q.Status != store.DreamOpen {
			return q, personal, fmt.Errorf("%w: %s is %s", ErrDreamDecided, ref, q.Status)
		}
		return q, personal, nil
	}
	return p, personal, fmt.Errorf("%w: %s", ErrDreamUnknown, ref)
}

// AcceptDream applies proposal n by the operation of its kind and closes it:
// a new note, an erratum, a replacement, a merge or a retirement for the
// project's proposals; the quoted line replaced in the working tree, with no
// commit, for an instruction; nothing written for a personal one, whose text
// the caller prints with the agent's memory folder (F-0618). The decision is a
// dream.accepted event on the note it made or changed, carrying the proposal
// number and the sessions it came from. module is the one of the card a check
// opens, as the person says it; "" leaves it to what the note says (B-0169), and
// so does capability (B-0170).
func AcceptDream(repoDir, projDir, cacheDir string, instr []lint.InstructionFile, ref, keep, module, capability string) (DreamAccepted, error) {
	got, err := acceptDream(repoDir, projDir, cacheDir, instr, ref, keep, module, capability)
	if err != nil {
		var each []string // the sides of an "each in its case" that did not apply
		if p := got.Proposal; p.Kind == dreamKindConflict && keep == dreamKeepBoth && len(p.Sides) == 2 {
			each = []string{p.Sides[0].ID, p.Sides[1].ID}
		}
		return got, dreamAcceptError(err, strings.TrimPrefix(strings.TrimSpace(ref), "#"), got.Proposal.Kind, each...)
	}
	return got, nil
}

func acceptDream(repoDir, projDir, cacheDir string, instr []lint.InstructionFile, ref, keep, module, capability string) (DreamAccepted, error) {
	p, personal, err := findOpenDream(repoDir, cacheDir, ref)
	if err != nil {
		return DreamAccepted{}, err
	}
	got := DreamAccepted{Proposal: p}
	if module != "" && p.Kind != dreamKindCheck {
		return got, fmt.Errorf("--module is of the card a check opens and proposal %s is of kind %q; nothing was changed", ref, p.Kind)
	}
	if capability != "" && p.Kind != dreamKindCheck {
		return got, fmt.Errorf("--capability is of the card a check opens and proposal %s is of kind %q; nothing was changed", ref, p.Kind)
	}
	var winner, loser store.DreamSide // the two sides of a contradiction
	sized := p                        // what the accept does to the notes
	each := p.Kind == dreamKindConflict && keep == dreamKeepBoth && DreamHasEachCase(p)
	if each {
		got.Keep = keep
	} else if p.Kind == dreamKindConflict {
		if winner, loser, err = dreamKept(p, keep); err != nil {
			return got, err
		}
		if dreamNoteID.MatchString(loser.ID) {
			sized.Kind, sized.Target = "supersede", loser.ID
		}
		got.Keep, got.Lost = winner.ID, loser.ID
	} else if keep != "" {
		return got, fmt.Errorf("%w: --keep takes a side of a contradiction and proposal %s is of kind %q; nothing was changed", ErrDreamKeep, ref, p.Kind)
	}
	var cards, comps []string // a proposal that retires or edits an instruction links nothing
	if p.Kind != "retire" && p.Kind != "instruction" && p.Kind != dreamKindLessons && !dreamRunbookErrata(p) && !personal {
		cards, comps = dreamCardsOf(repoDir, p)
	}
	reason := firstNonEmpty(p.Reason, fmt.Sprintf("dream proposal %s", DreamLabel(p)))
	check := checkDreamStale(repoDir, projDir, p)
	size := dreamSizeBefore(repoDir, sized)
	var inLock func() error // what closing checks when the accept wrote nothing else
	switch {
	case personal:
		got.MemoryDir, _ = HarvestMemoryDir(projDir, "")
	case p.Kind == "new":
		in := noteInput{title: firstNonEmpty(p.Title, dreamTitle(p.Text)), body: p.Text, informs: cards, components: comps}
		in.by = docAuthor(projDir) // outside the backend lock (F-0621)
		var note store.Note
		err := mutateAndSnapshot(repoDir, projDir, true, func() (string, error) {
			if err := check(); err != nil {
				return "", err
			}
			var err error
			if note, err = createNoteLocked(repoDir, in); err != nil {
				return "", err
			}
			return fmt.Sprintf("cerne: create %s (%s)", note.ID, note.Title), nil
		})
		if err != nil {
			return got, err
		}
		got.ID = note.ID
	case each: // both texts and the decision are one commit
		if got.ID, got.Also, got.Edit, got.Record, err = acceptDreamEachCase(repoDir, projDir, p, reason, check); err != nil {
			return got, err
		}
		got.Proposal.Status = store.DreamAccepted
		return got, nil
	case p.Kind == dreamKindCheck: // the card, the link and the decision are one commit
		if got.ID, err = acceptDreamCheck(repoDir, projDir, p, module, capability, check); err != nil {
			return got, err
		}
		got.Proposal.Status = store.DreamAccepted
		return got, nil
	case p.Kind == dreamKindLessons: // the page and the decision are one commit
		err := mutateAndSnapshot(repoDir, projDir, true, func() (string, error) {
			if err := check(); err != nil {
				return "", err
			}
			if err := writeLessons(repoDir, p); err != nil {
				return "", err
			}
			return writeDreamDecision(repoDir, p, store.DreamAccepted, "", lessonsID(p.Target), nil)
		})
		if err != nil {
			return got, err
		}
		got.ID, got.Proposal.Status = lessonsID(p.Target), store.DreamAccepted
		return got, nil
	case p.Kind == "errata":
		if _, err := addErrataLinked(repoDir, projDir, p.Target, p.Text, EventActor(), nil, false, cards, check); err != nil {
			return got, err
		}
		got.ID = p.Target
	case p.Kind == "supersede":
		_, succ, err := supersedeNotes(repoDir, projDir, []string{p.Target}, p.Title, p.Text, p.Gist, reason, false, false, cards, check, false)
		if err != nil {
			return got, err
		}
		got.ID = succ.ID
	case p.Kind == "merge":
		_, succ, err := mergeNotes(repoDir, projDir, strings.Split(p.Target, ","), p.Title, p.Text, p.Gist, reason, false, cards, check, false)
		if err != nil {
			return got, err
		}
		got.ID = succ.ID
	case p.Kind == "retire":
		by := "" // a repeated note points at the one that stays (F-0724)
		if p.Why == dreamWhyDuplicate && len(p.Proof) > 0 {
			by = p.Proof[0].Note
		}
		if _, err := transitionNote(repoDir, projDir, p.Target, by, reason, check, false); err != nil {
			return got, err
		}
		got.ID = p.Target
	case p.Kind == dreamKindRunbook:
		if got.ID, got.Note, err = acceptDreamRunbook(repoDir, projDir, p, check, cards, comps); err != nil {
			return got, err
		}
	case p.Kind == dreamKindTrigger:
		if err := moveNote(repoDir, projDir, p, check); err != nil {
			return got, err
		}
		got.ID = p.Target
	case p.Kind == dreamKindConflict && dreamNoteID.MatchString(loser.ID):
		// The note that lost becomes what the side that holds says of it.
		_, succ, err := supersedeNotes(repoDir, projDir, []string{loser.ID}, "", winner.Other, winner.Gist, winner.ID+" holds: "+reason, false, false, nil, check, false)
		if err != nil {
			return got, err
		}
		got.ID = succ.ID
	case p.Kind == dreamKindConflict:
		got.Edit, inLock = dreamConflictEdit(repoDir, projDir, winner, loser), check
	case p.Kind == "instruction":
		inLock = func() error { // the file is written only while the proposal is open
			if err := check(); err != nil || got.Diff != "" {
				return err
			}
			var err error
			got.Diff, err = replaceInstructionLine(projDir, instr, p)
			return err
		}
	default:
		return got, fmt.Errorf("proposal %s has the kind %q, which this cerne does not apply", ref, p.Kind)
	}
	// The size is of the notes: of a runbook proposal, the shorter note it left.
	wrote := got.ID
	if p.Kind == dreamKindRunbook || dreamRunbookErrata(p) {
		wrote = got.Note
	}
	fields := size.after(repoDir, sized.Kind, wrote)
	if p.Kind == dreamKindConflict {
		if fields == nil {
			fields = map[string]string{}
		}
		fields["keep"] = keep
	}
	if got.Note != "" {
		fields["note"] = got.Note
	}
	if p.Kind == "retire" && p.Why != "" {
		fields["why"] = p.Why // the results count the notes a check made leave (F-0736)
	}
	if err := closeDream(repoDir, projDir, cacheDir, p, personal, store.DreamAccepted, "", got.ID, fields, inLock); err != nil {
		if inLock != nil && got.Diff == "" {
			return got, err // nothing was applied
		}
		return got, fmt.Errorf("proposal %s was applied, but closing it failed: %w", ref, err)
	}
	got.Proposal.Status = store.DreamAccepted
	return got, nil
}

// acceptDreamEachCase replaces each note of a contradiction with its own text,
// the case in which it holds included, and closes the proposal, all in one
// commit: a failure on the way commits nothing (F-0740). edit is what a person
// changes in the side that is a decision or a file.
func acceptDreamEachCase(repoDir, projDir string, p store.DreamProposal, reason string, check func() error) (id, also, edit string, record []string, err error) {
	by := docAuthor(projDir) // outside the backend lock (F-0621)
	var notes []store.DreamSide
	var pair, ids []string
	var file *store.DreamSide // the side that is not a note
	for _, s := range p.Sides {
		if dreamNoteID.MatchString(s.ID) {
			notes, pair = append(notes, s), append(pair, s.ID)
		} else {
			file = &s
		}
	}
	err = mutateAndSnapshot(repoDir, projDir, true, func() (string, error) {
		if err := check(); err != nil {
			return "", err
		}
		ids = nil // a lost id race runs this again
		var size dreamSize
		renamed := map[string]string{}
		var made []store.Note
		for _, s := range notes {
			old, err := dreamNoteText(repoDir, s.ID)
			size.unread = size.unread || err != nil
			size.before += utf8.RuneCountInString(old)
			// The two were kept side by side: neither new one is a repeat of the other.
			_, succ, _, err := writeSuccessor(repoDir, []string{s.ID}, "", s.Own.Text, s.Own.Gist, "each in its case: "+reason, false, false, true, nil, by, false, append(slices.Clone(pair), ids...)...)
			if err != nil {
				return "", err
			}
			ids, made = append(ids, succ.ID), append(made, succ)
			renamed[s.ID] = succ.ID
		}
		// Only now are both new ids known: a text that cites a note it replaces
		// cites its successor.
		rename := func(text string) string {
			return domain.ReplaceLocalIDs(citedNoteID, text, func(id string) string { return cmp.Or(renamed[id], id) })
		}
		after := 0
		for i, succ := range made {
			succ.Title, succ.Gist = rename(succ.Title), rename(succ.Gist)
			if err := store.SaveNote(repoDir, succ); err != nil {
				return "", err
			}
			body := rename(notes[i].Own.Text)
			if err := writeNoteBody(repoDir, succ.ID, succ.Title, body); err != nil {
				return "", err
			}
			after += utf8.RuneCountInString(strings.TrimSpace(body))
		}
		if file != nil {
			edit, record = dreamEachEdit(repoDir, projDir, *file, rename(file.Own.Text), rename)
		}
		n := strconv.Itoa(len(ids))
		fields := map[string]string{"keep": dreamKeepBoth, "created": strings.Join(ids, ","), "notes_out": n, "notes_in": n}
		if !size.unread {
			fields["chars_before"], fields["chars_after"] = strconv.Itoa(size.before), strconv.Itoa(after)
		}
		return writeDreamDecision(repoDir, p, store.DreamAccepted, "", ids[0], fields)
	})
	if err != nil {
		return "", "", "", nil, err
	}
	if len(ids) > 1 {
		also = ids[1]
	}
	return ids[0], also, edit, record, nil
}

// RejectDream closes proposal n without changing anything.
func RejectDream(repoDir, projDir, cacheDir string, ref, reason string) (store.DreamProposal, error) {
	p, personal, err := findOpenDream(repoDir, cacheDir, ref)
	if err != nil {
		return p, err
	}
	if err := closeDream(repoDir, projDir, cacheDir, p, personal, store.DreamRejected, strings.TrimSpace(reason), "", nil, nil); err != nil {
		return p, err
	}
	p.Status, p.RejectReason = store.DreamRejected, strings.TrimSpace(reason)
	p.DecidedBy = EventActor()
	return p, nil
}

// closeDream records the decision: in the cache for a personal proposal, with
// no backend write; otherwise in the backend's queue and event log.
func closeDream(repoDir, projDir, cacheDir string, p store.DreamProposal, personal bool, status, reason, entity string, size map[string]string, check func() error) error {
	if personal {
		list, err := store.LoadPersonalDream(cacheDir)
		if err != nil {
			return err
		}
		if err := decideDreamIn(list, p, status, reason); err != nil {
			return err
		}
		return store.SavePersonalDream(cacheDir, list)
	}
	return mutateAndSnapshot(repoDir, projDir, true, func() (string, error) {
		if check != nil {
			if err := check(); err != nil {
				return "", err
			}
		}
		return writeDreamDecision(repoDir, p, status, reason, entity, size)
	})
}

// decideDreamIn closes p in list, when it is still open there.
func decideDreamIn(list []store.DreamProposal, p store.DreamProposal, status, reason string) error {
	if err := dreamStillOpen(list, p); err != nil {
		return err
	}
	for i := range list {
		if list[i].N == p.N {
			list[i].Status, list[i].DecidedAt, list[i].DecidedBy, list[i].RejectReason = status, time.Now().UTC(), EventActor(), reason
		}
	}
	return nil
}

// writeDreamDecision writes the decision of a project proposal, queue and
// event, inside the caller's backend lock, and returns the commit message.
func writeDreamDecision(repoDir string, p store.DreamProposal, status, reason, entity string, size map[string]string) (string, error) {
	list, err := store.LoadDreamProposals(repoDir)
	if err != nil {
		return "", err
	}
	if err := decideDreamIn(list, p, status, reason); err != nil {
		return "", err
	}
	if err := store.SaveDreamProposals(repoDir, list); err != nil {
		return "", err
	}
	payload := map[string]string{"dream_proposal": strconv.Itoa(p.N), "kind": p.Kind}
	if status == store.DreamAccepted {
		payload["dream_sessions"] = strings.Join(p.Sessions, ",")
		maps.Copy(payload, size)
	} else if reason != "" {
		payload["reason"] = reason
	}
	if p.Target != "" {
		payload["target"] = p.Target
	}
	if entity == "" {
		entity = "dream"
	}
	if err := store.AppendEvent(repoDir, domain.NewEvent(entity, "dream."+status, payload, EventActor())); err != nil {
		return "", err
	}
	return fmt.Sprintf("cerne: dream #%d %s", p.N, status), nil
}

// dreamSize is what an accept does to the active notes (F-0731): how many
// leave and enter, and the characters of their text before and after.
type dreamSize struct {
	out, in, before int
	unread          bool // a text did not open: no size is written, never 0
}

// dreamSizeBefore is read before the accept changes anything.
func dreamSizeBefore(repoDir string, p store.DreamProposal) dreamSize {
	var z dreamSize
	switch p.Kind {
	case "new":
		z.in = 1
		return z
	case "supersede", "merge":
		z.in = 1
	case dreamKindRunbook:
		if p.Target == "" {
			return z // no note left or changed
		}
		if p.Keeps != "" {
			z.in = 1
		}
	case "errata":
		if dreamRunbookErrata(p) {
			return z // no note changes
		}
	case "retire":
	default:
		return z // an instruction touches no note
	}
	for _, id := range strings.Split(p.Target, ",") {
		text, err := dreamNoteText(repoDir, id)
		z.unread = z.unread || err != nil
		z.before += utf8.RuneCountInString(text)
		if p.Kind != "errata" {
			z.out++
		}
	}
	return z
}

// after is the fields of the accept's event: id is the note made or changed. A
// move changes no text, so it has no size.
func (z dreamSize) after(repoDir, kind, id string) map[string]string {
	if kind == dreamKindTrigger || kind == dreamKindConflict {
		return nil
	}
	n := 0
	if kind != "retire" && kind != "instruction" && id != "" {
		text, err := dreamNoteText(repoDir, id)
		z.unread = z.unread || err != nil
		n = utf8.RuneCountInString(text)
	}
	fields := map[string]string{"notes_out": strconv.Itoa(z.out), "notes_in": strconv.Itoa(z.in)}
	if !z.unread {
		fields["chars_before"], fields["chars_after"] = strconv.Itoa(z.before), strconv.Itoa(n)
	}
	return fields
}

// dreamTitle is the first line of text, cut to a title's length.
func dreamTitle(text string) string {
	line, _, _ := strings.Cut(strings.TrimSpace(text), "\n")
	r := []rune(strings.TrimSpace(strings.TrimLeft(line, "# ")))
	if len(r) > 80 {
		r = r[:80]
	}
	return string(r)
}

// replaceInstructionLine swaps the first line of the instruction file that is
// the proposal's quoted line for its text, in the working tree and without a
// commit, and returns the change as a diff. A file the lint does not know, or
// a line no longer in it, is ErrDreamLineGone and nothing changes.
func replaceInstructionLine(projDir string, instr []lint.InstructionFile, p store.DreamProposal) (string, error) {
	if !slices.ContainsFunc(instr, func(f lint.InstructionFile) bool { return f.Path == p.Target && !f.Symlink }) {
		return "", fmt.Errorf("%w: %s is not an instruction file of this project", ErrDreamLineGone, p.Target)
	}
	path := filepath.Join(projDir, filepath.FromSlash(p.Target))
	raw, err := os.ReadFile(path)
	if err != nil {
		return "", fmt.Errorf("%w: %v", ErrDreamLineGone, err)
	}
	lines := strings.Split(string(raw), "\n")
	for i, l := range lines {
		if strings.TrimSuffix(l, "\r") != p.Line {
			continue
		}
		cr := ""
		if strings.HasSuffix(l, "\r") {
			cr = "\r"
		}
		lines[i] = p.Text + cr
		if err := os.WriteFile(path, []byte(strings.Join(lines, "\n")), 0o644); err != nil {
			return "", err
		}
		return fmt.Sprintf("--- %s\n+++ %s\n@@ line %d @@\n-%s\n+%s\n", p.Target, p.Target, i+1, p.Line, p.Text), nil
	}
	return "", fmt.Errorf("%w: %s no longer has %q", ErrDreamLineGone, p.Target, p.Line)
}

// DreamCurrent is the text a proposal would change, for a screen to show it
// beside the proposed one: the body of the note an erratum, a replacement or a
// retirement targets, the bodies of the notes of a merge, the quoted line of an
// instruction as the file has it now ("" when it is gone). "" for a new note
// and for a personal proposal. The pass over the notes read them whole, so its
// proposals show the errata too (F-0724).
func DreamCurrent(repoDir string, instr []lint.InstructionFile, p store.DreamProposal) string {
	note := store.LoadNoteContent
	if p.From == store.DreamFromNotes {
		note = dreamNoteText
	}
	if dreamRunbookErrata(p) {
		body, _ := store.LoadRunbookContent(repoDir, p.Target)
		return body
	}
	switch p.Kind {
	case "errata", "supersede", "retire", dreamKindRunbook:
		if p.Target == "" {
			return "" // a runbook of the sessions replaces nothing
		}
		body, _ := note(repoDir, p.Target)
		return body
	case "merge":
		var parts []string
		for _, id := range strings.Split(p.Target, ",") {
			if body, err := note(repoDir, id); err == nil {
				parts = append(parts, id+"\n"+body)
			}
		}
		return strings.Join(parts, "\n\n---\n\n")
	case dreamKindLessons:
		page, _ := LessonsPageOf(repoDir, p.Target)
		return page.Text
	case "instruction":
		if dreamInstructionLine(instr, p.Target, p.Line) {
			return p.Line
		}
	}
	return ""
}

// dreamCardsOf is the cards a proposal cites that still exist in the backend,
// and the components the proposal names that the project uses (F-0698): the
// cards' own components say what each card was about, not what the lesson is.
func dreamCardsOf(repoDir string, p store.DreamProposal) (cards, comps []string) {
	for _, s := range p.Sessions {
		id, ok := strings.CutPrefix(s, cardSource)
		if !ok || slices.Contains(cards, id) {
			continue
		}
		if _, err := store.LoadFeature(repoDir, id); err == nil {
			cards = append(cards, id)
		}
	}
	if len(p.Components) == 0 {
		return cards, nil
	}
	use, _ := ComponentUsage(repoDir) // unreadable: no component, never a wrong one
	for _, c := range p.Components {
		if use[c] != nil {
			comps = append(comps, c)
		}
	}
	return cards, comps
}

var cardIDInText = regexp.MustCompile(`F-[0-9]+`)

// citedNoteID is a whole note id in a text: N-0002 is not in N-00021.
var citedNoteID = regexp.MustCompile(`\bN-[0-9]+\b`)

// dreamRefused is a refusal of the notes' rules as the accept of a proposal
// says it: they advise flags, which 'cerne dream accept' does not have.
type dreamRefused struct {
	msg string
	err error
}

func (e *dreamRefused) Error() string { return e.msg }
func (e *dreamRefused) Unwrap() error { return e.err }

// dreamAcceptError is err as the accept of proposal ref says it. each is the two
// sides of a contradiction answered "both" (F-0740).
func dreamAcceptError(err error, ref, kind string, each ...string) error {
	if len(Refusals(err)) > 1 {
		return err // F-0775: one sentence about one problem would hide the rest
	}
	var similar *SimilarExistsError
	var why, taken string // taken: the live items whose title the accept ran into
	switch {
	case errors.As(err, &similar):
		var ids []string
		for _, m := range similar.Live {
			ids = append(ids, m.ID)
		}
		taken = strings.Join(ids, ", ")
		why = "the title it writes is like the one of " + taken
	case errors.Is(err, ErrDuplicateTitle):
		taken = cardIDInText.FindString(err.Error())
		why = "a live card already has the title of the one it would open: " + taken
	case errors.Is(err, ErrNearComponent):
		why = "a component it writes is close to one the project already uses (see 'cerne tags')"
	case errors.Is(err, domain.ErrForbidNotGlossary):
		why = "the note it writes would hold forbidden words without being a glossary term"
	case each != nil && errors.Is(err, domain.ErrForbidOtherTerm):
		why = err.Error()
	default:
		return err
	}
	// A rejected contradiction does not come back, and the other answers may
	// still apply (F-0740).
	if each != nil {
		return &dreamRefused{fmt.Sprintf("proposal %s cannot be applied with --keep both: %s; nothing was changed — 'cerne dream accept %s --keep %s' and 'cerne dream accept %s --keep %s' are still open", ref, why, ref, each[0], ref, each[1]), err}
	}
	// The other item closes some day, and a reject of a check is for good.
	if kind == dreamKindCheck && taken != "" {
		return &dreamRefused{fmt.Sprintf("proposal %s cannot be applied yet: %s; nothing was changed — accept it again once %s closes, or, if %s already covers the rule, reject it with 'cerne dream reject %s'", ref, why, taken, taken, ref), err}
	}
	return &dreamRefused{fmt.Sprintf("proposal %s cannot be applied: %s; nothing was changed — reject it with 'cerne dream reject %s'", ref, why, ref), err}
}
