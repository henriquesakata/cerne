package app

import (
	"errors"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/henriquesakata/cerne/internal/domain"
	"github.com/henriquesakata/cerne/internal/store"
)

// startedPayload is the payload of the work.started event of id.
func startedPayload(t *testing.T, repoDir, id string) map[string]string {
	t.Helper()
	evs, err := store.ReadEvents(repoDir)
	if err != nil {
		t.Fatalf("ReadEvents: %v", err)
	}
	for _, ev := range evs {
		if ev.EntityID == id && ev.Type == "work.started" {
			return ev.Payload
		}
	}
	t.Fatalf("no work.started for %s", id)
	return nil
}

// F-0642 crit. 1: the work.started payload records the session that opened
// the work, and carries no key at all without one.
func TestWorkStartedRecordsTheSession(t *testing.T) {
	for name, tc := range map[string]struct {
		env  string
		want string
		has  bool
	}{
		"session":    {"s1", "s1", true},
		"no session": {"", "", false},
	} {
		t.Run(name, func(t *testing.T) {
			t.Setenv("CERNE_SESSION", tc.env)
			t.Setenv("CLAUDE_CODE_SESSION_ID", "")
			t.Setenv("CURSOR_AGENT", "")
			t.Setenv("COPILOT_CLI", "")
			repoDir, projDir, _ := newFeatureBackend(t)
			w, err := StartWork(repoDir, projDir, "Investigar o vinculo", nil, "", false, nil, "")
			if err != nil {
				t.Fatalf("StartWork: %v", err)
			}
			got, ok := startedPayload(t, repoDir, w.ID)["session"]
			if ok != tc.has || got != tc.want {
				t.Fatalf("session = %q (present %v), want %q (present %v)", got, ok, tc.want, tc.has)
			}
		})
	}
}

// adoptFixture opens a work as session sess and returns the backend plus its id.
func adoptFixture(t *testing.T, sess string) (repoDir, projDir, id string) {
	t.Helper()
	t.Setenv("CERNE_SESSION", sess)
	t.Setenv("CLAUDE_CODE_SESSION_ID", "")
	t.Setenv("CURSOR_AGENT", "")
	t.Setenv("COPILOT_CLI", "")
	repoDir, projDir, _ = newFeatureBackend(t)
	w, err := StartWork(repoDir, projDir, "Investigar o vinculo", []string{}, "", false, nil, "")
	if err != nil {
		t.Fatalf("StartWork: %v", err)
	}
	return repoDir, projDir, w.ID
}

func repoHead(t *testing.T, repoDir string) string {
	t.Helper()
	out, err := exec.Command("git", "-C", repoDir, "rev-parse", "HEAD").Output()
	if err != nil {
		t.Fatalf("rev-parse: %v", err)
	}
	return string(out)
}

// F-0642 crit. 7, 10: the same title, from the session that opened the work
// and nobody bound: nothing is created or written, the work comes back
// adopted, and its own refs and paths stay as they were.
func TestWorkStartAdoptsTheSessionsOwnUnboundWork(t *testing.T) {
	repoDir, projDir, id := adoptFixture(t, "s1")
	seedFeatureInState(t, repoDir, "F-0001", domain.StateCandidate, "spec.md")
	head := repoHead(t, repoDir)
	next, _ := store.NextID(repoDir, "W")

	w, err := StartWork(repoDir, projDir, "Investigar o vinculo", []string{"F-0001"}, "", false, []string{"x/**"}, "")
	if err != nil {
		t.Fatalf("second start: %v", err)
	}
	if !w.Adopted || w.ID != id {
		t.Fatalf("got %s adopted=%v, want %s adopted", w.ID, w.Adopted, id)
	}
	if got, _ := store.NextID(repoDir, "W"); got != next {
		t.Fatalf("next W id moved: %s -> %s", next, got)
	}
	if got := repoHead(t, repoDir); got != head {
		t.Fatalf("backend HEAD moved: %s -> %s", head, got)
	}
	if len(w.Refs) != 0 || len(w.Paths) != 0 {
		t.Fatalf("adopted work refs/paths = %v/%v, want the work's own (none)", w.Refs, w.Paths)
	}
}

// F-0642 crit. 5, 6, 9: whatever cannot be proven to be this session's own is
// refused as before — another session's work, one with no recorded session,
// one bound to another session, and more than one live entity.
func TestWorkStartAdoptionRefusals(t *testing.T) {
	t.Run("another session's work", func(t *testing.T) {
		repoDir, projDir, id := adoptFixture(t, "s2")
		t.Setenv("CERNE_SESSION", "s1")
		_, err := StartWork(repoDir, projDir, "Investigar o vinculo", nil, "", false, nil, "")
		if !errors.Is(err, ErrSimilarExists) {
			t.Fatalf("err = %v, want ErrSimilarExists", err)
		}
		if strings.Contains(err.Error(), "--from") {
			t.Fatalf("a work recorded to another session must not be offered for --from (%s), got:\n%v", id, err)
		}
	})
	t.Run("work with no recorded session", func(t *testing.T) {
		repoDir, projDir, id := adoptFixture(t, "")
		t.Setenv("CERNE_SESSION", "s1")
		_, err := StartWork(repoDir, projDir, "Investigar o vinculo", nil, "", false, nil, "")
		if !errors.Is(err, ErrSimilarExists) || !strings.Contains(err.Error(), "--from "+id) {
			t.Fatalf("err = %v, want ErrSimilarExists with --from %s", err, id)
		}
	})
	t.Run("bound to another session", func(t *testing.T) {
		repoDir, projDir, id := adoptFixture(t, "s1")
		if err := BindSession(filepath.Dir(repoDir), "s2", id); err != nil {
			t.Fatal(err)
		}
		_, err := StartWork(repoDir, projDir, "Investigar o vinculo", nil, "", false, nil, "")
		if !errors.Is(err, ErrSimilarExists) {
			t.Fatalf("err = %v, want ErrSimilarExists", err)
		}
		if strings.Contains(err.Error(), "--from") {
			t.Fatalf("a work another session holds must not be offered for --from:\n%v", err)
		}
	})
	t.Run("two live entities", func(t *testing.T) {
		repoDir, projDir, _ := adoptFixture(t, "s1")
		if _, err := StartWork(repoDir, projDir, "Investigar o vinculo", nil, "z@y", true, nil, ""); err != nil {
			t.Fatal(err) // a second live work of the same title, forced
		}
		_, err := StartWork(repoDir, projDir, "Investigar o vinculo", nil, "", false, nil, "")
		if !errors.Is(err, ErrSimilarExists) {
			t.Fatalf("err = %v, want ErrSimilarExists", err)
		}
	})
}
