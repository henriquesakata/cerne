package app

import (
	"cmp"
	"os"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/henriquesakata/cerne/internal/domain"
	"github.com/henriquesakata/cerne/internal/index"
	"github.com/henriquesakata/cerne/internal/lint"
	"github.com/henriquesakata/cerne/internal/project"
	"github.com/henriquesakata/cerne/internal/store"
)

// DreamNoteSeen is one note a proposal changes: how long its text is and its
// use on this machine.
type DreamNoteSeen struct {
	ID         string `json:"id"`
	Chars      int    `json:"chars"`
	Deliveries int    `json:"deliveries"`
	Uses       int    `json:"uses"`
	NoteCards         // what the cards answered about it (F-0730)
}

// DreamLost is what a repeated note has and the one that stays lacks: accepting
// takes it away, since the note that stays does not change.
type DreamLost struct {
	When       []string `json:"when,omitempty"`
	Components []string `json:"components,omitempty"`
	Links      []string `json:"links,omitempty"`
}

// DreamSideSeen is what a person reads about one side of a contradiction,
// beside what the proposal quotes (F-0735): its title, the text of a note as it
// is now, and the line of an instruction file.
type DreamSideSeen struct {
	Title   string `json:"title,omitempty"`
	Current string `json:"current,omitempty"`
	Line    int    `json:"line,omitempty"`
}

// DreamView is an open proposal with what a person decides it with: the text it
// would change, why it is stale and, for one of the pass over the notes
// (F-0724), the use of its notes and who still cites them.
type DreamView struct {
	store.DreamProposal
	Current string `json:"current"`
	// TargetTitle names the note it changes (F-0723), the first of a merge:
	// most errata and retirements carry no title of their own.
	TargetTitle string `json:"target_title,omitempty"`
	// TargetGist is the one line of the note a "trigger" proposal moves
	// (F-0748): the list by condition shows it beside the note.
	TargetGist string          `json:"target_gist,omitempty"`
	StaleNote  string          `json:"stale_note,omitempty"`
	StaleWhy   string          `json:"stale_why,omitempty"` // DreamStaleInactive or DreamStaleChanged
	Notes      []DreamNoteSeen `json:"notes,omitempty"`
	// CharsBefore is the text of the notes it changes, whatever pass it came
	// from (F-0739): as the accept measures it. 0 when none changes or opens.
	CharsBefore int `json:"chars_before,omitempty"`
	// Modules is what the person picks the card's module from, set only on a
	// check whose accept needs that answer (B-0169).
	Modules []string `json:"modules,omitempty"`
	// Capabilities is the same for the capability of the card (B-0170).
	Capabilities []DreamCapability `json:"capabilities,omitempty"`
	// Lost is set only for a repeated note that has something of its own.
	Lost *DreamLost `json:"lost,omitempty"`
	// SidesSeen goes with Sides, one for one.
	SidesSeen []DreamSideSeen `json:"sides_seen,omitempty"`
	// NoteTriggers is what stops showing up with a note that leaves for a
	// runbook (F-0734): a runbook has no trigger.
	NoteTriggers []string `json:"note_triggers,omitempty"`
	// SourceNote is the note an erratum of a runbook came from.
	SourceNote string `json:"source_note,omitempty"`
	// Unmeasured: this machine recorded no delivery at all, so the zeros of
	// Notes say nothing.
	Unmeasured bool     `json:"unmeasured,omitempty"`
	CitedFiles []string `json:"cited_files,omitempty"`
	CitedDocs  []string `json:"cited_docs,omitempty"`
	// CitesUnread: git or the index did not answer, so the two lists say nothing.
	CitesUnread bool `json:"cites_unread,omitempty"`
	// FeedbackUnread: the event log did not open, so the answers of Notes say
	// nothing (F-0730).
	FeedbackUnread bool `json:"feedback_unread,omitempty"`
	// Of a decided proposal only (F-0738), as its accept recorded them: the
	// entity it made or changed, the shorter note a runbook left, and the side
	// that held of a contradiction.
	Result     string `json:"result,omitempty"`
	ResultNote string `json:"result_note,omitempty"`
	Kept       string `json:"kept,omitempty"`
	// ResultAlso is the second note of "each in its case" (F-0740).
	ResultAlso string `json:"result_also,omitempty"`
	// LessonsDiff is what an open lessons page changes in the one in force
	// (F-0752); nil when it is the first.
	LessonsDiff *LessonsDiff `json:"lessons_diff,omitempty"`
}

