package app

import (
	"errors"
	"maps"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/henriquesakata/cerne/internal/domain"
	"github.com/henriquesakata/cerne/internal/gauntlet"
	"github.com/henriquesakata/cerne/internal/gitback"
	"github.com/henriquesakata/cerne/internal/store"
)

// lastCriticEvent is the last gauntlet.critic_pass event in the log of dir.
func lastCriticEvent(t *testing.T, dir string) domain.Event {
	t.Helper()
	evs, err := store.ReadEvents(dir)
	if err != nil {
		t.Fatal(err)
	}
	for i := len(evs) - 1; i >= 0; i-- {
		if evs[i].Type == "gauntlet.critic_pass" {
			return evs[i]
		}
	}
	t.Fatal("no gauntlet.critic_pass event")
	return domain.Event{}
}

// The pass is an event of the feature in the backend, already on the origin,
// and reads back as it was given (texts with commas and quotes included).
func TestRecordCriticPass(t *testing.T) { // F-0593 crit. 1
	repoDir, projDir, origin := newFeatureBackend(t)
	seedFeatureInState(t, repoDir, "F-0001", domain.StateInDevelopment)
	p := gauntlet.CriticPass{N: 3, Majors: 3, Fixed: []string{"a, b; f | proof: a.go:1", `o "c"; f | proof: a.go:2`}, Refuted: []string{"x.go:1"}}
	replaced, err := RecordCriticPass(repoDir, projDir, "F-0001", p)
	if err != nil || replaced {
		t.Fatalf("replaced=%v err=%v", replaced, err)
	}
	fresh := filepath.Join(t.TempDir(), "fresh")
	if err := gitback.Clone(origin, fresh); err != nil {
		t.Fatal(err)
	}
	if ev := lastCriticEvent(t, fresh); ev.EntityID != "F-0001" || ev.Payload["pass"] != "3" {
		t.Errorf("event on the origin: %+v", ev)
	}
	got, err := CriticPasses(repoDir, "F-0001")
	if err != nil || len(got) != 1 || got[0].N != 3 || got[0].Majors != 3 ||
		!slices.Equal(got[0].Fixed, p.Fixed) || !slices.Equal(got[0].Refuted, p.Refuted) || len(got[0].Limits) != 0 {
		t.Errorf("CriticPasses = %+v, %v", got, err)
	}
	if other, _ := CriticPasses(repoDir, "F-0002"); len(other) != 0 {
		t.Errorf("another feature reads %+v", other)
	}
}

// The record F-0594, F-0595 and F-0596 read: its type, entity and payload keys.
func TestCriticPassEventShape(t *testing.T) { // F-0593 crit. 1
	t.Setenv("CERNE_ORIGIN", "")
	repoDir, projDir, _ := newFeatureBackend(t)
	seedFeatureInState(t, repoDir, "F-0001", domain.StateInDevelopment)
	if _, err := RecordCriticPass(repoDir, projDir, "F-0001", gauntlet.CriticPass{N: 2, Majors: 1, Limits: []string{"teto"}}); err != nil {
		t.Fatal(err)
	}
	ev := lastCriticEvent(t, repoDir)
	want := map[string]string{"pass": "2", "majors": "1", "fixed": "[]", "refuted": "[]", "limits": `["teto"]`}
	if ev.EntityID != "F-0001" || !maps.Equal(ev.Payload, want) {
		t.Errorf("event %s %v, want F-0001 %v", ev.EntityID, ev.Payload, want)
	}
}

