package app

import (
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/henriquesakata/cerne/internal/gitback"
	"github.com/henriquesakata/cerne/internal/project"
	"github.com/henriquesakata/cerne/internal/store"
)

// promoting is a project with one note, on one machine: its backend clone and
// its directory, linking base as plat.
type promoting struct{ repo, dir, cache string }

// newPromoting is one machine of the project whose backend is own.
func newPromoting(t *testing.T, own, base linkedOwner) promoting {
	t.Helper()
	p := promoting{filepath.Join(t.TempDir(), "repo"), t.TempDir(), t.TempDir()}
	if err := gitback.Clone(own.origin, p.repo); err != nil {
		t.Fatal(err)
	}
	cernerc := "project_id = \"reader\"\nbackend = \"" + filepath.ToSlash(own.origin) + "\"\n" +
		"[knowledge]\nbases = [{name = \"plat\", backend = \"" + filepath.ToSlash(base.origin) + "\"}]\n"
	if err := os.WriteFile(filepath.Join(p.dir, ".cernerc"), []byte(cernerc), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := project.SaveLock(p.dir, project.Lock{}); err != nil {
		t.Fatal(err)
	}
	return p
}

// on runs fn as this machine, with its own cache.
func (p promoting) on(t *testing.T, fn func()) {
	t.Helper()
	mine := os.Getenv("CERNE_CACHE_DIR")
	_ = os.Setenv("CERNE_CACHE_DIR", p.cache)
	defer func() { _ = os.Setenv("CERNE_CACHE_DIR", mine) }()
	fn()
}

func (p promoting) table(t *testing.T) PromoteTable {
	t.Helper()
	seen, err := PromoteRows(p.repo, p.dir, []PromoteNote{{ID: "N-0001"}}, "plat")
	if err != nil {
		t.Fatal(err)
	}
	return seen
}

func (p promoting) promote(t *testing.T, seen PromoteTable) PromoteResult {
	t.Helper()
	got, err := Promote(p.repo, p.dir, seen, false)
	if err != nil || len(got) != 1 {
		t.Fatalf("Promote: %+v %v", got, err)
	}
	return got[0]
}

func promoteSetup(t *testing.T) {
	t.Helper()
	t.Setenv("CERNE_ACTOR", "")
	t.Setenv("CERNE_CACHE_DIR", t.TempDir())
}

// F-0767 crit. 11: two machines promote the same note at once: the push of one
// is refused, the origin is checked again on the new tip, one note is created.
func TestPromoteTwoMachinesAtOnce(t *testing.T) {
	promoteSetup(t)
	base := newLinkedOwner(t, "platform rule")
	own := newLinkedOwner(t, "timeouts everywhere")
	a, b := newPromoting(t, own, base), newPromoting(t, own, base)
	var seenA, seenB PromoteTable
	a.on(t, func() { seenA = a.table(t) })
	b.on(t, func() { seenB = b.table(t) })
	reconcileHookBeforePush = func(int) {
		reconcileHookBeforePush = nil
		b.on(t, func() {
			if r := b.promote(t, seenB); r.Err != nil {
				t.Error(r.Err)
			}
		})
	}
	defer func() { reconcileHookBeforePush = nil }()
	a.on(t, func() {
		if r := a.promote(t, seenA); r.Err != nil || r.Target != "plat:N-0002" {
			t.Errorf("a: %+v", r)
		}
	})
	if got := base.onServer(); len(got) != 2 {
		t.Fatalf("base %v", got)
	}
	n, err := store.LoadNote(a.repo, "N-0001")
	if err != nil || n.PromotedTo == nil || n.PromotedTo.ID != "N-0002" {
		t.Fatalf("%+v %v", n, err)
	}
}

// F-0767 crit. 4: another project's similar note reaches the base while this one
// is being written: the duplicate check runs again on the new tip and refuses.
func TestPromoteSimilarArrivingDuringTheWrite(t *testing.T) {
	promoteSetup(t)
	base := newLinkedOwner(t, "platform rule")
	a := newPromoting(t, newLinkedOwner(t, "timeouts everywhere"), base)
	b := newPromoting(t, newLinkedOwner(t, "timeouts everywhere"), base)
	var seenA, seenB PromoteTable
	a.on(t, func() { seenA = a.table(t) })
	b.on(t, func() { seenB = b.table(t) })
	reconcileHookBeforePush = func(int) {
		reconcileHookBeforePush = nil
		b.on(t, func() { b.promote(t, seenB) })
	}
	defer func() { reconcileHookBeforePush = nil }()
	a.on(t, func() {
		if r := a.promote(t, seenA); !errors.Is(r.Err, ErrPromoteChanged) {
			t.Errorf("a: %+v", r)
		}
	})
	if got := base.onServer(); len(got) != 2 {
		t.Fatalf("base %v", got)
	}
	if n, err := store.LoadNote(a.repo, "N-0001"); err != nil || n.PromotedTo != nil {
		t.Fatalf("%+v %v", n, err)
	}
}

// F-0767 crit. 11: a fall between the commit and the push leaves nothing that
// counts: the repeat creates the note once.
func TestPromoteRepeatAfterAFallBeforeThePush(t *testing.T) {
	promoteSetup(t)
	base := newLinkedOwner(t, "platform rule")
	p := newPromoting(t, newLinkedOwner(t, "timeouts everywhere"), base)
	p.on(t, func() {
		seen := p.table(t)
		reconcileHookBeforePush = func(int) { panic("crash before the push") }
		func() {
			defer func() { _ = recover(); reconcileHookBeforePush = nil }()
			p.promote(t, seen)
		}()
		if got := base.onServer(); len(got) != 1 {
			t.Fatalf("published by a fall: %v", got)
		}
		if r := p.promote(t, p.table(t)); r.Err != nil || r.Action != PromoteCreate {
			t.Fatalf("%+v", r)
		}
	})
	if got := base.onServer(); len(got) != 2 {
		t.Fatalf("base %v", got)
	}
}

// F-0767 crit. 11: a note of the base made from this one is found inside the
// write too, and is not finished when it says something else.
func TestPromoteWriteRefusesADifferentNoteOfTheSameOrigin(t *testing.T) {
	promoteSetup(t)
	base := newLinkedOwner(t, "platform rule")
	own := newLinkedOwner(t, "timeouts everywhere")
	a := newPromoting(t, own, base)
	seen := a.table(t)
	p, err := newPromotion(a.repo, a.dir, "plat")
	if err != nil {
		t.Fatal(err)
	}
	err = writeBase(p.projDir, p.base, func(repo string) (string, error) {
		origin := store.BaseRef{Backend: baseRefOf(p.projDir, p.ownURL), Branch: p.ownBranch, ID: "N-0001"}
		_, err := createNoteLocked(repo, noteInput{title: "timeouts everywhere", body: "something else", origin: &origin})
		return "cerne: seed", err
	})
	if err != nil {
		t.Fatal(err)
	}
	row := seen.Rows[0]
	target, err := p.take(row, row, false, DocAuthor{})
	if !errors.Is(err, ErrPromoteRefused) {
		t.Fatalf("take = %q %v", target, err)
	}
	if n, err := store.LoadNote(a.repo, "N-0001"); err != nil || n.PromotedTo != nil {
		t.Fatalf("%+v %v", n, err)
	}
}
