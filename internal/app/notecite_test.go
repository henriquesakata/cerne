package app

import (
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"testing"
	"time"

	"github.com/henriquesakata/cerne/internal/domain"
	"github.com/henriquesakata/cerne/internal/store"
)

func citeFile(t *testing.T, dir, rel, body string) {
	t.Helper()
	p := filepath.Join(dir, filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
}

func citeGit(t *testing.T, dir string, args ...string) {
	t.Helper()
	if out, err := exec.Command("git", append([]string{"-C", dir}, args...)...).CombinedOutput(); err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, out)
	}
}

// F-0725 crit. 1: the versioned files that cite a note, with path and line, and
// only by that very id.
func TestWhoCitesCode(t *testing.T) {
	proj := t.TempDir()
	citeGit(t, proj, "init", "-q")
	citeFile(t, proj, "a.go", "package a\n// see N-0001 and N-0002\n// N-00012 and RN-0001\n")
	citeFile(t, proj, "d/b.md", "N-0002\n")
	citeFile(t, proj, ".docs/x.md", "N-0001\n")
	citeGit(t, proj, "add", "-A")
	citeFile(t, proj, "untracked.go", "// N-0001\n")
	got := WhoCites(filepath.Join(t.TempDir(), "repo"), proj, []string{"n-0001", "N-0002"})
	want := []NoteCite{{"a.go:2", []string{"N-0001", "N-0002"}}, {"d/b.md:1", []string{"N-0002"}}}
	if got.CodeUnread || !reflect.DeepEqual(got.Code, want) {
		t.Fatalf("code = %v unread=%v, want %v", got.Code, got.CodeUnread, want)
	}
}

// F-0725 crit. 2: the live documents that cite a note; a concluded card is
// history and a note that leaves too does not count.
func TestWhoCitesDocs(t *testing.T) {
	repo := filepath.Join(t.TempDir(), "repo")
	for id, body := range map[string]string{"N-0001": "One.\n", "N-0002": "See N-0001.\n", "N-0003": "See N-0001 and N-0002.\n"} {
		if err := store.SaveNote(repo, store.Note{ID: id, Title: "Note " + id, State: domain.NoteActive}); err != nil {
			t.Fatal(err)
		}
		citeFile(t, repo, "content/notes/"+id+".md", body)
	}
	for id, st := range map[string]domain.FeatureState{"F-0001": domain.StateInDevelopment, "F-0002": domain.StateDone} {
		if err := store.SaveFeature(repo, store.Feature{ID: id, Title: "Card", State: st}); err != nil {
			t.Fatal(err)
		}
		citeFile(t, repo, "content/features/"+id+"/spec.md", "N-0002 says so.\n")
	}
	citeGit(t, repo, "init", "-q") // the index follows the clone's HEAD
	citeGit(t, repo, "add", "-A")
	citeGit(t, repo, "-c", "user.name=t", "-c", "user.email=t@t", "commit", "-qm", "docs")
	got := WhoCites(repo, t.TempDir(), []string{"N-0001", "N-0002"})
	want := []NoteCite{{"F-0001", []string{"N-0002"}}, {"N-0003", []string{"N-0001", "N-0002"}}}
	if got.DocsUnread || !reflect.DeepEqual(got.Docs, want) {
		t.Fatalf("docs = %v unread=%v, want %v", got.Docs, got.DocsUnread, want)
	}
}

// F-0725 crit. 6: a git that fails, one that is out of time and a folder that
// is no repository are unread, never "nothing cites".
func TestWhoCitesUnread(t *testing.T) {
	repo := filepath.Join(t.TempDir(), "repo")
	if got := WhoCites(repo, t.TempDir(), []string{"N-0001"}); !got.CodeUnread {
		t.Fatalf("no repository read as %+v", got)
	}
	proj := t.TempDir()
	citeGit(t, proj, "init", "-q")
	if _, err := noteCiteLines(proj, []string{"N-0001"}, time.Nanosecond); err == nil {
		t.Fatal("a git out of time read as nothing found")
	}
	bin := t.TempDir()
	citeFile(t, bin, "git", "#!/bin/sh\nexit 128\n")
	if err := os.Chmod(filepath.Join(bin, "git"), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin)
	if got := WhoCites(repo, proj, []string{"N-0001"}); !got.CodeUnread {
		t.Fatalf("a failing git read as %+v", got)
	}
}
