package app

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/henriquesakata/cerne/internal/doccheck"
	"github.com/henriquesakata/cerne/internal/domain"
	"github.com/henriquesakata/cerne/internal/gitback"
	"github.com/henriquesakata/cerne/internal/store"
)

// ErrNoteNotActive: a write that only applies to an active note met a superseded one.
var ErrNoteNotActive = errors.New("note is not active")

// NoteOutcome reports a note transition that was applied and synced.
type NoteOutcome struct {
	ID   string
	From domain.NoteState
	To   domain.NoteState
}

// CreateNote mints a new active note in the backend clone at repoDir: validates
// each --informs target (F-/D-) exists, allocates the next N- id, persists the
// entity, writes the note body (from body, or a minimal stub when empty),
// appends the note.created event, commits+pushes the backend and refreshes the
// docs.lock snapshot in projDir. An empty body yields a scaffold that reads as a
// stub (doccheck.HasRealContent false) until the author fills it.
//
// A live note with a similar title refuses the creation (F-0324, same guard as
// feature new); force overrides it and records guard=forced on note.created.
//
// durable (F-0249) marks the note as reviewed-durable at birth, so lint's
// stale-note never flags it: knowledge that does not expire with a feature
// (domain vocabulary, rejected scope) would otherwise need a second KeepNote —
// a whole extra commit+push to set one bool.
//
// when (F-0457) are the note's declared triggers and gist (F-0459) its
// one-line gist ("" for none), validated with the tags: an invalid one aborts
// before any side effect. questions (F-0742) are what the note answers.
func CreateNote(repoDir, projDir, title, body string, informs, facets, components, when []string, gist string, forbid []string, durable, force bool, questions ...string) (store.Note, error) {
	in := noteInput{title: title, body: body, informs: informs, facets: facets, components: components, when: when, gist: gist, forbid: forbid, durable: durable, force: force, questions: questions}
	return createNote(repoDir, projDir, in)
}

// CreateCandidateNote is CreateNote with the note born marked as a candidate
// for the linked base of that name (F-0767), in the same commit.
func CreateCandidateNote(repoDir, projDir, title, body string, informs, facets, components, when []string, gist string, forbid []string, force bool, base string, questions ...string) (store.Note, error) {
	ref, err := CandidateRef(projDir, base)
	if err != nil {
		return store.Note{}, err
	}
	return createNote(repoDir, projDir, noteInput{title: title, body: body, informs: informs, facets: facets, components: components, when: when, gist: gist, forbid: forbid, force: force, questions: questions, candidate: ref})
}

func createNote(repoDir, projDir string, in noteInput) (store.Note, error) {
	in.by = docAuthor(projDir) // outside the backend lock (F-0621)
	var n store.Note
	// Reads, id mint and writes run inside the backend lock's critical section
	// (F-0122): concurrent creations serialize instead of minting the same id.
	err := MutateAndSnapshot(repoDir, projDir, func() (string, error) {
		var err error
		if n, err = createNoteLocked(repoDir, in); err != nil {
			return "", err
		}
		return fmt.Sprintf("cerne: create %s (%s)", n.ID, n.Title), nil
	})
	if err != nil {
		return store.Note{}, err
	}
	return n, nil
}

// checkAlways refuses an agent actor that gives a note the condition always
// (F-0748): the note enters every card, which is a person's call.
func checkAlways(before, after []string) error {
	if slices.Contains(before, domain.TriggerAlways) || !slices.Contains(after, domain.TriggerAlways) {
		return nil
	}
	return CheckOwnerAct("giving a note the condition '" + domain.TriggerAlways + "', or a new text to one that has it,")
}

// noteInput is what a new note is made of, as the caller passed it.
type noteInput struct {
	title, body, gist                 string
	informs, facets, components, when []string
	forbid, questions                 []string
	fromIdea                          string
	durable, force                    bool
	by                                DocAuthor // who writes it, resolved before the lock (F-0621)
	candidate, origin                 *store.BaseRef
}

