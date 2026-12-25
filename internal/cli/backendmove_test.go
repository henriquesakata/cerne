package cli

import (
	"errors"
	"maps"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/henriquesakata/cerne/internal/app"
	"github.com/henriquesakata/cerne/internal/gitback"
	"github.com/henriquesakata/cerne/internal/project"
)

// moveFixture is a project on a local backend with a few commits, a second
// branch and a tag, plus an empty destination repository reachable as file://.
type moveFixture struct {
	projDir, old, repoDir, dest, url string
}

func newMoveFixture(t *testing.T) moveFixture {
	t.Helper()
	projDir, old, repoDir := setupProject(t)
	if out, err := execCerne(t, "feature", "new", "First", "--context", "ctx", "--dir", projDir); err != nil {
		t.Fatalf("feature new: %v\n%s", err, out)
	}
	gitRun(t, old, "branch", "side", "main")
	gitRun(t, old, "tag", "v1", "main")
	dest := filepath.Join(t.TempDir(), "dest.git")
	if err := gitback.InitBare(dest); err != nil {
		t.Fatal(err)
	}
	return moveFixture{projDir, old, repoDir, dest, "file://" + dest}
}

func (f moveFixture) move(t *testing.T) (string, error) {
	t.Helper()
	return execCerne(t, "backend", "move", f.url, "--dir", f.projDir)
}

func mustRefs(t *testing.T, repo string) map[string]string {
	t.Helper()
	refs, err := gitback.LocalRefs(repo)
	if err != nil {
		t.Fatal(err)
	}
	return refs
}

// untouched is what a refused move must leave as it was.
type untouched struct {
	old, dest     map[string]string
	cernerc, lock string
	origin        string
}

func snapshotOf(t *testing.T, f moveFixture) untouched {
	t.Helper()
	origin, err := gitback.OriginURL(f.repoDir)
	if err != nil {
		t.Fatal(err)
	}
	return untouched{mustRefs(t, f.old), mustRefs(t, f.dest), readFile(t, filepath.Join(f.projDir, ".cernerc")), readFile(t, filepath.Join(f.projDir, "docs.lock")), origin}
}

func (f moveFixture) assertUntouched(t *testing.T, before untouched) {
	t.Helper()
	after := snapshotOf(t, f)
	if !maps.Equal(before.old, after.old) || !maps.Equal(before.dest, after.dest) ||
		before.cernerc != after.cernerc || before.lock != after.lock || before.origin != after.origin {
		t.Errorf("a refused move changed state:\nbefore %+v\nafter  %+v", before, after)
	}
}

// F-0643 crit. 9, 10, 11, 15
func TestMoveBackendPushesEverythingAndSwitchesTheProject(t *testing.T) {
	f := newMoveFixture(t)
	lockBefore, _ := project.LoadLock(f.projDir)
	rcBefore := readFile(t, filepath.Join(f.projDir, ".cernerc"))
	oldRefs := mustRefs(t, f.old)

	out, err := f.move(t)
	if err != nil {
		t.Fatalf("backend move: %v\n%s", err, out)
	}
	// crit. 9: every branch and tag, same heads
	if got := mustRefs(t, f.dest); !maps.Equal(got, oldRefs) {
		t.Fatalf("destination refs %v, want %v", got, oldRefs)
	}
	// crit. 10: only the backend line changed; docs.lock keeps the snapshot
	rcAfter := readFile(t, filepath.Join(f.projDir, ".cernerc"))
	var changed int
	for i, l := range strings.Split(rcAfter, "\n") {
		if l != strings.Split(rcBefore, "\n")[i] {
			changed++
			if !strings.HasPrefix(l, "backend = ") || !strings.Contains(l, f.url) {
				t.Errorf("unexpected change: %q", l)
			}
		}
	}
	if changed != 1 || strings.Count(rcAfter, "\n") != strings.Count(rcBefore, "\n") {
		t.Errorf(".cernerc: %d lines changed:\n%s", changed, rcAfter)
	}
	lock, _ := project.LoadLock(f.projDir)
	if lock.Backend != f.url || lock.Snapshot != lockBefore.Snapshot {
		t.Errorf("docs.lock = %+v, want backend %s and snapshot %s", lock, f.url, lockBefore.Snapshot)
	}
	// crit. 11: the next write reaches the destination; the old backend stays
	if out, err := execCerne(t, "feature", "new", "Second", "--context", "ctx", "--dir", f.projDir); err != nil {
		t.Fatalf("feature new after the move: %v\n%s", err, out)
	}
	if got := mustRefs(t, f.dest)["refs/heads/main"]; got == oldRefs["refs/heads/main"] {
		t.Error("the write after the move did not reach the destination")
	}
	if got := mustRefs(t, f.old); !maps.Equal(got, oldRefs) {
		t.Errorf("the old backend moved: %v, want %v", got, oldRefs)
	}
	// crit. 15
	for _, want := range []string{f.old, "not deleted", "no longer receives writes", ".cernerc", "docs.lock"} {
		if !strings.Contains(out, want) {
			t.Errorf("output lacks %q:\n%s", want, out)
		}
	}
}

