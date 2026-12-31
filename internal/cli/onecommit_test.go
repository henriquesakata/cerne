package cli

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/henriquesakata/cerne/internal/app"
	"github.com/henriquesakata/cerne/internal/cost"
	"github.com/henriquesakata/cerne/internal/domain"
	"github.com/henriquesakata/cerne/internal/gauntlet"
	"github.com/henriquesakata/cerne/internal/gitback"
	"github.com/henriquesakata/cerne/internal/store"
)

// originWrites counts what reaches the origin from here on: commits on its
// branch and pushes it accepted.
func originWrites(t *testing.T, origin string) func() (commits, pushes int) {
	t.Helper()
	log := filepath.Join(t.TempDir(), "pushes")
	originHook(t, origin, "post-receive", "#!/bin/sh\necho p >> '"+filepath.ToSlash(log)+"'\n")
	count := func() int {
		out, err := exec.Command("git", "--git-dir", origin, "rev-list", "--count", "--all").Output()
		if err != nil {
			t.Fatalf("rev-list: %v", err)
		}
		n, err := strconv.Atoi(strings.TrimSpace(string(out)))
		if err != nil {
			t.Fatal(err)
		}
		return n
	}
	before := count()
	return func() (int, int) {
		b, err := os.ReadFile(log)
		if err != nil && !os.IsNotExist(err) {
			t.Fatal(err)
		}
		return count() - before, strings.Count(string(b), "p")
	}
}

// originHook installs script as the hook name of the bare origin.
func originHook(t *testing.T, origin, name, script string) {
	t.Helper()
	dir := filepath.Join(origin, "hooks")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	mustWrite(t, filepath.Join(dir, name), script)
	if err := os.Chmod(filepath.Join(dir, name), 0o755); err != nil {
		t.Fatal(err)
	}
}

const refusingHook = "#!/bin/sh\necho 'the backend says no' >&2\nexit 1\n"

var criticArgs = []string{"gauntlet", "critic", "F-0001", "--pass", "1", "--majors", "1", "--fixed", provedFix, "--minors", "0"}

// The pass and the result it rewrites are one write, the local edit of the
// result along with them, whether the result goes as a document or, on an
// implemented card, as an amend.
func TestGauntletCriticWritesOnce(t *testing.T) { // F-0805 crit. 18
	for _, implemented := range []bool{false, true} {
		name := "in development"
		if implemented {
			name = "implemented"
		}
		t.Run(name, func(t *testing.T) {
			spec := judgeSpecPT
			if implemented { // the amend checks the record: the pass is all this bar owes
				spec = "## Problema\n\nprosa\n\n## Verificação\n\nBarra: só o crítico (sem referência)\nMétodo: m\nSaída: s\n"
			}
			projDir, origin, repoDir, res := judgeFixture(t, spec)
			if implemented {
				setState(t, repoDir, "F-0001", domain.StateImplemented)
				if out, err := execCerne(t, "pull", "--dir", projDir); err != nil {
					t.Fatalf("pull: %v\n%s", err, out)
				}
			}
			editLocal(t, res, "ok\n", "edicao local\n")
			written := originWrites(t, origin)

			out, err := execCerne(t, append(criticArgs, "--dir", projDir)...)
			if err != nil {
				t.Fatalf("critic: %v\n%s", err, out)
			}
			if c, p := written(); c != 1 || p != 1 {
				t.Errorf("wrote %d commits in %d pushes, want 1 and 1\n%s", c, p, out)
			}
			got := originResult(t, origin)
			if !strings.Contains(got, "edicao local") || !strings.Contains(got, "Achados do crítico: 1 grave") {
				t.Errorf("origin result lacks the local edit plus the line:\n%s", got)
			}
			if evs := criticEvents(t, repoDir); len(evs) != 1 {
				t.Errorf("recorded %d passes, want 1", len(evs))
			}
		})
	}
}