// createNoteLocked validates and writes a new note inside the caller's open
// backend critical section (it never takes the lock itself, as moveIdea): every
// validation and guard runs before the id mint, so a refusal writes nothing.
func createNoteLocked(repoDir string, in noteInput) (store.Note, error) {
	title, gist := strings.TrimSpace(in.title), in.gist
	if title == "" {
		return store.Note{}, fmt.Errorf("the note title cannot be empty")
	}
	// Validate/normalize tags before any side effect (NextID, save): an unknown
	// facet must abort without minting an id or writing a file.
	normFacets, err := domain.NormalizeFacets(in.facets)
	if err != nil {
		return store.Note{}, err
	}
	normComponents := domain.NormalizeComponents(in.components)
	normWhen, err := domain.NormalizeNoteTriggers(in.when)
	if err != nil {
		return store.Note{}, err
	}
	if err := checkNewNoteWhen(repoDir, normComponents, normWhen); err != nil {
		return store.Note{}, err
	}
	if gist != "" {
		if gist, err = domain.NormalizeGist(gist); err != nil {
			return store.Note{}, err
		}
	}
	questions, err := domain.NormalizeQuestions(in.questions)
	if err != nil {
		return store.Note{}, err
	}
	cleaned, err := validateInforms(repoDir, in.informs)
	if err != nil {
		return store.Note{}, err
	}
	// Duplicate guard (F-0324): before the id mint and any write.
	forced, err := guardNote(repoDir, title, nil, tagSet{normFacets, normComponents, cleaned}, in.force)
	if err != nil {
		return store.Note{}, err
	}
	// After the duplicate guard (E-0005): a duplicate is refused first, so
	// the --force a near component asks for is never given blind to it.
	if err := checkComponents(repoDir, normComponents, in.force); err != nil {
		return store.Note{}, err
	}
	normForbid, err := resolveForbid(repoDir, "", title, normComponents, in.forbid)
	if err != nil {
		return store.Note{}, err
	}
	id, err := store.NextID(repoDir, "N")
	if err != nil {
		return store.Note{}, err
	}
	now := time.Now().UTC()
	n := store.Note{
		ID:         id,
		Title:      title,
		Forbid:     normForbid,
		Questions:  questions,
		State:      domain.NoteActive,
		Informs:    cleaned,
		Facets:     normFacets,
		Components: normComponents,
		When:       normWhen,
		Gist:       gist,
		Durable:    in.durable,
		FromIdea:   in.fromIdea,
		ByAgent:    isAgentActor(EventActor()),
		CreatedAt:  now,
		UpdatedAt:  now,
	}
	n.CandidateFor, n.Origin = in.candidate, in.origin
	if err := store.SaveNote(repoDir, n); err != nil {
		return store.Note{}, err
	}
	if err := writeNoteBody(repoDir, id, title, in.body); err != nil {
		return store.Note{}, err
	}
	return n, noteCreated(repoDir, n, forced, in.by)
}

// noteCreated records the creation of n, and the mark it was born with.
func noteCreated(repoDir string, n store.Note, forced bool, by DocAuthor) error {
	payload := map[string]string{"title": n.Title}
	if forced {
		payload["guard"] = "forced"
	}
	if err := store.AppendEvent(repoDir, domain.NewEvent(n.ID, "note.created", withAuthor(payload, by), EventActor())); err != nil {
		return err
	}
	if n.CandidateFor == nil {
		return nil
	}
	return store.AppendEvent(repoDir, candidateEvent(n))
}

// resolveForbid validates a glossary note's forbid list (F-0550): it needs the
// glossary component, each word passes domain.NormalizeForbid, and no word may
// be the term of another active glossary note, nor the term itself be a word
// another one forbids. selfID is the note being written ("" for a new one), so
// it is not compared with itself. A note that is not glossary and has no list
// passes untouched.
func resolveForbid(repoDir, selfID, term string, components, forbid []string) ([]string, error) {
	if !slices.Contains(components, domain.GlossaryComponent) {
		if len(forbid) > 0 {
			return nil, fmt.Errorf("%w: add --component %s", domain.ErrForbidNotGlossary, domain.GlossaryComponent)
		}
		return nil, nil
	}
	norm, err := domain.NormalizeForbid(forbid, term)
	if err != nil {
		return nil, err
	}
	return norm, checkGlossaryCollision(repoDir, []string{selfID}, term, norm)
}

// checkGlossaryCollision refuses the term and words against the other active
// glossary notes (F-0550).
func checkGlossaryCollision(repoDir string, self []string, term string, words []string) error {
	all, err := store.LoadAllNotes(repoDir)
	if err != nil {
		return err
	}
	for _, o := range all {
		if slices.Contains(self, o.ID) || o.State != domain.NoteActive || !slices.Contains(o.Components, domain.GlossaryComponent) {
			continue
		}
		for _, w := range words {
			if strings.EqualFold(w, o.Title) {
				return fmt.Errorf("%w: %q is the term of %s", domain.ErrForbidOtherTerm, w, o.ID)
			}
		}
		for _, w := range o.Forbid {
			if strings.EqualFold(w, term) {
				return fmt.Errorf("%w: %q is a word %s forbids", domain.ErrForbidOtherTerm, term, o.ID)
			}
		}
	}
	return nil
}

