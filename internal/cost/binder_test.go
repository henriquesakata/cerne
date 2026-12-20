package cost

import (
	"slices"
	"testing"

	"github.com/henriquesakata/cerne/internal/domain"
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
