package lint

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/henriquesakata/cerne/internal/domain"
	"github.com/henriquesakata/cerne/internal/store"
)

// TestStaleNoteFindings pins the stale-note rule: an active note whose --informs
// targets are ALL terminal (feature implemented/rejected/superseded, decision
// superseded) is flagged; a note with any live target, no targets, or a note that
// is itself already superseded is left alone.
func TestStaleNoteFindings(t *testing.T) {
	dir := t.TempDir()
	now := time.Now().UTC()

	features := []store.Feature{
		{ID: "F-0001", Title: "Concluída", State: domain.StateImplemented},
		{ID: "F-0002", Title: "Em curso", State: domain.StateInDevelopment},
	}
	for _, f := range features {
		f.CreatedAt, f.UpdatedAt = now, now
		if err := store.SaveFeature(dir, f); err != nil {
			t.Fatalf("SaveFeature: %v", err)
		}
	}
	decisions := []store.Decision{
		{ID: "D-0001", Title: "Vigente", State: domain.DecisionActive},
		{ID: "D-0002", Title: "Antiga", State: domain.DecisionSuperseded},
	}
	for _, d := range decisions {
		d.CreatedAt, d.UpdatedAt = now, now
		if err := store.SaveDecision(dir, d); err != nil {
			t.Fatalf("SaveDecision: %v", err)
		}
	}
	notes := []store.Note{
		{ID: "N-0001", Title: "informa só feature concluída", State: domain.NoteActive, Informs: []string{"F-0001"}},            // stale
		{ID: "N-0002", Title: "informa feature em curso", State: domain.NoteActive, Informs: []string{"F-0002"}},               // live target
		{ID: "N-0003", Title: "informa concluída e em curso", State: domain.NoteActive, Informs: []string{"F-0001", "F-0002"}}, // not ALL terminal
		{ID: "N-0004", Title: "sem informs", State: domain.NoteActive},                                                         // no informs
		{ID: "N-0005", Title: "informa decisão superseded", State: domain.NoteActive, Informs: []string{"D-0002"}},             // stale
		{ID: "N-0006", Title: "informa decisão vigente", State: domain.NoteActive, Informs: []string{"D-0001"}},                // live target
		{ID: "N-0007", Title: "já aposentada", State: domain.NoteSuperseded, Informs: []string{"F-0001"}},                      // not active
		{ID: "N-0008", Title: "durável, ainda que informe feature concluída", State: domain.NoteActive, Informs: []string{"F-0001"}, Durable: true}, // durable → skip
	}
	for _, n := range notes {
		n.CreatedAt, n.UpdatedAt = now, now
		if err := store.SaveNote(dir, n); err != nil {
			t.Fatalf("SaveNote: %v", err)
		}
	}

	got := staleNoteFindings(nil, dir, features, decisions, notes, nil)

	// Exactly N-0001 (feature implemented) and N-0005 (decision superseded).
	want := map[string]bool{"N-0001": true, "N-0005": true}
	if len(got) != len(want) {
		t.Fatalf("got %d stale-note findings, want %d: %+v", len(got), len(want), got)
	}
	for _, f := range got {
		if f.Rule != RuleStaleNote {
			t.Errorf("finding rule = %q, want %q (%+v)", f.Rule, RuleStaleNote, f)
		}
		if !want[f.Entity] {
			t.Errorf("unexpected stale-note for %q (%+v)", f.Entity, f)
		}
		delete(want, f.Entity)
	}
	if len(want) != 0 {
		t.Errorf("missing stale-note findings for: %v", want)
	}

	// The detail names the terminal target(s) with their raw state.
	for _, f := range got {
		if f.Entity == "N-0001" && !strings.Contains(f.Detail, "F-0001 implemented") {
			t.Errorf("N-0001 detail should name 'F-0001 implemented': %q", f.Detail)
		}
		if f.Entity == "N-0005" && !strings.Contains(f.Detail, "D-0002 superseded") {
			t.Errorf("N-0005 detail should name 'D-0002 superseded': %q", f.Detail)
		}
	}
}

