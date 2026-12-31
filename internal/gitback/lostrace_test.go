package gitback

import (
	"os"
	"path/filepath"
	"testing"
)

var pushPaths = map[string]func(*testing.T){
	"git binary": requireGitBin,
	"go-git":     withoutGitBin,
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

// B-0193 guard: a lock left behind on the server fails with the same "failed to update ref"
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