func TestGauntletCriticRefusedWritesNothing(t *testing.T) { // F-0805 crit. 18
	projDir, origin, repoDir, res := judgeFixture(t, judgeSpecPT)
	editLocal(t, res, "ok\n", "edicao local\n")
	local, err := os.ReadFile(res)
	if err != nil {
		t.Fatal(err)
	}
	before := originResult(t, origin)
	written := originWrites(t, origin)
	originHook(t, origin, "pre-receive", refusingHook)

	out, err := execCerne(t, append(criticArgs, "--dir", projDir)...)
	if err == nil || !strings.Contains(err.Error(), "nothing recorded") {
		t.Fatalf("err = %v, want 'nothing recorded'\n%s", err, out)
	}
	if c, p := written(); c != 0 || p != 0 {
		t.Errorf("wrote %d commits in %d pushes on a refusal", c, p)
	}
	if got := originResult(t, origin); got != before {
		t.Errorf("origin result changed:\n%s", got)
	}
	if got, _ := os.ReadFile(res); string(got) != string(local) {
		t.Errorf(".docs/ changed on a refusal:\n%s", got)
	}
	if evs := criticEvents(t, repoDir); len(evs) != 0 {
		t.Errorf("a refused critic recorded %+v", evs)
	}
}

// A pass that changes no byte of the result is still recorded.
func TestGauntletCriticSameLineStillRecords(t *testing.T) { // F-0805 crit. 18
	projDir, origin, repoDir, _ := judgeFixture(t, judgeSpecPT)
	if out, err := execCerne(t, append(criticArgs, "--dir", projDir)...); err != nil {
		t.Fatalf("critic: %v\n%s", err, out)
	}
	written := originWrites(t, origin)
	out, err := execCerne(t, append(criticArgs, "--dir", projDir)...)
	if err != nil {
		t.Fatalf("critic again: %v\n%s", err, out)
	}
	if c, p := written(); c != 1 || p != 1 {
		t.Errorf("wrote %d commits in %d pushes, want 1 and 1\n%s", c, p, out)
	}
	if evs := criticEvents(t, repoDir); len(evs) != 2 {
		t.Errorf("recorded %d passes, want 2", len(evs))
	}
}

// The pass of another machine this clone has not fetched yet counts in the line
// and in what the command says, --no-push included.
func TestGauntletCriticNoPushCountsThePassesOfOthers(t *testing.T) { // F-0805 crit. 18
	projDir, origin, _, res := judgeFixture(t, judgeSpecPT)
	second := filepath.Join(t.TempDir(), "second")
	gitRun(t, filepath.Dir(second), "clone", "-q", origin, second)
	none := 0
	if err := app.AppendCriticPass(second, "F-0001", gauntlet.CriticPass{N: 1, Minors: &none}); err != nil {
		t.Fatal(err)
	}
	gitRun(t, second, "add", "-A")
	gitRun(t, second, "commit", "-qm", "their pass")
	gitRun(t, second, "push", "-q", "origin", "HEAD")

	out, err := execCerne(t, "gauntlet", "critic", "F-0001", "--pass", "2", "--majors", "1", "--fixed", provedFix, "--minors", "0", "--no-push", "--dir", projDir)
	if err != nil || !strings.Contains(out, "in 2 passes") {
		t.Fatalf("err = %v, want 2 passes\n%s", err, out)
	}
	if got := readText(t, res); !strings.Contains(got, "2 passadas") {
		t.Errorf("the line does not count both passes:\n%s", got)
	}
}

// What was saved in .docs/ while the send ran stays when the send is refused.
func TestGauntletCriticRefusedKeepsWhatWasSavedMeanwhile(t *testing.T) { // F-0805 crit. 18
	projDir, origin, _, res := judgeFixture(t, judgeSpecPT)
	originHook(t, origin, "pre-receive", "#!/bin/sh\nprintf 'salvo no meio\\n' >> '"+filepath.ToSlash(res)+"'\n"+strings.TrimPrefix(refusingHook, "#!/bin/sh\n"))
	out, err := execCerne(t, append(criticArgs, "--dir", projDir)...)
	if err == nil || !strings.Contains(err.Error(), "nothing recorded") || !strings.Contains(err.Error(), "saved meanwhile") {
		t.Fatalf("err = %v, want 'nothing recorded' and the word on the file\n%s", err, out)
	}
	if got := readText(t, res); !strings.Contains(got, "salvo no meio") {
		t.Errorf("the text saved during the send is gone:\n%s", got)
	}
}

// Rewriting a line the backend already has is no failure.
func TestGauntletCriticRewriteOfTheSameLine(t *testing.T) { // F-0805 crit. 18
	projDir, _, _, _ := judgeFixture(t, judgeSpecPT)
	mustCerne(t, append(criticArgs, "--dir", projDir)...)
	if out, err := execCerne(t, "gauntlet", "critic", "F-0001", "--dir", projDir); err != nil {
		t.Errorf("the line is in the backend and the command failed: %v\n%s", err, out)
	}
}