// TransitionNote supersedes note id by note `by` in the backend clone at
// repoDir. Unlike a gated entity, `by` is OPTIONAL: with it, the successor note
// replaces id; without it, id is merely retired (still moved to superseded, no
// successor). It validates the flags, loads id (errors when missing, when by is
// the note itself, or when id is already terminal), validates by exists when
// given, applies the domain transition, persists state+superseded_by+reason,
// appends the note.superseded event and syncs the backend + docs.lock in projDir.
func TransitionNote(repoDir, projDir, id, by, reason string) (NoteOutcome, error) {
	return transitionNote(repoDir, projDir, id, by, reason, nil, false)
}

// errDryRun stops a note change after its last check and before its first
// write (F-0725 crit. 4).
var errDryRun = errors.New("dry run")

// CheckNoteTransition is TransitionNote's refusals with nothing written.
func CheckNoteTransition(repoDir, projDir, id, by, reason string) error {
	_, err := transitionNote(repoDir, projDir, id, by, reason, nil, true)
	return dryResult(err)
}

// CheckNoteSupersede is SupersedeNoteWithContent's refusals, or with merge
// MergeNotes', with nothing written and no id spent.
func CheckNoteSupersede(repoDir, projDir string, ids []string, title, body, gist, reason string, merge, force bool) error {
	var err error
	if merge {
		_, _, err = mergeNotes(repoDir, projDir, ids, title, body, gist, reason, force, nil, nil, true)
	} else {
		_, _, err = supersedeNotes(repoDir, projDir, ids, title, body, gist, reason, false, false, nil, nil, true)
	}
	return dryResult(err)
}

func dryResult(err error) error {
	if errors.Is(err, errDryRun) {
		return nil
	}
	return err
}

// transitionNote is TransitionNote with check, run first inside the backend
// lock when it is not nil, on the backend's latest state: its error writes
// nothing (F-0724).
func transitionNote(repoDir, projDir, id, by, reason string, check func() error, dry bool) (NoteOutcome, error) {
	var out NoteOutcome
	if strings.TrimSpace(reason) == "" {
		return out, fmt.Errorf("--reason is required")
	}
	err := mutateAndSnapshot(repoDir, projDir, check != nil, func() (string, error) {
		if check != nil {
			if err := check(); err != nil {
				return "", err
			}
		}
		n, err := store.LoadNote(repoDir, id)
		if errors.Is(err, store.ErrNotFound) {
			return "", fmt.Errorf("note %s not found in backend", id)
		}
		if err != nil {
			return "", err
		}
		if by != "" {
			if by == id {
				return "", fmt.Errorf("--by cannot be the note itself (%s)", id)
			}
			if _, err := store.LoadNote(repoDir, by); errors.Is(err, store.ErrNotFound) {
				return "", fmt.Errorf("note %s (--by) not found in backend", by)
			} else if err != nil {
				return "", err
			}
		}

		newState, err := domain.TransitionNote(n.State, domain.ActionSupersede)
		if err != nil {
			return "", err
		}
		if dry {
			return "", errDryRun
		}
		oldState := n.State
		if err := retireNote(repoDir, n, newState, by, reason); err != nil {
			return "", err
		}
		out = NoteOutcome{ID: id, From: oldState, To: newState}
		return fmt.Sprintf("cerne: supersede %s", id), nil
	})
	if err != nil {
		return NoteOutcome{}, err
	}
	return out, nil
}

// retireNote writes n out of the active notes into state, pointing at by, with
// its event. It runs inside the caller's commit.
func retireNote(repoDir string, n store.Note, state domain.NoteState, by, reason string) error {
	n.State, n.SupersededBy, n.Reason, n.UpdatedAt = state, by, reason, time.Now().UTC()
	if err := store.SaveNote(repoDir, n); err != nil {
		return err
	}
	return store.AppendEvent(repoDir, domain.NewEvent(n.ID, "note.superseded", map[string]string{"by": by, "reason": reason}, EventActor()))
}

// SupersedeNoteWithContent corrects note id with new content (F-0530): in one
// commit it creates the successor note with body and supersedes id by it. The
// successor's title is title, else the body's "# " heading, else id's own; it
// inherits id's facets, components, informs and when, not its gist (written for
// the old body): gist, normalized like CreateNote's, is the successor's own ("" for
// none). The duplicate guard skips id, so the correction may keep the title,
// and still refuses any other live similar note.
func SupersedeNoteWithContent(repoDir, projDir, id, title, body, gist, reason string) (NoteOutcome, store.Note, error) {
	outs, succ, err := supersedeNotes(repoDir, projDir, []string{id}, title, body, gist, reason, false, false, nil, nil, false)
	if err != nil {
		return NoteOutcome{}, store.Note{}, err
	}
	return outs[0], succ, nil
}

