package hooks

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/go-git/go-git/v5"
)

const extRel = ".github/extensions/cerne/extension.mjs"

// publishedExtension puts the extension cerne 0.23.1 wrote into a new project.
func publishedExtension(t *testing.T) (dir string, content []byte) {
	t.Helper()
	content, err := os.ReadFile("testdata/published-extension.mjs")
	if err != nil {
		t.Fatal(err)
	}
	dir = t.TempDir()
	writeExt(t, dir, content)
	return dir, content
}

func writeExt(t *testing.T, dir string, content []byte) {
	t.Helper()
	path := filepath.Join(dir, filepath.FromSlash(extRel))
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, content, 0o644); err != nil {
		t.Fatal(err)
	}
}

// extensionLine is the Copilot install's line about the extension, if any.
func extensionLine(t *testing.T, dir string) (Result, bool) {
	t.Helper()
	res, err := Install(dir, ProviderCopilot)
	if err != nil {
		t.Fatal(err)
	}
	for _, r := range res {
		if r.Asset == CopilotExtensionAsset {
			return r, true
		}
	}
	return Result{}, false
}

func requireKept(t *testing.T, dir string, want []byte, reason, command string) {
	t.Helper()
	r, ok := extensionLine(t, dir)
	if !ok || r.Status != StatusSkipped || !strings.Contains(r.Note, reason) || !strings.Contains(r.Note, command+" "+extRel) {
		t.Fatalf("result = %+v (%v), want kept: %q, %q", r, ok, reason, command)
	}
	if got, err := os.ReadFile(filepath.Join(dir, filepath.FromSlash(extRel))); err != nil || string(got) != string(want) {
		t.Fatalf("extension changed (%v)", err)
	}
}

// F-0769 crit. 9: a published copy git does not track goes, with the folder it
// leaves empty; the install writes it no more.
func TestInstallRemovesThePublishedExtension(t *testing.T) {
	dir, _ := publishedExtension(t)
	if r, ok := extensionLine(t, dir); !ok || r.Status != StatusRemoved {
		t.Fatalf("result = %+v (%v), want removed", r, ok)
	}
	if _, err := os.Stat(filepath.Join(dir, ".github", "extensions", "cerne")); !os.IsNotExist(err) {
		t.Fatalf("extension folder left behind: %v", err)
	}
	if r, ok := extensionLine(t, dir); ok {
		t.Fatalf("absent extension: %+v, want no line", r)
	}
}

// F-0769 crit. 9: any doubt keeps the file, with the reason and the command.
func TestInstallKeepsTheExtensionInDoubt(t *testing.T) {
	t.Run("tracked", func(t *testing.T) {
		dir, content := publishedExtension(t)
		repo, err := git.PlainInit(dir, false)
		if err != nil {
			t.Fatal(err)
		}
		wt, err := repo.Worktree()
		if err != nil {
			t.Fatal(err)
		}
		if _, err := wt.Add(extRel); err != nil {
			t.Fatal(err)
		}
		requireKept(t, dir, content, "tracked by git", "git rm")
	})
	t.Run("edited", func(t *testing.T) {
		dir := t.TempDir()
		writeExt(t, dir, []byte("// mine\n"))
		requireKept(t, dir, []byte("// mine\n"), "not a version cerne published", "rm")
	})
	t.Run("symlink on the path", func(t *testing.T) {
		dir, content := publishedExtension(t)
		real := filepath.Join(t.TempDir(), "elsewhere")
		if err := os.Rename(filepath.Join(dir, ".github"), real); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(real, filepath.Join(dir, ".github")); err != nil {
			t.Skip("no symlinks here")
		}
		requireKept(t, dir, content, "is a symlink", "rm")
	})
	t.Run("cannot be deleted", func(t *testing.T) {
		if runtime.GOOS == "windows" || os.Geteuid() == 0 {
			t.Skip("permission bits do not stop a delete here")
		}
		dir, content := publishedExtension(t)
		folder := filepath.Dir(filepath.Join(dir, filepath.FromSlash(extRel)))
		if err := os.Chmod(folder, 0o500); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = os.Chmod(folder, 0o755) })
		requireKept(t, dir, content, "could not delete it", "rm")
	})
	t.Run("cannot be read", func(t *testing.T) {
		if runtime.GOOS == "windows" || os.Geteuid() == 0 {
			t.Skip("permission bits do not stop a read here")
		}
		dir, content := publishedExtension(t)
		file := filepath.Join(dir, filepath.FromSlash(extRel))
		if err := os.Chmod(file, 0); err != nil {
			t.Fatal(err)
		}
		r, ok := extensionLine(t, dir)
		if !ok || r.Status != StatusSkipped || !strings.Contains(r.Note, "cannot read it") || !strings.Contains(r.Note, "rm "+extRel) {
			t.Errorf("result = %+v (%v), want kept: cannot read it", r, ok)
		}
		if err := os.Chmod(file, 0o644); err != nil {
			t.Fatal(err)
		}
		if got, err := os.ReadFile(file); err != nil || string(got) != string(content) {
			t.Fatalf("extension changed (%v)", err)
		}
	})
	t.Run("git cannot answer", func(t *testing.T) {
		dir, content := publishedExtension(t)
		if err := os.Mkdir(filepath.Join(dir, ".git"), 0o755); err != nil {
			t.Fatal(err)
		}
		requireKept(t, dir, content, "cannot tell whether git tracks it", "rm")
	})
}
