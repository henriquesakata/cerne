package app

import (
	"errors"
	"path/filepath"
	"testing"
	"time"

	"github.com/henriquesakata/cerne/internal/domain"
	"github.com/henriquesakata/cerne/internal/gitback"
	"github.com/henriquesakata/cerne/internal/store"
)

var passTime = time.Date(2026, 12, 12, 10, 0, 0, 0, time.UTC)

func TestRecordPassNumbersAndSyncs(t *testing.T) { // F-0594 crit. 1
	repoDir, projDir, origin := newFeatureBackend(t)
	seedFeatureInState(t, repoDir, "F-0001", domain.StateInDevelopment)
	for i, head := range []string{"aaa", "bbb"} {
		p, err := RecordPass(repoDir, projDir, "F-0001", "notes "+head, head, false, passTime)
		if err != nil || p.N != i+1 || p.Head != head {
			t.Fatalf("pass %d: %+v, %v", i+1, p, err)
		}
	}
	fresh := filepath.Join(t.TempDir(), "fresh")
	if err := gitback.Clone(origin, fresh); err != nil {
		t.Fatal(err)
	}
	h, err := store.LoadGauntlet(fresh, "F-0001")
	if err != nil || len(h.Passes) != 2 || h.Passes[1].Notes != "notes bbb" || h.Passes[1].At != "2026-12-12T10:00:00Z" {
		t.Errorf("origin history: %+v, %v", h, err)
	}
}

func TestRecordPassAmend(t *testing.T) { // F-0594 crit. 2
	repoDir, projDir, _ := newFeatureBackend(t)
	seedFeatureInState(t, repoDir, "F-0001", domain.StateInDevelopment)
	if _, err := RecordPass(repoDir, projDir, "F-0001", "x", "h", true, passTime); !errors.Is(err, ErrNoPassToAmend) {
		t.Fatalf("amend without pass: %v", err)
	}
	if _, err := store.LoadGauntlet(repoDir, "F-0001"); !errors.Is(err, store.ErrNotFound) {
		t.Errorf("a refused amend wrote: %v", err)
	}
	RecordPass(repoDir, projDir, "F-0001", "old", "h1", false, passTime)
	p, err := RecordPass(repoDir, projDir, "F-0001", "new", "h2", true, passTime.Add(time.Hour))
	h, _ := store.LoadGauntlet(repoDir, "F-0001")
	if err != nil || p.N != 1 || len(h.Passes) != 1 || h.Passes[0].Notes != "new" || h.Passes[0].Head != "h2" {
		t.Errorf("amend: %+v %+v %v", p, h, err)
	}
}

func TestRecordPassRefusals(t *testing.T) { // F-0594 crit. 3
	repoDir, projDir, _ := newFeatureBackend(t)
	seedFeatureInState(t, repoDir, "F-0001", domain.StateInDevelopment)
	seedFeatureInState(t, repoDir, "F-0002", domain.StateDone)
	for _, c := range []struct {
		id, notes string
		want      error
	}{{"F-0999", "n", store.ErrNotFound}, {"F-0002", "n", ErrFeatureFrozen}, {"F-0001", " \n", ErrPassNotesEmpty}} {
		if _, err := RecordPass(repoDir, projDir, c.id, c.notes, "h", false, passTime); !errors.Is(err, c.want) {
			t.Errorf("%s: err=%v, want %v", c.id, err, c.want)
		}
		if _, err := store.LoadGauntlet(repoDir, c.id); !errors.Is(err, store.ErrNotFound) {
			t.Errorf("%s: a refusal wrote: %v", c.id, err)
		}
	}
}