// TestStaleNoteSparesLearningNotes pins F-0552: a note recording a learning of a
// concluded feature is not stale; everything else keeps its finding.
func TestStaleNoteSparesLearningNotes(t *testing.T) {
	dir := t.TempDir()
	done := time.Date(2026, 1, 10, 0, 0, 0, 0, time.UTC)
	before, after := done.Add(-time.Hour), done.Add(time.Hour)
	features := []store.Feature{
		{ID: "F-0001", Title: "Concluída", State: domain.StateImplemented},
		{ID: "F-0002", Title: "Rejeitada", State: domain.StateRejected},
	}
	var events []domain.Event
	for _, f := range features {
		ev := domain.NewEvent(f.ID, "feature.completed", nil, "t")
		ev.At = done
		events = append(events, ev)
	}
	result := "## Resultado\n\nx\n\n## Aprendizados e desvios\n\n- N-0002 explica\n"
	p := filepath.Join(dir, "content", "features", "F-0001", "result.md")
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(result), 0o644); err != nil {
		t.Fatal(err)
	}
	mk := func(id string, created time.Time, informs ...string) store.Note {
		return store.Note{ID: id, State: domain.NoteActive, Informs: informs, CreatedAt: created}
	}
	notes := []store.Note{
		mk("N-0001", after, "F-0001"),           // F-0552 crit. 1: created after the completion
		mk("N-0002", before, "F-0001"),          // F-0552 crit. 2: cited in the learnings
		mk("N-0003", before, "F-0001"),          // F-0552 crit. 4: old and not cited
		mk("N-0004", after, "F-0001", "F-0002"), // F-0552 crit. 5: one target is rejected
	}
	got := map[string]bool{}
	for _, f := range staleNoteFindings(nil, dir, features, nil, notes, events) {
		got[f.Entity] = true
	}
	if got["N-0001"] || got["N-0002"] {
		t.Errorf("learning notes flagged: %v", got)
	}
	if !got["N-0003"] || !got["N-0004"] {
		t.Errorf("stale notes spared: %v", got)
	}
}

// F-0656 crit. 3: the stale-note rule spares a note errata'd or linked after the
// conclusion (the F-0648 / N-0092 shape: created before, touched after).
func TestStaleNoteSparesNotesTouchedAfterConclusion(t *testing.T) {
	done := time.Date(2026, 1, 10, 0, 0, 0, 0, time.UTC)
	features := []store.Feature{{ID: "F-0001", State: domain.StateImplemented}, {ID: "F-0002", State: domain.StateImplemented}}
	mkEv := func(id, typ string, at time.Time, informs string) domain.Event {
		e := domain.NewEvent(id, typ, map[string]string{"informs": informs}, "t")
		e.At = at
		return e
	}
	events := []domain.Event{
		mkEv("F-0001", "feature.completed", done, ""),
		mkEv("F-0002", "feature.completed", done, ""),
		mkEv("N-0001", "errata.added", done.Add(time.Hour), ""),
		mkEv("N-0002", "note.linked", done.Add(time.Hour), "F-0001"),
		mkEv("N-0003", "errata.added", done.Add(-time.Hour), ""),
		mkEv("N-0004", "note.linked", done.Add(time.Hour), "F-0002"), // another card
	}
	old := done.Add(-24 * time.Hour)
	notes := []store.Note{
		{ID: "N-0001", State: domain.NoteActive, Informs: []string{"F-0001"}, CreatedAt: old},
		{ID: "N-0002", State: domain.NoteActive, Informs: []string{"F-0001"}, CreatedAt: old},
		{ID: "N-0003", State: domain.NoteActive, Informs: []string{"F-0001"}, CreatedAt: old},
		{ID: "N-0004", State: domain.NoteActive, Informs: []string{"F-0001"}, CreatedAt: old},
	}
	got := map[string]bool{}
	for _, f := range staleNoteFindings(nil, t.TempDir(), features, nil, notes, events) {
		got[f.Entity] = true
	}
	if got["N-0001"] || got["N-0002"] {
		t.Errorf("touched notes flagged: %v", got)
	}
	if !got["N-0003"] || !got["N-0004"] {
		t.Errorf("untouched notes spared: %v", got)
	}
}
