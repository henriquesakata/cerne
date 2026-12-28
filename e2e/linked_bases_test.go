package e2e

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/henriquesakata/cerne/internal/gitback"
)

// F-0763 crit. 12: on a machine without the copy, 'cerne pull' of the built
// binary starts it in a child that outlives the command, and the copy counts
// once whole. In process the child never runs (go test refuses to respawn).
func TestLinkedFirstCopyByTheBuiltBinary(t *testing.T) {
	cache := t.TempDir()
	t.Setenv("CERNE_CACHE_DIR", cache)
	t.Setenv("CERNE_CONFIG_DIR", t.TempDir())
	t.Setenv("CERNE_ACTOR", "human") // link is a person's act
	bin := filepath.Join(t.TempDir(), "cerne")
	if runtime.GOOS == "windows" {
		bin += ".exe"
	}
	if out, err := exec.Command("go", "build", "-o", bin, "../cmd/cerne").CombinedOutput(); err != nil {
		t.Fatalf("go build: %v\n%s", err, out)
	}
	run := func(dir string, args ...string) string {
		t.Helper()
		cmd := exec.Command(bin, args...)
		cmd.Dir = dir
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("cerne %v: %v\n%s", args, err, out)
		}
		return string(out)
	}
	project := func(name string) (dir, origin string) {
		origin, dir = filepath.Join(t.TempDir(), "origin.git"), t.TempDir()
		if err := gitback.InitBare(origin); err != nil {
			t.Fatal(err)
		}
		run(dir, "init", "--name", name, "--backend", origin)
		return dir, origin
	}
	owner, ownerOrigin := project("plat")
	body := filepath.Join(t.TempDir(), "body.md")
	if err := os.WriteFile(body, []byte("Retry with backoff.\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	run(owner, "note", "new", "Retry", "--file", body)
	reader, _ := project("reader")
	run(reader, "backend", "link", "plat", ownerOrigin)
	if err := os.RemoveAll(filepath.Join(cache, "linked")); err != nil { // another machine
		t.Fatal(err)
	}
	if out := run(reader, "backend", "list"); !strings.Contains(out, "was not consulted") {
		t.Fatalf("list without a copy:\n%s", out)
	}
	run(reader, "pull")
	// The deadline only keeps a child that never ran from hanging the suite.
	for end := time.Now().Add(2 * time.Minute); ; time.Sleep(100 * time.Millisecond) {
		if out := run(reader, "backend", "list"); strings.Contains(out, "1 note(s)") {
			break
		} else if time.Now().After(end) {
			t.Fatalf("no copy appeared:\n%s", out)
		}
	}
	if out := run(reader, "show", "plat:N-0001"); !strings.Contains(out, "Retry with backoff.") {
		t.Errorf("show:\n%s", out)
	}
}
