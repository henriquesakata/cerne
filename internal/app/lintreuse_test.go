package app

import (
	"bytes"
	"os"
	"path/filepath"
	"reflect"
	"sync"
	"testing"
	"time"

	"github.com/henriquesakata/cerne/internal/domain"
	"github.com/henriquesakata/cerne/internal/gitback"
	"github.com/henriquesakata/cerne/internal/lint"
	"github.com/henriquesakata/cerne/internal/project"
	"github.com/henriquesakata/cerne/internal/store"
)

// lintReuseFixture is a backend with delivered cards that lack evidence, the
// project cache of its project id and the cfg that reads it.
func lintReuseFixture(t *testing.T) (repoDir, projDir, file string, cfg project.Config) {
	t.Helper()
	cache := t.TempDir()
	t.Setenv("CERNE_CACHE_DIR", cache)
	cfg = project.Config{ProjectID: "p", Backend: "backend-a"}
	if err := os.MkdirAll(filepath.Join(cache, "p"), 0o755); err != nil {
		t.Fatal(err)
	}
	repoDir, projDir = t.TempDir(), t.TempDir()
	now := time.Now().UTC()
	for _, id := range []string{"F-0001", "F-0002", "F-0003"} {
		if err := store.SaveFeature(repoDir, store.Feature{ID: id, Title: id, State: domain.StateImplemented, CreatedAt: now, UpdatedAt: now}); err != nil {
			t.Fatal(err)
		}
		if err := store.AppendEvent(repoDir, domain.Event{EntityID: id, Type: "feature.completed", At: now}); err != nil {
			t.Fatal(err)
		}
		dir := filepath.Join(repoDir, "content", "features", id)
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
		for doc, body := range map[string]string{"spec.md": "## Objetivo e critérios de aceitação\n\n1. narwhal " + id + ".\n", "result.md": "narwhal " + id + "\n"} {
			if err := os.WriteFile(filepath.Join(dir, doc), []byte(body), 0o644); err != nil {
				t.Fatal(err)
			}
		}
	}
	return repoDir, projDir, filepath.Join(cache, "p", "lint-reuse.json"), cfg
}

// reusingLint is one command: open, one pass, save.
func reusingLint(t *testing.T, repoDir, projDir string, cfg project.Config) ([]lint.Finding, int, int) {
	t.Helper()
	r := OpenLintReuse(cfg)
	pass := r.Pass()
	findings, err := ProjectLint(repoDir, projDir, cfg, pass)
	if err != nil {
		t.Error(err)
	}
	SaveLintReuse(cfg, r)
	checked, reused := pass.Counts()
	return findings, checked, reused
}

// F-0777 crit. 8: the file lives in the machine cache, outside the backend,
// and holds no document text.
func TestLintReuseFileInTheMachineCache(t *testing.T) {
	repoDir, projDir, file, cfg := lintReuseFixture(t)
	reusingLint(t, repoDir, projDir, cfg)
	data, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(data, []byte("narwhal")) {
		t.Fatalf("document text in the file:\n%s", data)
	}
	if _, checked, reused := reusingLint(t, repoDir, projDir, cfg); checked != 0 || reused == 0 {
		t.Fatalf("second call: checked %d, reused %d", checked, reused)
	}
}

// F-0777 crit. 3, 7: another cerne build, another backend or an unreadable file
// are ignored, without error.
func TestLintReuseIgnoredFile(t *testing.T) {
	repoDir, projDir, file, cfg := lintReuseFixture(t)
	want, cold, _ := reusingLint(t, repoDir, projDir, cfg)
	build := lintBuild
	t.Cleanup(func() { lintBuild = build })
	other := cfg
	other.Backend = "backend-b"
	truncate := func() {
		data, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(file, data[:len(data)/2], 0o644); err != nil {
			t.Fatal(err)
		}
	}
	for _, c := range []struct {
		name   string
		cfg    project.Config
		before func()
	}{
		{"new cerne build", cfg, func() { lintBuild = func() string { return "next" } }},
		{"other backend", other, func() {}},
		{"truncated file", cfg, truncate},
		{"unreadable file", cfg, func() {
			if err := os.WriteFile(file, []byte("not json"), 0o644); err != nil {
				t.Fatal(err)
			}
		}},
	} {
		lintBuild = build
		reusingLint(t, repoDir, projDir, cfg) // a good file of this build and backend
		c.before()
		got, checked, reused := reusingLint(t, repoDir, projDir, c.cfg)
		if !reflect.DeepEqual(got, want) || checked != cold || reused != 0 {
			t.Errorf("%s: checked %d (cold %d), reused %d, findings %v", c.name, checked, cold, reused, got)
		}
	}
}