// supersedeNotes is the one commit behind SupersedeNoteWithContent and
// MergeNotes (F-0574): the successor of every note in ids, carrying the union
// of their tags, triggers and forbidden words. With merge, a note that is not
// active is refused by name, and the live references and active decisions
// informing one of the notes inform the successor too. check is transitionNote's.
func supersedeNotes(repoDir, projDir string, ids []string, title, body, gist, reason string, merge, force bool, link []string, check func() error, dry bool) ([]NoteOutcome, store.Note, error) {
	if strings.TrimSpace(reason) == "" {
		return nil, store.Note{}, fmt.Errorf("--reason is required")
	}
	if strings.TrimSpace(body) == "" {
		return nil, store.Note{}, fmt.Errorf("the successor's body cannot be empty")
	}
	if gist != "" {
		var err error
		if gist, err = domain.NormalizeGist(gist); err != nil {
			return nil, store.Note{}, err
		}
	}
	by := docAuthor(projDir) // outside the backend lock (F-0621)
	var outs []NoteOutcome
	var succ store.Note
	err := mutateAndSnapshot(repoDir, projDir, check != nil, func() (string, error) {
		if check != nil {
			if err := check(); err != nil {
				return "", err
			}
		}
		var msg string
		var err error
		// check is the dream's alone (F-0734).
		outs, succ, msg, err = writeSuccessor(repoDir, ids, title, body, gist, reason, merge, force, check != nil, link, by, dry)
		return msg, err
	})
	if err != nil {
		return nil, store.Note{}, err
	}
	return outs, succ, nil
}

// writeSuccessor is the writes of supersedeNotes, inside the caller's commit,
// with the commit's message. beside lets the successor resemble the notes the
// old ones already resembled: a person kept them side by side. So does pair,
// naming them (F-0740).
func writeSuccessor(repoDir string, ids []string, title, body, gist, reason string, merge, force, beside bool, link []string, by DocAuthor, dry bool, pair ...string) ([]NoteOutcome, store.Note, string, error) {
	var outs []NoteOutcome
	var olds []store.Note
	var facets, comps, informs, forbidAll, questions []string
	var whens [][]string
	union := func(dst *[]string, src []string) {
		for _, s := range src {
			if !slices.Contains(*dst, s) {
				*dst = append(*dst, s)
			}
		}
	}
	for _, id := range ids {
		old, err := store.LoadNote(repoDir, id)
		if errors.Is(err, store.ErrNotFound) {
			return nil, store.Note{}, "", fmt.Errorf("note %s not found in backend", id)
		}
		if err != nil {
			return nil, store.Note{}, "", err
		}
		if _, err := domain.TransitionNote(old.State, domain.ActionSupersede); err != nil {
			if merge {
				return nil, store.Note{}, "", fmt.Errorf("note %s is not active (it is %s): %w", id, old.State, err)
			}
			return nil, store.Note{}, "", err
		}
		olds = append(olds, old)
		union(&facets, old.Facets)
		union(&comps, old.Components)
		union(&informs, old.Informs)
		whens = append(whens, old.When)
		union(&forbidAll, old.Forbid)
		questions = append(questions, old.Questions...)
	}
	when := domain.UnionTriggers(whens...)
	if len(link) > 0 { // the successor also informs these (F-0698), in this commit
		cleaned, err := validateInforms(repoDir, link)
		if err != nil {
			return nil, store.Note{}, "", err
		}
		union(&informs, cleaned)
	}
	t := strings.TrimSpace(title)
	if t == "" {
		t = strings.TrimSpace(doccheck.BodyTitle([]byte(body)))
	}
	if t == "" {
		t = olds[0].Title
	}
	except := append(slices.Clone(ids), pair...)
	if beside {
		all, err := store.LoadAllNotes(repoDir)
		if err != nil {
			return nil, store.Note{}, "", err
		}
		for _, o := range olds {
			for _, n := range similarNotes(all, o.Title, ids) {
				except = append(slices.Clone(except), n.ID)
			}
		}
	}
	if _, err := guardNote(repoDir, t, except, tagSet{facets, comps, informs}, force); err != nil {
		return nil, store.Note{}, "", err
	}
	newID, err := store.NextID(repoDir, "N")
	if err != nil {
		return nil, store.Note{}, "", err
	}
	now := time.Now().UTC()
	// F-0550: the words carry over, minus the one that is now the term.
	forbid := slices.DeleteFunc(forbidAll, func(w string) bool { return strings.EqualFold(w, t) })
	if slices.Contains(comps, domain.GlossaryComponent) { // the successor is a term like a new one
		if err := checkGlossaryCollision(repoDir, ids, t, forbid); err != nil {
			return nil, store.Note{}, "", err
		}
	}
	if err := checkAlways(nil, when); err != nil { // a new text for every card is a person's call too
		return nil, store.Note{}, "", err
	}
	if dry {
		return nil, store.Note{}, "", errDryRun
	}
	succ := store.Note{ID: newID, Title: t, State: domain.NoteActive, Informs: informs, Facets: facets,
		Components: comps, When: when, Gist: gist, Forbid: forbid, CreatedAt: now, UpdatedAt: now, CandidateFor: sharedMark(olds)}
	// F-0742: the successor answers what the old notes answered, the first
	// QuestionsMax of them.
	if questions = domain.DedupeQuestions(questions); len(questions) > 0 {
		succ.Questions = questions[:min(len(questions), domain.QuestionsMax)]
	}
	if err := store.SaveNote(repoDir, succ); err != nil {
		return nil, store.Note{}, "", err
	}
	if err := writeNoteBody(repoDir, newID, t, body); err != nil {
		return nil, store.Note{}, "", err
	}
	if err := store.AppendEvent(repoDir, domain.NewEvent(newID, "note.created", withAuthor(map[string]string{"title": t}, by), EventActor())); err != nil {
		return nil, store.Note{}, "", err
	}
	for _, old := range olds {
		oldState := old.State
		old.State, old.SupersededBy, old.Reason, old.UpdatedAt = domain.NoteSuperseded, newID, reason, now
		if err := store.SaveNote(repoDir, old); err != nil {
			return nil, store.Note{}, "", err
		}
		if err := store.AppendEvent(repoDir, domain.NewEvent(old.ID, "note.superseded", map[string]string{"by": newID, "reason": reason}, EventActor())); err != nil {
			return nil, store.Note{}, "", err
		}
		if merge {
			if err := carryReferenceLinks(repoDir, old.ID, newID); err != nil {
				return nil, store.Note{}, "", err
			}
		}
		outs = append(outs, NoteOutcome{ID: old.ID, From: oldState, To: domain.NoteSuperseded})
	}
	return outs, succ, fmt.Sprintf("cerne: supersede %s by %s (%s)", strings.Join(ids, ", "), newID, t), nil
}

