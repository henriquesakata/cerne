package app

import (
	"os"
	"slices"
	"time"

	"github.com/henriquesakata/cerne/internal/domain"
	"github.com/henriquesakata/cerne/internal/gitback"
	"github.com/henriquesakata/cerne/internal/lint"
	"github.com/henriquesakata/cerne/internal/store"
)

// citedCodeSince is the day the cited-code-changed rule entered (F-0619
// criterion 5): the stock that existed then is compared from this day, not
// from its creation, so it is not flagged all at once.
var citedCodeSince = time.Date(2026, 12, 16, 0, 0, 0, 0, time.UTC)

// CitedCodeFindings runs the cited-code-changed rule (F-0619): the files the
// active notes and decisions cite, one git call for all of them in the
// project repo at projDir. It reads the project's git, so it belongs to the
// default 'cerne lint', not to ProjectLint (which runs on every 'cerne next').
func CitedCodeFindings(repoDir, projDir string) ([]lint.Finding, error) {
	notes, err := store.LoadAllNotes(repoDir)
	if err != nil {
		return nil, err
	}
	decisions, err := store.LoadAllDecisions(repoDir)
	if err != nil {
		return nil, err
	}
	events, err := store.ReadEvents(repoDir)
	if err != nil {
		return nil, err
	}
	errata := map[string]time.Time{}
	for _, e := range events {
		if e.Type == "errata.added" && e.At.After(errata[e.EntityID]) {
			errata[e.EntityID] = e.At
		}
	}
	var ents []lint.CitedEntity
	add := func(kind, id, body string, created time.Time, reviews ...*time.Time) {
		paths := citedPaths(body)
		if len(paths) == 0 {
			return
		}
		ent := lint.CitedEntity{Kind: kind, ID: id, Paths: paths, Created: created, Errata: errata[id]}
		for _, r := range reviews {
			if r != nil && r.After(ent.Reviewed) {
				ent.Reviewed = *r
			}
		}
		ents = append(ents, ent)
	}
	for _, n := range notes {
		if n.State != domain.NoteActive {
			continue
		}
		body, err := store.LoadNoteContent(repoDir, n.ID)
		if err != nil {
			continue // fail open: a note with no readable body cites nothing
		}
		var rv *time.Time
		if n.Review != nil {
			rv = &n.Review.At
		}
		add("note", n.ID, body, n.CreatedAt, rv)
	}
	for _, d := range decisions {
		if d.State != domain.DecisionActive {
			continue
		}
		data, err := os.ReadFile(DecisionDocPath(repoDir, d.ID))
		if err != nil {
			continue
		}
		var rv *time.Time
		if d.Review != nil {
			rv = &d.Review.At
		}
		add("decision", d.ID, string(data), d.CreatedAt, d.ReviewedAt, rv)
	}
	// The git window opens at the oldest reference of any entity: an older
	// change cannot be reported, and the full history is the slow part.
	window := time.Time{}
	var paths []string
	for _, e := range ents {
		ref := citedCodeSince
		for _, t := range []time.Time{e.Created, e.Errata, e.Reviewed} {
			if t.After(ref) {
				ref = t
			}
		}
		if window.IsZero() || ref.Before(window) {
			window = ref
		}
		for _, p := range e.Paths {
			if !slices.Contains(paths, p) {
				paths = append(paths, p)
			}
		}
	}
	if len(paths) == 0 {
		return nil, nil
	}
	last, err := gitback.LastChanges(projDir, paths, window)
	if err != nil {
		return nil, nil // fail open: no project git, no warning
	}
	changes := make(map[string]lint.CodeChange, len(last))
	for p, c := range last {
		changes[p] = lint.CodeChange{SHA: c.SHA, At: c.At, Exists: c.Exists}
	}
	return lint.CitedCodeFindings(ents, changes, citedCodeSince), nil
}
