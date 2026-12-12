package project

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"testing"
)

// F-0591 crit. 5: the call log finds the project's cache as LoadConfig finds
// the project, from a subfolder too, and prints nothing, not even the stray
// [gates] key warning LoadConfig gives.
func TestCacheDirAtIsQuiet(t *testing.T) {
	var buf bytes.Buffer
	old := configWarnings
	configWarnings = &buf
	t.Cleanup(func() { configWarnings = old })
	t.Setenv("CERNE_CACHE_DIR", "/cache")
	t.Setenv("CERNE_ROOT", "")
	dir := t.TempDir()
	body := "project_id = \"demo\"\nbackend = \"b\"\n\n[gates]\ncompile_on_push = true\n"
	if err := os.WriteFile(filepath.Join(dir, ".cernerc"), []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	sub := filepath.Join(dir, "a", "b")
	if err := os.MkdirAll(sub, 0o755); err != nil {
		t.Fatal(err)
	}
	got, err := CacheDirAt(sub)
	if err != nil || got != filepath.Join("/cache", "demo") || buf.Len() != 0 {
		t.Fatalf("CacheDirAt = %q, %v; warnings %q", got, err, buf.String())
	}
	if err := os.WriteFile(filepath.Join(dir, ".cernerc"), []byte("backend = \"b\"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if got, err := CacheDirAt(dir); !errors.Is(err, ErrNoProject) {
		t.Fatalf("no project_id: %q, %v, want ErrNoProject", got, err)
	}
}
