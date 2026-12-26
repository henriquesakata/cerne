package app

import (
	"fmt"
	"regexp"
	"slices"
	"strings"

	"github.com/henriquesakata/cerne/internal/doccheck"
	"github.com/henriquesakata/cerne/internal/doclang"
	"github.com/henriquesakata/cerne/internal/domain"
	"github.com/henriquesakata/cerne/internal/store"
)

// dreamKindRunbook is the proposal that turns a procedure into a runbook
// (F-0734): a note that is step by step, or a sequence of steps that repeats
// across sessions.
const dreamKindRunbook = "runbook"

// Why of a "runbook" proposal of the pass over the notes: the whole note is
// the procedure and leaves, or a part of it stays as a shorter note. An older
// cerne that rewrites the queue keeps Why and loses Keeps: the accept tells.
const (
	dreamWhyProcedure = "procedure"
	dreamWhyMixed     = "mixed"
)

// Why the ingestion drops a "runbook" proposal.
const (
	DreamDropFormat     = "runbook-format"
	DreamDropFewSteps   = "fewer-than-3-steps"
	DreamDropTitleTaken = "runbook-title-taken"
)

// dreamMinSteps is the fewest steps a procedure has to be a runbook.
const dreamMinSteps = 3

// dreamStepLine is a line that opens a step: its number, after a heading, list
// marker or bold if any, and, outside a heading, a separator, so a sentence
// that starts with "S3 bucket" is no step.
var dreamStepLine = regexp.MustCompile(`^\s*(?:(#{3,6})\s+|(?:[-*+]|\d+[.)])\s+)?\*{0,2}(S\d+[a-z]?(?:\.\d+)*)(\*\*|[.):]|\s+[-—–]\s)?`)

// dreamStepCount is how many steps the procedure of body has. Stricter than
// store.RunbookSteps, which reads every token of a runbook a person wrote.
func dreamStepCount(body string) int {
	steps := map[string]bool{}
	inside, fence := false, false
	for _, l := range strings.Split(body, "\n") {
		if strings.HasPrefix(strings.TrimSpace(l), "```") {
			fence = !fence
			continue
		}
		if heading, ok := strings.CutPrefix(strings.TrimSpace(l), "## "); ok && !fence {
			inside = doclang.IsSection(doclang.Runbook, 2, heading) // Procedure
			continue
		}
		if m := dreamStepLine.FindStringSubmatch(l); m != nil && inside && !fence && m[1]+m[3] != "" {
			steps[m[2]] = true
		}
	}
	return len(steps)
}

// dreamRunbookDrop is why title and body cannot be proposed as a runbook, nor
// created as one, "" when they can.
func dreamRunbookDrop(repoDir, title, body string) string {
	title, body = strings.TrimSpace(title), strings.TrimSpace(body)
	switch {
	case title == "" || body == "":
		return DreamDropText
	case RedactSecrets(title) != title || RedactSecrets(body) != body || strings.Contains(body, redacted):
		return DreamDropSecret
	// cerne writes the frontmatter and the title: a body with its own would
	// carry them twice.
	case strings.HasPrefix(body, "---"), strings.HasPrefix(body, "# "):
		return DreamDropFormat
	case len(doccheck.CheckBody([]byte(body), doclang.Runbook, store.DocsLanguage(repoDir), true)) > 0:
		return DreamDropFormat
	case dreamStepCount(body) < dreamMinSteps:
		return DreamDropFewSteps
	}
	all, err := store.LoadAllRunbooks(repoDir)
	if err != nil || slices.ContainsFunc(all, func(rb store.Runbook) bool {
		return rb.State == domain.RunbookActive && dreamSameTitle(rb.Title, title)
	}) {
		return DreamDropTitleTaken // unread runbooks: never a second one of a title
	}
	return ""
}

func dreamSameTitle(a, b string) bool { return strings.EqualFold(oneLine(a), oneLine(b)) }

// dreamTitleWaits reports whether a runbook of the title of p waits for a
// person among others: two proposals cannot make runbooks of one title.
func dreamTitleWaits(repoDir, projDir string, p store.DreamProposal, others []store.DreamProposal) bool {
	return p.Kind == dreamKindRunbook && slices.ContainsFunc(others, func(o store.DreamProposal) bool {
		if o.Kind != p.Kind || o.Status != store.DreamOpen || !dreamSameTitle(o.Title, p.Title) {
			return false
		}
		_, stale := DreamStale(repoDir, projDir, o)
		return stale == ""
	})
}

