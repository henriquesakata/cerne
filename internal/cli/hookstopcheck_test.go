package cli

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/henriquesakata/cerne/internal/app"
)

// openedBug is an agent's complete bug this session registered.
func openedBug(t *testing.T, sess string) (projDir, cacheDir, id string) {
	t.Helper()
	projDir, _, repoDir := checkProject(t)
	cacheDir = filepath.Dir(repoDir)
	id = agentBug(t, projDir, "Save crashes")
	markOpened(t, cacheDir, sess, "", id)
	return projDir, cacheDir, id
}

// B-0198: a complete bug with no independent check is reminded once, with the
// step of cerne next.
func TestStopRemindsTheBugCheck(t *testing.T) {
	projDir, _, id := openedBug(t, "sess-chk")
	out := stopCheck(t, projDir, "sess-chk")
	wantAll(t, "stop", out, id, "wait for the independent check", "start an agent with a fresh context",
		"cerne bug verify "+id, "say so to the person")
	wantNone(t, "stop", out, "not complete")
	if again := stopCheck(t, projDir, "sess-chk"); strings.TrimSpace(again) != "" {
		t.Fatalf("same debt: want silence, got:\n%s", again)
	}
}

// B-0198: the second vote is owed too, and stays blind.
func TestStopRemindsTheSecondVote(t *testing.T) {
	projDir, _, id := openedBug(t, "sess-vote")
	stopCheck(t, projDir, "sess-vote")
	mustVerify(t, projDir, id, "not-a-bug")
	out := stopCheck(t, projDir, "sess-vote")
	wantAll(t, "stop", out, id, "second vote", "do not tell it there was one")
}

// B-0198: silence when no check is owed.
func TestStopSilentWithoutACheckOwed(t *testing.T) {
	for name, settle := range map[string]func(t *testing.T, projDir, id string){
		"confirmed": func(t *testing.T, projDir, id string) { mustVerify(t, projDir, id, "confirmed", fromSpec...) },
		"two not-a-bug": func(t *testing.T, projDir, id string) {
			mustVerify(t, projDir, id, "not-a-bug")
			mustVerify(t, projDir, id, "not-a-bug")
		},
		"two unsure": func(t *testing.T, projDir, id string) {
			mustVerify(t, projDir, id, "unsure")
			mustVerify(t, projDir, id, "unsure")
		},
		"key off": func(t *testing.T, projDir, _ string) { setSetting(t, projDir, "gates.bug_check", "off") },
		"reminder off": func(t *testing.T, projDir, _ string) {
			setSetting(t, projDir, "hooks.card_birth_reminder", "false")
		},
	} {
		t.Run(name, func(t *testing.T) {
			projDir, _, id := openedBug(t, "sess-quiet")
			settle(t, projDir, id)
			if out := stopCheck(t, projDir, "sess-quiet"); strings.TrimSpace(out) != "" {
				t.Fatalf("want silence, got:\n%s", out)
			}
		})
	}
}

// B-0198: reminded as incomplete, then completed with no check: reminded once
// more, for the check.
func TestStopRemindsTheCheckAfterCompletion(t *testing.T) {
	projDir, _, repoDir := checkProject(t)
	cacheDir := filepath.Dir(repoDir)
	id := untaggedAgentBug(t, projDir, "Save crashes")
	markOpened(t, cacheDir, "sess-late", "", id)
	out := stopCheck(t, projDir, "sess-late")
	wantAll(t, "incomplete", out, "not complete", id+" (untagged)", "after that an independent check decides it")
	if out, err := execCerne(t, "feature", "retag", id, "--facet", "code", "--component", "store", "--dir", projDir); err != nil {
		t.Fatalf("retag: %v\n%s", err, out)
	}
	out = stopCheck(t, projDir, "sess-late")
	wantAll(t, "completed", out, id, "wait for the independent check")
	if again := stopCheck(t, projDir, "sess-late"); strings.TrimSpace(again) != "" {
		t.Fatalf("want silence, got:\n%s", again)
	}
}

// B-0198: an open question is a person's first, so a complete bug that has one
// owes no check yet.
func TestStopSilentOnAnOpenQuestion(t *testing.T) {
	projDir, _, repoDir := checkProject(t)
	cacheDir := filepath.Dir(repoDir)
	id := agentBug(t, projDir, "Save crashes")
	spec, err := os.ReadFile(app.FeatureDocPath(repoDir, id, "spec.md"))
	if err != nil {
		t.Fatal(err)
	}
	writeDoc(t, repoDir, id, "spec.md", string(spec)+"\n[ESCLARECER: which file?]\n")
	commitBackend(t, repoDir)
	markOpened(t, cacheDir, "sess-ask", "", id)
	if out := stopCheck(t, projDir, "sess-ask"); strings.TrimSpace(out) != "" {
		t.Fatalf("want silence, got:\n%s", out)
	}
}

// B-0198: a bug cerne cannot read drops only itself from the reminder.
func TestStopSkipsOnlyTheUnreadableBug(t *testing.T) {
	projDir, cacheDir, good := openedBug(t, "sess-bad")
	repoDir := filepath.Join(cacheDir, "repo")
	bad := agentBug(t, projDir, "Load crashes")
	mustVerify(t, projDir, bad, "unsure") // its route now reads the report
	seed := untaggedAgentBug(t, projDir, "Seed defect")
	markOpened(t, cacheDir, "sess-bad", "", seed) // every write first: a write restores the clone
	spec := app.FeatureDocPath(repoDir, bad, "spec.md")
	if err := os.Remove(spec); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(spec, 0o755); err != nil {
		t.Fatal(err)
	}
	markOpened(t, cacheDir, "sess-bad", "", bad)

	stop := stopCheck(t, projDir, "sess-bad")
	wantAll(t, "stop", stop, "not complete", seed+" (", good+" — next:")
	wantNone(t, "stop", stop, bad)
}