// F-0777 crit. 6: calls running at once each return what one alone returns,
// and the file is left whole.
func TestLintReuseConcurrentCalls(t *testing.T) {
	repoDir, projDir, _, cfg := lintReuseFixture(t)
	want, err := ProjectLint(repoDir, projDir, cfg, nil)
	if err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	for range 8 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for range 5 {
				if got, _, _ := reusingLint(t, repoDir, projDir, cfg); !reflect.DeepEqual(got, want) {
					t.Errorf("concurrent call returned %v, want %v", got, want)
				}
			}
		}()
	}
	wg.Wait()
	if _, checked, reused := reusingLint(t, repoDir, projDir, cfg); checked != 0 || reused == 0 {
		t.Fatalf("after the concurrent calls the file must still be whole: checked %d, reused %d", checked, reused)
	}
}

// F-0777 crit. 2: the state of a clone changes with a commit, with an edit not
// committed and with a new file; a folder that is no clone has none.
func TestLintReuseBackendState(t *testing.T) {
	repoDir, _, _ := newFeatureBackend(t)
	first := BackendState(repoDir)
	if first == "" || first != BackendState(repoDir) {
		t.Fatalf("an unchanged clone keeps its state: %q", first)
	}
	seen := map[string]bool{first: true}
	for _, body := range []string{"one", "two"} {
		if err := os.WriteFile(filepath.Join(repoDir, "extra.md"), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
		state := BackendState(repoDir)
		if state == "" || seen[state] {
			t.Fatalf("an uncommitted %q must change the state", body)
		}
		seen[state] = true
	}
	if _, err := gitback.CommitAndPush(repoDir, "extra"); err != nil {
		t.Fatal(err)
	}
	if state := BackendState(repoDir); state == "" || seen[state] {
		t.Fatal("a commit must change the state")
	}
	if state := BackendState(t.TempDir()); state != "" {
		t.Fatalf("no clone, no state: %q", state)
	}
}

// F-0777 crit. 2: a file git ignores is still a file the lint reads, and a
// symlink answers with a target git does not watch.
func TestLintReuseStateSeesWhatGitHides(t *testing.T) {
	repoDir, _, _ := newFeatureBackend(t)
	write := func(rel, body string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(repoDir, rel), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write(".gitignore", "*.tmp\n")
	before := BackendState(repoDir)
	write("x.tmp", "one")
	if state := BackendState(repoDir); state == "" || state == before {
		t.Fatalf("an ignored file must change the state: %q", state)
	}
	if err := os.Symlink(t.TempDir(), filepath.Join(repoDir, "elsewhere")); err != nil {
		t.Skip("no symlinks here:", err)
	}
	if _, err := gitback.CommitAndPush(repoDir, "a link"); err != nil {
		t.Fatal(err)
	}
	if state := BackendState(repoDir); state != "" {
		t.Fatalf("a backend with a symlink has no state: %q", state)
	}
}

// F-0777 crit. 2: what a command read before the backend was named is read
// again, so no result is computed from an older list than its state.
func TestLintReuseStateForgetsWhatWasRead(t *testing.T) {
	repoDir, _, _ := newFeatureBackend(t)
	defer store.Remember()()
	count := func() int {
		t.Helper()
		notes, err := store.LoadAllNotes(repoDir)
		if err != nil {
			t.Fatal(err)
		}
		return len(notes)
	}
	before := count()
	path := filepath.Join(repoDir, "entities", "notes", "N-0009.json")
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(`{"id":"N-0009","title":"de fora","state":"active"}`), 0o644); err != nil {
		t.Fatal(err)
	}
	BackendState(repoDir)
	if got := count(); got != before+1 {
		t.Fatalf("%d notes, want %d", got, before+1)
	}
}
