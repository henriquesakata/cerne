package cost

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/henriquesakata/cerne/internal/domain"
	"github.com/henriquesakata/cerne/internal/store"
)

// F-0689 crit. 1, 2: the entity a session was bound to at an instant — before
// the first bind, between two, after, a session with no bind, a subagent's
// retro bind, and the close of the bound entity.
func TestBinderEntityAt(t *testing.T) {
	in := fixture(t)
	saveFeature(t, in.RepoDir, "F-0001", domain.StateInDevelopment)
	saveFeature(t, in.RepoDir, "F-0002", domain.StateImplemented)
	bindAt(t, in.CacheDir, "s", "", "F-0001", at(2))
	bindAt(t, in.CacheDir, "s", "", "F-0002", at(4))
	if err := AppendBind(in.CacheDir, Bind{Session: "s", Agent: "a1", Entity: "F-0001", Harness: HarnessClaudeCode, Retro: true, TS: at(9)}); err != nil {
		t.Fatal(err)
	}
	if err := AppendBind(in.CacheDir, Bind{Session: "r", Agent: "a1", Entity: "F-0001", Harness: HarnessClaudeCode, Retro: true, TS: at(1)}); err != nil {
		t.Fatal(err)
	}
	closeAt(t, in.RepoDir, "F-0002", "feature.completed", at(7))
	b, err := NewBinder(in.CacheDir, in.RepoDir)
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		sess string
		min  int
		want string
	}{
		{"s", 1, ""}, {"s", 3, "F-0001"}, {"s", 5, "F-0002"}, {"s", 8, ""}, {"other", 5, ""},
		// the retro bind of a subagent (at +9m) is no main-thread binding: F-0002 closed at +7m, so nothing governs
		{"s", 9, ""}, {"s", 10, ""},
		// a session with only a retro bind has no main binding at all
		{"r", 10, ""},
		// a line exactly at the bind instant belongs to that binding
		{"s", 2, "F-0001"}, {"s", 4, "F-0002"},
	} {
		if got := b.EntityAt(c.sess, at(c.min)); got != c.want {
			t.Errorf("EntityAt(%s, +%dm) = %q, want %q", c.sess, c.min, got, c.want)
		}
	}
	if got := b.Sessions("F-0002"); !slices.Equal(got, []string{"s"}) {
		t.Errorf("Sessions(F-0002) = %v", got)
	}
	if got := b.Sessions("F-0009"); len(got) != 0 {
		t.Errorf("Sessions(F-0009) = %v", got)
	}
}

// F-0689 crit. 1: no ledger binds nothing, and is no error.
func TestBinderWithoutLedger(t *testing.T) {
	in := fixture(t)
	b, err := NewBinder(in.CacheDir, in.RepoDir)
	if err != nil || b.EntityAt("s", at(1)) != "" || len(b.Sessions("F-0001")) != 0 {
		t.Fatalf("binder = %v, err %v", b, err)
	}
}

// F-0689 crit. 1: a session bound to a W- that refs the card counts on the card.
func TestBinderResolvesAWorkItem(t *testing.T) {
	in := fixture(t)
	saveFeature(t, in.RepoDir, "F-0001", domain.StateInDevelopment)
	if err := store.SaveWork(in.RepoDir, store.Work{ID: "W-0003", Title: "w", State: domain.WorkActive, Refs: []string{"F-0001"}, CreatedAt: base, UpdatedAt: base}); err != nil {
		t.Fatal(err)
	}
	bindAt(t, in.CacheDir, "s3", "", "W-0003", at(2))
	b, err := NewBinder(in.CacheDir, in.RepoDir)
	if err != nil {
		t.Fatal(err)
	}
	if got := b.EntityAt("s3", at(3)); got != "F-0001" {
		t.Errorf("EntityAt = %q, want F-0001", got)
	}
	if got := b.Sessions("F-0001"); !slices.Equal(got, []string{"s3"}) {
		t.Errorf("Sessions(F-0001) = %v", got)
	}
}

// F-0826 crit. 2: every work is resolved from one read of the list, and one
// unreadable file changes nothing for the others: it stays itself.
func TestBinderResolvesEveryWorkFromOneRead(t *testing.T) {
	in := fixture(t)
	for id, refs := range map[string][]string{"W-0001": {"F-0001"}, "W-0002": {"F-0002"}, "W-0003": {"D-0001", "F-0003"}, "W-0004": {"F-0001", "F-0003"}} {
		if err := store.SaveWork(in.RepoDir, store.Work{ID: id, Title: id, State: domain.WorkActive, Refs: refs, CreatedAt: base, UpdatedAt: base}); err != nil {
			t.Fatal(err)
		}
		bindAt(t, in.CacheDir, "s-"+id, "", id, at(2))
	}
	bindAt(t, in.CacheDir, "s-W-0009", "", "W-0009", at(2)) // no such file
	works := filepath.Join(in.RepoDir, "entities", "works")
	if err := os.WriteFile(filepath.Join(works, "W-0002.json"), []byte("{"), 0o644); err != nil {
		t.Fatal(err)
	}
	b, err := NewBinder(in.CacheDir, in.RepoDir)
	if err != nil {
		t.Fatal(err)
	}
	for i, want := range []struct{ work, card string }{{"W-0001", "F-0001"}, {"W-0002", "W-0002"}, {"W-0003", "F-0003"}, {"W-0004", "W-0004"}, {"W-0009", "W-0009"}} {
		if got := b.EntityAt("s-"+want.work, at(3)); got != want.card {
			t.Errorf("%s resolves to %q, want %q", want.work, got, want.card)
		}
		if i == 0 { // nothing below is on disk any more
			if err := os.RemoveAll(works); err != nil {
				t.Fatal(err)
			}
		}
	}
}