// sharedMark is the candidate mark all of olds carry, or nil (F-0767).
func sharedMark(olds []store.Note) *store.BaseRef {
	mark := olds[0].CandidateFor
	for _, o := range olds[1:] {
		if mark == nil || o.CandidateFor == nil || *o.CandidateFor != *mark {
			return nil
		}
	}
	return mark
}

// KeepNote marks note id as durable in the backend clone at repoDir: the note
// has been reviewed as durable team knowledge, so lint's stale-note rule no
// longer flags it even when every --informs target has concluded. It requires an
// active note (a superseded one is history), renews the review stamp on every
// call (F-0578), appends the note.kept event and syncs the backend + docs.lock
// in projDir.
func KeepNote(repoDir, projDir, id string) (store.Note, error) {
	var n store.Note
	err := MutateAndSnapshot(repoDir, projDir, func() (string, error) {
		var err error
		n, err = store.LoadNote(repoDir, id)
		if errors.Is(err, store.ErrNotFound) {
			return "", fmt.Errorf("note %s not found in backend", id)
		}
		if err != nil {
			return "", err
		}
		if n.State != domain.NoteActive {
			return "", fmt.Errorf("note %s is not active (it is %s) — keep only applies to an active note", id, n.State)
		}
		now := time.Now().UTC()
		n.Durable = true
		rv, err := newReview(repoDir, "note", id, now)
		if err != nil {
			return "", err
		}
		n.Review = rv // the latest keep, person or agent: the review line and its deadline (F-0578)
		if !rv.Agent {
			n.PersonReviewed = rv.ContentHash // F-0622: only a person's keep clears the mark
		}
		n.UpdatedAt = now
		if err := store.SaveNote(repoDir, n); err != nil {
			return "", err
		}
		ev := domain.NewEvent(id, "note.kept", map[string]string{}, EventActor())
		if err := store.AppendEvent(repoDir, ev); err != nil {
			return "", err
		}
		return fmt.Sprintf("cerne: keep %s (durable)", id), nil
	})
	if err != nil {
		return store.Note{}, err
	}
	return n, nil
}

