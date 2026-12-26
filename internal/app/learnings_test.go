package app

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/henriquesakata/cerne/internal/domain"
	"github.com/henriquesakata/cerne/internal/store"
)

var t0 = time.Date(2026, 11, 1, 12, 0, 0, 0, time.UTC)

const withLearnings = "## Resultado\nok\n\n## Aprendizados e desvios\n- the gate reads the clone\n- second thing\n\n## Gauntlet\nBarra: x\n"

// seedLearnFeature writes a feature with a result and a feature.completed event at done.
func seedLearnFeature(t *testing.T, repoDir, id string, st domain.FeatureState, result string, done time.Time, parent string) {
	t.Helper()
	if err := store.SaveFeature(repoDir, store.Feature{ID: id, Title: "Title " + id, State: st, Parent: parent, CreatedAt: t0, UpdatedAt: t0}); err != nil {
		t.Fatal(err)
	}
	p := FeatureDocPath(repoDir, id, "result.md")
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(result), 0o644); err != nil {
		t.Fatal(err)
	}
	ev := domain.NewEvent(id, "feature.completed", nil, "t")
	ev.At = done
	if err := store.AppendEvent(repoDir, ev); err != nil {
		t.Fatal(err)
	}
}

func seedInformingNote(t *testing.T, repoDir, id string, informs []string, st domain.NoteState, created time.Time) {
	t.Helper()
	if err := store.SaveNote(repoDir, store.Note{ID: id, Title: id, State: st, Informs: informs, CreatedAt: created, UpdatedAt: created}); err != nil {
		t.Fatal(err)
	}
}

func listedIDs(r LearningsReport) []string {
	var out []string
	for _, f := range r.Features {
		out = append(out, f.ID)
	}
	return out
}

// F-0598 crit. 9: an epic's learnings are triaged like any feature's.
func TestLearningsTriageRules(t *testing.T) {
	repoDir, _, _ := newFeatureBackend(t)
	seedLearnFeature(t, repoDir, "F-0001", domain.StateImplemented, withLearnings, t0, "")                  // pending, oldest
	seedLearnFeature(t, repoDir, "F-0002", domain.StateDone, withLearnings, t0.Add(1*time.Hour), "")        // pending
	seedLearnFeature(t, repoDir, "F-0003", domain.StateImplemented, withLearnings, t0.Add(2*time.Hour), "") // triaged by a later note
	seedInformingNote(t, repoDir, "N-0001", []string{"F-0003"}, domain.NoteActive, t0.Add(3*time.Hour))
	seedLearnFeature(t, repoDir, "F-0004", domain.StateImplemented, withLearnings, t0.Add(4*time.Hour), "") // earlier note: provenance only
	seedInformingNote(t, repoDir, "N-0002", []string{"F-0004"}, domain.NoteActive, t0.Add(3*time.Hour))
	seedLearnFeature(t, repoDir, "F-0005", domain.StateImplemented, withLearnings, t0.Add(5*time.Hour), "") // triaged by --skip
	if err := store.AppendEvent(repoDir, domain.NewEvent("F-0005", "feature.learnings_triaged", map[string]string{"reason": "x"}, "t")); err != nil {
		t.Fatal(err)
	}
	seedLearnFeature(t, repoDir, "F-0006", domain.StateRejected, withLearnings, t0.Add(6*time.Hour), "")                         // wrong state
	seedLearnFeature(t, repoDir, "E-0007", domain.StateImplemented, withLearnings, t0.Add(7*time.Hour), "")                      // epic, pending (F-0598)
	seedLearnFeature(t, repoDir, "F-0008", domain.StateImplemented, withLearnings, t0.Add(8*time.Hour), "E-0007")                // child of the epic, pending
	seedLearnFeature(t, repoDir, "F-0009", domain.StateImplemented, "## Aprendizados e desvios\nN/A\n", t0.Add(9*time.Hour), "") // no items
	seedLearnFeature(t, repoDir, "F-0010", domain.StateImplemented, withLearnings, t0.Add(10*time.Hour), "")                     // triaged only by a superseded note -> still pending
	seedInformingNote(t, repoDir, "N-0003", []string{"F-0010"}, domain.NoteSuperseded, t0.Add(11*time.Hour))

	r, err := Learnings(repoDir, LearningsOpts{All: true})
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"F-0010", "F-0008", "E-0007", "F-0004", "F-0002", "F-0001"}
	if got := listedIDs(r); fmt.Sprint(got) != fmt.Sprint(want) {
		t.Fatalf("features = %v, want %v", got, want)
	}
	if r.TotalFeatures != 6 || r.TotalItems != 12 {
		t.Errorf("totals = %d features / %d items, want 6 / 12", r.TotalFeatures, r.TotalItems)
	}
	if n := len(r.Features[0].Items); n != 2 || r.Features[0].Items[0].Text != "the gate reads the clone" {
		t.Errorf("items = %+v", r.Features[0].Items)
	}
	if !r.Features[0].CompletedAt.Equal(t0.Add(10 * time.Hour)) {
		t.Errorf("completed_at = %v", r.Features[0].CompletedAt)
	}
}