// The same number twice: the latest counts, and the second reports it.
func TestRecordCriticPassReplaces(t *testing.T) { // F-0593 crit. 4
	repoDir, projDir, _ := newFeatureBackend(t)
	seedFeatureInState(t, repoDir, "F-0001", domain.StateInDevelopment)
	for i, p := range []gauntlet.CriticPass{
		{N: 3, Majors: 1, Fixed: []string{"first; f | proof: a.go:1"}},
		{N: 1, Majors: 0},
		{N: 3, Majors: 2, Fixed: []string{"second; f | proof: a.go:1"}, Refuted: []string{"y.go:2"}},
	} {
		replaced, err := RecordCriticPass(repoDir, projDir, "F-0001", p)
		if err != nil || replaced != (i == 2) {
			t.Fatalf("pass %d (#%d): replaced=%v err=%v", p.N, i, replaced, err)
		}
	}
	got, err := CriticPasses(repoDir, "F-0001")
	if err != nil || len(got) != 2 || got[0].N != 1 || got[1].N != 3 || got[1].Majors != 2 || got[1].Fixed[0] != "second; f | proof: a.go:1" {
		t.Errorf("CriticPasses = %+v, %v", got, err)
	}
}

func TestRecordCriticPassRefusals(t *testing.T) { // F-0593 crit. 2
	repoDir, projDir, _ := newFeatureBackend(t)
	seedFeatureInState(t, repoDir, "F-0001", domain.StateInDevelopment)
	if _, err := RecordCriticPass(repoDir, projDir, "F-0001", gauntlet.CriticPass{N: 1, Majors: 2}); !errors.Is(err, gauntlet.ErrCriticSum) {
		t.Errorf("sum: %v", err)
	}
	if _, err := RecordCriticPass(repoDir, projDir, "F-0009", gauntlet.CriticPass{N: 1}); !errors.Is(err, store.ErrNotFound) {
		t.Errorf("unknown feature: %v", err)
	}
	if evs, _ := store.ReadEvents(repoDir); slices.ContainsFunc(evs, func(e domain.Event) bool { return e.Type == "gauntlet.critic_pass" }) {
		t.Error("a refusal wrote an event")
	}
}

func criticEv(id, entity string, pass, majors string, fixed string) domain.Event {
	return domain.Event{ID: id, EntityID: entity, Type: "gauntlet.critic_pass",
		Payload: map[string]string{"pass": pass, "majors": majors, "fixed": fixed, "refuted": "[]", "limits": "[]"}}
}

// One fold serves every card: the latest of each number, per entity.
func TestCriticPassesByID(t *testing.T) { // F-0688 crit. 1
	evs := []domain.Event{
		criticEv("e1", "F-0001", "1", "1", `["old"]`),
		criticEv("e2", "F-0002", "1", "1", `["other"]`),
		criticEv("e3", "F-0001", "1", "1", `["new"]`),
		criticEv("e4", "F-0001", "2", "0", `[]`),
		{ID: "e5", EntityID: "F-0003", Type: "feature.completed"},
	}
	got, errs := criticPassesByID(evs)
	if len(errs) != 0 {
		t.Fatal(errs)
	}
	a := got["F-0001"]
	if len(a) != 2 || a[0].N != 1 || a[0].Fixed[0] != "new" || a[1].N != 2 {
		t.Errorf("F-0001 = %+v", a)
	}
	if len(got["F-0002"]) != 1 || got["F-0002"][0].Fixed[0] != "other" {
		t.Errorf("F-0002 = %+v", got["F-0002"])
	}
	if _, ok := got["F-0003"]; ok {
		t.Errorf("a card with no critic event has a key: %+v", got)
	}
	bad := criticEv("e6", "F-0004", "x", "1", `[]`)
	if _, errs := criticPassesByID([]domain.Event{bad}); errs["F-0004"] == nil {
		t.Error("invalid payload: no error")
	}
	null := criticEv("e7", "F-0005", "1", "0", `null`)
	null.Payload["refuted"], null.Payload["limits"] = "null", "null"
	g, _ := criticPassesByID([]domain.Event{null})
	for name, l := range map[string][]string{"fixed": g["F-0005"][0].Fixed, "refuted": g["F-0005"][0].Refuted, "limits": g["F-0005"][0].Limits} {
		if l == nil {
			t.Errorf(`"%s": null reads as nil, want an empty list`, name)
		}
	}
}

