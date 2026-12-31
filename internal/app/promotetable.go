package app

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/henriquesakata/cerne/internal/domain"
	"github.com/henriquesakata/cerne/internal/index"
	"github.com/henriquesakata/cerne/internal/lint"
	"github.com/henriquesakata/cerne/internal/project"
	"github.com/henriquesakata/cerne/internal/store"
)

// What promoting notes to a linked base would do (F-0767), said before it is
// done: the one table of the command and of the screen.

// What happens in the base to the rule of a row.
const (
	PromoteCreate = "create" // a new note of the base
	PromotePoint  = "point"  // the note of the base the person named
	PromoteFinish = "finish" // already created: only the end in the project is left
	PromoteDone   = "done"   // nothing left to do
)

// PromoteNote is one note asked for, with what the person chose: As is the
// base's note (plat:N-0236) that already says it, "" to create one.
type PromoteNote struct {
	ID string `json:"id"`
	As string `json:"as,omitempty"`
	// Force creates this note despite a similar one or a near component.
	Force bool `json:"force,omitempty"`
}

// PromoteBaseNote is a note of the base, under its qualified id.
type PromoteBaseNote struct {
	ID    string `json:"id"`
	Title string `json:"title"`
}

// PromoteRefusal is one reason a row is not taken; Force says --force passes it.
type PromoteRefusal struct {
	Code   string            `json:"code"`
	Values map[string]string `json:"values,omitempty"`
	Text   string            `json:"text"`
	Force  bool              `json:"force"`
}

// PromoteRow is one note of the table.
type PromoteRow struct {
	PromoteNote
	Title  string `json:"title"`
	Action string `json:"action"`
	// Target is the base's note of the row; empty when one is still to create.
	Target *PromoteBaseNote `json:"target,omitempty"`
	// Similar are the base's notes the duplicate guard finds, the closest first.
	Similar []PromoteBaseNote `json:"similar,omitempty"`
	// ByWords is the base's note closest to the text, when the guard finds
	// none: it informs and refuses nothing. NoIndex: there was no index to ask.
	ByWords *PromoteBaseNote `json:"by_words,omitempty"`
	NoIndex bool             `json:"no_index,omitempty"`
	// Keeps is what holds the note in force here, as a line pointing at the
	// base's rule: "triggers", "a check", "forbidden words"; none retires it.
	Keeps []string `json:"keeps,omitempty"`
	// NotSent is what stays behind: it speaks of this project.
	NotSent []string `json:"not_sent,omitempty"`
	// OriginIDs are the ids the base's note carries with origin: before them.
	OriginIDs []string `json:"origin_ids,omitempty"`
	// OnlyHere are the files and images the text cites that a reader of the
	// base cannot open.
	OnlyHere []string         `json:"only_here,omitempty"`
	Refusals []PromoteRefusal `json:"refusals,omitempty"`
	// Sum is what the note said when the row was made.
	Sum string `json:"sum,omitempty"`
}

// Blocked reports whether the row is not taken.
func (r PromoteRow) Blocked() bool {
	return slices.ContainsFunc(r.Refusals, func(p PromoteRefusal) bool { return !r.Force || !p.Force })
}

// PromoteTable is the table for one base.
type PromoteTable struct {
	Base string `json:"base"`
	// CopyFrom is the date of the copy read when it could not be updated.
	CopyFrom string `json:"copy_from,omitempty"`
	// Notice is what must be said of the copy of the base read; "" when current.
	Notice string       `json:"notice,omitempty"`
	Rows   []PromoteRow `json:"rows"`
}

// Promotion errors.
var (
	// ErrPromoteAs: --as that does not name one note of the base.
	ErrPromoteAs = errors.New("--as does not apply")
	// ErrBaseUnread: the base could not be read, so nothing may be said of it.
	ErrBaseUnread = errors.New("the base was not consulted")
)

// promotion is what the table and the write share: the project, the base and
// the origin its notes carry there.
type promotion struct {
	repoDir, projDir string
	base             project.LinkedBase
	// read and index are the read copy of the base the table is made from.
	read, index string
	// own is this project's address, the origin of what it promotes.
	ownURL, ownBranch string
}