func TestLearningsLimitSinceFeature(t *testing.T) {
	repoDir, _, _ := newFeatureBackend(t)
	for i := 1; i <= 4; i++ {
		seedLearnFeature(t, repoDir, fmt.Sprintf("F-000%d", i), domain.StateImplemented, withLearnings, t0.Add(time.Duration(i)*24*time.Hour), "")
	}
	r, _ := Learnings(repoDir, LearningsOpts{Limit: 2})
	if fmt.Sprint(listedIDs(r)) != "[F-0004 F-0003]" || r.TotalFeatures != 4 || r.TotalItems != 8 {
		t.Errorf("limit: %v totals %d/%d", listedIDs(r), r.TotalFeatures, r.TotalItems)
	}
	r, _ = Learnings(repoDir, LearningsOpts{All: true, Limit: 1})
	if len(r.Features) != 4 {
		t.Errorf("--all must ignore the limit, got %v", listedIDs(r))
	}
	r, _ = Learnings(repoDir, LearningsOpts{All: true, Since: t0.Add(72 * time.Hour)})
	if fmt.Sprint(listedIDs(r)) != "[F-0004 F-0003]" {
		t.Errorf("since: %v", listedIDs(r))
	}
	r, _ = Learnings(repoDir, LearningsOpts{Feature: "F-0002"})
	if fmt.Sprint(listedIDs(r)) != "[F-0002]" {
		t.Errorf("feature: %v", listedIDs(r))
	}
}

func TestLearningsWritesNothing(t *testing.T) {
	repoDir, _, _ := newFeatureBackend(t)
	seedLearnFeature(t, repoDir, "F-0001", domain.StateImplemented, withLearnings, t0, "")
	before := treeDigest(t, repoDir)
	if _, err := Learnings(repoDir, LearningsOpts{All: true}); err != nil {
		t.Fatal(err)
	}
	if after := treeDigest(t, repoDir); after != before {
		t.Error("Learnings changed the backend clone")
	}
}

func eventsOf(t *testing.T, repoDir, typ string) []domain.Event {
	t.Helper()
	all, err := store.ReadEvents(repoDir)
	if err != nil {
		t.Fatal(err)
	}
	var out []domain.Event
	for _, e := range all {
		if e.Type == typ {
			out = append(out, e)
		}
	}
	return out
}