// F-0689 crit. 1: the shape of a real session. The call log stamps a command
// when it ends; the binding is written by the hook right after, so `feature
// start` precedes its own binding by ~70 ms, and the event that closes a card
// is written inside `feature complete`, before that command's own stamp.
func TestBinderEntityOfCall(t *testing.T) {
	in := fixture(t)
	saveFeature(t, in.RepoDir, "F-0001", domain.StateInDevelopment)
	saveFeature(t, in.RepoDir, "F-0002", domain.StateInDevelopment)
	ms := func(n int) time.Time { return base.Add(time.Duration(n) * time.Millisecond) }
	bindAt(t, in.CacheDir, "s", "", "F-0001", ms(1070)) // `feature start F-0001` ended at ms(1000)
	bindAt(t, in.CacheDir, "s", "", "F-0002", ms(5070)) // a rebind: `feature start F-0002` ended at ms(5000)
	closeAt(t, in.RepoDir, "F-0002", "feature.completed", ms(9500))
	b, err := NewBinder(in.CacheDir, in.RepoDir)
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		name           string
		at, prev, next int // ms; 0 prev or next: none
		ok             bool
		want           string
	}{
		{"the start counts for the binding it opened", 1000, 0, 2000, true, "F-0001"},
		{"the start of a rebind counts for the new card", 5000, 3000, 6000, true, "F-0002"},
		{"a call in the middle", 3000, 2000, 4000, true, "F-0001"},
		{"another line between the call and the bind: not the opener", 900, 0, 1000, true, ""},
		// B-0142: a failed `feature start` (class other) still binds, 70 ms later.
		{"a failed call counts for the binding it opened", 1000, 0, 2000, false, "F-0001"},
		{"a failed call with a line before its binding opened nothing", 900, 0, 1000, false, ""},
		{"the close-out counts for the card it closed", 9800, 9000, 0, true, "F-0002"},
		{"a call after the close, with a line between, is unbound", 9800, 9600, 0, true, ""},
		{"a failed close-out command is not the close", 9800, 9000, 0, false, ""},
	} {
		got := b.EntityOfCall("s", ms(c.at), ms(c.prev), ms(c.next), c.ok)
		if c.prev == 0 {
			got = b.EntityOfCall("s", ms(c.at), time.Time{}, ms(c.next), c.ok)
		}
		if c.next == 0 {
			got = b.EntityOfCall("s", ms(c.at), ms(c.prev), time.Time{}, c.ok)
		}
		if got != c.want {
			t.Errorf("%s: EntityOfCall = %q, want %q", c.name, got, c.want)
		}
	}
}

// F-0689 crit. 2: a hook line written while no binding is in force counts for
// the next binding its session opens (the session-start text stays in context
// while the agent works on that card); with no next binding it counts on none.
func TestBinderEntityAtOrNext(t *testing.T) {
	in := fixture(t)
	saveFeature(t, in.RepoDir, "F-0001", domain.StateImplemented)
	saveFeature(t, in.RepoDir, "F-0002", domain.StateInDevelopment)
	if err := store.SaveWork(in.RepoDir, store.Work{ID: "W-0003", Title: "w", State: domain.WorkActive, Refs: []string{"F-0002"}, CreatedAt: base, UpdatedAt: base}); err != nil {
		t.Fatal(err)
	}
	bindAt(t, in.CacheDir, "s", "", "F-0001", at(5))
	closeAt(t, in.RepoDir, "F-0001", "feature.completed", at(10))
	bindAt(t, in.CacheDir, "s", "", "W-0003", at(20))
	b, err := NewBinder(in.CacheDir, in.RepoDir)
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		name string
		sess string
		min  int
		want string
	}{
		{"before the first bind: the first bind", "s", 1, "F-0001"},
		{"in force: the binding in force", "s", 7, "F-0001"},
		{"in a gap after a close: the next bind, through the W- resolver", "s", 15, "F-0002"},
		{"after the last binding in force: it stays", "s", 25, "F-0002"},
		{"a session with no bind", "other", 1, ""},
	} {
		if got := b.EntityAtOrNext(c.sess, at(c.min)); got != c.want {
			t.Errorf("%s: EntityAtOrNext = %q, want %q", c.name, got, c.want)
		}
	}
	closeAt(t, in.RepoDir, "W-0003", "work.done", at(30))
	b, _ = NewBinder(in.CacheDir, in.RepoDir)
	if got := b.EntityAtOrNext("s", at(35)); got != "" {
		t.Errorf("after the last binding closed, no next bind: %q, want none", got)
	}
}