// dreamRunbookErrata reports whether p adds an erratum to a runbook.
func dreamRunbookErrata(p store.DreamProposal) bool {
	return p.Kind == "errata" && strings.HasPrefix(p.Target, "RB-")
}

func dreamActiveRunbook(repoDir, id string) bool {
	if !dreamRunbookID.MatchString(id) {
		return false
	}
	rb, err := store.LoadRunbook(repoDir, id)
	return err == nil && rb.State == domain.RunbookActive
}

var dreamRunbookID = regexp.MustCompile(`^RB-[0-9]+$`)

// runbook checks a "runbook" proposal of a note and fills it: the reason is ""
// when it holds.
func (c dreamNotesCheck) runbook(p *store.DreamProposal, r RawDreamNote, ids []string) string {
	p.Text = strings.TrimSpace(r.Text)
	if reason := dreamRunbookDrop(c.repoDir, r.Title, r.Text); reason != "" {
		return reason
	}
	if r.Removed == nil {
		return DreamDropRemoved
	}
	p.Removed = dreamRemoved(r.Removed)
	p.Why = dreamWhyProcedure
	keeps := strings.TrimSpace(r.Keeps)
	if keeps == "" {
		return ""
	}
	gist, err := domain.NormalizeGist(r.Gist)
	if err != nil {
		return DreamDropGist
	}
	if c.hidesText(keeps, gist, ids) {
		return DreamDropSecret
	}
	p.Keeps, p.Gist, p.Why = keeps, gist, dreamWhyMixed
	return ""
}

// DreamRunbookLines is the active runbooks as a request lists them: id, title
// and components. Unread runbooks list none: the ingest reads them again.
func DreamRunbookLines(repoDir string) []string {
	all, _ := store.LoadAllRunbooks(repoDir)
	var out []string
	for _, rb := range all {
		if rb.State != domain.RunbookActive {
			continue
		}
		line := rb.ID + "  " + RedactSecrets(oneLine(rb.Title))
		if len(rb.Components) > 0 {
			line += "  [" + strings.Join(rb.Components, ", ") + "]"
		}
		out = append(out, line)
	}
	return out
}

// dreamRunbookWriting is how the text of a runbook is to be written: thin ones
// left a fresh agent to invent what was missing.
const dreamRunbookWriting = `Write it for an agent that has only this text, nobody to ask, and a shell that forgets variables between calls. A missing piece is what makes that agent invent, so length is not a defect here:
- Check against the code every command, flag, path, address and on-screen text the source gives, and correct it. A part you changed and could not run says so in its step.
- Give whole what must exist: a script or a config goes inline, complete, never described; give the command that builds or gets the tool, the exact address of a page, and the format of each value to write, with an example.
- Say what starts out empty and how to fill it.
- Put the steps in the order they must run: whatever reads a file only once is stopped before that file is written. Say what runs in the background and how to stop only that.
- A wait ends on what proves the end, not on its first sign, and a check says what a wrong result looks like.
- Name each step that is a person's act (an approval, anything the tool refuses to an agent), and how to leave it ready for them.
- End with what else the change leaves out of date, and with the cleanup.
`

// dreamRunbookFormat is what both requests say of the body of a runbook and of
// the runbooks that exist.
func dreamRunbookFormat(l doclang.Lang, runbooks []string) string {
	var headings []string
	for _, h := range doclang.Sections(doclang.Runbook, l) {
		headings = append(headings, `"## `+h+`"`)
	}
	listed := "(none)"
	if len(runbooks) > 0 {
		listed = strings.Join(runbooks, "\n")
	}
	return fmt.Sprintf(`The "text" of a runbook is markdown with these headings, in this order: %s. No frontmatter and no "# " title. Under %q every step is a line that starts "S1.", "S2.", ... or a "### S1" heading (%d of them at least), each one a command or an action with the result to expect. cerne drops a runbook with a section missing, with fewer steps, with an open clarification marker, with anything shaped like a secret, or with the title of an active runbook.
%sActive runbooks of the project:
%s
When one of them already covers the case, do not propose another: propose {"kind": "errata", "target": "RB-0001", "text": "what to add to it", "reason": ""}, with the id of that runbook. Before that, open it first: its text is in .docs/current/runbooks/ (or 'cerne show RB-0001'). The erratum holds only what that text lacks, says which of its steps it adds to or corrects, and follows the same writing rules as above. When you cannot read it, do not propose the erratum: say so in left_out.
`, strings.Join(headings, ", "), doclang.Section(doclang.Runbook, "Procedure", l), dreamMinSteps, dreamRunbookWriting, listed)
}

