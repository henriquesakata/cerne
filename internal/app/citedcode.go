package app

import (
	"encoding/json"
	"fmt"
	"hash/fnv"
	"os"
	"path/filepath"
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

// citedEntities assembles the rule's input from the active notes and
// decisions: the cited paths of each body, the newest errata.added of the
// entity, the newest review (a note's Review, a decision's Review or
// ReviewedAt). An entity citing nothing, or with no readable body, is left out.
func citedEntities(notes []store.Note, decisions []store.Decision, errata map[string]time.Time, noteBody, decisionBody func(id string) (string, bool)) []lint.CitedEntity {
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
		body, ok := noteBody(n.ID)
		if n.State != domain.NoteActive || !ok {
			continue
		}
		var rv *time.Time
		if n.Review != nil {
			rv = &n.Review.At
		}
		add("note", n.ID, body, n.CreatedAt, rv)
	}
	for _, d := range decisions {
		body, ok := decisionBody(d.ID)
		if d.State != domain.DecisionActive || !ok {
			continue
		}
		var rv *time.Time
		if d.Review != nil {
			rv = &d.Review.At
		}
		add("decision", d.ID, body, d.CreatedAt, d.ReviewedAt, rv)
	}
	return ents
}

// citedCodeCachePath is the project cache file of the path → last change map,
// one per project directory (worktrees share the backend clone, not the HEAD).
func citedCodeCachePath(repoDir, projDir string) string {
	h := fnv.New64a()
	_, _ = h.Write([]byte(projDir))
	return filepath.Join(filepath.Dir(repoDir), fmt.Sprintf("cited-code-%016x.json", h.Sum64()))
}

// CitedCodeFindings runs the cited-code-changed rule (F-0619): the files the
// active notes and decisions cite, in the project repo at projDir. It reads
// the project's git, so it belongs to the default 'cerne lint', not to
// ProjectLint (which runs on every 'cerne next'). The path → last change map
// is kept in the project cache by HEAD, so a run after new commits reads only
// those commits.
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
	ents := citedEntities(notes, decisions, errata,
		func(id string) (string, bool) { b, err := store.LoadNoteContent(repoDir, id); return b, err == nil },
		func(id string) (string, bool) {
			b, err := os.ReadFile(DecisionDocPath(repoDir, id))
			return string(b), err == nil
		})
	// The git window opens at the oldest reference of any entity: an older
	// change cannot be reported.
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
	cachePath := citedCodeCachePath(repoDir, projDir)
	var cache gitback.ChangeCache
	if data, err := os.ReadFile(cachePath); err == nil {
		_ = json.Unmarshal(data, &cache) // a broken cache is a cold run
	}
	last, cache, err := gitback.CachedLastChanges(projDir, paths, window, cache)
	if err != nil {
		return nil, nil // fail open: no project git, no warning
	}
	if data, err := json.Marshal(cache); err == nil {
		_ = os.WriteFile(cachePath, data, 0o644) // best effort
	}
	changes := make(map[string]lint.CodeChange, len(last))
	for p, c := range last {
		changes[p] = lint.CodeChange{SHA: c.SHA, At: c.At, Exists: c.Exists}
	}
	return lint.CitedCodeFindings(ents, changes, citedCodeSince), nil
}
