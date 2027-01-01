package materialize

import (
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/henriquesakata/cerne/internal/domain"
	"github.com/henriquesakata/cerne/internal/store"
)

// tree maps every entry under dir, by its exact name, to what it holds.
func tree(t *testing.T, dir string) map[string]string {
	t.Helper()
	out := map[string]string{}
	err := filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(dir, p)
		if err != nil {
			return err
		}
		out[rel] = d.Type().String()
		if d.Type().IsRegular() {
			body, err := os.ReadFile(p)
			if err != nil {
				return err
			}
			out[rel] += string(body)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return out
}

// F-0822: a pull with nothing new leaves the files of .docs/ as they are, and
// one that changes something ends with the same tree as one made from nothing.
func TestMaterializeWritesOnlyWhatChanged(t *testing.T) {
	now := time.Date(2026, 5, 4, 0, 0, 0, 0, time.UTC)
	for name, okf := range map[string]bool{"plain": false, "okf": true} {
		t.Run(name, func(t *testing.T) {
			backend := seedBackend(t)
			put := func(root, rel, body string) { writeAssetFile(t, root, rel, body) }
			addFeature(t, backend, "F-0001", "Login social", "", domain.StateInDevelopment,
				map[string]string{"spec.md": "spec\n", "plan.md": "plan\n"})
			addFeature(t, backend, "F-0002", "Busca", "", domain.StateCandidate, map[string]string{"spec.md": "spec\n"})
			for _, id := range []string{"N-0001", "N-0002", "N-0003", "N-0004"} {
				if err := store.SaveNote(backend, store.Note{ID: id, Title: "nota", State: domain.NoteActive, CreatedAt: now}); err != nil {
					t.Fatal(err)
				}
				put(backend, "content/notes/"+id+".md", "nota "+id+"\n")
			}
			put(backend, "content/errata/F-0001.md", "errata\n")
			put(backend, "content/wiki/pages/Base.md", "base\n")
			put(backend, "content/assets/a.png", "png")

			docs := filepath.Join(t.TempDir(), ".docs")
			pull := func(docs string) {
				t.Helper()
				if _, err := MaterializeAt(backend, docs, "", okf, 7, now); err != nil {
					t.Fatal(err)
				}
			}
			pull(docs)
			before := map[string]fs.FileInfo{}
			for rel := range tree(t, docs) {
				p := filepath.Join(docs, rel)
				if err := os.Chtimes(p, now, now); err != nil {
					t.Fatal(err)
				}
				info, err := os.Lstat(p)
				if err != nil {
					t.Fatal(err)
				}
				before[rel] = info
			}
			pull(docs)
			for rel, was := range before {
				info, err := os.Lstat(filepath.Join(docs, rel))
				if err != nil {
					t.Fatal(err)
				}
				// its errata record is replaced whole
				if info.Mode().IsRegular() && rel != ".errata-blocks.json" && (!os.SameFile(info, was) || !info.ModTime().Equal(now)) {
					t.Errorf("%s was written again", rel)
				}
			}

			// the base moves
			put(backend, "content/features/F-0001/plan.md", "another plan\n")
			put(backend, "content/wiki/pages/other.md", "other\n")
			for _, rel := range []string{"content/features/F-0002/spec.md", "content/assets/a.png", "content/errata/F-0001.md", "content/wiki/pages/Base.md"} {
				if err := os.Remove(filepath.Join(backend, filepath.FromSlash(rel))); err != nil {
					t.Fatal(err)
				}
			}
			put(backend, "content/wiki/pages/base.md", "base\n") // only its case changed
			// and .docs/ holds what no pull wrote
			outside := filepath.Join(t.TempDir(), "mine.md")
			put(filepath.Dir(outside), "mine.md", "nota N-0002\n")
			at := func(rel string) string { return filepath.Join(docs, "current", "notes", rel) }
			put(docs, "current/notes/N-0001-nota.md", "edited\n")
			for _, rel := range []string{"N-0002-nota.md", "N-0003-nota.md"} {
				if err := os.Remove(at(rel)); err != nil {
					t.Fatal(err)
				}
			}
			if err := os.Symlink(outside, at("N-0002-nota.md")); err != nil {
				t.Skip("no symlinks here")
			}
			put(docs, "current/notes/N-0003-nota.md/inside.md", "a folder in its place\n")
			put(docs, "current/notes/empty/deep/x", "")
			if err := os.Remove(at("empty/deep/x")); err != nil {
				t.Fatal(err)
			}
			if err := os.Mkdir(filepath.Join(docs, "dream"), 0o755); err != nil { // its .pending was used up
				t.Fatal(err)
			}

			fresh := filepath.Join(t.TempDir(), ".docs")
			pull(fresh)
			pull(docs)
			got, want := tree(t, docs), tree(t, fresh)
			for _, rel := range slices.Sorted(maps.Keys(want)) {
				if got[rel] != want[rel] {
					t.Errorf("%s = %q, want %q", rel, got[rel], want[rel])
				}
				delete(got, rel)
			}
			if len(got) > 0 {
				t.Errorf("stayed: %q", got)
			}
			if body, err := os.ReadFile(outside); err != nil || string(body) != "nota N-0002\n" {
				t.Errorf("the file behind the link: %q, %v", body, err)
			}
		})
	}
}

// F-0822: a pull that fails half way leaves .docs/ as it was.
func TestMaterializeThatFailsChangesNothing(t *testing.T) {
	backend := seedBackend(t)
	addFeature(t, backend, "F-0001", "Login social", "", domain.StateInDevelopment, map[string]string{"spec.md": "spec\n"})
	docs := filepath.Join(t.TempDir(), ".docs")
	if _, err := Materialize(backend, docs, "", false); err != nil {
		t.Fatal(err)
	}
	want := tree(t, docs)
	addFeature(t, backend, "F-0000", "Antes", "", domain.StateInDevelopment, map[string]string{"plan.md": "plan\n"})
	if err := os.Mkdir(filepath.Join(backend, "content", "features", "F-0000", "spec.md"), 0o755); err != nil { // not a document
		t.Fatal(err)
	}
	if _, err := Materialize(backend, docs, "", false); err == nil {
		t.Fatal("a document that cannot be read was accepted")
	}
	if got := tree(t, docs); !maps.Equal(got, want) {
		t.Errorf("%q\nwant %q", got, want)
	}
}