// Stale reports whether a note the proposal depends on changed or left.
func (v DreamView) Stale() bool { return v.StaleWhy != "" }

// DreamViews is the open proposals of both queues as a person reads them, in
// the order of DreamPending with the stale ones last.
func DreamViews(repoDir, projDir, cacheDir string, instr []lint.InstructionFile) ([]DreamView, error) {
	q, err := DreamQueueOf(repoDir, projDir, cacheDir, instr)
	return q.Proposals, err
}

// DreamQueue is the open proposals with how many were already decided, all of
// one read of the queues, so the three numbers agree (F-0738).
type DreamQueue struct {
	Proposals []DreamView `json:"proposals"`
	Accepted  int         `json:"accepted"`
	Rejected  int         `json:"rejected"`
	// LessonsDue is the lessons pages worth redoing (F-0752).
	LessonsDue []LessonsDue `json:"lessons_due,omitempty"`
}

// DreamQueueOf is DreamViews with the counts of the decided ones.
func DreamQueueOf(repoDir, projDir, cacheDir string, instr []lint.InstructionFile) (q DreamQueue, err error) {
	all, err := dreamQueues(repoDir, cacheDir)
	if err != nil {
		return q, err
	}
	for _, p := range all {
		switch p.Status {
		case store.DreamAccepted:
			q.Accepted++
		case store.DreamRejected:
			q.Rejected++
		}
	}
	q.Proposals = dreamOpenViews(repoDir, projDir, cacheDir, instr, openDreams(all))
	q.LessonsDue = LessonsToRedo(repoDir)
	return q, nil
}

