package gauntlet

import (
	"bytes"
	"cmp"
	"slices"
	"strconv"
	"strings"
)

// FileLines is a text file the delivery created or enlarged: its path from the
// repository root, its lines before and after, and the lines added to it.
type FileLines struct {
	Path               string
	Before, After, New int
}

// numstat is one file of a --numstat -z output; From differs from Path on a rename.
type numstat struct {
	From, Path     string
	Added, Removed int
	Binary         bool
}

// numstatArgs keeps the user's git config (relative paths, no renames) from
// changing which paths and counts come out.
func numstatArgs(cmd string, excludes []string, rev ...string) []string {
	args := []string{cmd, "--numstat", "-z", "-M", "--no-relative", "--no-color", "--no-ext-diff", "--no-textconv"}
	args = append(append(args, rev...), "--", ".")
	return append(args, excludeArgs(excludes)...)
}

func parseNumstat(out string) []numstat {
	var stats []numstat
	recs := strings.Split(out, "\x00")
	for i := 0; i < len(recs); i++ {
		f := strings.SplitN(strings.TrimLeft(recs[i], "\n"), "\t", 3)
		if len(f) < 3 {
			continue
		}
		s := numstat{From: f[2], Path: f[2], Binary: f[0] == "-"}
		s.Added, _ = strconv.Atoi(f[0])
		s.Removed, _ = strconv.Atoi(f[1])
		if f[2] == "" && i+2 < len(recs) { // a rename: the old and the new path follow
			s.From, s.Path = recs[i+1], recs[i+2]
			i += 2
		}
		stats = append(stats, s)
	}
	return stats
}

// lineCounts is the line count of each regular file of paths in ref's tree; a
// path the tree does not have, or has as a link, is left out.
func lineCounts(dir, ref string, paths []string) (map[string]int, error) {
	prefix, err := RepoPrefix(dir)
	if err != nil {
		return nil, err
	}
	tree, err := TreeFiles(dir, ref, prefix)
	if err != nil {
		return nil, err
	}
	wanted := map[string]bool{}
	for _, p := range paths {
		wanted[p] = true
	}
	var found, objects []string
	for _, f := range tree {
		if wanted[f.Path] && strings.HasPrefix(f.Mode, "100") {
			found, objects = append(found, f.Path), append(objects, f.Object)
		}
	}
	blobs, err := ReadBlobs(dir, objects)
	if err != nil {
		return nil, err
	}
	counts := map[string]int{}
	for i, b := range blobs {
		counts[found[i]] = bytes.Count(b, []byte("\n"))
		if len(b) > 0 && b[len(b)-1] != '\n' {
			counts[found[i]]++
		}
	}
	return counts, nil
}

// largestFirst orders by the lines added: where the diff concentrated.
func largestFirst(files []FileLines) []FileLines {
	slices.SortFunc(files, func(a, b FileLines) int {
		return cmp.Or(cmp.Compare(b.New, a.New), strings.Compare(a.Path, b.Path))
	})
	return files
}

// DiffSizes is the files DiffAt's diff, of the same ends and excludes, created
// or enlarged, the ones with more lines added first.
func DiffSizes(dir, base, pinBranch string, excludes []string, ref string) ([]FileLines, error) {
	ref = cmp.Or(ref, "HEAD")
	base, err := resolveBase(dir, base, pinBranch)
	if err != nil {
		return nil, err
	}
	out, err := runGit(dir, numstatArgs("diff", excludes, base+"..."+ref)...)
	if err != nil {
		return nil, err
	}
	stats := parseNumstat(out)
	var paths []string
	for _, s := range stats {
		if !s.Binary {
			paths = append(paths, s.Path)
		}
	}
	after, err := lineCounts(dir, ref, paths)
	if err != nil {
		return nil, err
	}
	var files []FileLines
	for _, s := range stats {
		n, ok := after[s.Path]
		if before := n - s.Added + s.Removed; ok && n > before {
			files = append(files, FileLines{Path: s.Path, Before: before, After: n, New: s.Added})
		}
	}
	return largestFirst(files), nil
}

// cardFiles is what a card's commits did to their files: the lines added to
// each, by its last path, the path it had before the first of them, and the
// binary ones.
type cardFiles struct {
	added  map[string]int
	origin map[string]string
	binary map[string]bool
}

func readCardFiles(dir string, commits []Commit, excludes []string) (cardFiles, error) {
	c := cardFiles{map[string]int{}, map[string]string{}, map[string]bool{}}
	for _, commit := range commits {
		out, err := runGit(dir, numstatArgs("show", excludes, "--root", "--format=", commit.Sha)...)
		if err != nil {
			return c, err
		}
		for _, s := range parseNumstat(out) {
			origin := cmp.Or(c.origin[s.From], s.From)
			added, binary := c.added[s.From]+s.Added, c.binary[s.From] || s.Binary
			delete(c.added, s.From)
			c.origin[s.Path], c.added[s.Path], c.binary[s.Path] = origin, added, binary
		}
	}
	return c, nil
}

// CommitSizes is DiffSizes for the commits of a card, oldest first (as
// FeatureCommits lists them): before is the file at the parent of the first,
// after is it at the last.
func CommitSizes(dir string, commits []Commit, excludes []string) ([]FileLines, error) {
	if len(commits) == 0 {
		return nil, nil
	}
	card, err := readCardFiles(dir, commits, excludes)
	if err != nil {
		return nil, err
	}
	var paths, origins []string
	for p := range card.added {
		if !card.binary[p] {
			paths, origins = append(paths, p), append(origins, card.origin[p])
		}
	}
	after, err := lineCounts(dir, commits[len(commits)-1].Sha, paths)
	if err != nil {
		return nil, err
	}
	before := map[string]int{}
	if parent, err := ResolveRef(dir, commits[0].Sha+"^"); err == nil { // none: the repository's first commit
		if before, err = lineCounts(dir, parent, origins); err != nil {
			return nil, err
		}
	}
	var files []FileLines
	for _, p := range paths {
		if n, ok := after[p]; ok && n > before[card.origin[p]] {
			files = append(files, FileLines{Path: p, Before: before[card.origin[p]], After: n, New: card.added[p]})
		}
	}
	return largestFirst(files), nil
}
