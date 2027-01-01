package cost

import "testing"

// F-0823 crit. 7: a subagent's own card at an instant; "" for one with no
// binding of its own, before it, after its card closed, or on no single card.
func TestOwnCardAt(t *testing.T) {
	in := fixture(t)
	saveFeature(t, in.RepoDir, "F-0001", "implemented")
	saveFeature(t, in.RepoDir, "F-0002", "implemented")
	bindAt(t, in.CacheDir, "s", "", "F-0001", at(1))
	bindAt(t, in.CacheDir, "s", "a", "F-0002", at(5))
	bindAt(t, in.CacheDir, "s", "w", "W-0009", at(5))
	b, err := NewBinder(in.CacheDir, in.RepoDir)
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		agent string
		min   int
		want  string
	}{{"a", 6, "F-0002"}, {"a", 4, ""}, {"b", 6, ""}, {"w", 6, ""}, {"", 6, ""}} {
		if got := b.OwnCardAt("s", c.agent, at(c.min)); got != c.want {
			t.Errorf("agent %q at +%dm: %q, want %q", c.agent, c.min, got, c.want)
		}
	}
}
