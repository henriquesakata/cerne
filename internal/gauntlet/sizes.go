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

// revFile is a file as of a revision.
type revFile struct{ rev, path string }

// lineCounts is the line count of each wanted file that is a regular file in
// its revision's tree; a missing one, or a link, is left out. One tree listing
// per revision and a single read of all the blobs.
func lineCounts(dir string, want []revFile) (map[revFile]int, error) {
	prefix, err := RepoPrefix(dir)
	if err != nil {
		return nil, err
	}
	paths := map[string]map[string]bool{}
	for _, w := range want {
		if paths[w.rev] == nil {
			paths[w.rev] = map[string]bool{}
		}
		paths[w.rev][w.path] = true
	}
	var found []revFile
	var objects []string
	for rev, wanted := range paths {
		tree, err := TreeFiles(dir, rev, prefix)
		if err != nil {
			return nil, err
		}
		for _, f := range tree {
			if wanted[f.Path] && strings.HasPrefix(f.Mode, "100") {
				found, objects = append(found, revFile{rev, f.Path}), append(objects, f.Object)
			}
		}
	}
	blobs, err := ReadBlobs(dir, objects)
	if err != nil {
		return nil, err
	}
	counts := map[revFile]int{}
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
	out, err := runGit(dir, diffArgs("diff", excludes, "--numstat", "-z", base+"..."+ref)...)
	if err != nil {
		return nil, err
	}
	stats := parseNumstat(out)
	var want []revFile
	for _, s := range stats {
		if !s.Binary {
			want = append(want, revFile{ref, s.Path})
		}
	}
	after, err := lineCounts(dir, want)
	if err != nil {
		return nil, err
	}
	var files []FileLines
	for _, s := range stats {
		n, ok := after[revFile{ref, s.Path}]
		if before := n - s.Added + s.Removed; ok && n > before {
			files = append(files, FileLines{Path: s.Path, Before: before, After: n, New: s.Added})
		}
	}
	return largestFirst(files), nil
}

// cardFile is what a card's commits did to one file: the first and the last of
// them that touched it, the path it had before the first and the lines added.
type cardFile struct {
	first, last, origin string
	added               int
	binary              bool
}

// readCardFiles maps each file by the last path the card's commits gave it.
func readCardFiles(dir string, commits []Commit, excludes []string) (map[string]cardFile, error) {
	files := map[string]cardFile{}
	for _, commit := range commits {
		out, err := runGit(dir, diffArgs("show", excludes, "--numstat", "-z", "--root", "--format=", commit.Sha)...)
		if err != nil {
			return nil, err
		}
		for _, s := range parseNumstat(out) {
			f, seen := files[s.From]
			if !seen {
				f.first, f.origin = commit.Sha, s.From
			}
			f.last, f.added, f.binary = commit.Sha, f.added+s.Added, f.binary || s.Binary
			delete(files, s.From)
			files[s.Path] = f
		}
	}
	return files, nil
}

// cardEnds asks for each file before and after the card: at the parent of the
// first commit that touched it and at the last one, which no single pair of
// commits gives when the card worked on parallel branches.
func cardEnds(dir string, files map[string]cardFile) (before map[string]revFile, want []revFile) {
	parents := map[string]string{} // "" for the repository's first commit
	before = map[string]revFile{}
	for path, f := range files {
		if f.binary {
			continue
		}
		parent, seen := parents[f.first]
		if !seen {
			parent, _ = ResolveRef(dir, f.first+"^")
			parents[f.first] = parent
		}
		want = append(want, revFile{f.last, path})
		if parent != "" {
			before[path] = revFile{parent, f.origin}
			want = append(want, before[path])
		}
	}
	return before, want
}

// CommitSizes is DiffSizes for the commits of a card, oldest first (as
// FeatureCommits lists them).
func CommitSizes(dir string, commits []Commit, excludes []string) ([]FileLines, error) {
	card, err := readCardFiles(dir, commits, excludes)
	if err != nil {
		return nil, err
	}
	before, want := cardEnds(dir, card)
	counts, err := lineCounts(dir, want)
	if err != nil {
		return nil, err
	}
	var files []FileLines
	for path, f := range card {
		was := counts[before[path]]
		if n, ok := counts[revFile{f.last, path}]; ok && !f.binary && n > was {
			files = append(files, FileLines{Path: path, Before: was, After: n, New: f.added})
		}
	}
	return largestFirst(files), nil
}
