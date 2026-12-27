package gitback

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/go-git/go-git/v5/plumbing/format/index"
)

// setIndexTrailer overwrites the 20-byte checksum that ends dir's git index.
// Zeros are what git writes under index.skipHash (feature.manyFiles turns it on).
func setIndexTrailer(t *testing.T, dir string, b byte) {
	t.Helper()
	p := filepath.Join(dir, ".git", "index")
	raw, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	for i := len(raw) - 20; i < len(raw); i++ {
		raw[i] = b
	}
	if err := os.WriteFile(p, raw, 0o644); err != nil {
		t.Fatal(err)
	}
}

// B-0175: git accepts an index with no checksum, so cerne reads it too, also in
// a repository that openRepo opens through the ported storage.
func TestTrackedReadsAnIndexWithoutChecksum(t *testing.T) {
	for name, dir := range map[string]string{
		"plain":          initRepoWith(t, map[string]string{"a.txt": "x"}),
		"worktreeConfig": worktreeConfigRepo(t),
	} {
		setIndexTrailer(t, dir, 0)
		got, err := Tracked(dir, []string{"a.txt", "b.txt"})
		if err != nil || !slices.Equal(got, []string{"a.txt"}) {
			t.Errorf("%s: Tracked = %v, %v", name, got, err)
		}
	}
}

// B-0175: only the absent checksum is accepted; a wrong one is a damaged index.
func TestTrackedStillRefusesAWrongChecksum(t *testing.T) {
	dir := initRepoWith(t, map[string]string{"a.txt": "x"})
	setIndexTrailer(t, dir, 7)
	if _, err := Tracked(dir, []string{"a.txt"}); !errors.Is(err, index.ErrInvalidChecksum) {
		t.Fatalf("err = %v, want ErrInvalidChecksum", err)
	}
}

// B-0175: the docs.lock pin reads the index itself and again inside go-git's add.
func TestCommitPathWithAnIndexWithoutChecksum(t *testing.T) {
	dir := initRepoWith(t, map[string]string{"docs.lock": "v1", "other.txt": "x"})
	setIndexTrailer(t, dir, 0)
	writeFile(t, dir, "docs.lock", "v2")
	if _, err := CommitPath(dir, "docs.lock", "chore(docs): pin docs.lock", AsCerne); err != nil {
		t.Fatalf("CommitPath: %v", err)
	}
}
