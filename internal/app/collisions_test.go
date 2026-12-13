package app

import (
	"reflect"
	"testing"
	"time"

	"github.com/henriquesakata/cerne/internal/domain"
	"github.com/henriquesakata/cerne/internal/store"
)

// collisionRepo is a repository whose main is the base, with one branch per
// feature id off it (feat/<id>-x), each changing its files.
func collisionRepo(t *testing.T, branches map[string][]string) string {
	t.Helper()
	dir := t.TempDir()
	riskGit(t, dir, "init", "-q", "-b", "main")
	riskWrite(t, dir, "base.txt", "base\n")
	riskGit(t, dir, "add", ".")
	riskGit(t, dir, "commit", "-q", "-m", "base")
	for id, files := range branches {
		riskGit(t, dir, "checkout", "-q", "-b", "feat/"+id+"-x", "main")
		for _, f := range files {
			riskWrite(t, dir, f, id+"\n")
		}
		riskGit(t, dir, "add", ".")
		riskGit(t, dir, "commit", "-q", "-m", "feat: work")
	}
	riskGit(t, dir, "checkout", "-q", "main")
	return dir
}

func child(id, parent string, s domain.FeatureState) store.Feature {
	return store.Feature{ID: id, Parent: parent, State: s}
}

func started(id string, at time.Time) domain.Event {
	return domain.Event{EntityID: id, Type: "feature.started", At: at}
}

// F-0600 crit. 1: two live children on one file collide; a done child changing
// it too stays out.
func TestEpicCollisionsLiveChildren(t *testing.T) {
	dir := collisionRepo(t, map[string][]string{
		"F-0011": {"actions.ts", "a.ts"},
		"F-0012": {"actions.ts", "b.ts"},
		"F-0013": {"actions.ts"},
	})
	features := []store.Feature{
		{ID: "E-0001", State: domain.StateInDevelopment},
		child("F-0011", "E-0001", domain.StateInDevelopment),
		child("F-0012", "E-0001", domain.StateImplemented),
		child("F-0013", "E-0001", domain.StateDone),
	}
	got := EpicCollisions(dir, "", features, nil)
	want := []Collision{{
		Epic:     "E-0001",
		Order:    []string{"F-0012", "F-0011"},
		Files:    []SharedFile{{Path: "actions.ts", Features: []string{"F-0012", "F-0011"}}},
		NoBranch: []string{},
	}}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("collisions = %+v, want %+v", got, want)
	}
}

// F-0600 crit. 4: implemented first; among equals the earliest start; on a
// tie, the id. Files list the most-shared first.
func TestEpicCollisionsOrder(t *testing.T) {
	dir := collisionRepo(t, map[string][]string{
		"F-0021": {"x.ts", "y.ts"},
		"F-0022": {"x.ts", "y.ts"},
		"F-0023": {"x.ts"},
		"F-0024": {"x.ts"},
	})
	t0 := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	features := []store.Feature{
		{ID: "E-0002", State: domain.StateInDevelopment},
		child("F-0021", "E-0002", domain.StateInDevelopment),
		child("F-0022", "E-0002", domain.StateInDevelopment),
		child("F-0023", "E-0002", domain.StateInDevelopment),
		child("F-0024", "E-0002", domain.StateImplemented),
	}
	events := []domain.Event{
		started("F-0024", t0.Add(3*time.Hour)),
		started("F-0021", t0.Add(2*time.Hour)),
		started("F-0023", t0.Add(time.Hour)),
		started("F-0022", t0.Add(time.Hour)),
	}
	got := EpicCollisions(dir, "", features, events)
	if len(got) != 1 {
		t.Fatalf("collisions = %+v, want one", got)
	}
	if want := []string{"F-0024", "F-0022", "F-0023", "F-0021"}; !reflect.DeepEqual(got[0].Order, want) {
		t.Errorf("order = %v, want %v", got[0].Order, want)
	}
	wantFiles := []SharedFile{
		{Path: "x.ts", Features: []string{"F-0024", "F-0022", "F-0023", "F-0021"}},
		{Path: "y.ts", Features: []string{"F-0022", "F-0021"}},
	}
	if !reflect.DeepEqual(got[0].Files, wantFiles) {
		t.Errorf("files = %+v, want %+v", got[0].Files, wantFiles)
	}
}

// F-0600 crit. 5: a live child with no branch is named in its epic's block.
func TestEpicCollisionsNoBranch(t *testing.T) {
	dir := collisionRepo(t, map[string][]string{
		"F-0031": {"x.ts"},
		"F-0032": {"x.ts"},
	})
	features := []store.Feature{
		{ID: "E-0003", State: domain.StateInDevelopment},
		child("F-0031", "E-0003", domain.StateInDevelopment),
		child("F-0032", "E-0003", domain.StateInDevelopment),
		child("F-0033", "E-0003", domain.StateInDevelopment),
	}
	got := EpicCollisions(dir, "", features, nil)
	if len(got) != 1 || !reflect.DeepEqual(got[0].NoBranch, []string{"F-0033"}) {
		t.Errorf("collisions = %+v, want F-0033 with no branch", got)
	}
}

