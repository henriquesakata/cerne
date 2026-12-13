package gauntlet

import (
	"errors"
	"maps"
	"path/filepath"
	"slices"
	"testing"
)

// branchesFixture is a clone whose origin/main is the base, with one branch
// per entry of branches off it: each commits its files with its message.
// A branch named with "origin:" is pushed and its local copy deleted.
func branchesFixture(t *testing.T, branches []fixtureBranch) string {
	t.Helper()
	root := t.TempDir()
	origin := filepath.Join(root, "origin.git")
	git(t, root, "init", "-q", "--bare", "-b", "main", origin)
	dir := filepath.Join(root, "w")
	git(t, root, "clone", "-q", origin, dir)
	git(t, dir, "checkout", "-q", "-b", "main")
	write(t, dir, "base.txt", "base\n")
	git(t, dir, "add", ".")
	git(t, dir, "commit", "-q", "-m", "base")
	git(t, dir, "push", "-q", "origin", "main")
	for _, b := range branches {
		git(t, dir, "checkout", "-q", "-b", b.name, "main")
		for _, f := range b.files {
			write(t, dir, f, b.name+"\n")
		}
		git(t, dir, "add", ".")
		git(t, dir, "commit", "-q", "-m", b.msg)
		if b.remote {
			git(t, dir, "push", "-q", "origin", b.name)
			git(t, dir, "checkout", "-q", "main")
			git(t, dir, "branch", "-q", "-D", b.name)
		}
		if b.merged {
			git(t, dir, "checkout", "-q", "main")
			git(t, dir, "merge", "-q", "--ff-only", b.name)
			git(t, dir, "push", "-q", "origin", "main")
		}
	}
	git(t, dir, "checkout", "-q", "main")
	return dir
}

type fixtureBranch struct {
	name, msg      string
	files          []string
	remote, merged bool
}

// F-0600 crit. 2: a branch is a feature's by its name (with or without the
// dash) or by a commit of it outside the base (ownCommit); a feature with
// several branches sums their files; a commit whose subject names another card
// is not the one its body mentions; a branch already in the base is none.
func TestFeatureBranchFiles(t *testing.T) {
	dir := branchesFixture(t, []fixtureBranch{
		{name: "claude/f0101-investments", msg: "feat: screen", files: []string{"a.tsx"}},
		{name: "tl-f0101", msg: "fix: more", files: []string{"d.ts"}},
		{name: "worktree-agent-abc", msg: "feat: actions\n\nCerne: F-0102", files: []string{"b.ts"}},
		{name: "other-work", msg: "feat(F-0200): y\n\nalso touches F-0103", files: []string{"c.ts"}},
		{name: "F-0105-remote", msg: "feat: remote only", files: []string{"e.ts"}, remote: true},
		{name: "f-0104-old", msg: "feat: merged", files: []string{"old.ts"}, merged: true},
	})
	files, base, err := FeatureBranchFiles(dir, "main", []string{"F-0101", "F-0102", "F-0103", "F-0104", "F-0105"})
	if err != nil {
		t.Fatal(err)
	}
	if base != "origin/main" {
		t.Errorf("base = %q, want origin/main", base)
	}
	want := map[string][]string{
		"F-0101": {"a.tsx", "d.ts"},
		"F-0102": {"b.ts"},
		"F-0105": {"e.ts"},
	}
	if !maps.EqualFunc(files, want, slices.Equal) {
		t.Errorf("files = %v, want %v", files, want)
	}
}

// F-0600 crit. 3: the default excludes of gauntlet artifact stay out; a
// branch that changes only them still is the feature's, with no file.
func TestFeatureBranchFilesExcludes(t *testing.T) {
	dir := branchesFixture(t, []fixtureBranch{
		{name: "feat/F-0106-x", msg: "feat: x", files: []string{"src.go", "docs.lock", "ui/dist/a.js"}},
		{name: "feat/F-0107-pin", msg: "chore: pin", files: []string{"docs.lock"}},
	})
	files, _, err := FeatureBranchFiles(dir, "main", []string{"F-0106", "F-0107"})
	if err != nil {
		t.Fatal(err)
	}
	want := map[string][]string{"F-0106": {"src.go"}, "F-0107": {}}
	if !maps.EqualFunc(files, want, slices.Equal) {
		t.Errorf("files = %v, want %v", files, want)
	}
}

// F-0600 crit. 6: no git or no base is an error and an empty map.
func TestFeatureBranchFilesNoBase(t *testing.T) {
	noGit := t.TempDir()
	noBase := t.TempDir()
	git(t, noBase, "init", "-q", "-b", "trunk")
	write(t, noBase, "a.txt", "a\n")
	git(t, noBase, "add", ".")
	git(t, noBase, "commit", "-q", "-m", "feat: a (F-0101)")
	for _, tc := range []struct {
		dir  string
		want error
	}{{noGit, ErrNotGitRepo}, {noBase, ErrNoBase}} {
		files, _, err := FeatureBranchFiles(tc.dir, "", []string{"F-0101"})
		if !errors.Is(err, tc.want) || len(files) != 0 {
			t.Errorf("files, err = %v, %v; want empty, %v", files, err, tc.want)
		}
	}
}