// RetagNote sets the tag axes of a note, in any state, in the backend clone at repoDir.
// Each axis is replaced only when its set flag is true, so a caller can update
// facets without touching components (or clear an axis by passing an empty slice
// with set=true); state, durable, informs and the body are preserved. Facets are
// validated against the closed set before any write, so an unknown facet aborts
// leaving the note untouched. Appends note.retagged and syncs the backend +
// docs.lock in projDir.
func RetagNote(repoDir, projDir, id string, facets, components []string, setFacets, setComponents, force bool) (store.Note, error) {
	var n store.Note
	err := MutateAndSnapshot(repoDir, projDir, func() (string, error) {
		var err error
		n, err = store.LoadNote(repoDir, id)
		if errors.Is(err, store.ErrNotFound) {
			return "", fmt.Errorf("note %s not found in backend", id)
		}
		if err != nil {
			return "", err
		}
		before := n.Components
		if setFacets {
			nf, err := domain.NormalizeFacets(facets)
			if err != nil {
				return "", err // unknown facet: note untouched
			}
			n.Facets = nf
		}
		if setComponents {
			if err := setNoteComponents(repoDir, &n, components, force); err != nil {
				return "", err
			}
		}
		n.UpdatedAt = time.Now().UTC()
		if err := store.SaveNote(repoDir, n); err != nil {
			return "", err
		}
		ev := noteRetaggedEvent(n, before)
		if err := store.AppendEvent(repoDir, ev); err != nil {
			return "", err
		}
		return fmt.Sprintf("cerne: retag %s", id), nil
	})
	if err != nil {
		return store.Note{}, err
	}
	return n, nil
}

// setNoteComponents replaces n's components in memory, refusing what a retag
// refuses.
func setNoteComponents(repoDir string, n *store.Note, components []string, force bool) error {
	n.Components = domain.NormalizeComponents(components)
	if err := checkComponents(repoDir, n.Components, force); err != nil {
		return err
	}
	// F-0550: glossary and its forbid list move together.
	if !slices.Contains(n.Components, domain.GlossaryComponent) && len(n.Forbid) > 0 {
		return fmt.Errorf("%w: %s has forbidden words — empty the list first (cerne note forbid %s --clear)", domain.ErrForbidNotGlossary, n.ID, n.ID)
	}
	if slices.Contains(n.Components, domain.GlossaryComponent) && n.State == domain.NoteActive {
		return checkGlossaryCollision(repoDir, []string{n.ID}, n.Title, n.Forbid)
	}
	return nil
}

// noteRetaggedEvent records the tags of n; before is the components it had, so
// that a change of facets alone is not read as a change of place (F-0801).
func noteRetaggedEvent(n store.Note, before []string) domain.Event {
	return domain.NewEvent(n.ID, "note.retagged", map[string]string{
		"facets":            strings.Join(n.Facets, ","),
		"components":        strings.Join(n.Components, ","),
		"components_before": strings.Join(before, ","),
	}, EventActor())
}

func noteWhenEvent(n store.Note) domain.Event {
	return domain.NewEvent(n.ID, "note.when", map[string]string{"when": strings.Join(n.When, ",")}, EventActor())
}

// SetNoteForbid replaces the forbid list of an active glossary note in the
// backend clone at repoDir (F-0550); an empty list clears it. The words are
// validated like CreateNote's before any write; an unchanged list is a
// successful no-op with no commit. Appends note.forbid and syncs the backend +
// docs.lock in projDir.
func SetNoteForbid(repoDir, projDir, id string, words []string) (store.Note, error) {
	var n store.Note
	err := MutateAndSnapshot(repoDir, projDir, func() (string, error) {
		var err error
		n, err = store.LoadNote(repoDir, id)
		if errors.Is(err, store.ErrNotFound) {
			return "", fmt.Errorf("note %s not found in backend: %w", id, store.ErrNotFound)
		}
		if err != nil {
			return "", err
		}
		if n.State != domain.NoteActive {
			return "", fmt.Errorf("%w: note %s is %s — forbid only applies to an active note", ErrNoteNotActive, id, n.State)
		}
		if !slices.Contains(n.Components, domain.GlossaryComponent) { // even --clear: there is no list to set
			return "", fmt.Errorf("%w: %s has no %s component", domain.ErrForbidNotGlossary, id, domain.GlossaryComponent)
		}
		norm, err := resolveForbid(repoDir, id, n.Title, n.Components, words)
		if err != nil {
			return "", err
		}
		if slices.Equal(n.Forbid, norm) {
			return "", nil // unchanged: writes nothing, surfaces as ErrNothingToCommit
		}
		n.Forbid = norm
		n.UpdatedAt = time.Now().UTC()
		if err := store.SaveNote(repoDir, n); err != nil {
			return "", err
		}
		ev := domain.NewEvent(id, "note.forbid", map[string]string{"forbid": strings.Join(norm, ",")}, EventActor())
		if err := store.AppendEvent(repoDir, ev); err != nil {
			return "", err
		}
		return fmt.Sprintf("cerne: forbid %s", id), nil
	})
	if errors.Is(err, gitback.ErrNothingToCommit) {
		return n, nil
	}
	if err != nil {
		return store.Note{}, err
	}
	return n, nil
}