func editLocal(t *testing.T, path, old, new string) {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(b), old) {
		t.Fatalf("%s lacks %q:\n%s", path, old, b)
	}
	mustWrite(t, path, strings.Replace(string(b), old, new, 1))
}

// completeFixture is F-0001 in development, and the args of its complete, with
// or without --file.
func completeFixture(t *testing.T, withFile bool) (projDir, origin, repoDir string, args []string) {
	t.Helper()
	projDir, origin, repoDir = setupProject(t)
	seedResultFeatures(t, repoDir, domain.StateInDevelopment)
	if out, err := execCerne(t, "pull", "--dir", projDir); err != nil {
		t.Fatalf("pull: %v\n%s", err, out)
	}
	args = []string{"feature", "complete", "F-0001", "--dir", projDir}
	if withFile {
		file := filepath.Join(t.TempDir(), "result.md")
		mustWrite(t, file, readResult(t, repoDir, "F-0001")+"\nResult brought as a file.\n")
		args = append(args, "--file", file)
	}
	return projDir, origin, repoDir, args
}

func TestCompleteStampsInTheTransitionsWrite(t *testing.T) { // F-0805 crit. 19
	for name, withFile := range map[string]bool{"plain": false, "file": true} {
		t.Run(name, func(t *testing.T) {
			_, origin, repoDir, args := completeFixture(t, withFile)
			costSessions(t, repoDir)
			written := originWrites(t, origin)
			out, err := execCerne(t, args...)
			if err != nil {
				t.Fatalf("complete: %v\n%s", err, out)
			}
			if c, p := written(); c != 1 || p != 1 {
				t.Errorf("wrote %d commits in %d pushes, want 1 and 1\n%s", c, p, out)
			}
			if !stampedLine.MatchString(out) || !cost.Stamped(repoDir, "F-0001") || stampEvents(t, repoDir) != 1 {
				t.Errorf("not stamped once (events %d):\n%s", stampEvents(t, repoDir), out)
			}
			if left := costSnapshots(t, repoDir); len(left) != 0 {
				t.Errorf("the snapshot stayed after an accepted push: %v", left)
			}
		})
	}
}

// harvest writes the local cost snapshot of what session ran, as the hook at
// its end does.
func harvest(t *testing.T, projDir, repoDir, session string) {
	t.Helper()
	m, err := filepath.Glob(filepath.Join(os.Getenv("CLAUDE_CONFIG_DIR"), "projects", "*", session+".jsonl"))
	if err != nil || len(m) != 1 {
		t.Fatalf("transcript of %s: %v, %v", session, m, err)
	}
	in := cost.Inputs{CacheDir: filepath.Dir(repoDir), RepoDir: repoDir, ProjectDir: projDir, Roots: claudeRoots()}
	if err := cost.Harvest(in, session, m[0], time.Now()); err != nil {
		t.Fatal(err)
	}
}

func costSnapshots(t *testing.T, repoDir string) []string {
	t.Helper()
	m, err := filepath.Glob(filepath.Join(filepath.Dir(repoDir), "cost", "*.json"))
	if err != nil {
		t.Fatal(err)
	}
	return m
}

// A refused write leaves neither the transition nor the stamp and keeps the
// local snapshot; a snapshot a crash left behind is counted once.
func TestCompleteRefusedKeepsTheSnapshot(t *testing.T) { // F-0805 crit. 19
	projDir, origin, repoDir, args := completeFixture(t, false)
	costSessions(t, repoDir)
	harvest(t, projDir, repoDir, "sess-1")
	written := originWrites(t, origin)
	originHook(t, origin, "pre-receive", refusingHook)
	out, err := execCerne(t, args...)
	if err == nil {
		t.Fatalf("complete succeeded past a refusal:\n%s", out)
	}
	if c, p := written(); c != 0 || p != 0 {
		t.Errorf("wrote %d commits in %d pushes on a refusal", c, p)
	}
	f, err := store.LoadFeature(repoDir, "F-0001")
	if err != nil || f.State != domain.StateInDevelopment || cost.Stamped(repoDir, "F-0001") {
		t.Errorf("state = %s, stamped = %v, %v", f.State, cost.Stamped(repoDir, "F-0001"), err)
	}
	kept := costSnapshots(t, repoDir)
	if len(kept) != 1 {
		t.Fatalf("snapshots after a refusal: %v, want the one of F-0001", kept)
	}
	snap, err := os.ReadFile(kept[0])
	if err != nil {
		t.Fatal(err)
	}

	originHook(t, origin, "pre-receive", "#!/bin/sh\n")
	if out, err := execCerne(t, args...); err != nil {
		t.Fatalf("complete: %v\n%s", err, out)
	}
	stamped, ok := cost.StampedReport(repoDir, "F-0001")
	if !ok {
		t.Fatal("no stamp")
	}
	mustWrite(t, kept[0], string(snap)) // as a crash before its deletion leaves it
	if out, err := execCerne(t, "cost", "F-0001", "--stamp", "--dir", projDir); err != nil {
		t.Fatalf("stamp again: %v\n%s", err, out)
	}
	again, _ := cost.StampedReport(repoDir, "F-0001")
	if again.Messages != stamped.Messages || again.Counters != stamped.Counters {
		t.Errorf("a snapshot left behind was counted again: %d %+v, was %d %+v", again.Messages, again.Counters, stamped.Messages, stamped.Counters)
	}
}

