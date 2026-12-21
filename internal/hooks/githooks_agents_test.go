package hooks

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

var allGitHooks = []string{"prepare-commit-msg", "commit-msg", "post-merge", "post-checkout", "post-rewrite"}

func gitRepo(t *testing.T) string {
	t.Helper()
	t.Setenv("HOME", t.TempDir()) // no global core.hooksPath of this machine
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	dir := t.TempDir()
	if out, err := exec.Command("git", "-C", dir, "init", "-q").CombinedOutput(); err != nil {
		t.Fatalf("git init: %v\n%s", err, out)
	}
	return dir
}

func countAssets(rs []Result) map[string][]Status {
	got := map[string][]Status{}
	for _, r := range rs {
		got[r.Asset] = append(got[r.Asset], r.Status)
	}
	return got
}

// B-0146: the git hooks depend on no agent: the explicit install of any
// provider writes each once, and a second install changes nothing.
func TestInstallNetworkGitHooksAnyProvider(t *testing.T) {
	sets := [][]Provider{
		{ProviderCodex}, {ProviderCursor}, {ProviderGemini}, {ProviderCopilot}, {ProviderDroid},
		{ProviderCursor, ProviderCodex}, {ProviderClaude, ProviderCodex},
	}
	for _, ps := range sets {
		dir := gitRepo(t)
		for _, want := range []Status{StatusCreated, StatusUnchanged} {
			rs, err := InstallNetwork(dir, false, ps...)
			if err != nil {
				t.Fatal(err)
			}
			got := countAssets(rs)
			for _, name := range allGitHooks {
				if len(got[name]) != 1 || got[name][0] != want {
					t.Errorf("%v: %s = %v, want one %s", ps, name, got[name], want)
				}
			}
		}
	}
}

// B-0146: a foreign hook keeps its content and core.hooksPath is respected.
func TestInstallNetworkGitHooksKeepForeign(t *testing.T) {
	dir := gitRepo(t)
	slot := filepath.Join(dir, ".git", "hooks", "prepare-commit-msg")
	const foreign = "#!/usr/bin/env sh\necho mine\n"
	if err := os.MkdirAll(filepath.Dir(slot), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(slot, []byte(foreign), 0o755); err != nil {
		t.Fatal(err)
	}
	rs, err := InstallNetwork(dir, false, ProviderCodex)
	if err != nil {
		t.Fatal(err)
	}
	if got := countAssets(rs)["prepare-commit-msg"]; len(got) != 1 || got[0] != StatusSkipped {
		t.Errorf("foreign slot = %v, want skipped", got)
	}
	if b, _ := os.ReadFile(slot); string(b) != foreign {
		t.Errorf("foreign hook rewritten:\n%s", b)
	}

	managed := gitRepo(t)
	if out, err := exec.Command("git", "-C", managed, "config", "core.hooksPath", ".husky").CombinedOutput(); err != nil {
		t.Fatalf("git config: %v\n%s", err, out)
	}
	rs, err = InstallNetwork(managed, false, ProviderCodex)
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range allGitHooks {
		if got := countAssets(rs)[name]; len(got) != 1 || got[0] != StatusSkipped {
			t.Errorf("hooksPath: %s = %v, want skipped", name, got)
		}
		if _, err := os.Stat(filepath.Join(managed, ".git", "hooks", name)); !os.IsNotExist(err) {
			t.Errorf("hooksPath: %s written", name)
		}
	}
}

// B-0146: outside a git repository an install without Claude Code says nothing
// about git hooks; and the renewal (Install: cerne update, automatic refresh)
// of another agent never adds them to a project that did not ask.
func TestGitHooksStaySilentAndUnasked(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	plain := t.TempDir()
	rs, err := InstallNetwork(plain, false, ProviderCodex)
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range allGitHooks {
		if got := countAssets(rs)[name]; got != nil {
			t.Errorf("not a repo: %s = %v, want no line", name, got)
		}
	}

	dir := gitRepo(t)
	if _, err := Install(dir, ProviderCodex, ProviderCursor); err != nil {
		t.Fatal(err)
	}
	for _, name := range allGitHooks {
		if _, err := os.Stat(filepath.Join(dir, ".git", "hooks", name)); !os.IsNotExist(err) {
			t.Errorf("renewal wrote %s", name)
		}
	}
}
