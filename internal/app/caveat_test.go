package app

import (
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/henriquesakata/cerne/internal/domain"
	"github.com/henriquesakata/cerne/internal/store"
)

var caveatToday = time.Date(2026, 12, 21, 10, 0, 0, 0, time.UTC)

func newTestCaveat(t *testing.T, repoDir, projDir, title string) store.Caveat {
	t.Helper()
	c, err := CreateCaveat(repoDir, projDir, CaveatInput{
		Title: title, Gist: "Do not run sync-realm apply from main until MR 42 merges.", Until: "2026-12-28",
		When: []string{"bash:sync-realm", "edit:infra/auth/**"},
	}, caveatToday)
	if err != nil {
		t.Fatalf("CreateCaveat: %v", err)
	}
	return c
}

func caveatEvents(t *testing.T, repoDir, id string) []domain.Event {
	t.Helper()
	events, err := store.ReadEvents(repoDir)
	if err != nil {
		t.Fatal(err)
	}
	return slices.DeleteFunc(events, func(e domain.Event) bool { return e.EntityID != id })
}

// F-0699 crit. 2: an active CV- with its fields and the creation event.
func TestCaveatNew(t *testing.T) {
	repoDir, projDir, _ := newFeatureBackend(t)
	f := pendingOrigin(t, repoDir, projDir, "Feature informada", nil, nil)
	c, err := CreateCaveat(repoDir, projDir, CaveatInput{
		Title: "  Realm de produção à frente da main  ", Gist: "  Não rode\nsync-realm da main.  ", Until: "2026-12-28",
		Body: "contexto", When: []string{"bash: sync-realm ", "edit:./infra/auth/**"}, Informs: []string{f.ID},
		Facets: []string{"infra"}, Components: []string{"realm"},
	}, caveatToday)
	if err != nil {
		t.Fatalf("CreateCaveat: %v", err)
	}
	if c.ID != "CV-0001" || c.State != domain.CaveatActive || c.Title != "Realm de produção à frente da main" ||
		c.Gist != "Não rode sync-realm da main." || c.Until != "2026-12-28" {
		t.Fatalf("caveat = %+v", c)
	}
	got, err := store.LoadCaveat(repoDir, c.ID)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(got.When, []string{"bash:sync-realm", "edit:infra/auth/**"}) || !slices.Equal(got.Informs, []string{f.ID}) ||
		got.Body != "contexto" || !slices.Equal(got.Facets, []string{"infra"}) || !slices.Equal(got.Components, []string{"realm"}) || got.Actor == "" {
		t.Fatalf("persisted = %+v", got)
	}
	evs := caveatEvents(t, repoDir, c.ID)
	if len(evs) != 1 || evs[0].Type != "caveat.created" || evs[0].Actor == "" || evs[0].Payload["until"] != "2026-12-28" {
		t.Fatalf("events = %+v, want one caveat.created with actor and until", evs)
	}
}

// F-0699 crit. 1: each refusal by its error, nothing written.
func TestCaveatNewRefusalsApp(t *testing.T) {
	repoDir, projDir, _ := newFeatureBackend(t)
	ok := CaveatInput{Title: "Aviso", Gist: "faça isto", Until: "2026-12-28"}
	long := make([]rune, domain.GistMax+1)
	for i := range long {
		long[i] = 'x'
	}
	cases := []struct {
		name string
		mod  func(*CaveatInput)
		want error
	}{
		{"no gist", func(in *CaveatInput) { in.Gist = " " }, domain.ErrEmptyGist},
		{"long gist", func(in *CaveatInput) { in.Gist = string(long) }, domain.ErrGistTooLong},
		{"no until", func(in *CaveatInput) { in.Until = "" }, ErrCaveatUntilRequired},
		{"past until", func(in *CaveatInput) { in.Until = "2026-12-20" }, domain.ErrCaveatUntilPast},
		{"far until", func(in *CaveatInput) { in.Until = "2027-01-21" }, domain.ErrCaveatUntilTooFar},
		{"bad when", func(in *CaveatInput) { in.When = []string{"git status"} }, domain.ErrTriggerKind},
		{"no title", func(in *CaveatInput) { in.Title = " " }, ErrCaveatTitleRequired},
	}
	for _, tc := range cases {
		in := ok
		tc.mod(&in)
		if _, err := CreateCaveat(repoDir, projDir, in, caveatToday); !errors.Is(err, tc.want) {
			t.Errorf("%s: err = %v, want %v", tc.name, err, tc.want)
		}
	}
	if all, _ := store.LoadAllCaveats(repoDir); len(all) != 0 {
		t.Fatalf("refusals wrote %d caveats", len(all))
	}
}