func newPromotion(repoDir, projDir, to string) (promotion, error) {
	projDir = projectRoot(projDir)
	lb, err := linkedBase(projDir, to)
	if err != nil {
		return promotion{}, err
	}
	cfg, _, err := project.LoadConfig(projDir)
	if err != nil {
		return promotion{}, err
	}
	g, err := ProjectGit(projDir)
	if err != nil {
		return promotion{}, err
	}
	return promotion{repoDir: repoDir, projDir: projDir, base: lb, ownURL: cfg.Backend, ownBranch: g.Branch()}, nil
}

// asID is the id in the base that as names; "" for none.
func (p promotion) asID(as string) (string, error) {
	if as == "" {
		return "", nil
	}
	name, id, ok := domain.SplitQualifiedID(as)
	if !ok || name != p.base.Name || !strings.HasPrefix(id, "N-") || strings.Contains(id, ":") {
		return "", fmt.Errorf("%w: %q is not a note of %s (write it as %s:N-0001)", ErrPromoteAs, as, p.base.Name, p.base.Name)
	}
	return id, nil
}

func (p promotion) qualified(n store.Note) PromoteBaseNote {
	return PromoteBaseNote{ID: p.base.Name + ":" + n.ID, Title: plainLine(n.Title)}
}

// created are the base's notes made from note id of this project.
func (p promotion) created(baseNotes []store.Note, id string) (inForce, gone []store.Note) {
	for _, n := range baseNotes {
		if n.Origin == nil || n.Origin.ID != id || !sameBackend(*n.Origin, p.ownURL, p.ownBranch, p.projDir) {
			continue
		}
		if n.State == domain.NoteActive {
			inForce = append(inForce, n)
		} else {
			gone = append(gone, n)
		}
	}
	return inForce, gone
}

// differences are the parts in which note target of the base, read from
// baseRepo, no longer says what n says; none lets a promotion be finished.
func differences(baseRepo string, target store.Note, n promoted) ([]string, error) {
	body, err := store.LoadNoteContent(baseRepo, target.ID)
	if err != nil {
		return nil, err
	}
	same := func(a, b []string) bool {
		return slices.Equal(slices.Sorted(slices.Values(a)), slices.Sorted(slices.Values(b)))
	}
	var out []string
	for _, f := range []struct {
		name string
		same bool
	}{
		{"title", strings.TrimSpace(target.Title) == strings.TrimSpace(n.Title)},
		{"text", strings.TrimSpace(withoutFrontmatter(body)) == strings.TrimSpace(n.body)},
		{"gist", target.Gist == n.Gist},
		{"questions", slices.Equal(target.Questions, n.Questions)},
		{"tags", same(target.Facets, n.Facets) && same(target.Components, n.Components)},
	} {
		if !f.same {
			out = append(out, f.name)
		}
	}
	return out, nil
}

func (p promotion) differsRefusal(n store.Note, fields []string) string {
	q := p.base.Name + ":" + n.ID
	return fmt.Sprintf("%s was already created from this note and the two differ (%s): point at it with --as %s to accept what the base says, or correct it there and run the command again", q, strings.Join(fields, ", "), q)
}

func (p promotion) differsValues(n store.Note, fields []string) map[string]string {
	return map[string]string{"target": p.base.Name + ":" + n.ID, "fields": strings.Join(fields, ",")}
}

func (p promotion) goneValues(n store.Note) (string, map[string]string) {
	q := p.base.Name + ":"
	if n.SupersededBy != "" {
		return "gone_superseded", map[string]string{"old": q + n.ID, "new": q + n.SupersededBy}
	}
	return "gone_retired", map[string]string{"old": q + n.ID}
}

// goneRefusal is why a note of the base made from this one, no longer in force,
// is not used again.
func (p promotion) goneRefusal(n store.Note) string {
	q := p.base.Name + ":"
	if n.SupersededBy != "" {
		return fmt.Sprintf("this note already became %s%s, which %s%s superseded: point at the one in force with --as %s%s", q, n.ID, q, n.SupersededBy, q, n.SupersededBy)
	}
	return fmt.Sprintf("this note already became %s%s, which was retired there: point at one in force with --as", q, n.ID)
}

