package app

import (
	"context"
	"fmt"
	"slices"
	"testing"
	"time"

	"github.com/henriquesakata/cerne/internal/domain"
	"github.com/henriquesakata/cerne/internal/store"
)

func saveCaveat(t testing.TB, repo, id string, state domain.CaveatState, when ...string) {
	t.Helper()
	now := time.Now().UTC()
	if err := store.SaveCaveat(repo, store.Caveat{ID: id, Title: "t " + id, Gist: "g " + id, Until: "2026-12-28", State: state, When: when, CreatedAt: now, UpdatedAt: now}); err != nil {
		t.Fatal(err)
	}
}

func caveatIDs(cs []store.Caveat) []string {
	var out []string
	for _, c := range cs {
		out = append(out, c.ID)
	}
	return out
}

// F-0699 crit. 7, 8: the active caveats whose trigger matches a command or
// an edited path, by the F-0457 matching rules; nothing else.
func TestCaveatsForCommandAndPath(t *testing.T) {
	repo := t.TempDir()
	saveCaveat(t, repo, "CV-0001", domain.CaveatActive, "bash:sync-realm", "edit:infra/auth/**")
	saveCaveat(t, repo, "CV-0002", domain.CaveatActive, "edit:infra/auth/realm.json")
	saveCaveat(t, repo, "CV-0003", domain.CaveatResolved, "bash:sync-realm")
	cache := buildIndex(t, repo)
	ctx := context.Background()
	for cmd, want := range map[string][]string{
		"./tools/sync-realm apply": {"CV-0001"},
		"cd x && sync-realm plan":  {"CV-0001"},
		"git status":               nil,
		"":                         nil,
	} {
		got, err := CaveatsForCommand(ctx, cache, repo, cmd)
		if err != nil || !slices.Equal(caveatIDs(got), want) {
			t.Errorf("CaveatsForCommand(%q) = %v, %v; want %v", cmd, caveatIDs(got), err, want)
		}
	}
	for rel, want := range map[string][]string{
		"infra/auth/realm.json": {"CV-0001", "CV-0002"},
		"infra/auth/x/y.tf":     {"CV-0001"},
		"infra/other.tf":        nil,
	} {
		got, err := CaveatsForPath(ctx, cache, repo, rel)
		if err != nil || !slices.Equal(caveatIDs(got), want) {
			t.Errorf("CaveatsForPath(%q) = %v, %v; want %v", rel, caveatIDs(got), err, want)
		}
	}
	// A caveat closed after the last index refresh is not delivered.
	saveCaveat(t, repo, "CV-0001", domain.CaveatResolved, "bash:sync-realm")
	if got, _ := CaveatsForCommand(ctx, cache, repo, "sync-realm apply"); len(got) != 0 {
		t.Fatalf("stale index delivered %v", caveatIDs(got))
	}
	if got, err := CaveatsForCommand(ctx, t.TempDir(), repo, "sync-realm"); got != nil || err != nil {
		t.Fatalf("no index: %v, %v", got, err)
	}
}

// F-0699 crit. 13: matching caveats fits the F-0457 budget — median <= 20 ms
// with 1,000 notes and 100 caveats in the index.
func TestCaveatsForCommandLatency(t *testing.T) {
	_, repo := commandBench(t)
	for i := 1; i <= 100; i++ {
		saveCaveat(t, repo, fmt.Sprintf("CV-%04d", i), domain.CaveatActive, fmt.Sprintf("bash:tool%d run", i%40), "edit:infra/**")
	}
	cache := buildIndex(t, repo)
	var ds []time.Duration
	for i := 0; i < 50; i++ {
		s := time.Now()
		got, err := CaveatsForCommand(context.Background(), cache, repo, "cd x && tool10 run --all")
		if err != nil {
			t.Fatal(err)
		}
		if len(got) == 0 {
			t.Fatal("bench command matched no caveat")
		}
		if _, err := NotesForCommand(context.Background(), cache, repo, "cd x && tool10 run --all"); err != nil {
			t.Fatal(err)
		}
		ds = append(ds, time.Since(s))
	}
	slices.Sort(ds)
	med := ds[len(ds)/2]
	t.Logf("median %v over 50 runs (caveats + notes)", med)
	if med > 20*time.Millisecond {
		t.Fatalf("median %v > 20ms", med)
	}
}