// SetNoteWhen replaces the declared triggers of an active note in the backend
// clone at repoDir (F-0457); an empty when clears them. Triggers are validated
// before any write, so an invalid one leaves the note untouched; an unchanged
// set is a successful no-op with no commit. Appends note.when and syncs the
// backend + docs.lock in projDir.
func SetNoteWhen(repoDir, projDir, id string, when []string) (store.Note, error) {
	norm, err := domain.NormalizeNoteTriggers(when)
	if err != nil {
		return store.Note{}, err
	}
	var n store.Note
	err = MutateAndSnapshot(repoDir, projDir, func() (string, error) {
		var err error
		n, err = store.LoadNote(repoDir, id)
		if errors.Is(err, store.ErrNotFound) {
			return "", fmt.Errorf("note %s not found in backend", id)
		}
		if err != nil {
			return "", err
		}
		if n.State != domain.NoteActive {
			return "", fmt.Errorf("note %s is not active (it is %s) — when only applies to an active note", id, n.State)
		}
		if slices.Equal(n.When, norm) {
			return "", nil // unchanged: writes nothing, surfaces as ErrNothingToCommit
		}
		if err := errors.Join(checkAlways(n.When, norm), checkAboutPlace(n.Components, norm), checkNewSubject(repoDir, n.When, norm)); err != nil {
			return "", err
		}
		n.When = norm
		n.UpdatedAt = time.Now().UTC()
		if err := store.SaveNote(repoDir, n); err != nil {
			return "", err
		}
		ev := noteWhenEvent(n)
		if err := store.AppendEvent(repoDir, ev); err != nil {
			return "", err
		}
		return fmt.Sprintf("cerne: when %s", id), nil
	})
	if errors.Is(err, gitback.ErrNothingToCommit) {
		return n, nil
	}
	if err != nil {
		return store.Note{}, err
	}
	return n, nil
}

// SetNoteGist replaces the gist of an active note in the backend clone at
// repoDir (F-0459); an empty gist clears it. The gist is normalized before any
// write, so an invalid one leaves the note untouched; an unchanged gist is a
// successful no-op with no commit. Appends note.gist and syncs the backend +
// docs.lock in projDir.
func SetNoteGist(repoDir, projDir, id, gist string) (store.Note, error) {
	if gist != "" {
		var err error
		if gist, err = domain.NormalizeGist(gist); err != nil {
			return store.Note{}, err
		}
	}
	var n store.Note
	err := MutateAndSnapshot(repoDir, projDir, func() (string, error) {
		var err error
		n, err = store.LoadNote(repoDir, id)
		if errors.Is(err, store.ErrNotFound) {
			return "", fmt.Errorf("note %s not found in backend", id)
		}
		if err != nil {
			return "", err
		}
		if n.State != domain.NoteActive {
			return "", fmt.Errorf("note %s is not active (it is %s) — a gist only applies to an active note", id, n.State)
		}
		if n.Gist == gist {
			return "", nil // unchanged: writes nothing, surfaces as ErrNothingToCommit
		}
		n.Gist = gist
		n.UpdatedAt = time.Now().UTC()
		if err := store.SaveNote(repoDir, n); err != nil {
			return "", err
		}
		ev := domain.NewEvent(id, "note.gist", map[string]string{"gist": gist}, EventActor())
		if err := store.AppendEvent(repoDir, ev); err != nil {
			return "", err
		}
		return fmt.Sprintf("cerne: gist %s", id), nil
	})
	if errors.Is(err, gitback.ErrNothingToCommit) {
		return n, nil
	}
	if err != nil {
		return store.Note{}, err
	}
	return n, nil
}

// TagCatalog is the tag menu across active notes: each distinct facet and
// component with the count of active notes carrying it. It is the surface an
// agent reads to self-select which conventions/knowledge to pull
// (cerne note tags).
type TagCatalog struct {
	Facets     map[string]int `json:"facets"`
	Components map[string]int `json:"components"`
}