// PromoteRows is what promoting notes to the linked base to would do. It brings
// the read copy of the base up to date and writes nothing else.
func PromoteRows(repoDir, projDir string, notes []PromoteNote, to string) (PromoteTable, error) {
	p, err := newPromotion(repoDir, projDir, to)
	if err != nil {
		return PromoteTable{}, err
	}
	if len(notes) == 0 {
		return PromoteTable{}, errors.New("name at least one note")
	}
	_ = RefreshBase(p.projDir, p.base) // a failure is the copy's notice
	b := openBase(p.projDir, p.base)
	if b.RepoDir == "" {
		return PromoteTable{}, fmt.Errorf("%w: %s", ErrBaseUnread, b.Notice)
	}
	p.read, p.index = b.RepoDir, b.IndexPath
	baseNotes, err := store.LoadAllNotes(b.RepoDir)
	if err != nil {
		return PromoteTable{}, err
	}
	use, err := ComponentUsage(b.RepoDir)
	if err != nil {
		return PromoteTable{}, err
	}
	marks, err := p.marks()
	if err != nil {
		return PromoteTable{}, err
	}
	out := PromoteTable{Base: to, Notice: b.Notice, Rows: []PromoteRow{}}
	if b.Notice != "" {
		out.CopyFrom = CopyDate(b.SyncedAt)
	}
	for _, req := range notes {
		req.ID = domain.CanonicalID(req.ID)
		if slices.ContainsFunc(out.Rows, func(r PromoteRow) bool { return r.ID == req.ID }) {
			continue
		}
		as, err := p.asID(req.As)
		if err != nil {
			return PromoteTable{}, err
		}
		row := PromoteRow{PromoteNote: req, Action: PromoteCreate}
		if err := p.fill(&row, as, baseNotes, use, marks); err != nil {
			return PromoteTable{}, err
		}
		out.Rows = append(out.Rows, row)
	}
	return out, nil
}

// promoted is a note of the project as it is promoted.
type promoted struct {
	store.Note
	body string
}

func (p promotion) load(id string) (promoted, error) {
	n, err := store.LoadNote(p.repoDir, id)
	if err != nil {
		return promoted{}, err
	}
	body, err := store.LoadNoteContent(p.repoDir, id)
	if err != nil {
		return promoted{}, err
	}
	return promoted{n, withoutFrontmatter(body)}, nil
}

// sum is what the person saw of the note.
func (n promoted) sum() string {
	return ContentHash([]byte(strings.Join([]string{n.Title, n.body, strings.Join(n.Facets, ","),
		strings.Join(n.Components, ","), n.Gist, strings.Join(n.Questions, "\n")}, "\x00")))
}

// byWords is the base's note in force that shares the most words with n, for
// the same rule under another title; noIndex when the base could not be asked.
func (p promotion) byWords(n promoted, baseNotes []store.Note) (found *PromoteBaseNote, noIndex bool) {
	ranked, _, err := index.RankNotes(p.index, n.Title+"\n"+n.Gist+"\n"+n.body, linkedTerms)
	if err != nil || !exists(p.index) {
		return nil, true
	}
	for _, r := range ranked {
		if i := slices.IndexFunc(baseNotes, func(o store.Note) bool { return o.ID == r.ID && o.State == domain.NoteActive }); i >= 0 {
			q := p.qualified(baseNotes[i])
			return &q, false
		}
	}
	return nil, false
}

// openErratum reports an erratum of note id that is not in its text.
func (p promotion) openErratum(id string) (bool, error) {
	errata, err := store.LoadErrata(p.repoDir, id)
	return err == nil && withoutFrontmatter(errata) != "", err
}

// marks are the check marks of the project's code; a directory that is no git
// repository has none. A check missed would retire a note that warns.
func (p promotion) marks() ([]lint.EnforceMark, error) {
	marks, err := EnforceMarks(p.projDir)
	if _, notGit := enforceGit(p.projDir, "rev-parse", "--git-dir"); err != nil && notGit == nil {
		return nil, err
	}
	return marks, nil
}

// warns is how note n warns by itself in the project: notSent what stays
// behind, keeps what holds it in force here.
func (p promotion) warns(n store.Note, marks []lint.EnforceMark) (notSent, keeps []string) {
	for _, w := range n.When {
		if w != domain.TriggerSubject {
			notSent = append(notSent, "trigger "+w)
		}
	}
	if len(notSent) > 0 && len(domain.WithoutAbout(n.When)) > 0 { // about: alone brings it nowhere (F-0816)
		keeps = append(keeps, "triggers")
	}
	enforced := Enforcements(p.repoDir, p.projDir, n.ID, marks)
	for _, e := range enforced {
		notSent = append(notSent, "check "+e.File)
	}
	if len(enforced) > 0 {
		keeps = append(keeps, "a check")
	}
	for _, w := range n.Forbid {
		notSent = append(notSent, "forbidden word "+w)
	}
	if len(n.Forbid) > 0 {
		keeps = append(keeps, "forbidden words")
	}
	return notSent, keeps
}