func TestSkipLearnings(t *testing.T) {
	t.Setenv("CERNE_ACTOR", "tester")
	repoDir, projDir, _ := newFeatureBackend(t)
	seedLearnFeature(t, repoDir, "F-0001", domain.StateImplemented, withLearnings, t0, "")
	seedLearnFeature(t, repoDir, "F-0002", domain.StateImplemented, "## Aprendizados e desvios\nN/A\n", t0, "")
	commitBackend(t, repoDir)
	at := t0.Add(48 * time.Hour)

	if err := SkipLearnings(repoDir, projDir, []string{"F-0001"}, "all provenance", at); err != nil {
		t.Fatal(err)
	}
	evs := eventsOf(t, repoDir, "feature.learnings_triaged")
	if len(evs) != 1 || evs[0].EntityID != "F-0001" || evs[0].Payload["reason"] != "all provenance" || evs[0].Actor != "tester" || !evs[0].At.Equal(at) {
		t.Fatalf("event = %+v", evs)
	}
	if r, _ := Learnings(repoDir, LearningsOpts{All: true}); len(r.Features) != 0 {
		t.Errorf("skipped feature still listed: %v", listedIDs(r))
	}

	for _, tt := range []struct {
		id  string
		err error
	}{{"F-0099", ErrNoSuchFeature}, {"F-0002", ErrNoLearnings}, {"F-0001", ErrAlreadyTriaged}} {
		before := treeDigest(t, filepath.Join(repoDir, "events"))
		if err := SkipLearnings(repoDir, projDir, []string{tt.id}, "", at); !errors.Is(err, tt.err) {
			t.Errorf("%s: err = %v, want %v", tt.id, err, tt.err)
		}
		if treeDigest(t, filepath.Join(repoDir, "events")) != before {
			t.Errorf("%s: a refused skip wrote to the backend", tt.id)
		}
	}
}

func TestLearningsNothingPendingIsAnEmptyList(t *testing.T) {
	repoDir, _, _ := newFeatureBackend(t)
	r, err := Learnings(repoDir, LearningsOpts{All: true})
	if err != nil {
		t.Fatal(err)
	}
	b, _ := json.Marshal(r)
	if !strings.Contains(string(b), `"features":[]`) {
		t.Errorf("json = %s, want \"features\":[]", b)
	}
}

// An imported feature has no completed event: its CreatedAt, which never
// moves, dates the conclusion, so a later edit cannot un-triage it.
func TestLearningsImportedFeatureKeepsItsTriageAfterAnEdit(t *testing.T) {
	repoDir, _, _ := newFeatureBackend(t)
	if err := store.SaveFeature(repoDir, store.Feature{ID: "F-0001", Title: "Old", State: domain.StateImplemented, CreatedAt: t0, UpdatedAt: t0}); err != nil {
		t.Fatal(err)
	}
	p := FeatureDocPath(repoDir, "F-0001", "result.md")
	os.MkdirAll(filepath.Dir(p), 0o755)
	os.WriteFile(p, []byte(withLearnings), 0o644)
	if r, _ := Learnings(repoDir, LearningsOpts{All: true}); len(r.Features) != 1 || !r.Features[0].CompletedAt.Equal(t0) {
		t.Fatalf("before the note: %+v", r.Features)
	}
	seedInformingNote(t, repoDir, "N-0001", []string{"F-0001"}, domain.NoteActive, t0.Add(time.Hour))
	if err := store.SaveFeature(repoDir, store.Feature{ID: "F-0001", Title: "Old, renamed", State: domain.StateImplemented, CreatedAt: t0, UpdatedAt: t0.Add(24 * time.Hour)}); err != nil {
		t.Fatal(err)
	}
	if r, _ := Learnings(repoDir, LearningsOpts{All: true}); len(r.Features) != 0 {
		t.Errorf("a later edit reopened a triaged feature: %v", listedIDs(r))
	}
}

// F-0552 crit. 3: a note the learnings section cites triages the feature even
// when it was created before the completion; an uncited old note does not.
func TestLearningsCountsANoteTheResultCites(t *testing.T) {
	repoDir, _, _ := newFeatureBackend(t)
	cited := "## Resultado\nok\n\n## Aprendizados e desvios\n- recorded in N-0001\n"
	seedLearnFeature(t, repoDir, "F-0001", domain.StateImplemented, cited, t0.Add(time.Hour), "")
	seedLearnFeature(t, repoDir, "F-0002", domain.StateImplemented, withLearnings, t0.Add(time.Hour), "")
	seedInformingNote(t, repoDir, "N-0001", []string{"F-0001"}, domain.NoteActive, t0)
	seedInformingNote(t, repoDir, "N-0002", []string{"F-0002"}, domain.NoteActive, t0)
	r, err := Learnings(repoDir, LearningsOpts{All: true})
	if err != nil {
		t.Fatal(err)
	}
	if got := listedIDs(r); len(got) != 1 || got[0] != "F-0002" {
		t.Errorf("listed = %v, want only F-0002", got)
	}
}