// NoteTagCatalog aggregates the tag catalog over ACTIVE notes in the backend
// clone at repoDir. A superseded note's tags are history and are not counted.
// Maps are always non-nil so the JSON encoding is {} rather than null.
func NoteTagCatalog(repoDir string) (TagCatalog, error) {
	cat := TagCatalog{Facets: map[string]int{}, Components: map[string]int{}}
	notes, err := store.LoadAllNotes(repoDir)
	if err != nil {
		return TagCatalog{}, err
	}
	for _, n := range notes {
		if n.State != domain.NoteActive {
			continue
		}
		for _, f := range n.Facets {
			cat.Facets[f]++
		}
		for _, c := range n.Components {
			cat.Components[c]++
		}
	}
	return cat, nil
}

// NoteDocPath returns the backend path of a note's content document.
func NoteDocPath(repoDir, id string) string {
	return filepath.Join(repoDir, "content", "notes", id+".md")
}

// writeNoteBody writes content/notes/<id>.md as cerne's stamped cerne_id
// frontmatter followed by the body. A note is freeform (no template), so an
// empty body falls back to writeNoteStub: a minimal title scaffold that
// doccheck reads as a stub until the author fills it.
func writeNoteBody(repoDir, id, title, body string) error {
	if strings.TrimSpace(body) == "" {
		return writeNoteStub(repoDir, id, title)
	}
	path := NoteDocPath(repoDir, id)
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	content := "---\ncerne_id: " + id + "\n---\n\n" + strings.TrimSpace(body) + "\n"
	return os.WriteFile(path, []byte(content), 0o644)
}

// writeNoteStub creates content/notes/<id>.md with the minimal scaffold for a
// freeform note: the title heading plus an HTML-comment prompt. doccheck treats
// the heading and comment as scaffold, so the stub reads as pending (no real
// content) until the author writes the knowledge.
func writeNoteStub(repoDir, id, title string) error {
	path := NoteDocPath(repoDir, id)
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	content := "---\ncerne_id: " + id + "\n---\n\n# " + strings.TrimSpace(title) + "\n\n" +
		"<!-- Record the durable knowledge here: the gotcha, the invariant, the tacit convention " +
		"and the why. Free text — no required sections. Replace this line. -->\n"
	return os.WriteFile(path, []byte(content), 0o644)
}

// linkNoteLocked is LinkNote's write inside the caller's open backend
// critical section: the note, the ids that were not there to remove and whether
// anything changed (F-0698: a dream accept links in the commit that changes the note).
func linkNoteLocked(repoDir, id string, add, remove []string) (n store.Note, absent []string, changed bool, err error) {
	n, err = store.LoadNote(repoDir, id)
	if errors.Is(err, store.ErrNotFound) {
		return n, nil, false, fmt.Errorf("note %s not found in backend", id)
	}
	if err != nil {
		return n, nil, false, err
	}
	if n.State != domain.NoteActive {
		return n, nil, false, fmt.Errorf("note %s is not active (it is %s) — link only applies to an active note", id, n.State)
	}
	cleaned, err := validateInforms(repoDir, add)
	if err != nil {
		return n, nil, false, err
	}
	var added, removed []string
	n.Informs, added, removed, absent, err = relink(n.Informs, cleaned, remove)
	if err != nil || len(added)+len(removed) == 0 {
		return n, absent, false, err
	}
	n.UpdatedAt = time.Now().UTC()
	if err := store.SaveNote(repoDir, n); err != nil {
		return n, absent, false, err
	}
	return n, absent, true, appendLinkEvents(repoDir, "note", id, added, removed, "")
}

// LinkNote adds (add) and removes (remove) the entities an active note informs,
// the mirror of LinkReference (E-0005 criterion 14: a note without trigger and
// without link reaches an agent only through a shared component, a file both
// cite or a search). It returns the note and
// the removed ids that were not there; a change of nothing commits nothing.
func LinkNote(repoDir, projDir, id string, add, remove []string) (store.Note, []string, error) {
	id = domain.CanonicalID(id) // N-0061: file names and events by the canonical id
	var n store.Note
	var absent []string
	err := MutateAndSnapshot(repoDir, projDir, func() (string, error) {
		absent = nil // the mutation may run again
		var changed bool
		var err error
		if n, absent, changed, err = linkNoteLocked(repoDir, id, add, remove); err != nil || !changed {
			return "", err
		}
		return fmt.Sprintf("cerne: link %s", id), nil
	})
	if err != nil && !errors.Is(err, gitback.ErrNothingToCommit) { // unchanged: nothing to link
		return store.Note{}, nil, err
	}
	return n, absent, nil
}