// refuse adds a reason against the row; force says --force passes it.
func (r *PromoteRow) refuse(force bool, code string, values map[string]string, format string, args ...any) {
	r.Refusals = append(r.Refusals, PromoteRefusal{code, values, fmt.Sprintf(format, args...), force})
}

// fill completes row, gathering every reason against it rather than the first.
func (p promotion) fill(row *PromoteRow, as string, baseNotes []store.Note, use map[string]map[string]int, marks []lint.EnforceMark) error {
	n, err := p.load(row.ID)
	if errors.Is(err, store.ErrNotFound) {
		row.refuse(false, "not_found", nil, "no such note in this project")
		return nil
	}
	if err != nil {
		return err
	}
	row.Title, row.Sum = n.Title, n.sum()
	if r := n.PromotedTo; r != nil && sameBackend(*r, p.base.Backend, p.base.Branch, p.projDir) {
		row.Action = PromoteDone
		if row.Target = p.find(baseNotes, r.ID); row.Target == nil {
			row.Target = &PromoteBaseNote{ID: p.base.Name + ":" + r.ID}
		}
		return nil
	}
	if err := p.refuseNote(row, n); err != nil {
		return err
	}
	if err := p.choose(row, as, n, baseNotes); err != nil {
		return err
	}
	w, ids := p.written(n)
	for _, o := range similarEither(baseNotes, n.Title, w.Title) {
		if row.Target == nil || row.Target.ID != p.base.Name+":"+o.ID {
			row.Similar = append(row.Similar, p.qualified(o))
		}
	}
	if row.Action == PromoteCreate {
		if len(row.Similar) == 0 {
			row.ByWords, row.NoIndex = p.byWords(n, baseNotes)
		}
		p.refuseCreate(row, n, baseNotes, use)
		refuseTooLong(row, w)
	}
	row.NotSent, row.Keeps = p.warns(n.Note, marks)
	for _, id := range n.Informs {
		row.NotSent = append(row.NotSent, "link "+id)
	}
	if row.Action == PromoteCreate { // nothing else writes in the base
		row.OriginIDs = ids
	}
	row.OnlyHere = citedOnlyHere(p.projDir, strings.Join(append([]string{n.Title, n.body, n.Gist}, n.Questions...), "\n"))
	return nil
}

// find is note id of the base, nil when it has none.
func (p promotion) find(baseNotes []store.Note, id string) *PromoteBaseNote {
	i := slices.IndexFunc(baseNotes, func(o store.Note) bool { return o.ID == id })
	if i < 0 {
		return nil
	}
	q := p.qualified(baseNotes[i])
	return &q
}

// refuseNote adds what the project's note itself has against being promoted.
func (p promotion) refuseNote(row *PromoteRow, n promoted) error {
	switch {
	case n.State != domain.NoteActive && n.SupersededBy != "":
		row.refuse(false, "superseded", map[string]string{"by": n.SupersededBy}, "superseded by %s: only a note in force is promoted", n.SupersededBy)
	case n.State != domain.NoteActive:
		row.refuse(false, "retired", nil, "retired: only a note in force is promoted")
	case n.PromotedTo != nil:
		row.refuse(false, "already_promoted", refValues(p.projDir, *n.PromotedTo, map[string]string{}), "already promoted to %s", BaseRefLabel(p.projDir, *n.PromotedTo))
	}
	open, err := p.openErratum(n.ID)
	if open {
		row.refuse(false, "erratum", map[string]string{"id": n.ID}, "it has an erratum that is not in the text, so the base would publish the wrong version: put the corrected text in a file, run cerne note supersede %s with --file and --reason, and promote the successor, which keeps the mark", n.ID)
	}
	return err
}