// F-0643 crit. 9: the branch of git.backend_branch carries over too.
func TestMoveBackendFollowsTheBackendBranch(t *testing.T) {
	f := newMoveFixture(t)
	gitRun(t, f.old, "branch", "feature/cerne", "main")
	if err := project.SetSetting(f.projDir, "git.backend_branch", project.ScopeProject, "feature/cerne"); err != nil {
		t.Fatal(err)
	}
	if err := os.RemoveAll(f.repoDir); err != nil { // the next command clones the new branch
		t.Fatal(err)
	}
	if out, err := execCerne(t, "feature", "new", "On the branch", "--context", "ctx", "--dir", f.projDir); err != nil {
		t.Fatalf("feature new: %v\n%s", err, out)
	}
	want := mustRefs(t, f.old)["refs/heads/feature/cerne"]
	if want == "" {
		t.Fatalf("setup: the old backend has no feature/cerne: %v", mustRefs(t, f.old))
	}
	if out, err := f.move(t); err != nil {
		t.Fatalf("backend move: %v\n%s", err, out)
	}
	if got := mustRefs(t, f.dest)["refs/heads/feature/cerne"]; got != want {
		t.Errorf("destination feature/cerne = %q, want %q", got, want)
	}
}

// F-0643 crit. 12
func TestMoveBackendRefusesADestinationWithAnotherHistory(t *testing.T) {
	f := newMoveFixture(t)
	oc := filepath.Join(t.TempDir(), "oc")
	if err := gitback.Clone(f.dest, oc); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(oc, "README.md"), []byte("hi"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := gitback.CommitAndPush(oc, "readme"); err != nil {
		t.Fatal(err)
	}
	before := snapshotOf(t, f)
	out, err := f.move(t)
	if !errors.Is(err, app.ErrDestinationNotEmpty) {
		t.Fatalf("err = %v, want ErrDestinationNotEmpty\n%s", err, out)
	}
	f.assertUntouched(t, before)
}

// F-0643 crit. 13
func TestMoveBackendRefusesUnpublishedWork(t *testing.T) {
	for _, kind := range []string{"commit", "change"} {
		t.Run(kind, func(t *testing.T) {
			f := newMoveFixture(t)
			if err := os.WriteFile(filepath.Join(f.repoDir, "x.txt"), []byte("x"), 0o644); err != nil {
				t.Fatal(err)
			}
			if kind == "commit" {
				if _, err := gitback.CommitAll(f.repoDir, "unpublished"); err != nil {
					t.Fatal(err)
				}
			}
			before := snapshotOf(t, f)
			out, err := f.move(t)
			if !errors.Is(err, app.ErrBackendUnpublished) || !strings.Contains(err.Error(), "cerne push") {
				t.Fatalf("err = %v, want ErrBackendUnpublished naming 'cerne push'\n%s", err, out)
			}
			f.assertUntouched(t, before)
		})
	}
}

// F-0643 crit. 14: a move interrupted after each write finishes on the next
// run, with no new commit at the destination.
func TestMoveBackendResumesAfterAnInterruption(t *testing.T) {
	for _, stage := range []string{"after the push", "after the clone origin", "after the .cernerc"} {
		t.Run(stage, func(t *testing.T) {
			f := newMoveFixture(t)
			oldRefs := mustRefs(t, f.old)
			if err := gitback.PushAllTo(f.old, f.url); err != nil {
				t.Fatal(err)
			}
			if stage != "after the push" {
				if err := gitback.SetOriginURL(f.repoDir, f.url); err != nil {
					t.Fatal(err)
				}
			}
			if stage == "after the .cernerc" {
				if err := project.SetBackend(f.projDir, f.url); err != nil {
					t.Fatal(err)
				}
			}
			out, err := f.move(t)
			if err != nil {
				t.Fatalf("second run: %v\n%s", err, out)
			}
			if got := mustRefs(t, f.dest); !maps.Equal(got, oldRefs) {
				t.Errorf("destination refs %v, want the old ones %v", got, oldRefs)
			}
			cfg, _, _ := project.LoadConfig(f.projDir)
			lock, _ := project.LoadLock(f.projDir)
			origin, _ := gitback.OriginURL(f.repoDir)
			if cfg.Backend != f.url || lock.Backend != f.url || origin != f.url {
				t.Errorf("not switched: .cernerc %q, docs.lock %q, origin %q", cfg.Backend, lock.Backend, origin)
			}
			if !strings.Contains(out, f.old) {
				t.Errorf("the output must still name the old backend %s:\n%s", f.old, out)
			}
		})
	}
}

// F-0643 crit. 16
func TestMoveBackendRefusesWhenTheBackendIsAlreadyRemote(t *testing.T) {
	f := newMoveFixture(t)
	if err := project.SetBackend(f.projDir, "ssh://git@host.invalid/team/docs.git"); err != nil {
		t.Fatal(err)
	}
	_, err := execCerne(t, "backend", "move", f.url, "--dir", f.projDir)
	if !errors.Is(err, app.ErrNoLocalBackend) || !strings.Contains(err.Error(), "no local backend") {
		t.Fatalf("err = %v, want ErrNoLocalBackend", err)
	}
}

// F-0643 crit. 17 (decided as "the agent may run it too", plan of F-0643): an
// agent that was handed the URL completes the move; there is no owner gate.
func TestMoveBackendIsOpenToAnAgent(t *testing.T) {
	f := newMoveFixture(t)
	t.Setenv("CERNE_ACTOR", "agent")
	out, err := f.move(t)
	if err != nil {
		t.Fatalf("an agent's move must complete: %v\n%s", err, out)
	}
	if got := mustRefs(t, f.dest); !maps.Equal(got, mustRefs(t, f.old)) {
		t.Errorf("destination refs %v", got)
	}
}

// F-0643 crit. 18: the how-to cites the command, not the three manual steps.
func TestSetUpABackendHowToCitesTheMove(t *testing.T) {
	doc := readFile(t, filepath.Join("..", "..", "docs", "how-to", "set-up-a-backend.md"))
	if !strings.Contains(doc, "cerne backend move <url>") || strings.Contains(doc, "push --mirror") {
		t.Errorf("docs/how-to/set-up-a-backend.md must cite 'cerne backend move <url>' and drop 'push --mirror'")
	}
}

// F-0643 review: a destination URL with a password would land verbatim in the
// committed .cernerc, so it is refused before anything is written.
func TestMoveBackendRefusesAPasswordInTheURL(t *testing.T) {
	secret := "s3" + "cret" // split: no scanner flags the literal (N-0253)
	f := newMoveFixture(t)
	before := snapshotOf(t, f)
	out, err := execCerne(t, "backend", "move", "https://u:"+secret+"@host.invalid/x.git", "--dir", f.projDir)
	if !errors.Is(err, app.ErrCredentialsInURL) || !strings.Contains(err.Error(), "SSH") || !strings.Contains(err.Error(), "credential helper") {
		t.Fatalf("err = %v, want ErrCredentialsInURL telling to use SSH or a credential helper", err)
	}
	if strings.Contains(err.Error(), secret) || strings.Contains(out, secret) {
		t.Errorf("the password leaked:\n%v\n%s", err, out)
	}
	f.assertUntouched(t, before)
}

// A username alone is allowed (git@host, https://user@host); a failing move to
// such a URL must not print it either.
func TestMoveBackendFailureNeverPrintsTheURLCredentials(t *testing.T) {
	secret := "s3" + "cret"
	f := newMoveFixture(t)
	before := snapshotOf(t, f)
	out, err := execCerne(t, "backend", "move", "https://"+secret+"@host.invalid/x.git", "--dir", f.projDir)
	if err == nil {
		t.Fatalf("the move to an unreachable host succeeded:\n%s", out)
	}
	if strings.Contains(err.Error(), secret) || strings.Contains(out, secret) {
		t.Errorf("the credentials leaked:\n%v\n%s", err, out)
	}
	f.assertUntouched(t, before)
}
