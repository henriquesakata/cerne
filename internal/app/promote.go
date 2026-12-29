package app

import (
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
	"time"

	"github.com/henriquesakata/cerne/internal/doclang"
	"github.com/henriquesakata/cerne/internal/domain"
	"github.com/henriquesakata/cerne/internal/gitback"
	"github.com/henriquesakata/cerne/internal/store"
)

// Promoting a note to a linked base (F-0767): the base first, the project only
// with the published note of the base in hand, so a fall between the two is
// finished by running it again, on any machine.

// ErrPromoteChanged: what is there is no longer what the table showed.
var ErrPromoteChanged = errors.New("it changed since the table was shown; look at the table again")

// errPromotedElsewhere: another run ended the note pointing somewhere else.
var errPromotedElsewhere = errors.New("this note went elsewhere meanwhile")

// ErrPromoteRefused: the row has a reason against it.
var ErrPromoteRefused = errors.New("refused")

// PromoteResult is what was done with one row; Err says why nothing was.
type PromoteResult struct {
	ID     string `json:"id"`
	Target string `json:"target,omitempty"` // plat:N-0136
	Action string `json:"action"`
	Kept   bool   `json:"kept"` // stays in force here as one line
	Err    error  `json:"-"`
}

// Line is a result in words, the same on the command and on the screen.
func (r PromoteResult) Line(base string) string {
	if r.Action == PromoteDone {
		return fmt.Sprintf("%s: already promoted as %s: nothing to do", r.ID, r.Target)
	}
	did := map[string]string{
		PromoteCreate: "created in " + base,
		PromotePoint:  "points at the note of " + base,
		PromoteFinish: "was already created in " + base,
	}[r.Action]
	here := "retired here"
	if r.Kept {
		here = "kept here as one line pointing there"
	}
	return fmt.Sprintf("%s → %s: %s; %s", r.ID, r.Target, did, here)
}

// Promote takes to the base the rows of a table the person saw. Each row is
// made again first: one that is no longer what was seen is refused, and the
// others go on. A person's act: the caller checks it.
func Promote(repoDir, projDir string, seen PromoteTable) ([]PromoteResult, error) {
	p, err := newPromotion(repoDir, projDir, seen.Base)
	if err != nil {
		return nil, err
	}
	notes := make([]PromoteNote, len(seen.Rows))
	for i, r := range seen.Rows {
		notes[i] = r.PromoteNote
	}
	fresh, err := PromoteRows(repoDir, projDir, notes, seen.Base)
	if err != nil {
		return nil, err
	}
	by := docAuthor(p.projDir) // outside the backend lock (F-0621)
	out := []PromoteResult{}
	for _, was := range seen.Rows {
		i := slices.IndexFunc(fresh.Rows, func(r PromoteRow) bool { return r.ID == domain.CanonicalID(was.ID) })
		if i < 0 {
			continue
		}
		row := fresh.Rows[i]
		res := PromoteResult{ID: row.ID, Action: row.Action, Kept: len(row.Keeps) > 0}
		switch {
		case row.Action == PromoteDone:
			res.Target = row.Target.ID
		case row.Blocked():
			var why []string
			var refusals []PromoteRefusal
			for _, r := range row.Refusals {
				if !row.Force || !r.Force {
					why, refusals = append(why, r.Text), append(refusals, r)
				}
			}
			res.Err = &PromoteError{PromoteFailure{Code: "refused", Refusals: refusals},
				fmt.Errorf("%w: %s", ErrPromoteRefused, strings.Join(why, "; "))}
		case changedSince(p.base.Name, was, row) != nil:
			res.Err = changedSince(p.base.Name, was, row)
		default:
			res.Target, res.Err = p.take(row, was, by)
			if errors.Is(res.Err, ErrBaseWrite) {
				res.Err = failed("base_write", map[string]string{"base": p.base.Name}, res.Err)
			}
		}
		out = append(out, res)
	}
	return out, nil
}

// changedSince is what now says that the person did not see in was, nil for
// nothing.
func changedSince(base string, was, now PromoteRow) error {
	target := func(r PromoteRow) string {
		if r.Target == nil {
			return ""
		}
		return r.Target.ID
	}
	if id := unseen(was.Similar, now.Similar); id != "" {
		return similarArrived(base, id)
	}
	if was.Action != now.Action || target(was) != target(now) || was.Sum != now.Sum || !slices.Equal(was.Keeps, now.Keeps) {
		return errRowChanged()
	}
	return nil
}

func errRowChanged() error { return failed("changed", nil, ErrPromoteChanged) }

func similarArrived(base, id string) error {
	return failed("changed_similar", map[string]string{"target": id}, fmt.Errorf("%w: %s now has the similar note %s", ErrPromoteChanged, base, id))
}

// unseen is the first of now that seen does not hold, "" when all were shown.
func unseen(seen, now []PromoteBaseNote) string {
	for _, n := range now {
		if !slices.ContainsFunc(seen, func(s PromoteBaseNote) bool { return s.ID == n.ID }) {
			return n.ID
		}
	}
	return ""
}

