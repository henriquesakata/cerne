package app

import (
	"errors"
	"maps"
	"path/filepath"
	"slices"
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
	p := gauntlet.CriticPass{N: 3, Majors: 3, Fixed: []string{"a, b", `o "c"`}, Refuted: []string{"x.go:1"}}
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
		{N: 3, Majors: 1, Fixed: []string{"first"}},
		{N: 1, Majors: 0},
		{N: 3, Majors: 2, Fixed: []string{"second"}, Refuted: []string{"y.go:2"}},
	} {
		replaced, err := RecordCriticPass(repoDir, projDir, "F-0001", p)
		if err != nil || replaced != (i == 2) {
			t.Fatalf("pass %d (#%d): replaced=%v err=%v", p.N, i, replaced, err)
		}
	}
	got, err := CriticPasses(repoDir, "F-0001")
	if err != nil || len(got) != 2 || got[0].N != 1 || got[1].N != 3 || got[1].Majors != 2 || got[1].Fixed[0] != "second" {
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