func TestLearningsRecompletionReopensTriage(t *testing.T) {
	repoDir, _, _ := newFeatureBackend(t)
	seedLearnFeature(t, repoDir, "F-0001", domain.StateImplemented, withLearnings, t0, "")
	skip := domain.NewEvent("F-0001", eventLearningsTriaged, nil, "t")
	skip.At = t0.Add(time.Hour)
	store.AppendEvent(repoDir, skip)
	if r, _ := Learnings(repoDir, LearningsOpts{All: true}); len(r.Features) != 0 {
		t.Fatal("skipped feature listed")
	}
	again := domain.NewEvent("F-0001", "feature.completed", nil, "t")
	again.At = t0.Add(2 * time.Hour)
	store.AppendEvent(repoDir, again)
	if r, _ := Learnings(repoDir, LearningsOpts{All: true}); len(r.Features) != 1 {
		t.Errorf("a skip older than the latest completion must not count: %v", listedIDs(r))
	}
}

// A task, an epic and a bug report are feature-shaped: --skip accepts their ids.
func TestSkipLearningsFeatureShapedIDs(t *testing.T) {
	t.Setenv("CERNE_ACTOR", "tester")
	repoDir, projDir, _ := newFeatureBackend(t)
	for _, id := range []string{"T-0005", "E-0001", "B-0001"} {
		seedLearnFeature(t, repoDir, id, domain.StateImplemented, withLearnings, t0, "")
	}
	commitBackend(t, repoDir)
	for _, id := range []string{"T-0005", "E-0001", "b-0001"} {
		if err := SkipLearnings(repoDir, projDir, []string{id}, "triaged", t0.Add(time.Hour)); err != nil {
			t.Errorf("%s: %v", id, err)
		}
	}
}

func TestSkipLearningsRefusesWhatIsNotSkippable(t *testing.T) {
	repoDir, projDir, _ := newFeatureBackend(t)
	seedLearnFeature(t, repoDir, "F-0001", domain.StateInDevelopment, withLearnings, t0, "")
	seedLearnFeature(t, repoDir, "F-0002", domain.StateImplemented, withLearnings, t0, "")
	seedLearnFeature(t, repoDir, "F-0003", domain.StateImplemented, withLearnings, t0, "F-0002")
	seedInformingNote(t, repoDir, "N-0001", nil, domain.NoteActive, t0)
	commitBackend(t, repoDir)
	for _, tt := range []struct {
		id  string
		err error
	}{{"N-0001", ErrNotFeatureID}, {"../F-0002", ErrNotFeatureID}, {"F-0001", ErrNotSkippable}} {
		before := treeDigest(t, filepath.Join(repoDir, "events"))
		if err := SkipLearnings(repoDir, projDir, []string{tt.id}, "", t0); !errors.Is(err, tt.err) {
			t.Errorf("%s: err = %v, want %v", tt.id, err, tt.err)
		}
		if treeDigest(t, filepath.Join(repoDir, "events")) != before {
			t.Errorf("%s: wrote to the backend", tt.id)
		}
	}
	if err := SkipLearnings(repoDir, projDir, []string{" f-0003 "}, "", t0.Add(time.Hour)); err != nil {
		t.Errorf("a lowercase id is canonicalised: %v", err)
	}
	// F-0598 crit. 9: F-0002 is an epic (F-0003's parent): its learnings are skipped too.
	if err := SkipLearnings(repoDir, projDir, []string{"F-0002"}, "nothing durable", t0.Add(time.Hour)); err != nil {
		t.Fatalf("skip an epic: %v", err)
	}
	if evs := eventsOf(t, repoDir, "feature.learnings_triaged"); !slices.ContainsFunc(evs, func(e domain.Event) bool { return e.EntityID == "F-0002" }) {
		t.Errorf("no triage event for the epic: %+v", evs)
	}
	if !strings.Contains(ErrNotSkippable.Error(), "only a concluded feature has learnings to skip") {
		t.Errorf("ErrNotSkippable = %q", ErrNotSkippable)
	}
}