func minorsPass(n int) gauntlet.CriticPass {
	minors := 2
	return gauntlet.CriticPass{N: n, Majors: 1, Limits: []string{"teto"}, Minors: &minors,
		MinorFixed: []string{"c; f | proof: a.go:1"}, MinorLimits: []string{"d"}}
}

// The minors are four more keys of the event; a pass without them writes none.
func TestCriticPassEventMinors(t *testing.T) { // F-0788 crit. 1, 4
	t.Setenv("CERNE_ORIGIN", "")
	repoDir, projDir, _ := newFeatureBackend(t)
	seedFeatureInState(t, repoDir, "F-0001", domain.StateInDevelopment)
	if _, err := RecordCriticPass(repoDir, projDir, "F-0001", minorsPass(2)); err != nil {
		t.Fatal(err)
	}
	want := map[string]string{"pass": "2", "majors": "1", "fixed": "[]", "refuted": "[]", "limits": `["teto"]`,
		"minors": "2", "minor_fixed": `["c; f | proof: a.go:1"]`, "minor_refuted": "[]", "minor_limits": `["d"]`}
	if ev := lastCriticEvent(t, repoDir); !maps.Equal(ev.Payload, want) {
		t.Errorf("event %v, want %v", ev.Payload, want)
	}
	got, err := CriticPasses(repoDir, "F-0001")
	if err != nil || len(got) != 1 || got[0].Minors == nil || *got[0].Minors != 2 || len(got[0].MinorFixed) != 1 ||
		got[0].MinorRefuted == nil || !slices.Equal(got[0].MinorLimits, []string{"d"}) {
		t.Errorf("CriticPasses = %+v, %v", got, err)
	}
}

// An event with none of the four keys is an old pass: no record, never zero,
// and its majors read as before. Some of the four, or a value that does not
// read, is an unreadable record.
func TestCriticPassesByIDMinors(t *testing.T) { // F-0788 crit. 4, 5, 7
	old := criticEv("e1", "F-0001", "1", "1", `["a"]`)
	got, errs := criticPassesByID([]domain.Event{old})
	p := got["F-0001"]
	if len(errs) != 0 || len(p) != 1 || p[0].Majors != 1 || p[0].Minors != nil || p[0].MinorFixed != nil || p[0].MinorRefuted != nil || p[0].MinorLimits != nil {
		t.Errorf("old event = %+v, %v", p, errs)
	}
	with := func(kv map[string]string) domain.Event {
		ev := criticEv("e2", "F-0002", "1", "0", `[]`)
		maps.Copy(ev.Payload, kv)
		return ev
	}
	all := map[string]string{"minors": "0", "minor_fixed": "null", "minor_refuted": "[]", "minor_limits": "[]"}
	got, errs = criticPassesByID([]domain.Event{with(all)})
	if p := got["F-0002"]; len(errs) != 0 || len(p) != 1 || p[0].Minors == nil || *p[0].Minors != 0 || p[0].MinorFixed == nil {
		t.Errorf("zero minors = %+v, %v", p, errs)
	}
	for name, kv := range map[string]map[string]string{
		"half":   {"minors": "1"},
		"lists":  {"minor_fixed": "[]", "minor_refuted": "[]", "minor_limits": "[]"},
		"number": {"minors": "x", "minor_fixed": "[]", "minor_refuted": "[]", "minor_limits": "[]"},
		"list":   {"minors": "1", "minor_fixed": "no", "minor_refuted": "[]", "minor_limits": "[]"},
	} {
		if _, errs := criticPassesByID([]domain.Event{with(kv)}); errs["F-0002"] == nil || !strings.Contains(errs["F-0002"].Error(), "e2 of F-0002") {
			t.Errorf("%s: err = %v", name, errs["F-0002"])
		}
	}
}

// The sums of the cost and the experiences count the majors alone.
func TestCriticOfIgnoresMinors(t *testing.T) { // F-0788 crit. 7
	if c := criticOf([]gauntlet.CriticPass{minorsPass(1), minorsPass(2)}); c.Passes != 2 || c.Majors != 2 {
		t.Errorf("critic = %+v, want 2 passes, 2 majors", c)
	}
}