// take writes the rule of row in the base, then ends the note in the project.
func (p promotion) take(row, was PromoteRow, by DocAuthor) (string, error) {
	n, err := p.load(row.ID)
	if err != nil {
		return "", err
	}
	if n.sum() != was.Sum {
		return "", errRowChanged()
	}
	var target store.Note
	err = writeBase(p.projDir, p.base, func(base string) (msg string, err error) {
		target, msg, err = p.writeRule(base, row, was, n, by)
		return msg, err
	})
	if err != nil {
		return "", err
	}
	qualified := p.base.Name + ":" + target.ID
	if err := p.end(n, target, row.Keeps); err != nil {
		return "", p.endFailure(err, row.Action, qualified)
	}
	return qualified, nil
}

// writeRule finds the rule of row in the base at its tip, or creates it from n;
// the message is the commit's, "" when nothing was written. The caller holds
// the base's lock.
func (p promotion) writeRule(base string, row, was PromoteRow, n promoted, by DocAuthor) (store.Note, string, error) {
	notes, err := store.LoadAllNotes(base)
	if err != nil {
		return store.Note{}, "", err
	}
	if row.Action == PromotePoint {
		i := slices.IndexFunc(notes, func(o store.Note) bool {
			return p.base.Name+":"+o.ID == row.Target.ID && o.State == domain.NoteActive
		})
		if i < 0 {
			return store.Note{}, "", failed("as_gone", map[string]string{"target": row.Target.ID},
				fmt.Errorf("%w: %s is no longer in force", ErrPromoteChanged, row.Target.ID))
		}
		return notes[i], "", nil
	}
	// The origin first: a note made by this same promotion is never refused as
	// its own duplicate.
	if made, err := p.alreadyMade(base, notes, n); made != nil || err != nil {
		if err != nil {
			return store.Note{}, "", err
		}
		return *made, "", nil
	}
	if err := p.refusedAtTip(notes, was, n); err != nil {
		return store.Note{}, "", err
	}
	origin := store.BaseRef{Backend: baseRefOf(p.projDir, p.ownURL), Branch: p.ownBranch, ID: n.ID}
	w, _ := p.written(n)
	target, err := createNoteLocked(base, noteInput{title: w.Title, body: w.body, facets: w.Facets, components: w.Components,
		gist: w.Gist, questions: w.Questions, force: row.Force, by: by, origin: &origin})
	if err != nil {
		return store.Note{}, "", err
	}
	return target, fmt.Sprintf("cerne: create %s (%s)", target.ID, target.Title), nil
}

// alreadyMade is the base's note an earlier run made from n, nil for none. One
// that says something else, or is no longer in force, is refused.
func (p promotion) alreadyMade(base string, notes []store.Note, n promoted) (*store.Note, error) {
	inForce, gone := p.created(notes, n.ID)
	switch {
	case len(inForce) > 0:
		diff, err := p.unlike(base, inForce[0], n)
		if err != nil {
			return nil, err
		}
		if len(diff) > 0 {
			return nil, failed("differs", p.differsValues(inForce[0], diff),
				fmt.Errorf("%w: %s", ErrPromoteRefused, p.differsRefusal(inForce[0], diff)))
		}
		return &inForce[0], nil
	case len(gone) > 0:
		last := gone[len(gone)-1]
		code, values := p.goneValues(last)
		return nil, failed(code, values, fmt.Errorf("%w: %s", ErrPromoteRefused, p.goneRefusal(last)))
	}
	return nil, nil
}

// refusedAtTip is what the base, at its tip, has against creating n that the
// table did not show.
func (p promotion) refusedAtTip(notes []store.Note, was PromoteRow, n promoted) error {
	var similar []PromoteBaseNote
	w, _ := p.written(n)
	for _, o := range similarEither(notes, n.Title, w.Title) {
		similar = append(similar, p.qualified(o))
	}
	if id := unseen(was.Similar, similar); id != "" {
		return similarArrived(p.base.Name, id)
	}
	if slices.Contains(n.Components, domain.GlossaryComponent) {
		if id := glossaryTaken(notes, n.Title); id != "" {
			return failed("glossary", map[string]string{"term": n.Title, "target": p.base.Name + ":" + id},
				fmt.Errorf("%w: the glossary of %s already has the term %q (%s:%s)", ErrPromoteRefused, p.base.Name, n.Title, p.base.Name, id))
		}
	}
	return nil
}

// endFailure is what to say when the rule is in the base as qualified and the
// project's note could not be ended.
func (p promotion) endFailure(err error, action, qualified string) error {
	why := &PromoteError{PromoteFailure{Code: "end_failed"}, fmt.Errorf("the rule is in the base as %s, the end here failed; run the command again: %w", qualified, err)}
	var at *PromoteError
	coded := errors.As(err, &at)
	switch {
	case errors.Is(err, errPromotedElsewhere) && action == PromotePoint:
		why.Code, why.err = "promoted_elsewhere_point", fmt.Errorf("%w; %s was already a note of %s and stays", err, qualified, p.base.Name)
	case errors.Is(err, errPromotedElsewhere):
		why.Code, why.err = "promoted_elsewhere", fmt.Errorf("%w; retire %s, the copy just made, in %s", err, qualified, p.base.Name)
	case coded:
		why.Code = "end_" + at.Code
	}
	why.Values = map[string]string{}
	if coded {
		maps.Copy(why.Values, at.Values)
	}
	why.Values["copy"], why.Values["base"] = qualified, p.base.Name
	return why
}