// F-0600 crit. 7: features with no parent in common are never compared.
func TestEpicCollisionsOnlySiblings(t *testing.T) {
	dir := collisionRepo(t, map[string][]string{
		"F-0041": {"x.ts"},
		"F-0042": {"x.ts"},
		"F-0043": {"x.ts"},
		"F-0044": {"x.ts"},
	})
	features := []store.Feature{
		{ID: "E-0004", State: domain.StateInDevelopment},
		{ID: "E-0005", State: domain.StateInDevelopment},
		child("F-0041", "E-0004", domain.StateInDevelopment),
		child("F-0042", "E-0005", domain.StateInDevelopment),
		child("F-0043", "", domain.StateInDevelopment),
		child("F-0044", "", domain.StateInDevelopment),
	}
	if got := EpicCollisions(dir, "", features, nil); len(got) != 0 {
		t.Errorf("collisions = %+v, want none", got)
	}
}

// F-0600 crit. 6: outside git there is no collision and no failure.
func TestEpicCollisionsNoGit(t *testing.T) {
	features := []store.Feature{
		{ID: "E-0006", State: domain.StateInDevelopment},
		child("F-0061", "E-0006", domain.StateInDevelopment),
		child("F-0062", "E-0006", domain.StateInDevelopment),
	}
	if got := EpicCollisions(t.TempDir(), "", features, nil); got != nil {
		t.Errorf("collisions = %+v, want nil", got)
	}
}

// F-0600 crit. 6: a ref git cannot diff against the base (an orphan branch,
// no merge base) is skipped; the other children still collide, and the child
// it was the only branch of is named with no branch.
func TestEpicCollisionsSkipsUnreadableRef(t *testing.T) {
	dir := collisionRepo(t, map[string][]string{
		"F-0071": {"x.ts"},
		"F-0072": {"x.ts"},
	})
	riskGit(t, dir, "checkout", "-q", "--orphan", "feat/F-0073-orphan")
	riskWrite(t, dir, "x.ts", "orphan\n")
	riskGit(t, dir, "add", "x.ts")
	riskGit(t, dir, "commit", "-q", "-m", "feat: orphan")
	riskGit(t, dir, "checkout", "-q", "-f", "main")
	features := []store.Feature{
		{ID: "E-0007", State: domain.StateInDevelopment},
		child("F-0071", "E-0007", domain.StateInDevelopment),
		child("F-0072", "E-0007", domain.StateInDevelopment),
		child("F-0073", "E-0007", domain.StateInDevelopment),
	}
	got := EpicCollisions(dir, "", features, nil)
	if len(got) != 1 || !reflect.DeepEqual(got[0].Order, []string{"F-0071", "F-0072"}) || !reflect.DeepEqual(got[0].NoBranch, []string{"F-0073"}) {
		t.Errorf("collisions = %+v, want F-0071 and F-0072 colliding, F-0073 with no branch", got)
	}
}

// F-0600 crit. 4: "the earliest start" is a child's first feature.started, so
// a restart does not make it newer; a child with no start sorts last within
// its state.
func TestEpicCollisionsOrderFirstStartAndNoStart(t *testing.T) {
	dir := collisionRepo(t, map[string][]string{
		"F-0081": {"x.ts"},
		"F-0082": {"x.ts"},
		"F-0083": {"x.ts"},
		"F-0084": {"x.ts"},
		"F-0085": {"x.ts"},
	})
	t0 := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	features := []store.Feature{
		{ID: "E-0008", State: domain.StateInDevelopment},
		child("F-0081", "E-0008", domain.StateInDevelopment), // no start
		child("F-0082", "E-0008", domain.StateInDevelopment), // started second
		child("F-0083", "E-0008", domain.StateInDevelopment), // started first, restarted last
		child("F-0084", "E-0008", domain.StateImplemented),   // no start
		child("F-0085", "E-0008", domain.StateImplemented),
	}
	events := []domain.Event{
		started("F-0083", t0),
		started("F-0082", t0.Add(time.Hour)),
		started("F-0085", t0.Add(2*time.Hour)),
		started("F-0083", t0.Add(3*time.Hour)),
	}
	got := EpicCollisions(dir, "", features, events)
	if len(got) != 1 {
		t.Fatalf("collisions = %+v, want one", got)
	}
	if want := []string{"F-0085", "F-0084", "F-0083", "F-0082", "F-0081"}; !reflect.DeepEqual(got[0].Order, want) {
		t.Errorf("order = %v, want %v", got[0].Order, want)
	}
}