func dreamOpenViews(repoDir, projDir, cacheDir string, instr []lint.InstructionFile, open []store.DreamProposal) []DreamView {
	var views []DreamView
	var ids []string // the notes the live proposals of the pass over the notes change
	for _, p := range open {
		v := DreamView{DreamProposal: p, Current: DreamCurrent(repoDir, instr, p), TargetTitle: dreamTargetTitle(repoDir, p), SourceNote: dreamSourceNote(p), Modules: dreamCheckModules(repoDir, p), Capabilities: dreamCheckCapabilities(repoDir, p)}
		if p.Kind == dreamKindTrigger {
			n, _ := store.LoadNote(repoDir, p.Target) // gone: the proposal is stale
			v.TargetGist = n.Gist
		}
		if p.Kind == dreamKindLessons && v.Current != "" {
			d := diffLessons(v.Current, p.Text)
			v.LessonsDiff = &d
		}
		if size := dreamSizeBefore(repoDir, p); !size.unread {
			v.CharsBefore = size.before
		}
		if p.Kind == dreamKindRunbook && p.Keeps == "" && p.Target != "" {
			n, _ := store.LoadNote(repoDir, p.Target)
			v.NoteTriggers = n.When
		}
		for _, s := range p.Sides {
			v.SidesSeen = append(v.SidesSeen, seeDreamSide(repoDir, projDir, s))
		}
		// A contradiction takes no note out until a person picks a side, and a
		// check takes none: they have no sum, use nor citations.
		if v.StaleNote, v.StaleWhy = DreamStale(repoDir, projDir, p); !v.Stale() && p.From == store.DreamFromNotes && !dreamRunbookErrata(p) && p.Kind != dreamKindConflict && p.Kind != dreamKindCheck {
			ids = append(ids, dreamTargets(p)...)
		}
		views = append(views, v)
	}
	slices.SortStableFunc(views, func(a, b DreamView) int {
		switch {
		case a.Stale() == b.Stale():
			return 0
		case a.Stale():
			return 1
		}
		return -1
	})
	orderDreamChecks(repoDir, views)
	if len(ids) == 0 {
		return views
	}
	slices.Sort(ids)
	ids = slices.Compact(ids)
	files, filesErr := noteCitations(projDir, ids)
	docs, docsErr := liveCiting(repoDir, ids)
	use, unmeasured := NoteDeliveries(cacheDir), NoteDeliveriesSince(cacheDir).IsZero()
	cards, cardsErr := noteCardCounts(repoDir) // unread: the views say so (N-0021)
	for i := range views {
		v := &views[i]
		if v.From != store.DreamFromNotes || v.Stale() || dreamRunbookErrata(v.DreamProposal) || v.Kind == dreamKindConflict || v.Kind == dreamKindCheck {
			continue
		}
		moves := v.Kind == dreamKindTrigger // who cites it does not matter: it stays
		v.CitesUnread, v.Unmeasured = !moves && (filesErr != nil || docsErr != nil), unmeasured
		v.FeedbackUnread = cardsErr != nil
		targets := dreamTargets(v.DreamProposal)
		for _, id := range targets {
			text, _ := dreamNoteText(repoDir, id)
			v.Notes = append(v.Notes, DreamNoteSeen{ID: id, Chars: utf8.RuneCountInString(text), Deliveries: use[id].Count, Uses: use[id].uses(), NoteCards: cards[id]})
			if moves {
				continue
			}
			v.CitedFiles = append(v.CitedFiles, files[id]...)
			for _, by := range docs[id] {
				if !slices.Contains(targets, by) { // it leaves too
					v.CitedDocs = append(v.CitedDocs, by)
				}
			}
		}
		if v.Why == dreamWhyDuplicate && len(v.Proof) > 0 {
			v.Lost = dreamLost(repoDir, v.Target, v.Proof[0].Note)
		}
		slices.Sort(v.CitedFiles)
		slices.Sort(v.CitedDocs)
		v.CitedFiles, v.CitedDocs = slices.Compact(v.CitedFiles), slices.Compact(v.CitedDocs)
	}
	return views
}

// orderDreamChecks puts the live "check" proposals, in the places they hold, by
// how many cards their note helped (F-0754): the rule that helps most is the one
// a check saves most. Unread answers leave the order as it is.
func orderDreamChecks(repoDir string, views []DreamView) {
	var at []int
	for i, v := range views {
		if v.Kind == dreamKindCheck && !v.Stale() {
			at = append(at, i)
		}
	}
	if len(at) == 0 {
		return
	}
	cards, err := noteCardCounts(repoDir)
	if err != nil {
		return
	}
	checks := make([]DreamView, len(at))
	for i, j := range at {
		checks[i] = views[j]
	}
	slices.SortStableFunc(checks, func(a, b DreamView) int { return cards[b.Target].Helped - cards[a.Target].Helped })
	for i, j := range at {
		views[j] = checks[i]
	}
}

// dreamTargetTitle is the title of what p changes, "" when it was deleted: it
// is listed by its id alone then.
func dreamTargetTitle(repoDir string, p store.DreamProposal) string {
	id, _, _ := strings.Cut(p.Target, ",")
	if id == "" || p.Kind == "instruction" || p.Kind == dreamKindLessons {
		return ""
	}
	if dreamRunbookErrata(p) {
		rb, _ := store.LoadRunbook(repoDir, id)
		return rb.Title
	}
	n, _ := store.LoadNote(repoDir, id)
	return n.Title
}