// end is what happens to the project's note once target is published: retired
// with its address, or, when it warns by itself, one line pointing at it. It
// reads the note as it is now, under the project's lock; shown is what the
// table said keeps it in force.
func (p promotion) end(seen promoted, target store.Note, shown []string) error {
	ref := baseRef(p.projDir, p.base)
	ref.ID = target.ID
	err := mutateAndSnapshotLatest(p.repoDir, p.projDir, func() (string, error) {
		n, err := p.load(seen.ID)
		if err != nil {
			return "", err
		}
		if n.PromotedTo != nil && *n.PromotedTo == ref {
			return "", nil // another run ended it
		}
		if err := p.stillAsSeen(n, seen, shown); err != nil {
			return "", err
		}
		note := n.Note
		note.PromotedTo, note.CandidateFor = &ref, nil
		if err := store.AppendEvent(p.repoDir, domain.NewEvent(note.ID, "note.promoted",
			map[string]string{"backend": ref.Backend, "branch": ref.Branch, "id": ref.ID}, EventActor())); err != nil {
			return "", err
		}
		if len(shown) == 0 {
			err = retireNote(p.repoDir, note, domain.NoteSuperseded, "", "promoted to a linked base")
		} else {
			err = p.leaveLine(note, target.ID)
		}
		if err != nil {
			return "", err
		}
		return "cerne: promote " + note.ID, nil
	})
	if errors.Is(err, gitback.ErrNothingToCommit) {
		return nil
	}
	return err
}

// stillAsSeen refuses to end n when it is no longer what the table showed:
// ended elsewhere, edited, with an erratum, or warning by itself otherwise.
func (p promotion) stillAsSeen(n, seen promoted, shown []string) error {
	if n.PromotedTo != nil {
		return failed("", refValues(p.projDir, *n.PromotedTo, map[string]string{}),
			fmt.Errorf("%w: %s went to %s", errPromotedElsewhere, n.ID, BaseRefLabel(p.projDir, *n.PromotedTo)))
	}
	if n.State != domain.NoteActive || n.sum() != seen.sum() {
		return ErrPromoteChanged
	}
	if open, err := p.openErratum(n.ID); err != nil {
		return err
	} else if open {
		return failed("erratum", map[string]string{"id": n.ID},
			fmt.Errorf("%w: %s now has an erratum that is not in the text", ErrPromoteChanged, n.ID))
	}
	marks, err := p.marks()
	if err != nil {
		return err
	}
	_, keeps := p.warns(n.Note, marks)
	if slices.Equal(keeps, shown) {
		return nil
	}
	has := "nothing that warns by itself"
	if len(keeps) > 0 {
		has = strings.Join(keeps, ", ")
	}
	return failed("warns", map[string]string{"id": n.ID, "keeps": strings.Join(keeps, ",")},
		fmt.Errorf("%w: %s now has %s, so what happens to it here is not what was shown", ErrPromoteChanged, n.ID, has))
}

// leaveLine keeps note in force as one line, with its title here, pointing at
// note target of the base.
func (p promotion) leaveLine(note store.Note, target string) error {
	line := fmt.Sprintf("%s %s:%s: %s.", doclang.Display(doclang.PromotedRule, store.DocsLanguage(p.repoDir)),
		p.base.Name, target, strings.TrimRight(plainLine(note.Title), "."))
	old, err := store.ReviewContentHash(p.repoDir, "note", note.ID)
	if err != nil {
		return err
	}
	if err := writeNoteBody(p.repoDir, note.ID, note.Title, line); err != nil {
		return err
	}
	note.UpdatedAt = time.Now().UTC()
	if note.ByAgent { // a person just decided on this text (F-0622)
		if note.PersonReviewed, err = store.ReviewContentHash(p.repoDir, "note", note.ID); err != nil {
			return err
		}
	}
	if err := store.SaveNote(p.repoDir, note); err != nil {
		return err
	}
	return p.keepChecked(note.ID, old)
}

// keepChecked carries over the checks that read note id as it was (hash old):
// the rule did not change, only the text that says where it is (F-0754).
func (p promotion) keepChecked(id, old string) error {
	checks, err := store.LoadRuleChecks(p.repoDir, id)
	if err != nil {
		return err
	}
	now, err := store.ReviewContentHash(p.repoDir, "note", id)
	if err != nil {
		return err
	}
	for _, c := range checks.Checks {
		if c.TextHash != old {
			continue
		}
		c.TextHash = now
		if err := store.SaveRuleCheck(p.repoDir, id, c); err != nil {
			return err
		}
	}
	return nil
}
