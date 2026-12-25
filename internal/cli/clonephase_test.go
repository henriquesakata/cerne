package cli

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/henriquesakata/cerne/internal/gitback"
)

// stderrOf runs f and returns what it wrote to os.Stderr.
func stderrOf(t *testing.T, f func()) string {
	t.Helper()
	file, err := os.Create(filepath.Join(t.TempDir(), "stderr"))
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	old := os.Stderr
	os.Stderr = file
	defer func() { os.Stderr = old }()
	f()
	b, err := os.ReadFile(file.Name())
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// B-0163: the first clone is a phase that shows it is running (and closes), its
// first line unchanged (F-0412), and no credential of the backend is printed.
func TestRecreateCacheAnnouncesTheClonePhase(t *testing.T) {
	bare := filepath.Join(t.TempDir(), "b.git")
	if err := gitback.InitBare(bare); err != nil {
		t.Fatal(err)
	}
	cache := t.TempDir()
	var err error
	got := stderrOf(t, func() { err = recreateCache(cache, filepath.Join(cache, "repo"), cache, bare, "main") })
	if err != nil {
		t.Fatal(err)
	}
	phase := "cerne: cloning the backend from " + bare + " into the local cache"
	if !strings.HasPrefix(got, phase+"...\n") || !strings.Contains(got, phase+": done (") {
		t.Errorf("stderr = %q", got)
	}

	secret := "s3" + "cret" // split: no scanner flags the literal (N-0253)
	got = stderrOf(t, func() {
		err = recreateCache(cache, filepath.Join(cache, "repo"), cache, "https://u:"+secret+"@host.invalid/x.git", "main")
	})
	if err == nil || strings.Contains(err.Error()+got, secret) {
		t.Errorf("err = %v, stderr = %q", err, got)
	}
	if !strings.Contains(got, ": failed (") {
		t.Errorf("a failed clone must close its phase as failed: %q", got)
	}
}
