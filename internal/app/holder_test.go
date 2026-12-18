package app

import (
	"errors"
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
	seedFeatureInState(t, repoDir, "F-0001", domain.StateInDevelopment, "spec.md", "plan.md", "result.md")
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

// F-0650 crit. 5: complete refuses a card another session holds, naming the
// work, session and signal; --force passes and the event records it.
func TestCompleteRefusesCardHeldByOtherSession(t *testing.T) {
	repoDir, projDir, cacheDir := newHolderBackend(t)
	seedActiveWork(t, repoDir, "W-0001", autoWorkActor(), "F-0001", false)
	bindOtherSession(t, cacheDir, "fedd3bd2-0000", "W-0001", 48*time.Hour)

	_, err := TransitionFeature(repoDir, projDir, "F-0001", domain.ActionComplete, "", "", nil)
	if !errors.Is(err, ErrActiveWorkElsewhere) {
		t.Fatalf("complete error = %v, want ErrActiveWorkElsewhere", err)
	}
	for _, want := range []string{"W-0001", "fedd3bd2", "signal 2d ago", "--force"} {
		if !strings.Contains(err.Error(), want) {
			t.Fatalf("refusal must name %q: %v", want, err)
		}
	}
	if f, _ := store.LoadFeature(repoDir, "F-0001"); f.State != domain.StateInDevelopment {
		t.Fatalf("state = %s, a refused complete writes nothing", f.State)
	}

	out, err := TransitionFeatureForce(repoDir, projDir, "F-0001", domain.ActionComplete, "", "", nil, true)
	if err != nil {
		t.Fatalf("forced complete: %v", err)
	}
	if out.To != domain.StateImplemented {
		t.Fatalf("state = %s, want implemented", out.To)
	}
	evs, _ := store.ReadEvents(repoDir)
	var forced bool
	for _, ev := range evs {
		if ev.Type == "feature.completed" && ev.EntityID == "F-0001" && ev.Payload["guard"] == "forced" {
			forced = true
		}
	}
	if !forced {
		t.Fatalf("missing feature.completed with guard=forced: %+v", evs)
	}
}

// F-0650 crit. 4: work start --ref on a card another session holds still
// registers the work, and the result carries who holds the card; a card
// nobody else holds carries nothing.
func TestStartWorkReportsHoldersOfRefs(t *testing.T) {
	repoDir, projDir, cacheDir := newHolderBackend(t)
	seedActiveWork(t, repoDir, "W-0001", autoWorkActor(), "F-0001", false)
	bindOtherSession(t, cacheDir, "fedd3bd2-0000", "W-0001", 48*time.Hour)

	w, err := StartWork(repoDir, projDir, "Retomar o fechamento do cartão", []string{"F-0001"}, "", false, nil, "")
	if err != nil {
		t.Fatalf("StartWork: %v", err)
	}
	if w.ID != "W-0002" {
		t.Fatalf("work = %s, want W-0002 registered", w.ID)
	}
	hs := w.Holders["F-0001"]
	if len(hs) != 1 || hs[0].Work != "W-0001" || hs[0].Signal != "2d" {
		t.Fatalf("holders = %+v, want only W-0001 (not the work just opened)", w.Holders)
	}
}
