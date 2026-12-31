package gitback

import (
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"testing"
	"time"
)

var pushPaths = map[string]func(*testing.T){
	"git binary": requireGitBin,
	"go-git":     withoutGitBin,
}

// holdFirstPush makes origin's pre-receive hook hold the first push it sees
// until release is called; later pushes go straight through. started returns
// once the held push is inside the hook, so nothing depends on timing.
func holdFirstPush(t *testing.T, origin string) (started, release func()) {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("no /bin/sh for the hook")
	}
	dir := t.TempDir()
	held, free := filepath.Join(dir, "held"), filepath.Join(dir, "free")
	// The count only bounds a hook orphaned by a failed test.
	writeHook(t, origin, "#!/bin/sh\ncat >/dev/null\nif mkdir '"+held+"' 2>/dev/null; then\n"+
		"  n=0; while [ ! -e '"+free+"' ] && [ $n -lt 600 ]; do sleep 0.1; n=$((n+1)); done\nfi\n")
	release = func() { _ = os.WriteFile(free, nil, 0o644) }
	t.Cleanup(release)
	started = func() {
		for i := 0; i < 6000; i++ {
			if _, err := os.Stat(held); err == nil {
				return
			}
			time.Sleep(10 * time.Millisecond)
		}
		t.Fatal("the first push never reached the hook")
	}
	return started, release
}

func writeHook(t *testing.T, origin, script string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Join(origin, "hooks"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(origin, "hooks", "pre-receive"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
}

// B-0193: a push that passed the server's stale-base check and lost the ref
// swap to another one is the same race as a non-fast-forward.
func TestPushLostInsideServerIsNonFastForward(t *testing.T) {
	for name, setPath := range pushPaths {
		t.Run(name, func(t *testing.T) {
			setPath(t)
			origin, first, _ := fixture(t)
			second := filepath.Join(t.TempDir(), "second")
			if err := Clone(origin, second); err != nil {
				t.Fatalf("Clone: %v", err)
			}
			writeFile(t, first, "first.txt", "1")
			if _, err := CommitAll(first, "first"); err != nil {
				t.Fatalf("CommitAll: %v", err)
			}
			started, release := holdFirstPush(t, origin)
			done := make(chan error, 1)
			go func() { done <- Push(first) }()
			started()
			writeFile(t, second, "second.txt", "2")
			if _, err := CommitAndPush(second, "second"); err != nil {
				t.Fatalf("second push: %v", err)
			}
			release()
			if err := <-done; !IsNonFastForward(err) {
				t.Fatalf("held push err = %v, want classified as a lost race", err)
			}
		})
	}
}

// A lock left behind on the server fails with the same "failed to update ref"
// but never clears by itself; a hook's refusal is a rule, whatever it prints.
// Neither is retried.
func TestPushPermanentRefusalIsNotNonFastForward(t *testing.T) {
	forged := "#!/bin/sh\ncat >/dev/null\ncat >&2 <<'EOF'\n" +
		"error: cannot lock ref 'refs/heads/main': is at 1111111 but expected 2222222\n" +
		"non-fast-forward, fetch first, failed to update ref, incorrect old value provided\n" +
		"! refs/heads/main:refs/heads/main [remote rejected] (failed to update ref)\n" +
		"command error on refs/heads/main: failed to update ref\nEOF\nexit 1\n"
	cases := map[string]func(t *testing.T, origin string){
		"leftover lock": func(t *testing.T, origin string) {
			writeFile(t, origin, "refs/heads/main.lock", "")
		},
		"hook refusal": func(t *testing.T, origin string) { writeHook(t, origin, forged) },
	}
	for path, setPath := range pushPaths {
		for name, breakOrigin := range cases {
			t.Run(path+"/"+name, func(t *testing.T) {
				setPath(t)
				origin, clone, _ := fixture(t)
				writeFile(t, clone, "next.txt", "n")
				if _, err := CommitAll(clone, "next"); err != nil {
					t.Fatalf("CommitAll: %v", err)
				}
				breakOrigin(t, origin)
				err := Push(clone)
				if err == nil || IsNonFastForward(err) {
					t.Fatalf("Push err = %v, want a failure that is not retried", err)
				}
			})
		}
	}
}

// The wording of git >= 2.51 servers (refs.c ref_transaction_error_msg), which
// 2.51 to 2.53 send with no "is at … but expected …" line, and the older one.
func TestIsNonFastForwardServerWordings(t *testing.T) {
	lock := "remote: error: cannot lock ref 'refs/heads/main': is at 1dd0d289 but expected c80ed48b"
	exec := func(stderr, reason string) string {
		return gitPushErr("refs/heads/main:refs/heads/main", stderr,
			"!\trefs/heads/main:refs/heads/main\t[remote rejected] ("+reason+")\nDone").Error()
	}
	cases := map[string]struct {
		msg  string
		want bool
	}{
		"git binary, lock race":       {exec(lock, "failed to update ref"), true},
		"git binary, new wording":     {exec("To o", "incorrect old value provided"), true},
		"go-git, lock race":           {"command error on refs/heads/main: failed to update ref\n" + lock, true},
		"go-git, new wording":         {"command error on refs/heads/main: incorrect old value provided", true},
		"lock of another ref":         {"command error on refs/heads/pin: failed to update ref\n" + lock, false},
		"lock race with another rule": {exec(lock, "pre-receive hook declined"), false},
		"no server detail":            {exec("To o", "failed to update ref"), false},
	}
	for name, c := range cases {
		if got := IsNonFastForward(errors.New(c.msg)); got != c.want {
			t.Errorf("%s: IsNonFastForward = %v, want %v\n%s", name, got, c.want, c.msg)
		}
	}
}
