package index

import (
	"context"
	"database/sql"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/henriquesakata/cerne/internal/domain"
	"github.com/henriquesakata/cerne/internal/store"
)

func saveWhenCaveat(t *testing.T, repoDir, id, title string, state domain.CaveatState, when ...string) {
	t.Helper()
	now := time.Now().UTC()
	if err := store.SaveCaveat(repoDir, store.Caveat{ID: id, Title: title, Gist: "gist of " + id, Until: "2026-12-28", State: state, When: when, Components: []string{"realm"}, CreatedAt: now, UpdatedAt: now}); err != nil {
		t.Fatal(err)
	}
}

func caveatTriggerRows(t *testing.T, db string) []string {
	t.Helper()
	got, err := CaveatTriggers(context.Background(), db)
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, h := range got {
		out = append(out, h.ID+" "+h.Trig)
	}
	slices.Sort(out)
	return out
}

// F-0699: the caveat triggers live in their own table, active caveats only,
// apart from the notes'; Update rewrites the touched ids.
func TestCaveatTriggers(t *testing.T) {
	repoDir := t.TempDir()
	saveWhenNote(t, repoDir, "N-0001", "Tag", domain.NoteActive, "bash:git tag")
	saveWhenCaveat(t, repoDir, "CV-0001", "Realm", domain.CaveatActive, "bash:sync-realm", "edit:infra/auth/**")
	saveWhenCaveat(t, repoDir, "CV-0002", "Closed", domain.CaveatResolved, "bash:sync-realm")
	db := filepath.Join(t.TempDir(), "index.db")
	if err := Rebuild(repoDir, db, time.Time{}); err != nil {
		t.Fatal(err)
	}
	if got, want := caveatTriggerRows(t, db), []string{"CV-0001 bash:sync-realm", "CV-0001 edit:infra/auth/**"}; !slices.Equal(got, want) {
		t.Fatalf("caveat triggers = %q, want %q", got, want)
	}
	if got, want := triggerRows(t, db), []string{"N-0001 Tag bash:git tag"}; !slices.Equal(got, want) {
		t.Fatalf("note triggers = %q, want %q (no caveat among them)", got, want)
	}
	saveWhenCaveat(t, repoDir, "CV-0001", "Realm", domain.CaveatResolved, "bash:sync-realm")
	saveWhenCaveat(t, repoDir, "CV-0003", "Deploy", domain.CaveatActive, "bash:deploy")
	if err := Update(repoDir, db, []string{"CV-0001", "CV-0003"}, time.Time{}); err != nil {
		t.Fatal(err)
	}
	if got, want := caveatTriggerRows(t, db), []string{"CV-0003 bash:deploy"}; !slices.Equal(got, want) {
		t.Fatalf("after update = %q, want %q", got, want)
	}
	if got, err := CaveatTriggers(context.Background(), filepath.Join(t.TempDir(), "none.db")); got != nil || err != nil {
		t.Fatalf("no index: %v, %v", got, err)
	}
}

// F-0699: an index built before the caveat table makes Update fail (the
// caller rebuilds whole) and reads as "no caveats".
func TestUpdateNoCaveatWhenTable(t *testing.T) {
	repoDir := t.TempDir()
	saveWhenCaveat(t, repoDir, "CV-0001", "Realm", domain.CaveatActive, "bash:sync-realm")
	db := filepath.Join(t.TempDir(), "index.db")
	if err := Rebuild(repoDir, db, time.Time{}); err != nil {
		t.Fatal(err)
	}
	sdb, err := sql.Open("sqlite", db)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := sdb.Exec(`DROP TABLE caveat_when`); err != nil {
		t.Fatal(err)
	}
	sdb.Close()
	if got, err := CaveatTriggers(context.Background(), db); got != nil || err != nil {
		t.Fatalf("old index read: %v, %v", got, err)
	}
	if err := Update(repoDir, db, []string{"CV-0001"}, time.Time{}); err == nil {
		t.Fatal("Update on an index without caveat_when succeeded; want an error so the caller rebuilds")
	}
}

// F-0699 crit. 11: search finds a caveat by its gist, its body and its tags.
func TestSearchCaveat(t *testing.T) {
	repoDir := t.TempDir()
	saveWhenCaveat(t, repoDir, "CV-0001", "Realm de produção", domain.CaveatActive)
	db := filepath.Join(t.TempDir(), "index.db")
	if err := Rebuild(repoDir, db, time.Time{}); err != nil {
		t.Fatal(err)
	}
	for _, q := range []string{"produção", "gist", "realm"} {
		res, err := Search(db, q, 10)
		if err != nil {
			t.Fatal(err)
		}
		if len(res) == 0 || res[0].EntityID != "CV-0001" || res[0].Kind != "caveat" || res[0].State != "active" {
			t.Fatalf("search %q = %+v", q, res)
		}
	}
}
