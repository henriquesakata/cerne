package app

import (
	"context"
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

// citeBackend is a committed backend clone with these notes and documents.
func citeBackend(t *testing.T, notes map[string]domain.NoteState, docs map[string]string) string {
	t.Helper()
	repo := filepath.Join(t.TempDir(), "repo")
	for id, st := range notes {
		if err := store.SaveNote(repo, store.Note{ID: id, Title: "Note " + id, State: st}); err != nil {
			t.Fatal(err)
		}
	}
	for rel, body := range docs {
		citeFile(t, repo, rel, body)
	}
	citeGit(t, repo, "init", "-q") // the index follows the clone's HEAD
	citeGit(t, repo, "add", "-A")
	citeGit(t, repo, "-c", "user.name=t", "-c", "user.email=t@t", "commit", "-qm", "docs")
	return repo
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
	ctx, cancel := context.WithTimeout(context.Background(), time.Nanosecond)
	defer cancel()
	if _, err := noteCiteLines(ctx, proj, []string{"N-0001"}); err == nil {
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

// F-0725 crit. 1, 2: a citation in lower case is one, and is reported by the
// canonical id, in the code and in the documents.
func TestWhoCitesIgnoresCase(t *testing.T) {
	proj := t.TempDir()
	citeGit(t, proj, "init", "-q")
	citeFile(t, proj, "a.go", "// n-0001 rule\n// rn-0001 and Rn-0001\n")
	citeGit(t, proj, "add", "-A")
	repo := citeBackend(t, map[string]domain.NoteState{"N-0001": domain.NoteActive, "N-0002": domain.NoteActive},
		map[string]string{"content/notes/N-0002.md": "See [[n-0001]].\n"})
	got := WhoCites(repo, proj, []string{"N-0001"})
	if want := []NoteCite{{"a.go:1", []string{"N-0001"}}}; !reflect.DeepEqual(got.Code, want) {
		t.Fatalf("code = %v, want %v", got.Code, want)
	}
	if want := []NoteCite{{"N-0002", []string{"N-0001"}}}; !reflect.DeepEqual(got.Docs, want) {
		t.Fatalf("docs = %v, want %v", got.Docs, want)
	}
}

// F-0725 crit. 2: a live note's gist reaches agents, and an errata is where a
// concluded entity is still corrected: both cite.
func TestWhoCitesReadsGistsAndErrata(t *testing.T) {
	repo := citeBackend(t, map[string]domain.NoteState{"N-0001": domain.NoteActive}, map[string]string{
		"content/errata/F-0009.md": "Follow N-0001.\n",
		"content/errata/N-0001.md": "N-0001 was wrong.\n",
	})
	for id, st := range map[string]domain.NoteState{"N-0002": domain.NoteActive, "N-0003": domain.NoteSuperseded} {
		if err := store.SaveNote(repo, store.Note{ID: id, Title: "Note " + id, State: st, Gist: "Read n-0001 first"}); err != nil {
			t.Fatal(err)
		}
	}
	got := WhoCites(repo, t.TempDir(), []string{"N-0001"})
	want := []NoteCite{{"F-0009", []string{"N-0001"}}, {"N-0002", []string{"N-0001"}}}
	if got.DocsUnread || !reflect.DeepEqual(got.Docs, want) {
		t.Fatalf("docs = %v unread=%v, want %v", got.Docs, got.DocsUnread, want)
	}
}

// F-0725 crit. 1: the skill files cerne installs hold example ids and are not
// the project's to edit; the project's own skill under the same prefix is.
func TestWhoCitesLeavesOutInstalledSkills(t *testing.T) {
	proj := t.TempDir()
	citeGit(t, proj, "init", "-q")
	for f, body := range map[string]string{
		".claude/skills/cerne-authoring/SKILL.md":       "N-0001\n",
		".agents/skills/cerne-authoring/reference/a.md": "N-0001\n",
		".cursor/skills/learned-x/SKILL.md":             "made by `cerne skill sync`: N-0001\n",
		".claude/skills/cerne-mine/SKILL.md":            "N-0001\n",
		".claude/skills/learned-own/SKILL.md":           "N-0001\n",
		"skills/cerne-authoring/SKILL.md":               "N-0001\n",
	} {
		citeFile(t, proj, f, body)
	}
	citeGit(t, proj, "add", "-A", "-f")
	got := WhoCites(filepath.Join(t.TempDir(), "repo"), proj, []string{"N-0001"})
	var files []string
	for _, c := range got.Code {
		files = append(files, c.Where)
	}
	want := []string{".claude/skills/cerne-mine/SKILL.md:1", ".claude/skills/learned-own/SKILL.md:1", "skills/cerne-authoring/SKILL.md:1"}
	if !reflect.DeepEqual(files, want) {
		t.Fatalf("code = %v, want %v", files, want)
	}
}

// F-0725 crit. 1, 2: an id glued to a letter or an underscore is another word.
func TestWhoCitesGluedIDs(t *testing.T) {
	proj := t.TempDir()
	citeGit(t, proj, "init", "-q")
	citeFile(t, proj, "a.go", "N-0001a N-0001_v2 x_N-0001\nsee N-0001-slug.md, notes/N-0001.\n_N-0001_ or __see N-0001__\n")
	citeGit(t, proj, "add", "-A")
	repo := citeBackend(t, map[string]domain.NoteState{"N-0001": domain.NoteActive, "N-0002": domain.NoteActive, "N-0003": domain.NoteActive},
		map[string]string{"content/notes/N-0002.md": "N-0001a and N-0001_v2\n", "content/errata/N-0003.md": "N-0001b\n", "content/notes/N-0003.md": "_n-0001_\n"})
	got := WhoCites(repo, proj, []string{"N-0001"})
	if want := []NoteCite{{"a.go:2", []string{"N-0001"}}, {"a.go:3", []string{"N-0001"}}}; !reflect.DeepEqual(got.Code, want) ||
		!reflect.DeepEqual(got.Docs, []NoteCite{{"N-0003", []string{"N-0001"}}}) {
		t.Fatalf("code = %v docs = %v, want %v and N-0003", got.Code, got.Docs, want)
	}
}

// F-0725 crit. 6: every git call of the reading is under the one deadline. The
// marker is written only by a call that was left to finish.
func TestWhoCitesBoundsEveryGitCall(t *testing.T) {
	bin := t.TempDir()
	marker := filepath.Join(bin, "finished")
	citeFile(t, bin, "git", "#!/bin/sh\nsleep 3\ntouch '"+marker+"'\n")
	if err := os.Chmod(filepath.Join(bin, "git"), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	old := noteCiteTimeout
	noteCiteTimeout = 50 * time.Millisecond
	t.Cleanup(func() { noteCiteTimeout = old })
	got := WhoCites(filepath.Join(t.TempDir(), "repo"), t.TempDir(), []string{"N-0001"})
	if _, err := os.Stat(marker); err == nil || !got.CodeUnread {
		t.Fatalf("a git call ran to the end (marker: %v), unread=%v", err, got.CodeUnread)
	}
}