// F-0406: with CountOlder, what concluded before Since is counted apart, not listed.
func TestLearningsCountsOlderApart(t *testing.T) {
	repoDir, _, _ := newFeatureBackend(t)
	seedLearnFeature(t, repoDir, "F-0001", domain.StateImplemented, withLearnings, t0, "")
	seedLearnFeature(t, repoDir, "F-0002", domain.StateImplemented, withLearnings, t0.Add(48*time.Hour), "")
	since := t0.Add(24 * time.Hour)
	r, err := Learnings(repoDir, LearningsOpts{All: true, Since: since, CountOlder: true})
	if err != nil {
		t.Fatal(err)
	}
	if got := listedIDs(r); fmt.Sprint(got) != "[F-0002]" || r.TotalFeatures != 1 || r.TotalItems != 2 {
		t.Errorf("window = %v %+v", got, r)
	}
	if r.OlderFeatures != 1 || r.OlderItems != 2 {
		t.Errorf("older = %d/%d, want 1/2", r.OlderFeatures, r.OlderItems)
	}
	r, _ = Learnings(repoDir, LearningsOpts{All: true, Since: since})
	if r.OlderFeatures != 0 || r.OlderItems != 0 {
		t.Errorf("older counted without CountOlder: %+v", r)
	}
}

// F-0406: the cutoff boundary is inclusive, and Feature with a zero Since (the
// post-complete path) lists a feature of any age.
func TestLearningsCutoffBoundaryAndFeaturePath(t *testing.T) {
	repoDir, _, _ := newFeatureBackend(t)
	cut := time.Date(2026, 11, 13, 0, 0, 0, 0, time.UTC)
	seedLearnFeature(t, repoDir, "F-0001", domain.StateImplemented, withLearnings, cut, "")
	seedLearnFeature(t, repoDir, "F-0002", domain.StateImplemented, withLearnings, cut.Add(-time.Second), "")
	r, err := Learnings(repoDir, LearningsOpts{All: true, Since: cut, CountOlder: true})
	if err != nil {
		t.Fatal(err)
	}
	if fmt.Sprint(listedIDs(r)) != "[F-0001]" || r.OlderFeatures != 1 {
		t.Errorf("boundary: %v older=%d", listedIDs(r), r.OlderFeatures)
	}
	r, _ = Learnings(repoDir, LearningsOpts{All: true, Feature: "F-0002"})
	if fmt.Sprint(listedIDs(r)) != "[F-0002]" {
		t.Errorf("feature path: %v", listedIDs(r))
	}
}