// acceptDreamRunbook creates the runbook of p and, for one of a note, takes the
// note out or leaves a shorter one that points at it, all in one commit: a part
// that fails writes nothing. noteID is that shorter note.
func acceptDreamRunbook(repoDir, projDir string, p store.DreamProposal, check func() error, cards, comps []string) (rbID, noteID string, err error) {
	by := docAuthor(projDir) // outside the backend lock (F-0621)
	reason := firstNonEmpty(p.Reason, fmt.Sprintf("dream proposal %s", DreamLabel(p)))
	refuse := func(why string) error {
		return fmt.Errorf("%w: %s; nothing was changed — reject it with 'cerne dream reject %s'", ErrDreamStale, why, DreamLabel(p))
	}
	err = mutateAndSnapshot(repoDir, projDir, true, func() (string, error) {
		rbID, noteID = "", ""
		if err := check(); err != nil {
			return "", err
		}
		// An older cerne that rewrites the queue drops Keeps, and with it the
		// part of the note that stays: Why says whether there was one.
		if p.Target != "" && (p.NoteHashes[p.Target] == "" || !(p.Why == dreamWhyProcedure && p.Keeps == "" || p.Why == dreamWhyMixed && p.Keeps != "")) {
			return "", refuse("proposal " + DreamLabel(p) + " lost a field, as after an older cerne rewrote the queue")
		}
		if drop := dreamRunbookDrop(repoDir, p.Title, p.Text); drop != "" {
			return "", refuse("the runbook cannot be created (" + drop + ")")
		}
		rb := store.Runbook{Title: p.Title, Components: comps}
		links := cards
		var note store.Note
		if p.Target != "" {
			var err error
			if note, err = store.LoadNote(repoDir, p.Target); err != nil {
				return "", err
			}
			rb.Facets, rb.Components = note.Facets, note.Components
			links = append([]string{note.ID}, note.Informs...)
			if p.Keeps == "" { // the note leaves; one that stays keeps them
				rb.Questions = note.Questions
			}
		}
		rb, err := writeRunbook(repoDir, rb, p.Text+dreamRunbookSource(store.DocsLanguage(repoDir), links), by)
		if err != nil {
			return "", err
		}
		rbID = rb.ID
		switch {
		case p.Target == "":
		case p.Keeps == "":
			state, err := domain.TransitionNote(note.State, domain.ActionSupersede)
			if err != nil {
				return "", err
			}
			if err := retireNote(repoDir, note, state, rb.ID, reason); err != nil {
				return "", err
			}
		default:
			_, succ, _, err := writeSuccessor(repoDir, []string{note.ID}, "", p.Keeps+"\n\nRunbook: [["+rb.ID+"]]", p.Gist, reason, false, false, true, nil, by, false)
			if err != nil {
				return "", err
			}
			noteID = succ.ID
		}
		return fmt.Sprintf("cerne: create %s (%s) from dream proposal %s", rb.ID, p.Title, DreamLabel(p)), nil
	})
	return rbID, noteID, err
}

// dreamRunbookSource is the line that ends a runbook of the dreaming: what it
// came from, as links the graph reads (a runbook has no link field). It is
// history, so the line is marked: the note it replaces leaves, and an entity
// that note informed may be replaced already, or later.
func dreamRunbookSource(l doclang.Lang, ids []string) string {
	if len(ids) == 0 {
		return ""
	}
	return "\n\n" + doclang.Display(doclang.SourceLabel, l) + ": [[" + strings.Join(ids, "]], [[") + "]] <!-- lint:ok-superseded " + strings.Join(ids, ", ") + " -->"
}

// dreamSourceNote is the note an erratum of a runbook came from: the one it
// recorded the text of, "" for one of the sessions.
func dreamSourceNote(p store.DreamProposal) string {
	if dreamRunbookErrata(p) {
		for id := range p.NoteHashes {
			return id
		}
	}
	return ""
}
