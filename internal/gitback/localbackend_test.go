package gitback

import (
	"os"
	"path/filepath"
	"testing"

	git "github.com/go-git/go-git/v5"
	"github.com/go-git/go-git/v5/config"
)

func TestLocalBackendPathForms(t *testing.T) {
	home, _ := os.UserHomeDir()
	base := t.TempDir()
	cases := []struct {
		in, want string
		ok       bool
	}{
		{"/abs/b.git", "/abs/b.git", true},
		{"rel/b.git", filepath.Join(base, "rel/b.git"), true},
		{"~/b.git", filepath.Join(home, "b.git"), true},
		{"file:///abs/b.git", "/abs/b.git", true},
		{"ssh://git@host/x.git", "", false},
		{"https://host/x.git", "", false},
		{"git@host:x.git", "", false},
		{"", "", false},
	}
	for _, c := range cases {
		got, ok := LocalBackendPath(c.in, base)
		if ok != c.ok || got != c.want {
			t.Errorf("LocalBackendPath(%q) = %q,%v want %q,%v", c.in, got, ok, c.want, c.ok)
		}
	}
}

func TestHasRemote(t *testing.T) {
	bare := filepath.Join(t.TempDir(), "b.git")
	if err := InitBare(bare); err != nil {
		t.Fatal(err)
	}
	if has, err := HasRemote(bare); err != nil || has {
		t.Fatalf("HasRemote(no remote) = %v, %v", has, err)
	}
	repo, err := openRepo(bare)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := repo.CreateRemote(&config.RemoteConfig{Name: "origin", URLs: []string{"ssh://host.invalid/x.git"}}); err != nil {
		t.Fatal(err)
	}
	if has, err := HasRemote(bare); err != nil || !has {
		t.Fatalf("HasRemote(with remote) = %v, %v", has, err)
	}
	if _, err := HasRemote(filepath.Join(t.TempDir(), "missing")); err == nil {
		t.Fatal("HasRemote on a missing path must error")
	}
}

// backendWithBranchesAndTag builds a bare backend with main, a second branch
// and a tag, through a clone.
func backendWithBranchesAndTag(t *testing.T) (bare string) {
	t.Helper()
	bare, clone, _ := fixture(t)
	repo, err := openRepo(clone)
	if err != nil {
		t.Fatal(err)
	}
	head, _ := repo.Head()
	if _, err := repo.CreateTag("v1", head.Hash(), nil); err != nil {
		t.Fatal(err)
	}
	if err := repo.Push(&git.PushOptions{RemoteName: "origin", RefSpecs: []config.RefSpec{"refs/tags/*:refs/tags/*", "refs/heads/main:refs/heads/side"}}); err != nil {
		t.Fatal(err)
	}
	return bare
}

func TestPushAllToCarriesBranchesAndTags(t *testing.T) {
	src := backendWithBranchesAndTag(t)
	dst := filepath.Join(t.TempDir(), "dst.git")
	if err := InitBare(dst); err != nil {
		t.Fatal(err)
	}
	url := "file://" + dst
	refs, err := RemoteRefs(url)
	if err != nil || len(refs) != 0 {
		t.Fatalf("RemoteRefs(empty) = %v, %v", refs, err)
	}
	if err := PushAllTo(src, url); err != nil {
		t.Fatalf("PushAllTo: %v", err)
	}
	want, _ := RemoteRefs("file://" + src)
	got, err := RemoteRefs(url)
	if err != nil {
		t.Fatal(err)
	}
	for _, ref := range []string{"refs/heads/main", "refs/heads/side", "refs/tags/v1"} {
		if got[ref] == "" || got[ref] != want[ref] {
			t.Errorf("%s: dst %q, src %q", ref, got[ref], want[ref])
		}
	}
	// pushing again is a no-op, not an error
	if err := PushAllTo(src, url); err != nil {
		t.Fatalf("second PushAllTo: %v", err)
	}
}

func TestPushAllToRefusesAnotherHistory(t *testing.T) {
	src := backendWithBranchesAndTag(t)
	other := filepath.Join(t.TempDir(), "other.git") // an unrelated history on main
	if err := InitBare(other); err != nil {
		t.Fatal(err)
	}
	oc := filepath.Join(t.TempDir(), "oc")
	if err := Clone(other, oc); err != nil {
		t.Fatal(err)
	}
	writeFile(t, oc, "README.md", "readme")
	if _, err := CommitAndPush(oc, "readme"); err != nil {
		t.Fatal(err)
	}
	before, _ := RemoteRefs("file://" + other)
	if err := PushAllTo(src, "file://"+other); err == nil {
		t.Fatal("PushAllTo over another history must fail")
	}
	after, _ := RemoteRefs("file://" + other)
	if after["refs/heads/main"] != before["refs/heads/main"] {
		t.Fatalf("destination main moved: %s -> %s", before["refs/heads/main"], after["refs/heads/main"])
	}
}

func TestSetOriginURL(t *testing.T) {
	_, clone, _ := fixture(t)
	if err := SetOriginURL(clone, "file:///elsewhere.git"); err != nil {
		t.Fatal(err)
	}
	got, err := OriginURL(clone)
	if err != nil || got != "file:///elsewhere.git" {
		t.Fatalf("OriginURL = %q, %v", got, err)
	}
}

func TestLocalRefsAndSameBackend(t *testing.T) {
	src := backendWithBranchesAndTag(t)
	refs, err := LocalRefs(src)
	if err != nil {
		t.Fatal(err)
	}
	want, _ := RemoteRefs("file://" + src)
	for _, ref := range []string{"refs/heads/main", "refs/heads/side", "refs/tags/v1"} {
		if refs[ref] == "" || refs[ref] != want[ref] {
			t.Errorf("%s: local %q, ls-remote %q", ref, refs[ref], want[ref])
		}
	}
	if !SameBackend(src, "file://"+src) || SameBackend(src, src+"x") {
		t.Error("SameBackend must fold file:// and tell two folders apart")
	}
}