// F-0699 crit. 3: a similar title on an active caveat refuses; --force passes.
func TestCaveatNewDuplicate(t *testing.T) {
	repoDir, projDir, _ := newFeatureBackend(t)
	first := newTestCaveat(t, repoDir, projDir, "Não rodar sync-realm da main até o merge")
	in := CaveatInput{Title: "Não rodar sync-realm da main até o merge!", Gist: "g", Until: "2026-12-28"}
	_, err := CreateCaveat(repoDir, projDir, in, caveatToday)
	if !errors.Is(err, ErrSimilarExists) {
		t.Fatalf("err = %v, want ErrSimilarExists", err)
	}
	in.Force = true
	c, err := CreateCaveat(repoDir, projDir, in, caveatToday)
	if err != nil || c.ID != "CV-0002" {
		t.Fatalf("forced = %+v, %v", c, err)
	}
	if evs := caveatEvents(t, repoDir, c.ID); evs[0].Payload["guard"] != "forced" {
		t.Fatalf("forced creation event = %+v", evs[0])
	}
	// A closed caveat no longer collides.
	if _, err := ResolveCaveat(repoDir, projDir, first.ID, ""); err != nil {
		t.Fatal(err)
	}
	if _, err := ResolveCaveat(repoDir, projDir, c.ID, ""); err != nil {
		t.Fatal(err)
	}
	in.Force = false
	if _, err := CreateCaveat(repoDir, projDir, in, caveatToday); err != nil {
		t.Fatalf("after closing both: %v", err)
	}
}

// F-0699 crit. 4: done, drop and extend, their events, the extend ceiling
// and the refusals on a closed caveat.
func TestCaveatDoneDropExtend(t *testing.T) {
	repoDir, projDir, _ := newFeatureBackend(t)
	a := newTestCaveat(t, repoDir, projDir, "Primeiro aviso de realm")
	b := newTestCaveat(t, repoDir, projDir, "Segundo aviso sobre deploy")
	c := newTestCaveat(t, repoDir, projDir, "Terceiro: congelamento de schema")

	if _, err := ExtendCaveat(repoDir, projDir, c.ID, "2027-01-05", " ", caveatToday); !errors.Is(err, ErrCaveatReasonRequired) {
		t.Fatalf("extend without reason: %v", err)
	}
	if _, err := ExtendCaveat(repoDir, projDir, c.ID, "2027-01-21", "MR atrasou", caveatToday); !errors.Is(err, domain.ErrCaveatUntilTooFar) {
		t.Fatalf("extend past the ceiling: %v", err)
	}
	got, err := ExtendCaveat(repoDir, projDir, c.ID, "2027-01-05", "MR atrasou", caveatToday)
	if err != nil || got.State != domain.CaveatActive || got.Until != "2027-01-05" {
		t.Fatalf("extend = %+v, %v", got, err)
	}
	ev := caveatEvents(t, repoDir, c.ID)[1]
	if ev.Type != "caveat.extended" || ev.Payload["from"] != "2026-12-28" || ev.Payload["until"] != "2027-01-05" || ev.Payload["reason"] != "MR atrasou" {
		t.Fatalf("extend event = %+v", ev)
	}

	if _, err := DropCaveat(repoDir, projDir, b.ID, ""); !errors.Is(err, ErrCaveatReasonRequired) {
		t.Fatalf("drop without reason: %v", err)
	}
	if got, err := DropCaveat(repoDir, projDir, b.ID, "registrado por engano"); err != nil || got.State != domain.CaveatDropped || got.ClosedAt == nil {
		t.Fatalf("drop = %+v, %v", got, err)
	}
	if got, err := ResolveCaveat(repoDir, projDir, a.ID, "MR 42 mergeado"); err != nil || got.State != domain.CaveatResolved || got.Reason != "MR 42 mergeado" {
		t.Fatalf("done = %+v, %v", got, err)
	}
	if ev := caveatEvents(t, repoDir, a.ID)[1]; ev.Type != "caveat.resolved" || ev.Payload["note"] != "MR 42 mergeado" {
		t.Fatalf("done event = %+v", ev)
	}
	if ev := caveatEvents(t, repoDir, b.ID)[1]; ev.Type != "caveat.dropped" || ev.Payload["reason"] != "registrado por engano" {
		t.Fatalf("drop event = %+v", ev)
	}

	for _, id := range []string{a.ID, b.ID} {
		if _, err := ResolveCaveat(repoDir, projDir, id, ""); !errors.Is(err, domain.ErrInvalidTransition) {
			t.Errorf("done on closed %s: %v", id, err)
		}
		if _, err := DropCaveat(repoDir, projDir, id, "x"); !errors.Is(err, domain.ErrInvalidTransition) {
			t.Errorf("drop on closed %s: %v", id, err)
		}
		if _, err := ExtendCaveat(repoDir, projDir, id, "2026-12-30", "x", caveatToday); !errors.Is(err, domain.ErrInvalidTransition) {
			t.Errorf("extend on closed %s: %v", id, err)
		}
	}
	if _, err := ResolveCaveat(repoDir, projDir, "../x", ""); !errors.Is(err, ErrCaveatIDInvalid) {
		t.Fatalf("bad id: %v", err)
	}

	active, err := ListCaveats(repoDir, false)
	if err != nil || len(active) != 1 || active[0].ID != c.ID {
		t.Fatalf("active list = %+v, %v", active, err)
	}
	if all, _ := ListCaveats(repoDir, true); len(all) != 3 {
		t.Fatalf("all list = %d, want 3", len(all))
	}
}