// Another machine pushes while the complete is writing: the write is redone on
// top, with the stamp in it once.
func TestCompleteStampSurvivesALostRace(t *testing.T) { // F-0805 crit. 19
	_, origin, repoDir, args := completeFixture(t, false)
	costSessions(t, repoDir)
	second := filepath.Join(t.TempDir(), "second")
	gitRun(t, filepath.Dir(second), "clone", "-q", origin, second)
	mustWrite(t, filepath.Join(second, "raced.txt"), "other machine\n")
	gitRun(t, second, "add", "-A")
	gitRun(t, second, "commit", "-q", "-m", "other machine")
	written := originWrites(t, origin)
	done := filepath.ToSlash(filepath.Join(t.TempDir(), "done"))
	hook := "#!/bin/sh\n[ -e '" + done + "' ] && exit 0\n: > '" + done + "'\n" +
		"env -u GIT_DIR -u GIT_WORK_TREE git -C '" + filepath.ToSlash(second) + "' push -q origin HEAD\n"
	if err := os.MkdirAll(filepath.Join(repoDir, ".git", "hooks"), 0o755); err != nil {
		t.Fatal(err)
	}
	mustWrite(t, filepath.Join(repoDir, ".git", "hooks", "post-commit"), hook)
	if err := os.Chmod(filepath.Join(repoDir, ".git", "hooks", "post-commit"), 0o755); err != nil {
		t.Fatal(err)
	}

	out, err := execCerne(t, args...)
	if err != nil {
		t.Fatalf("complete: %v\n%s", err, out)
	}
	if c, _ := written(); c != 2 { // the other machine's and ours
		t.Errorf("origin gained %d commits, want 2\n%s", c, out)
	}
	if !stampedLine.MatchString(out) || stampEvents(t, repoDir) != 1 {
		t.Errorf("not stamped once (events %d):\n%s", stampEvents(t, repoDir), out)
	}
}

func TestCompleteWithoutSessionWritesOnce(t *testing.T) { // F-0805 crit. 19
	_, origin, repoDir, args := completeFixture(t, false)
	t.Setenv("CLAUDE_CONFIG_DIR", t.TempDir())
	written := originWrites(t, origin)
	out, err := execCerne(t, args...)
	if err != nil || !strings.Contains(out, "warning: cost not stamped: no session on this machine is bound to F-0001") {
		t.Fatalf("complete: %v\n%s", err, out)
	}
	if c, p := written(); c != 1 || p != 1 {
		t.Errorf("wrote %d commits in %d pushes, want 1 and 1", c, p)
	}
	if f, _ := store.LoadFeature(repoDir, "F-0001"); f.State != domain.StateImplemented {
		t.Errorf("state = %s, want implemented", f.State)
	}
}

