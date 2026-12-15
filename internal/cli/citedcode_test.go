package cli

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// F-0619 crit. 2, 6: a note citing a file whose last git change is newer than
// the note shows the advisory in the default 'cerne lint' and the exit stays 0.
func TestLintWarnsCitedCodeChanged(t *testing.T) {
	projDir, _, _ := setupProject(t)
	// Dated far ahead so no real clock decides: the change is after the note.
	t.Setenv("GIT_AUTHOR_DATE", "2099-01-01T00:00:00Z")
	t.Setenv("GIT_COMMITTER_DATE", "2099-01-01T00:00:00Z")
	if err := os.MkdirAll(filepath.Join(projDir, "internal", "x"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(projDir, "internal", "x", "y.go"), []byte("package x\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	gitRun(t, projDir, "init", "-q")
	gitRun(t, projDir, "add", ".")
	gitRun(t, projDir, "commit", "-q", "-m", "code")

	body := filepath.Join(t.TempDir(), "note.md")
	if err := os.WriteFile(body, []byte("The loader in `internal/x/y.go:3` is lazy.\nAnother project: `other/repo/z.go`.\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if out, err := execCerne(t, "note", "new", "Loader is lazy", "--file", body, "--facet", "code", "--dir", projDir); err != nil {
		t.Fatalf("note new: %v\n%s", err, out)
	}

	out, err := execCerne(t, "lint", "--dir", projDir)
	if err != nil {
		t.Fatalf("an advisory must not fail the lint: %v\n%s", err, out)
	}
	if !strings.Contains(out, "CITED-CODE-CHANGED") || !strings.Contains(out, "internal/x/y.go") {
		t.Fatalf("lint lacks the cited-code warning:\n%s", out)
	}
	if strings.Contains(out, "other/repo/z.go") {
		t.Fatalf("a path with no history here must be ignored:\n%s", out)
	}
}