// DreamDecidedViews is the accepted and the rejected proposals of both queues,
// the newest decision first (F-0738). They come as they were proposed: what a
// view works out from today's notes is left out, for a note may have changed
// since. What an accept made is read from its event, which a personal one, and
// one whose event is not in the log, does not have.
func DreamDecidedViews(repoDir, cacheDir string) ([]DreamView, error) {
	all, err := dreamQueues(repoDir, cacheDir)
	if err != nil {
		return nil, err
	}
	events, err := store.ReadEventsOfType(repoDir, "dream."+store.DreamAccepted)
	if err != nil {
		return nil, err
	}
	accepts := map[string]domain.Event{}
	for _, e := range events {
		accepts[e.Payload["dream_proposal"]] = e
	}
	var views []DreamView
	for _, p := range all {
		if p.Status == store.DreamOpen {
			continue
		}
		v := DreamView{DreamProposal: p, TargetTitle: dreamTargetTitle(repoDir, p), SourceNote: dreamSourceNote(p)}
		v.NoteHashes = nil
		if e, ok := accepts[strconv.Itoa(p.N)]; ok && p.Status == store.DreamAccepted && p.Scope != "personal" {
			if v.ResultNote, v.Kept = e.Payload["note"], e.Payload["keep"]; e.EntityID != "dream" {
				v.Result = e.EntityID
			}
			if _, also, ok := strings.Cut(e.Payload["created"], ","); ok {
				v.ResultAlso = also
			}
		}
		views = append(views, v)
	}
	slices.SortStableFunc(views, func(a, b DreamView) int {
		return cmp.Or(b.DecidedAt.Compare(a.DecidedAt), b.N-a.N)
	})
	return views, nil
}

// dreamLost is what the note that leaves has and keeper lacks, word for word: a
// trigger that a wider one of keeper covers is listed too. nil when nothing.
func dreamLost(repoDir, leaves, keeper string) *DreamLost {
	a, errA := store.LoadNote(repoDir, leaves)
	b, errB := store.LoadNote(repoDir, keeper)
	if errA != nil || errB != nil {
		return nil
	}
	only := func(from, in []string) []string {
		return slices.DeleteFunc(slices.Clone(from), func(x string) bool { return x == keeper || slices.Contains(in, x) })
	}
	l := DreamLost{When: only(a.When, b.When), Components: only(a.Components, b.Components), Links: only(a.Informs, b.Informs)}
	if len(l.When)+len(l.Components)+len(l.Links) == 0 {
		return nil
	}
	return &l
}

// liveCiting asks the search index, built here when there is none yet.
func liveCiting(repoDir string, ids []string) (map[string][]string, error) {
	db := project.IndexPathForRepo(repoDir)
	if _, err := os.Stat(db); err != nil {
		refreshIndex(repoDir, true)
	}
	return index.LiveCiting(db, ids)
}

// DreamNotesTotals is what the open proposals of the pass over the notes would
// do together: the notes that leave and enter, and the characters of their text.
type DreamNotesTotals struct{ Leave, Enter, Before, After int }

// SumDreamNotes adds up the proposals of the pass over the notes that still
// hold; a note two of them change counts once.
func SumDreamNotes(views []DreamView) DreamNotesTotals {
	var t DreamNotesTotals
	seen := map[string]bool{}
	for _, v := range views {
		if v.From != store.DreamFromNotes || v.Stale() || v.Kind == dreamKindTrigger || v.Kind == dreamKindCheck || dreamRunbookErrata(v.DreamProposal) {
			continue
		}
		for _, n := range v.Notes {
			if !seen[n.ID] {
				seen[n.ID] = true
				t.Leave++
				t.Before += n.Chars
			}
		}
		text := v.Text
		if v.Kind == dreamKindRunbook {
			text = v.Keeps // the runbook is not a note: only what stays enters
		}
		if v.Kind != "retire" && text != "" {
			t.Enter++
			t.After += utf8.RuneCountInString(text)
		}
	}
	return t
}
