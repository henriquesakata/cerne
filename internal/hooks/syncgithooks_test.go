package hooks

import (
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
)

// syncSlots are the git hook slots that sync the optional skills (F-0545).
var syncSlots = []string{"post-merge", "post-checkout", "post-rewrite"}

// resultFor finds the result of one asset.
func resultFor(rs []Result, asset string) (Result, bool) {
	for _, r := range rs {
		if r.Asset == asset {
			return r, true
		}
	}
	return Result{}, false
}

// plainRepo is a directory with an empty .git/hooks, enough for Install.
func plainRepo(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, ".git", "hooks"), 0o755); err != nil {
		t.Fatal(err)
	}
	return dir
}

// TestSyncGitHooksFreeSlots: cerne hook install writes the three hooks into
// free slots, each calling the command that syncs only the optional skills,
// and a second install leaves them as they are.
func TestSyncGitHooksFreeSlots(t *testing.T) { // F-0545 crit. 1, F-0545 crit. 7
	dir := plainRepo(t)
	results, err := Install(dir)
	if err != nil {
		t.Fatal(err)
	}
	for _, slot := range syncSlots {
		p := filepath.Join(dir, ".git", "hooks", slot)
		b, err := os.ReadFile(p)
		if err != nil {
			t.Fatalf("%s not written: %v", slot, err)
		}
		if !strings.Contains(string(b), syncMarker) || !strings.Contains(string(b), "cerne skill sync-optional") {
			t.Fatalf("%s lacks the marker or the sync command:\n%s", slot, b)
		}
		if strings.Contains(string(b), "cerne skill install") || strings.Contains(string(b), "cerne update") {
			t.Fatalf("%s calls a command that rewrites the canonical skills:\n%s", slot, b)
		}
		if runtime.GOOS != "windows" {
			if info, _ := os.Stat(p); info.Mode()&0o111 == 0 {
				t.Fatalf("%s not executable: %v", slot, info.Mode())
			}
		}
		if r, ok := resultFor(results, slot); !ok || r.Status != StatusCreated {
			t.Fatalf("%s result = %+v, want created", slot, r)
		}
	}
	results, err = Install(dir)
	if err != nil {
		t.Fatal(err)
	}
	for _, slot := range syncSlots {
		if r, _ := resultFor(results, slot); r.Status != StatusUnchanged {
			t.Fatalf("second install %s = %+v, want unchanged", slot, r)
		}
	}
}

// TestSyncGitHooksAppendToForeignHook: a hook already in the slot keeps its
// content on top and gains the sync block below the marker, once.
func TestSyncGitHooksAppendToForeignHook(t *testing.T) { // F-0545 crit. 1
	dir := plainRepo(t)
	foreign := "#!/bin/sh\necho lefthook"
	p := filepath.Join(dir, ".git", "hooks", "post-merge")
	if err := os.WriteFile(p, []byte(foreign), 0o755); err != nil {
		t.Fatal(err)
	}
	results, err := Install(dir)
	if err != nil {
		t.Fatal(err)
	}
	b, _ := os.ReadFile(p)
	if !strings.HasPrefix(string(b), foreign+"\n") {
		t.Fatalf("foreign hook not kept on top:\n%s", b)
	}
	if !strings.Contains(string(b), syncMarker+"\n") || !strings.Contains(string(b), "cerne skill sync-optional") {
		t.Fatalf("sync block not appended:\n%s", b)
	}
	if r, _ := resultFor(results, "post-merge"); r.Status != StatusUpdated {
		t.Fatalf("result = %+v, want updated", r)
	}
	results, err = Install(dir)
	if err != nil {
		t.Fatal(err)
	}
	b2, _ := os.ReadFile(p)
	if strings.Count(string(b2), syncMarker) != 1 {
		t.Fatalf("block appended twice:\n%s", b2)
	}
	if r, _ := resultFor(results, "post-merge"); r.Status != StatusUnchanged {
		t.Fatalf("second install = %+v, want unchanged", r)
	}
}

// TestSyncGitHooksSkipUnderHooksPath: with a hook manager owning the hooks,
// install writes nothing and gives the line to paste into the manager.
func TestSyncGitHooksSkipUnderHooksPath(t *testing.T) { // F-0545 crit. 4
	dir := plainRepo(t)
	if err := os.WriteFile(filepath.Join(dir, ".git", "config"), []byte("[core]\n\thooksPath = .husky\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	results, err := Install(dir)
	if err != nil {
		t.Fatal(err)
	}
	for _, slot := range syncSlots {
		r, ok := resultFor(results, slot)
		if !ok || r.Status != StatusSkipped || !strings.Contains(r.Note, "add to your hook manager: cerne skill sync-optional") {
			t.Fatalf("%s result = %+v, want skipped with the line to paste", slot, r)
		}
		if _, err := os.Stat(filepath.Join(dir, ".git", "hooks", slot)); !os.IsNotExist(err) {
			t.Fatalf("%s written under a custom core.hooksPath (stat %v)", slot, err)
		}
	}
}

// gitHookAsset reports whether asset is a .git/hooks slot: skipped outside a
// real git repo, each with its own test (F-0173, F-0225, F-0545).
func gitHookAsset(asset string) bool {
	return asset == trailerHookName || asset == guardHookName || slices.Contains(syncHookNames, asset)
}