// F-0656 crit. 1, 2, 3: an errata of an informing note, or a link of a note to the
// card, after the conclusion triages it; anything else leaves it listed.
func TestLearningsCountsNoteErrataAndLinkAfterConclusion(t *testing.T) {
	repoDir, _, _ := newFeatureBackend(t)
	old := t0.Add(-48 * time.Hour)
	touch := func(note, typ string, at time.Time, informs string) {
		t.Helper()
		ev := domain.NewEvent(note, typ, map[string]string{"informs": informs}, "t")
		ev.At = at
		if err := store.AppendEvent(repoDir, ev); err != nil {
			t.Fatal(err)
		}
	}
	for i, id := range []string{"F-0001", "F-0002", "F-0003", "F-0004", "F-0005", "F-0006"} {
		seedLearnFeature(t, repoDir, id, domain.StateImplemented, withLearnings, t0.Add(time.Duration(i)*time.Minute), "")
	}
	after := t0.Add(time.Hour)
	// F-0001: note created before, errata after (the F-0648 / N-0092 shape).
	seedInformingNote(t, repoDir, "N-0001", []string{"F-0001"}, domain.NoteActive, old)
	touch("N-0001", "errata.added", after, "")
	// F-0002: note created before, linked to it after.
	seedInformingNote(t, repoDir, "N-0002", []string{"F-0002"}, domain.NoteActive, old)
	touch("N-0002", "note.linked", after, "F-0002")
	// F-0003: errata before the conclusion stays pending.
	seedInformingNote(t, repoDir, "N-0003", []string{"F-0003"}, domain.NoteActive, old)
	touch("N-0003", "errata.added", t0.Add(-time.Hour), "")
	// F-0004: the errata is of a note that does not inform it.
	seedInformingNote(t, repoDir, "N-0004", []string{"F-0099"}, domain.NoteActive, old)
	touch("N-0004", "errata.added", after, "")
	// F-0005: the note informs it, but the link after is to another card.
	seedInformingNote(t, repoDir, "N-0005", []string{"F-0005"}, domain.NoteActive, old)
	touch("N-0005", "note.linked", after, "F-0006")
	// F-0006 is pending with no note at all.

	r, err := Learnings(repoDir, LearningsOpts{All: true})
	if err != nil {
		t.Fatal(err)
	}
	if got, want := listedIDs(r), []string{"F-0006", "F-0005", "F-0004", "F-0003"}; fmt.Sprint(got) != fmt.Sprint(want) {
		t.Fatalf("features = %v, want %v", got, want)
	}

	// Completing again reopens: the errata is now older than the conclusion.
	again := domain.NewEvent("F-0001", "feature.completed", nil, "t")
	again.At = after.Add(time.Hour)
	store.AppendEvent(repoDir, again)
	r, _ = Learnings(repoDir, LearningsOpts{All: true})
	if !slices.Contains(listedIDs(r), "F-0001") {
		t.Errorf("a touch older than the latest completion must not count: %v", listedIDs(r))
	}
}

func backendCommits(t *testing.T, repoDir string) int {
	t.Helper()
	out, err := exec.Command("git", "-C", repoDir, "rev-list", "--count", "HEAD").Output()
	if err != nil {
		t.Fatal(err)
	}
	n, _ := strconv.Atoi(strings.TrimSpace(string(out)))
	return n
}

