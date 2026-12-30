package app

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/henriquesakata/cerne/internal/domain"
	"github.com/henriquesakata/cerne/internal/index"
	"github.com/henriquesakata/cerne/internal/store"
)

// ErrNoRulesIndex means the search index the rules of the bundle are read from
// is not there.
var ErrNoRulesIndex = errors.New("the search index is missing, so the project rules cannot be read; run 'cerne pull' and build the bundle again")

// FileRules is the notes of the critic's bundle (F-0780): the ones listed, how
// many are past the limit and how many a check already enforces.
type FileRules struct {
	Listed        []PathNote
	More, Covered int
}

// fileRule is one note and the number of files of the diff it applies to.
type fileRule struct {
	PathNote
	files int
}

// RulesForFiles picks the notes in force for paths, relative to the project:
// the ones 'note list --path' lists for each and the 'always' ones, which apply
// to every file, less the covered. unique says whether a bare file name is one
// file of the tree under review (NotesForPath). checkout says the files are the checkout's:
// of another tree nothing is left out as covered, since its checks are read
// from the checkout and the delivery may be what removes them. Those of more files come first, then the
// most specific, and no more than limit are listed.
func RulesForFiles(cacheDir, repoDir, projDir string, paths []string, limit int, checkout bool, unique func(string) bool) (FileRules, error) {
	rules, err := rulesOfFiles(cacheDir, repoDir, paths, unique)
	if err != nil {
		return FileRules{}, err
	}
	var out FileRules
	ids := make([]string, len(rules)) // never nil: nil asks about every note
	for i, r := range rules {
		ids[i] = r.ID
	}
	covered := map[string]bool{}
	if checkout {
		covered = CoveredNotes(cacheDir, repoDir, projDir, ids, true)
	}
	rules = slices.DeleteFunc(rules, func(r fileRule) bool { return covered[r.ID] })
	out.Covered = len(ids) - len(rules)
	slices.SortFunc(rules, func(a, b fileRule) int {
		return cmp.Or(cmp.Compare(b.files, a.files), cmp.Compare(b.Score, a.Score), strings.Compare(a.ID, b.ID))
	})
	out.More = max(0, len(rules)-limit)
	for _, r := range rules[:len(rules)-out.More] {
		out.Listed = append(out.Listed, r.PathNote)
	}
	return out, nil
}

// rulesOfFiles is the active notes that apply to paths, each once.
func rulesOfFiles(cacheDir, repoDir string, paths []string, unique func(string) bool) ([]fileRule, error) {
	notes, err := store.LoadAllNotes(repoDir)
	if err != nil {
		return nil, err
	}
	active := map[string]*fileRule{}
	for _, n := range notes {
		if n.State == domain.NoteActive {
			active[n.ID] = &fileRule{PathNote: PathNote{ID: n.ID, Title: n.Title, Gist: n.Gist, Unreviewed: NoteUnreviewed(repoDir, n)}}
		}
	}
	if len(active) > 0 {
		if err := countFiles(cacheDir, repoDir, paths, unique, active); err != nil {
			return nil, err
		}
	}
	var out []fileRule
	for _, n := range notes {
		r := active[n.ID]
		if holdsAlways(n) {
			r.files = len(paths)
		}
		if r != nil && (r.files > 0 || holdsAlways(n)) {
			out = append(out, *r)
		}
	}
	return out, nil
}

// countFiles counts in active the files of paths each note applies to. Unlike
// the hook, it fails when the index cannot be read: the critic would take "no
// rule" for an answer.
func countFiles(cacheDir, repoDir string, paths []string, unique func(string) bool, active map[string]*fileRule) error {
	if _, err := os.Stat(filepath.Join(cacheDir, "index.db")); err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return ErrNoRulesIndex
		}
		return err
	}
	for _, p := range paths {
		found, err := notesForPath(context.Background(), cacheDir, repoDir, p, unique)
		if errors.Is(err, index.ErrBusy) {
			return fmt.Errorf("reading the project rules, run it again: %w", err)
		}
		if err != nil {
			return err
		}
		for _, f := range found {
			if r := active[f.ID]; r != nil {
				r.files++
				r.Score = max(r.Score, f.Score)
			}
		}
	}
	return nil
}