// An amend that finds the result already stored writes nothing of its own; the
// pass is recorded all the same.
func TestGauntletCriticUnchangedAmendStillRecords(t *testing.T) { // F-0805 crit. 18
	projDir, _, repoDir, res := judgeFixture(t, "## Problema\n\nprosa\n\n## Verificação\n\nBarra: só o crítico (sem referência)\nMétodo: m\nSaída: s\n")
	setState(t, repoDir, "F-0001", domain.StateImplemented)
	if out, err := execCerne(t, "pull", "--dir", projDir); err != nil {
		t.Fatalf("pull: %v\n%s", err, out)
	}
	if out, err := execCerne(t, append(criticArgs, "--dir", projDir)...); err != nil {
		t.Fatalf("critic: %v\n%s", err, out)
	}
	// A blank line at the end is a change to push that the backend drops.
	b, err := os.ReadFile(res)
	if err != nil {
		t.Fatal(err)
	}
	mustWrite(t, res, string(b)+"\n")
	// The same pass again, so the same line: each run is one record.
	out, err := execCerne(t, append(criticArgs, "--dir", projDir)...)
	if err != nil {
		t.Fatalf("critic again: %v\n%s", err, out)
	}
	if evs := criticEvents(t, repoDir); len(evs) != 2 {
		t.Errorf("recorded %d passes, want the 2 the command says\n%s", len(evs), out)
	}
}

// What fails after the backend took the write says that it was sent, and
// leaves .docs/ with the line.
func TestGauntletCriticFailureAfterTheSend(t *testing.T) { // F-0805 crit. 18
	projDir, origin, repoDir, res := judgeFixture(t, judgeSpecPT)
	manifest := filepath.ToSlash(filepath.Join(projDir, ".docs", ".manifest.json"))
	originHook(t, origin, "post-receive", "#!/bin/sh\nrm -f '"+manifest+"' && mkdir '"+manifest+"'\n")

	out, err := execCerne(t, append(criticArgs, "--dir", projDir)...)
	if err == nil || strings.Contains(err.Error(), "nothing recorded") || !strings.Contains(err.Error(), "the pass and the line were sent") {
		t.Fatalf("err = %v, want one that says both were sent\n%s", err, out)
	}
	if b, _ := os.ReadFile(res); !strings.Contains(string(b), "Achados do crítico: 1 grave") {
		t.Errorf("the line left .docs/:\n%s", b)
	}
	if evs := criticEvents(t, repoDir); len(evs) != 1 {
		t.Errorf("recorded %d passes, want 1", len(evs))
	}
}

// The cost of an epic sums the stamps its children got on other machines.
func TestCompleteEpicCountsAChildStampedElsewhere(t *testing.T) { // F-0805 crit. 19
	projDir, origin, repoDir := setupProject(t)
	t.Setenv("CLAUDE_CONFIG_DIR", t.TempDir())
	now := time.Now().UTC()
	for _, f := range []store.Feature{
		{ID: "E-0001", Title: "Épico", State: domain.StateInDevelopment},
		{ID: "F-0002", Title: "Filho", Parent: "E-0001", State: domain.StateImplemented},
	} {
		f.CreatedAt, f.UpdatedAt = now, now
		if err := store.SaveFeature(repoDir, f); err != nil {
			t.Fatal(err)
		}
		writeDoc(t, repoDir, f.ID, "spec.md", realDoc(f.ID, "Spec."))
		writeDoc(t, repoDir, f.ID, "result.md", realDoc(f.ID, "Result."))
	}
	commitBackend(t, repoDir)
	if out, err := execCerne(t, "pull", "--dir", projDir); err != nil {
		t.Fatalf("pull: %v\n%s", err, out)
	}

	stamped, err := cost.Stamp(realDoc("F-0002", "Result."), cost.Report{ID: "F-0002", Counters: cost.Counters{Input: 7, Output: 10}, Messages: 1, Sessions: 1})
	if err != nil {
		t.Fatal(err)
	}
	second := filepath.Join(t.TempDir(), "second")
	gitRun(t, filepath.Dir(second), "clone", "-q", origin, second)
	mustWrite(t, filepath.Join(second, "content", "features", "F-0002", "result.md"), stamped)
	gitRun(t, second, "add", "-A")
	gitRun(t, second, "commit", "-q", "-m", "stamp of the child")
	gitRun(t, second, "push", "-q", "origin", "HEAD")
	gitback.ResetSyncMarks() // a complete run long after the last sync

	out, err := execCerne(t, "feature", "complete", "E-0001", "--dir", projDir)
	if err != nil {
		t.Fatalf("complete: %v\n%s", err, out)
	}
	if !stampedLine.MatchString(out) || !cost.Stamped(repoDir, "E-0001") {
		t.Errorf("the epic was not stamped from its child:\n%s", out)
	}
}

