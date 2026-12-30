package app

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/henriquesakata/cerne/internal/cost"
	"github.com/henriquesakata/cerne/internal/domain"
	"github.com/henriquesakata/cerne/internal/store"
)

func precedentCard(t *testing.T, repo, id string, st domain.FeatureState, parent string, day int, spec string, comps ...string) {
	t.Helper()
	at := time.Date(2026, 10, day, 12, 0, 0, 0, time.UTC)
	if err := store.SaveFeature(repo, store.Feature{ID: id, Title: "Title " + id, State: st, Parent: parent, Components: comps, CreatedAt: at, UpdatedAt: at}); err != nil {
		t.Fatal(err)
	}
	if spec != "" {
		dir := filepath.Join(repo, "content", "features", id)
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, "spec.md"), []byte("# "+id+"\n\n## Problem\n\n"+spec+"\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

// picked is pickPrecedents over the cards and documents of repo.
func picked(t *testing.T, repo, id string, paths, comps []string) []precedentPick {
	t.Helper()
	feats, err := store.LoadAllFeatures(repo)
	if err != nil {
		t.Fatal(err)
	}
	return pickPrecedents(feats, id, paths, comps, traitsByDocs(repo))
}

// F-0696 crit. 1: a shared cited path beats a shared component, a component
// beats the date; an epic, the card itself and a rejected card are out; three at most.
func TestPickPrecedents(t *testing.T) {
	repo := t.TempDir()
	precedentCard(t, repo, "F-0001", domain.StateDone, "", 1, "It edits `internal/app/context.go` here.", "cli")
	precedentCard(t, repo, "F-0002", domain.StateImplemented, "", 2, "", "cli", "app")
	precedentCard(t, repo, "F-0003", domain.StateDone, "", 9, "", "app")
	precedentCard(t, repo, "F-0004", domain.StateDone, "", 8, "", "docs")
	precedentCard(t, repo, "F-0005", domain.StateRejected, "", 10, "`internal/app/context.go`", "app")
	precedentCard(t, repo, "E-0006", domain.StateDone, "", 11, "`internal/app/context.go`", "app")
	precedentCard(t, repo, "F-0007", domain.StateDone, "E-0006", 3, "", "app")
	precedentCard(t, repo, "F-0008", domain.StateInDevelopment, "", 4, "", "app", "cli")
	precedentCard(t, repo, "F-0009", domain.StateDone, "", 5, "", "app", "cli")

	got := picked(t, repo, "F-0009", []string{"internal/app/context.go"}, []string{"app", "cli"})
	var ids []string
	for _, p := range got {
		ids = append(ids, p.f.ID)
	}
	// F-0001 by path; then components in common (F-0002 has two); F-0003 and F-0007 have one, the newer first, capped at 3.
	if want := []string{"F-0001", "F-0002", "F-0003"}; !equalStrings(ids, want) {
		t.Fatalf("picked %v, want %v", ids, want)
	}
	if got[0].why != "internal/app/context.go" || got[1].why != "app, cli" {
		t.Errorf("why = %q, %q", got[0].why, got[1].why)
	}
}

func equalStrings(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

// precedentDelivered seeds a delivered card with rework, a critic pass, a lost
// Gauntlet round, an anchor with cerne failures and a note informing it.
func precedentDelivered(t *testing.T, c *criticFixture, withAnchor bool) {
	t.Helper()
	long := strings.Repeat("x", 200)
	e := criticEv("e1", "F-0001", "1", "1", `["`+long+`"]`)
	c.card("F-0001", "padrão", []string{"cli"}, e,
		reworkEv("w1", "feature.created", "F-0001", nil),
		reworkEv("w3", "feature.doc_edited", "F-0001", map[string]string{"doc": "spec", "reason": "tighten"}))
	body := "# F-0001\n\n## Resultado\n\nOk.\n\n## Gauntlet\n\nBarra: x\nRodada 1 — derrota: \"o juiz achou a regra torta\"\nRodada 2 — vitória: \"ok\"\n"
	if withAnchor {
		var err error
		body, err = cost.Stamp(body, cost.Report{ID: "F-0001", Messages: 1, Sessions: 1, Counters: cost.Counters{Input: 10},
			Cerne: &cost.CerneUse{Calls: 5, Failed: 2, FailedByClass: map[string]int{"flag": 2}, Source: "logs"}})
		if err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(c.repo, "content", "features", "F-0001", "result.md"), []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := store.SaveNote(c.repo, store.Note{ID: "N-0001", Title: "A lesson", State: domain.NoteActive, Informs: []string{"F-0001"}}); err != nil {
		t.Fatal(err)
	}
}

// F-0696 crit. 2, 5: every field comes from the backend alone — the transcript
// and cache locations point nowhere — and the texts stay whole for the indexers.
func TestPrecedentOf(t *testing.T) {
	t.Setenv("HOME", filepath.Join(t.TempDir(), "nowhere"))
	t.Setenv("CERNE_CACHE_DIR", filepath.Join(t.TempDir(), "nowhere"))
	c := newCriticFixture(t)
	precedentDelivered(t, c, true)
	p, err := PrecedentOf(c.repo, "F-0001")
	if err != nil {
		t.Fatal(err)
	}
	if p.ID != "F-0001" || p.Level != "padrão" || p.State != "implemented" {
		t.Errorf("identity = %+v", p)
	}
	if p.Rework == nil || p.Rework.Total != 1 || p.Critic == nil || p.Critic.Majors != 1 || len(p.Passes) != 1 || len(p.Passes[0].Fixed[0]) != 200 {
		t.Errorf("rework %+v critic %+v passes %+v", p.Rework, p.Critic, p.Passes)
	}
	if len(p.Rounds) != 2 || p.Rounds[0].Outcome != "loss" || p.Rounds[0].Judge != "o juiz achou a regra torta" {
		t.Errorf("rounds = %+v", p.Rounds)
	}
	if p.CerneFailures["flag"] != 2 {
		t.Errorf("cerne failures = %v", p.CerneFailures)
	}
	if len(p.Notes) != 1 || p.Notes[0].ID != "N-0001" {
		t.Errorf("notes = %+v", p.Notes)
	}
}

// F-0696 crit. 2: no anchor means no cerne measure (nil), not an empty count;
// what events and the result hold still comes.
func TestPrecedentOfUnstamped(t *testing.T) {
	c := newCriticFixture(t)
	precedentDelivered(t, c, false)
	p, err := PrecedentOf(c.repo, "F-0001")
	if err != nil {
		t.Fatal(err)
	}
	if p.CerneFailures != nil || p.Rework == nil || len(p.Rounds) != 2 || p.Level != "padrão" {
		t.Errorf("unstamped = %+v", p)
	}
	bare := newCriticFixture(t)
	bare.card("F-0002", "", nil)
	os.Remove(filepath.Join(bare.repo, "content", "features", "F-0002", "result.md"))
	q, err := PrecedentOf(bare.repo, "F-0002")
	if err != nil || q.Rework != nil || q.Critic != nil || q.Rounds != nil || q.CerneFailures != nil {
		t.Errorf("bare = %+v %v", q, err)
	}
}

// F-0696 crit. 2: a text is cut at 160 characters, counted in runes.
func TestCutText(t *testing.T) {
	if got := cutText(strings.Repeat("é", 200), 160); len([]rune(got)) != 160 || !strings.HasSuffix(got, "…") {
		t.Errorf("cut = %d runes", len([]rune(got)))
	}
	if got := cutText("short  text\n", 160); got != "short text" {
		t.Errorf("short = %q", got)
	}
}

// F-0696 crit. 4: the package carries the precedents (JSON field of their own,
// omitted with none); a tight budget cuts the rings and keeps them.
func TestTaskContextPrecedents(t *testing.T) {
	repo := contextFixture(t)
	full, err := TaskContext(repo, "T-0002", DefaultContextBudget)
	if err != nil {
		t.Fatal(err)
	}
	if len(full.Precedents) != 1 || full.Precedents[0].ID != "F-0009" || full.Precedents[0].Why != "cli" {
		t.Fatalf("precedents = %+v", full.Precedents)
	}
	if !strings.Contains(full.Text(), "## precedents") || !strings.Contains(full.Text(), "F-0009  [done]") {
		t.Errorf("text has no precedent:\n%s", full.Text())
	}
	raw, _ := json.Marshal(full)
	if !strings.Contains(string(raw), `"precedents":[{"id":"F-0009"`) {
		t.Errorf("json: %s", raw)
	}
	tight, err := TaskContext(repo, "T-0002", 1)
	if err != nil {
		t.Fatal(err)
	}
	if len(tight.Items) != 0 || len(tight.Precedents) != 1 {
		t.Errorf("tight: items %d, precedents %d: the rings leave before the precedents", len(tight.Items), len(tight.Precedents))
	}
	epic, err := TaskContext(repo, "E-0001", DefaultContextBudget)
	if err != nil || len(epic.Precedents) != 0 {
		t.Errorf("an epic has no precedent: %v %v", epic.Precedents, err)
	}
}

// F-0696 crit. 1 (amended after round 1): a card with a lesson — a critic
// major, a lost Gauntlet round or rework — comes before a clean one, whatever
// the clean one shares; inside each group, paths, then components, then the newest.
func TestPickPrecedentsLessonFirst(t *testing.T) {
	ids := func(got []precedentPick) []string {
		var out []string
		for _, p := range got {
			out = append(out, p.f.ID)
		}
		return out
	}
	lost := func(repo, id string) {
		t.Helper()
		body := "# " + id + "\n\n## Resultado\n\nOk.\n\n## Gauntlet\n\nBarra: x\nRodada 1 — derrota: \"o outro lado viu antes\"\nRodada 2 — vitória: \"ok\"\n"
		if err := os.WriteFile(filepath.Join(repo, "content", "features", id, "result.md"), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	event := func(repo string, ev domain.Event) {
		t.Helper()
		if err := store.AppendEvent(repo, ev); err != nil {
			t.Fatal(err)
		}
	}

	repo := t.TempDir()
	precedentCard(t, repo, "F-0001", domain.StateDone, "", 9, "It edits `internal/app/context.go`.", "cli") // clean, shares the path
	precedentCard(t, repo, "F-0005", domain.StateDone, "", 8, "Nothing cited.", "app", "cli")               // clean, two components
	precedentCard(t, repo, "F-0002", domain.StateDone, "", 1, "It edits `internal/app/context.go`.", "app") // critic major, shares the path
	event(repo, criticEv("c1", "F-0002", "1", "1", `["a wrong attribution"]`))
	precedentCard(t, repo, "F-0003", domain.StateDone, "", 2, "Nothing cited.", "app") // lost a round
	lost(repo, "F-0003")
	precedentCard(t, repo, "F-0004", domain.StateImplemented, "", 3, "Nothing cited.", "app") // rework: a spec amended after the approval
	event(repo, reworkEv("w1", "feature.created", "F-0004", nil))
	event(repo, reworkEv("w2", "feature.approved", "F-0004", nil))
	event(repo, reworkEv("w3", "feature.doc_edited", "F-0004", map[string]string{"doc": "spec", "reason": "tighten"}))
	precedentCard(t, repo, "F-0006", domain.StateDone, "", 7, "Nothing cited.", "app") // a critic pass with no major is no lesson
	event(repo, criticEv("c2", "F-0006", "1", "0", `[]`))
	precedentCard(t, repo, "F-0009", domain.StateDone, "", 10, "", "app", "cli")

	got := picked(t, repo, "F-0009", []string{"internal/app/context.go"}, []string{"app", "cli"})
	if want := []string{"F-0002", "F-0004", "F-0003"}; !equalStrings(ids(got), want) {
		t.Fatalf("picked %v, want the lessons first: %v", ids(got), want)
	}

	// With one lesson only, the clean cards fill the rest in the old order.
	repo2 := t.TempDir()
	precedentCard(t, repo2, "F-0001", domain.StateDone, "", 9, "It edits `internal/app/context.go`.", "cli")
	precedentCard(t, repo2, "F-0005", domain.StateDone, "", 8, "Nothing cited.", "app", "cli")
	precedentCard(t, repo2, "F-0003", domain.StateDone, "", 2, "Nothing cited.", "app")
	lost(repo2, "F-0003")
	precedentCard(t, repo2, "F-0009", domain.StateDone, "", 10, "", "app", "cli")
	got = picked(t, repo2, "F-0009", []string{"internal/app/context.go"}, []string{"app", "cli"})
	if want := []string{"F-0003", "F-0001", "F-0005"}; !equalStrings(ids(got), want) {
		t.Fatalf("picked %v, want %v", ids(got), want)
	}
}