// choose sets what is done with the row: point at the note the person named,
// finish an earlier run, or create.
func (p promotion) choose(row *PromoteRow, as string, n promoted, baseNotes []store.Note) error {
	inForce, gone := p.created(baseNotes, n.ID)
	switch {
	case as != "":
		row.Action = PromotePoint
		switch t := p.find(baseNotes, as); {
		case t == nil:
			row.refuse(false, "as_unknown", map[string]string{"target": p.base.Name + ":" + as}, "%s:%s is not a note of %s", p.base.Name, as, p.base.Name)
		case !slices.ContainsFunc(baseNotes, func(o store.Note) bool { return o.ID == as && o.State == domain.NoteActive }):
			row.refuse(false, "as_gone", map[string]string{"target": t.ID}, "%s is no longer in force in %s", t.ID, p.base.Name)
		default:
			row.Target = t
		}
	case len(inForce) > 0:
		row.Action = PromoteFinish
		q := p.qualified(inForce[0])
		row.Target = &q
		diff, err := p.unlike(p.read, inForce[0], n)
		if err != nil {
			return err
		}
		if len(diff) > 0 {
			row.refuse(false, "differs", p.differsValues(inForce[0], diff), "%s", p.differsRefusal(inForce[0], diff))
		}
	case len(gone) > 0:
		code, values := p.goneValues(gone[len(gone)-1])
		row.refuse(false, code, values, "%s", p.goneRefusal(gone[len(gone)-1]))
	}
	return nil
}

// refuseCreate adds what the base has against a new note made from n.
func (p promotion) refuseCreate(row *PromoteRow, n promoted, baseNotes []store.Note, use map[string]map[string]int) {
	if len(row.Similar) > 0 {
		o := row.Similar[0]
		row.refuse(true, "similar", map[string]string{"target": o.ID, "title": o.Title}, "similar to %s (%s): point at it with --as %s, or create this one anyway with --force", o.ID, o.Title, o.ID)
	}
	var nears []*NearComponentError
	var words []string // the components in the words of the base
	for _, c := range n.Components {
		var near *NearComponentError
		if errors.As(checkNear([]string{c}, use), &near) {
			nears, c = append(nears, near), near.Near
		}
		if !slices.Contains(words, c) {
			words = append(words, c)
		}
	}
	for _, near := range nears {
		// --force: this project may still use its own word on other notes.
		retag := fmt.Sprintf("cerne note retag %s --component %s --force", n.ID, strings.Join(words, ","))
		row.refuse(true, "near_component", map[string]string{"component": near.Component, "near": near.Near, "retag": retag},
			"component %q is close to %q of %s: give the note here the word of %s (%s), or create it with this one with --force", near.Component, near.Near, p.base.Name, p.base.Name, retag)
	}
	if !slices.Contains(n.Components, domain.GlossaryComponent) {
		return
	}
	if taken := glossaryTaken(baseNotes, n.Title); taken != "" {
		q := p.base.Name + ":" + taken
		row.refuse(false, "glossary", map[string]string{"term": n.Title, "target": q}, "the glossary of %s already has the term %q (%s): point at it with --as %s", p.base.Name, n.Title, q, q)
	}
}

// glossaryTaken is the id of the base's glossary note that has term, or forbids
// it; "" when none does.
func glossaryTaken(notes []store.Note, term string) string {
	for _, o := range notes {
		if o.State != domain.NoteActive || !slices.Contains(o.Components, domain.GlossaryComponent) {
			continue
		}
		if strings.EqualFold(o.Title, term) || slices.ContainsFunc(o.Forbid, func(w string) bool { return strings.EqualFold(w, term) }) {
			return o.ID
		}
	}
	return ""
}

var (
	pathWordRe = regexp.MustCompile(`[A-Za-z0-9_~./-]+`)
	mdTargetRe = regexp.MustCompile(`\]\(\s*<?([^)\s>#]+)`)
)

// citedOnlyHere are the files and images of text that live in this project: a
// reader of a base cannot open them.
func citedOnlyHere(projDir, text string) []string {
	var out []string
	add := func(s string) {
		if !slices.Contains(out, s) {
			out = append(out, s)
		}
	}
	for _, m := range mdTargetRe.FindAllStringSubmatch(text, -1) {
		if !strings.Contains(m[1], "://") && !strings.HasPrefix(m[1], "mailto:") {
			add(m[1])
		}
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	unique := UniqueNames(ctx, projDir)
	for _, w := range pathWordRe.FindAllString(text, -1) {
		w = strings.TrimRight(strings.TrimPrefix(w, "./"), "./")
		if !strings.ContainsAny(w, "./") || strings.HasPrefix(w, "..") {
			continue
		}
		path := w
		if !filepath.IsAbs(w) {
			path = filepath.Join(projDir, filepath.FromSlash(w))
		}
		if _, err := os.Stat(path); err == nil && w != "" && path != projDir {
			add(w)
		} else if !strings.Contains(w, "/") && unique(w) {
			add(w)
		}
	}
	return out
}