// Another machine edits the card's result itself, before the command starts
// (within the window the read refresh does not fetch again) or between the
// command's fetch and its push: the edit and the stamp both end in the backend.
func TestCompleteStampMeetsAnEditOfTheResult(t *testing.T) { // F-0805 crit. 19
	for _, between := range []bool{false, true} {
		t.Run(map[bool]string{false: "before the command", true: "between fetch and push"}[between], func(t *testing.T) {
			_, origin, repoDir, args := completeFixture(t, false)
			costSessions(t, repoDir)
			second := filepath.Join(t.TempDir(), "second")
			gitRun(t, filepath.Dir(second), "clone", "-q", origin, second)
			path := filepath.Join(second, "content", "features", "F-0001", "result.md")
			editLocal(t, path, "Result original.", "Result original.\nEdited on the other machine.")
			gitRun(t, second, "commit", "-qam", "their edit")
			if between {
				pushAfterTheCommit(t, repoDir, second, "HEAD")
			} else {
				gitRun(t, second, "push", "-q", "origin", "HEAD")
			}

			out, err := execCerne(t, args...)
			if err != nil {
				t.Fatalf("complete: %v\n%s", err, out)
			}
			verify := filepath.Join(t.TempDir(), "verify")
			gitRun(t, filepath.Dir(verify), "clone", "-q", origin, verify)
			got := readResult(t, verify, "F-0001")
			if !strings.Contains(got, "Edited on the other machine.") || !strings.Contains(got, "## Custo") {
				t.Errorf("the backend lacks the other edit or the stamp:\n%s", got)
			}
			if f, _ := store.LoadFeature(verify, "F-0001"); f.State != domain.StateImplemented {
				t.Errorf("state = %s, want implemented", f.State)
			}
			if stampEvents(t, repoDir) != 1 || !stampedLine.MatchString(out) {
				t.Errorf("not stamped once (events %d):\n%s", stampEvents(t, repoDir), out)
			}
		})
	}
}

// The result moves elsewhere on every try: the card concludes without the
// stamp, says so and keeps the cost on this machine.
func TestCompleteConcludesWhenTheResultKeepsMoving(t *testing.T) { // F-0805 crit. 19
	projDir, origin, repoDir, args := completeFixture(t, false)
	costSessions(t, repoDir)
	harvest(t, projDir, repoDir, "sess-1")
	second := filepath.Join(t.TempDir(), "second")
	gitRun(t, filepath.Dir(second), "clone", "-q", origin, second)
	path := filepath.Join(second, "content", "features", "F-0001", "result.md")
	editLocal(t, path, "Result original.", "Result original.\nTheir first edit.")
	gitRun(t, second, "commit", "-qam", "their edit")
	editLocal(t, path, "Their first edit.", "Their first edit.\nTheir second edit.")
	gitRun(t, second, "commit", "-qam", "their other edit")
	pushAfterTheCommit(t, repoDir, second, "HEAD~1", "HEAD")

	out, err := execCerne(t, args...)
	if err != nil {
		t.Fatalf("complete: %v\n%s", err, out)
	}
	if !strings.Contains(out, "warning: cost not stamped:") || !strings.Contains(out, "cerne cost F-0001 --stamp") {
		t.Errorf("no word on the missing stamp:\n%s", out)
	}
	if got := readResult(t, repoDir, "F-0001"); !strings.Contains(got, "Their second edit.") || strings.Contains(got, "## Custo") {
		t.Errorf("result:\n%s", got)
	}
	if f, _ := store.LoadFeature(repoDir, "F-0001"); f.State != domain.StateImplemented {
		t.Errorf("state = %s, want implemented", f.State)
	}
	if n := stampEvents(t, repoDir); n != 0 {
		t.Errorf("%d stamp events, want none", n)
	}
	if kept := costSnapshots(t, repoDir); len(kept) != 1 {
		t.Errorf("snapshots left: %v, want the one of F-0001", kept)
	}
}

