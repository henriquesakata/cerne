package app

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/henriquesakata/cerne/internal/domain"
	"github.com/henriquesakata/cerne/internal/gitback"
	"github.com/henriquesakata/cerne/internal/project"
	"github.com/henriquesakata/cerne/internal/store"
)

// newHolderBackend builds a project whose backend clone lives at
// <cacheDir>/repo, where SessionSignals(filepath.Dir(repoDir)) finds the
// bindings, with an in-development F-0001 and this session set to "mine".
func newHolderBackend(t *testing.T) (repoDir, projDir, cacheDir string) {
	t.Helper()
	t.Setenv("CERNE_CACHE_DIR", t.TempDir())
	t.Setenv("CERNE_SESSION", "mine0000-aaaa")
	base := t.TempDir()
	origin := filepath.Join(base, "origin.git")
	if err := gitback.InitBare(origin); err != nil {
		t.Fatal(err)
	}
	projDir = filepath.Join(base, "proj")
	if err := os.MkdirAll(projDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := project.SaveConfig(projDir, project.Config{ProjectID: "demo-holder", Backend: origin}); err != nil {
		t.Fatal(err)
	}
	if err := project.SaveLock(projDir, project.Lock{Version: 1, Backend: origin}); err != nil {
		t.Fatal(err)
	}
	var err error
	if cacheDir, err = project.CacheDir("demo-holder"); err != nil {
		t.Fatal(err)
	}
	repoDir = filepath.Join(cacheDir, "repo")
	if err := gitback.Clone(origin, repoDir); err != nil {
		t.Fatal(err)
	}
	if err := store.InitLayout(repoDir, store.Project{Name: "Demo"}); err != nil {
		t.Fatal(err)
	}
	if _, err := gitback.CommitAndPush(repoDir, "seed"); err != nil {
		t.Fatal(err)
	}
	seedFeatureInState(t, repoDir, "F-0001", domain.StateInDevelopment, "spec.md", "plan.md")
	return repoDir, projDir, cacheDir
}

// bindOtherSession binds session sess to work id with a signal age ago.
func bindOtherSession(t *testing.T, cacheDir, sess, id string, age time.Duration) {
	t.Helper()
	if err := BindSession(cacheDir, sess, id); err != nil {
		t.Fatal(err)
	}
	at := time.Now().Add(-age)
	if err := os.Chtimes(filepath.Join(cacheDir, sessionsSubdir, sess), at, at); err != nil {
		t.Fatal(err)
	}
}

// F-0650 crit. 1, 2: the holders of a card are the works of another session
// with the session and the signal age; this session's own work and its
// subagent's never show.
func TestCardHoldersSeparatesOtherSessionFromMine(t *testing.T) {
	repoDir, _, cacheDir := newHolderBackend(t)
	seedActiveWork(t, repoDir, "W-0001", autoWorkActor(), "F-0001", false)
	bindOtherSession(t, cacheDir, "fedd3bd2-0000", "W-0001", 48*time.Hour)

	got, err := CardHolders(repoDir, "F-0001")
	if err != nil {
		t.Fatal(err)
	}
	hs := got["F-0001"]
	if len(hs) != 1 || hs[0].Work != "W-0001" || hs[0].Session != "fedd3bd2" || hs[0].Signal != "2d" {
		t.Fatalf("holders = %+v, want W-0001 held by fedd3bd2 with signal 2d", hs)
	}
	if want := "session: fedd3bd2 signal 2d ago"; !strings.Contains(hs[0].Line(), want) {
		t.Fatalf("Line() = %q, want it to contain %q", hs[0].Line(), want)
	}

	// The session of the test and a subagent of it own W-0002: not holders.
	seedActiveWork(t, repoDir, "W-0002", autoWorkActor(), "F-0002", false)
	if err := BindSession(cacheDir, "mine0000-aaaa", "W-0002"); err != nil {
		t.Fatal(err)
	}
	if err := BindSessionAgent(cacheDir, "mine0000-aaaa", "dev", "claude", "W-0002"); err != nil {
		t.Fatal(err)
	}
	got, err = CardHolders(repoDir, "F-0002")
	if err != nil {
		t.Fatal(err)
	}
	if len(got["F-0002"]) != 0 {
		t.Fatalf("own session and subagent are holders: %+v", got["F-0002"])
	}
}