// F-0656 crit. 4: several cards are skipped in one backend commit; a repeated id counts once.
func TestSkipLearningsBatchIsOneCommit(t *testing.T) {
	t.Setenv("CERNE_ACTOR", "tester")
	repoDir, projDir, _ := newFeatureBackend(t)
	for _, id := range []string{"F-0001", "F-0002", "F-0003"} {
		seedLearnFeature(t, repoDir, id, domain.StateImplemented, withLearnings, t0, "")
	}
	commitBackend(t, repoDir)
	before := backendCommits(t, repoDir)
	if err := SkipLearnings(repoDir, projDir, []string{"F-0001", "f-0002", "F-0003", "F-0001"}, "provenance", t0.Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
	if got := backendCommits(t, repoDir) - before; got != 1 {
		t.Errorf("backend commits = %d, want 1", got)
	}
	if evs := eventsOf(t, repoDir, eventLearningsTriaged); len(evs) != 3 {
		t.Errorf("events = %d, want 3 (a repeated id counts once)", len(evs))
	}
}

// F-0656 crit. 4: one refusal writes nothing and every refusal is listed, errors.Is intact.
func TestSkipLearningsBatchRefusesAllOrNothing(t *testing.T) {
	repoDir, projDir, _ := newFeatureBackend(t)
	seedLearnFeature(t, repoDir, "F-0001", domain.StateImplemented, withLearnings, t0, "")
	seedLearnFeature(t, repoDir, "F-0002", domain.StateImplemented, "## Aprendizados e desvios\nN/A\n", t0, "")
	commitBackend(t, repoDir)
	before := backendCommits(t, repoDir)
	err := SkipLearnings(repoDir, projDir, []string{"F-0001", "F-0002", "F-0099"}, "", t0.Add(time.Hour))
	if !errors.Is(err, ErrNoLearnings) || !errors.Is(err, ErrNoSuchFeature) {
		t.Fatalf("err = %v, want both ErrNoLearnings and ErrNoSuchFeature", err)
	}
	if !strings.Contains(err.Error(), "F-0002") || !strings.Contains(err.Error(), "F-0099") {
		t.Errorf("refusals not listed: %v", err)
	}
	if backendCommits(t, repoDir) != before || len(eventsOf(t, repoDir, eventLearningsTriaged)) != 0 {
		t.Error("a refused batch wrote to the backend")
	}
}

// F-0747 crit. 5: --skip records the note that already said it, checked to
// exist and to be older than the start of every card; a refusal writes nothing.
func TestSkipLearningsCoveredBy(t *testing.T) {
	repoDir, projDir, _ := newFeatureBackend(t)
	for _, id := range []string{"F-0001", "F-0002"} {
		seedLearnFeature(t, repoDir, id, domain.StateImplemented, withLearnings, t0.Add(9*time.Hour), "")
	}
	for i, at := range []time.Time{t0.Add(2 * time.Hour), t0.Add(6 * time.Hour)} { // a restart: the first start counts
		ev := domain.NewEvent("F-0001", "feature.started", nil, "t")
		ev.ID, ev.At = fmt.Sprintf("start-%d", i), at
		if err := store.AppendEvent(repoDir, ev); err != nil {
			t.Fatal(err)
		}
	}
	seedInformingNote(t, repoDir, "N-0001", nil, domain.NoteActive, t0.Add(-time.Hour))
	seedInformingNote(t, repoDir, "N-0002", nil, domain.NoteActive, t0.Add(time.Hour))      // before F-0001 starts, after F-0002 (no start) is born
	seedInformingNote(t, repoDir, "N-0004", nil, domain.NoteSuperseded, t0.Add(-time.Hour)) // out of force before both
	seedInformingNote(t, repoDir, "N-0003", nil, domain.NoteActive, t0.Add(3*time.Hour))    // between the two starts
	commitBackend(t, repoDir)
	at := t0.Add(48 * time.Hour)

	before := treeDigest(t, filepath.Join(repoDir, "events"))
	for _, tt := range []struct {
		card, note string
		err        error
	}{{"F-0001", "N-0099", ErrNoSuchNote}, {"F-0001", "D-0001", ErrNoSuchNote}, {"F-0001", "N-0003", ErrNoteNotEarlier}, {"F-0001", "N-0004", ErrNoteNotEarlier}, {"F-0002", "N-0002", ErrNoteNotEarlier}} {
		if err := SkipLearnings(repoDir, projDir, []string{tt.card}, "", at, "N-0001", tt.note); !errors.Is(err, tt.err) || !strings.Contains(err.Error(), tt.note) {
			t.Errorf("%s by %s: err = %v, want %v", tt.card, tt.note, err, tt.err)
		}
	}
	if treeDigest(t, filepath.Join(repoDir, "events")) != before {
		t.Error("a refused skip wrote to the backend")
	}
	if err := SkipLearnings(repoDir, projDir, []string{"F-0001"}, "seen", at, "n-0001", "N-0002", "N-0001"); err != nil {
		t.Fatal(err)
	}
	if err := SkipLearnings(repoDir, projDir, []string{"F-0002"}, "", at); err != nil {
		t.Fatal(err)
	}
	evs := eventsOf(t, repoDir, "feature.learnings_triaged")
	if len(evs) != 2 || evs[0].Payload["covered_by"] != "N-0001,N-0002" || evs[0].Payload["reason"] != "seen" {
		t.Fatalf("events = %+v", evs)
	}
	if _, ok := evs[1].Payload["covered_by"]; ok {
		t.Errorf("a skip with no note carries the field: %+v", evs[1])
	}
}