// pushAfterTheCommit makes the next commits of repoDir lose the race, one for
// each ref: clone pushes it right after the commit, before repoDir's push.
func pushAfterTheCommit(t *testing.T, repoDir, clone string, refs ...string) {
	t.Helper()
	done := filepath.ToSlash(filepath.Join(t.TempDir(), "done"))
	hooks := filepath.Join(repoDir, ".git", "hooks")
	if err := os.MkdirAll(hooks, 0o755); err != nil {
		t.Fatal(err)
	}
	theirs := "git -C '" + filepath.ToSlash(clone) + "'"
	script := "#!/bin/sh\nunset GIT_DIR GIT_WORK_TREE GIT_INDEX_FILE\n"
	for i, ref := range refs {
		mark := fmt.Sprintf("'%s%d'", done, i)
		script += "[ -e " + mark + " ] || { : > " + mark + "; " + theirs + " push -q origin " + ref + ":$(" + theirs + " symbolic-ref HEAD); exit 0; }\n"
	}
	mustWrite(t, filepath.Join(hooks, "post-commit"), script)
	if err := os.Chmod(filepath.Join(hooks, "post-commit"), 0o755); err != nil {
		t.Fatal(err)
	}
}

// loseThePushAnswer makes the next push of repoDir fail to its caller: after
// really pushing (landed) or without, and with the origin gone afterwards
// (cut). The returned func brings the origin back.
func loseThePushAnswer(t *testing.T, repoDir, origin string, landed, cut bool) func() {
	t.Helper()
	q := func(p string) string { return "'" + filepath.ToSlash(p) + "'" }
	done := filepath.Join(t.TempDir(), "done")
	script := "#!/bin/sh\n[ -e " + q(done) + " ] && exit 0\n: > " + q(done) + "\n"
	if landed {
		script += "env -u GIT_DIR -u GIT_WORK_TREE git -C " + q(repoDir) + " push --no-verify -q origin HEAD\n"
	}
	if cut {
		script += "mv " + q(origin) + " " + q(origin+".off") + "\n"
	}
	hooks := filepath.Join(repoDir, ".git", "hooks")
	if err := os.MkdirAll(hooks, 0o755); err != nil {
		t.Fatal(err)
	}
	mustWrite(t, filepath.Join(hooks, "pre-push"), script+"exit 1\n")
	if err := os.Chmod(filepath.Join(hooks, "pre-push"), 0o755); err != nil {
		t.Fatal(err)
	}
	return func() {
		if cut {
			if err := os.Rename(origin+".off", origin); err != nil {
				t.Fatal(err)
			}
		}
	}
}

// A push whose answer is lost says what the backend has, or that it is not
// known; "nothing recorded" only when that is so. Either way the next pull
// leaves in .docs/ the line the backend has, and the local edit.
func TestGauntletCriticLostPushAnswer(t *testing.T) { // F-0805 crit. 18
	for _, implemented := range []bool{false, true} {
		for _, landed := range []bool{true, false} {
			for _, cut := range []bool{false, true} {
				name := fmt.Sprintf("implemented=%v landed=%v cut=%v", implemented, landed, cut)
				t.Run(name, func(t *testing.T) {
					spec := judgeSpecPT
					if implemented {
						spec = "## Problema\n\nprosa\n\n## Verificação\n\nBarra: só o crítico (sem referência)\nMétodo: m\nSaída: s\n"
					}
					projDir, origin, repoDir, res := judgeFixture(t, spec)
					if implemented {
						setState(t, repoDir, "F-0001", domain.StateImplemented)
						if out, err := execCerne(t, "pull", "--dir", projDir); err != nil {
							t.Fatalf("pull: %v\n%s", err, out)
						}
					}
					editLocal(t, res, "ok\n", "edicao local\n")
					back := loseThePushAnswer(t, repoDir, origin, landed, cut)

					out, err := execCerne(t, append(criticArgs, "--dir", projDir)...)
					back()
					if err == nil {
						t.Fatalf("critic succeeded past a lost answer:\n%s", out)
					}
					want := "nothing recorded"
					switch {
					case cut:
						want = "not known: run 'cerne pull'"
					case landed:
						want = "the pass and the line were sent"
					}
					if !strings.Contains(err.Error(), want) || want != "nothing recorded" && strings.Contains(err.Error(), "nothing recorded") {
						t.Errorf("err = %v, want one saying %q", err, want)
					}
					if out, err := execCerne(t, "pull", "--dir", projDir); err != nil {
						t.Fatalf("pull: %v\n%s", err, out)
					}
					b, err := os.ReadFile(res)
					if err != nil {
						t.Fatal(err)
					}
					if has := strings.Contains(string(b), "Achados do crítico: 1 grave"); has != landed {
						t.Errorf("after the pull the line is there = %v, the backend has it = %v\n%s", has, landed, b)
					}
					if !strings.Contains(string(b), "edicao local") {
						t.Errorf("the local edit was lost:\n%s", b)
					}
				})
			}
		}
	}
}
