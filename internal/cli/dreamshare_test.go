package cli

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/henriquesakata/cerne/internal/app"
	"github.com/henriquesakata/cerne/internal/project"
	"github.com/henriquesakata/cerne/internal/store"
)

// dreamShareDigests lists the digests of every machine in the backend clone.
func dreamShareDigests(t *testing.T, repoDir string) []store.DreamDigest {
	t.Helper()
	got, _, err := store.LoadDreamDigests(repoDir, "", time.Now().AddDate(0, 0, -30), time.Now().Add(time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	return got
}

// plantOtherMachine puts a digest of another machine in the backend, as its own pass would have.
func plantOtherMachine(t *testing.T, projDir, repoDir, machine, session, text string) {
	t.Helper()
	err := app.MutateAndSnapshot(repoDir, projDir, func() (string, error) {
		return "other machine", store.SaveDreamDigest(repoDir, store.DreamDigest{Machine: machine, Session: session, Date: time.Now(), RanBy: "agent:" + machine, Text: text})
	})
	if err != nil {
		t.Fatal(err)
	}
}

// F-0633 crit. 1, 2
func TestDreamShareOn_WritesTheCleanDigestsToTheBackendAndNoTokenWith(t *testing.T) {
	projDir, repoDir := dreamPassProject(t, "delegation")
	const token = "ghp_abcdefghij" + "klmnopqrstuvwxyz0123456789"
	leak := filepath.Join(os.Getenv("CLAUDE_CONFIG_DIR"), "projects", dreamCLISlug(projDir), "sess-leak.jsonl")
	if err := os.WriteFile(leak, []byte(`{"type":"user","message":{"content":"deploy with GITHUB_TOKEN=`+token+` now"}}`+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := project.SetSetting(projDir, "dream.share_digests", project.ScopeProject, "true"); err != nil {
		t.Fatal(err)
	}
	out, err := execCerne(t, "dream", "--dir", projDir)
	if err != nil || !strings.Contains(out, "Shared 4 session digest(s) to the backend") {
		t.Fatalf("dream: %v\n%s", err, out)
	}
	got := dreamShareDigests(t, repoDir)
	if len(got) != 4 || !strings.HasPrefix(got[0].Machine, "m-") || got[0].Machine != app.MachineActor() {
		t.Fatalf("backend digests = %+v; want the 4 sessions under this machine's anonymous id", got)
	}
	origin := strings.TrimSpace(gitOutCLI(t, repoDir, "remote", "get-url", "origin"))
	for _, dir := range []string{repoDir, origin} {
		if log := gitOutCLI(t, dir, "log", "-p", "--all"); strings.Contains(log, token) || strings.Contains(log, "ghp_") {
			t.Errorf("the token is in the git history of %s", dir)
		}
	}
	_ = filepath.WalkDir(repoDir, func(p string, d os.DirEntry, err error) error {
		if err == nil && !d.IsDir() {
			if b, _ := os.ReadFile(p); strings.Contains(string(b), token) {
				t.Errorf("the token is in the backend file %s", p)
			}
		}
		return nil
	})
}

func gitOutCLI(t *testing.T, dir string, args ...string) string {
	t.Helper()
	out, err := exec.Command("git", append([]string{"-C", dir}, args...)...).CombinedOutput()
	if err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, out)
	}
	return string(out)
}

// F-0633 crit. 3, 6
func TestDreamShareOff_WritesNothingButStillReadsWhatOtherMachinesShared(t *testing.T) {
	projDir, repoDir := dreamPassProject(t, "delegation")
	plantOtherMachine(t, projDir, repoDir, "m-0a0b0c00", "sess-far", "The person said:\n- always run go test, never make test\n")
	huge := filepath.Join(repoDir, "dream", "digests", "m-0a0b0c00", "huge.json")
	if err := os.WriteFile(huge, []byte(strings.Repeat("x", store.DreamDigestMaxBytes+1)), 0o644); err != nil {
		t.Fatal(err)
	}
	out, err := execCerne(t, "dream", "--dir", projDir)
	if err != nil || strings.Contains(out, "Shared") {
		t.Fatalf("dream: %v\n%s", err, out)
	}
	if !strings.Contains(out, "Other machines: 1 digest(s) read, 1 left out") || !strings.Contains(out, "huge.json") {
		t.Fatalf("the output does not say what was read and left out:\n%s", out)
	}
	prompt, _ := os.ReadFile(filepath.Join(projDir, filepath.FromSlash(dreamPromptRel)))
	if !strings.Contains(string(prompt), "=== Session sess-far (machine m-0a0b0c00) ===") {
		t.Fatalf("the prompt lacks the other machine's session:\n%s", prompt)
	}
	for _, d := range dreamShareDigests(t, repoDir) {
		if d.Machine == app.MachineActor() {
			t.Fatalf("this machine's digest %s was written with dream.share_digests off", d.Session)
		}
	}
	if _, err := os.Stat(filepath.Join(repoDir, "dream", "digests", app.MachineActor())); err == nil {
		t.Fatal("dream/digests/<this machine> exists with the switch off")
	}
}

// F-0633 crit. 5
func TestDreamForget_RemovesOneOrAllOfThisMachinesDigestsAndSaysHistoryKeepsThem(t *testing.T) {
	projDir, repoDir := dreamPassProject(t, "delegation")
	plantOtherMachine(t, projDir, repoDir, "m-0a0b0c00", "sess-far", "The person said:\n- hi\n")
	if err := project.SetSetting(projDir, "dream.share_digests", project.ScopeProject, "true"); err != nil {
		t.Fatal(err)
	}
	if out, err := execCerne(t, "dream", "--dir", projDir); err != nil {
		t.Fatalf("dream: %v\n%s", err, out)
	}
	mine := func() int {
		n := 0
		for _, d := range dreamShareDigests(t, repoDir) {
			if d.Machine == app.MachineActor() {
				n++
			}
		}
		return n
	}
	if mine() != 3 {
		t.Fatalf("this machine shared %d digests; want 3", mine())
	}
	out, err := execCerne(t, "dream", "forget", "--session", "sess-a", "--dir", projDir)
	if err != nil || mine() != 2 || !strings.Contains(out, "history") {
		t.Fatalf("forget one: %v, %d left\n%s", err, mine(), out)
	}
	out, err = execCerne(t, "dream", "forget", "--dir", projDir)
	if err != nil || mine() != 0 || !strings.Contains(out, "Removed 2 digest(s)") || !strings.Contains(out, "git history") {
		t.Fatalf("forget all: %v, %d left\n%s", err, mine(), out)
	}
	if !store.HasDreamDigest(repoDir, "m-0a0b0c00", "sess-far") {
		t.Fatal("forget removed another machine's digest")
	}
	if log := gitOutCLI(t, repoDir, "log", "-p", "--all", "--", "dream/digests/"+app.MachineActor()); !strings.Contains(log, "sess-a") {
		t.Fatal("the history lost the digest: forget is not a rewrite and must not claim to be")
	}
	if out, err := execCerne(t, "dream", "forget", "--dir", projDir); err != nil || !strings.Contains(out, "No shared digests") {
		t.Fatalf("forget with nothing shared: %v\n%s", err, out)
	}
}

// F-0633 crit. 3
func TestDreamPending_NamesTheMachineOfARemoteExcerpt(t *testing.T) {
	projDir, repoDir, _ := dreamCLIProject(t)
	list, _ := store.LoadDreamProposals(repoDir)
	list[0].Excerpts = append(list[0].Excerpts, store.DreamExcerpt{Session: "sess-far", Text: "always go test", Machine: "m-0a0b0c00"})
	if err := app.MutateAndSnapshot(repoDir, projDir, func() (string, error) { return "q", store.SaveDreamProposals(repoDir, list) }); err != nil {
		t.Fatal(err)
	}
	out, err := execCerne(t, "dream", "pending", "--dir", projDir)
	if err != nil || !strings.Contains(out, "sess-far") || !strings.Contains(out, "machine m-0a0b0c00") {
		t.Fatalf("pending: %v\n%s", err, out)
	}
}

// F-0633 crit. 3
func TestDreamPending_ShowsEveryExcerptWithItsOrigin(t *testing.T) {
	projDir, repoDir, _ := dreamCLIProject(t)
	list, _ := store.LoadDreamProposals(repoDir)
	list[0].Excerpts = append(list[0].Excerpts,
		store.DreamExcerpt{Session: "sess-far", Text: "make itest needs the schema", Machine: "m-0a0b0c00"},
		store.DreamExcerpt{Session: "pr:12", Text: "wrap it with %w", URL: "https://example.com/o/r/pull/12#discussion_r1"})
	if err := app.MutateAndSnapshot(repoDir, projDir, func() (string, error) { return "q", store.SaveDreamProposals(repoDir, list) }); err != nil {
		t.Fatal(err)
	}
	out, err := execCerne(t, "dream", "pending", "--dir", projDir)
	if err != nil {
		t.Fatalf("pending: %v\n%s", err, out)
	}
	for _, want := range []string{
		`    s1: "always go test"`, // this machine's own session: no machine, no link
		`    sess-far  machine m-0a0b0c00: "make itest needs the schema"`,
		`    pr:12  https://example.com/o/r/pull/12#discussion_r1: "wrap it with %w"`,
	} {
		if !strings.Contains(out, want) {
			t.Errorf("pending lacks %q:\n%s", want, out)
		}
	}
}

// F-0633 crit. 5
func TestDreamForget_StaysForgottenWhileSharingIsOn(t *testing.T) {
	projDir, repoDir := dreamPassProject(t, "delegation")
	if err := project.SetSetting(projDir, "dream.share_digests", project.ScopeProject, "true"); err != nil {
		t.Fatal(err)
	}
	if out, err := execCerne(t, "dream", "--dir", projDir); err != nil {
		t.Fatalf("dream: %v\n%s", err, out)
	}
	if out, err := execCerne(t, "dream", "forget", "--session", "sess-a", "--dir", projDir); err != nil {
		t.Fatalf("forget: %v\n%s", err, out)
	}
	if out, err := execCerne(t, "dream", "--dir", projDir); err != nil {
		t.Fatalf("dream again: %v\n%s", err, out)
	}
	if store.HasDreamDigest(repoDir, app.MachineActor(), "sess-a") {
		t.Fatal("the next pass shared the forgotten session again")
	}
	if !store.HasDreamDigest(repoDir, app.MachineActor(), "sess-b") {
		t.Fatal("the other sessions were forgotten too")
	}
	// forget with no --session records every id it removed
	if out, err := execCerne(t, "dream", "forget", "--dir", projDir); err != nil {
		t.Fatalf("forget all: %v\n%s", err, out)
	}
	if out, err := execCerne(t, "dream", "--dir", projDir); err != nil {
		t.Fatalf("dream third: %v\n%s", err, out)
	}
	for _, id := range []string{"sess-a", "sess-b", "sess-c"} {
		if store.HasDreamDigest(repoDir, app.MachineActor(), id) {
			t.Errorf("%s came back after forget", id)
		}
	}
}
