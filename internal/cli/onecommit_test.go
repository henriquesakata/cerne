package cli

import (
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/henriquesakata/cerne/internal/domain"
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
