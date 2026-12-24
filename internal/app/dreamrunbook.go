package app

import (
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

// dreamRunbookDrop is why title and body cannot be proposed as a runbook, nor
// created as one, "" when they can.
func dreamRunbookDrop(repoDir, title, body string) string {
	title, body = strings.TrimSpace(title), strings.TrimSpace(body)
	switch {
	case title == "" || body == "":
		return DreamDropText
	case RedactSecrets(title) != title || RedactSecrets(body) != body || strings.Contains(body, redacted):
		return DreamDropSecret
	case len(doccheck.CheckBody([]byte(body), doclang.Runbook, store.DocsLanguage(repoDir), true)) > 0:
		return DreamDropFormat
	case len(store.RunbookSteps(body)) < dreamMinSteps:
		return DreamDropFewSteps
	}
	all, err := store.LoadAllRunbooks(repoDir)
	if err != nil || slices.ContainsFunc(all, func(rb store.Runbook) bool {
		return rb.State == domain.RunbookActive && strings.EqualFold(strings.TrimSpace(rb.Title), title)
	}) {
		return DreamDropTitleTaken // unread runbooks: never a second one of a title
	}
	return ""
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
