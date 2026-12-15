package gitback

import (
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"
)

// LastChange is the newest commit that touched a path.
type LastChange struct {
	SHA    string
	At     time.Time
	Exists bool // the path is still in the work tree
}

// lastChangeBatch bounds the paths of one git log, far below any argv limit.
const lastChangeBatch = 2000

// runLog is the one place LastChanges spawns git; tests count through it.
var runLog = gitRun

// usablePaths drops what would make git fail the whole call: a path outside
// the repo (absolute, ~, ..) or not a path at all (a remote URL).
func usablePaths(paths []string) []string {
	return slices.DeleteFunc(slices.Clone(paths), func(p string) bool {
		return strings.HasPrefix(p, "/") || strings.HasPrefix(p, "~") || strings.Contains(p, "..") || strings.Contains(p, ":")
	})
}

// scanLog runs one git log (newest commit first, so the first sighting of a
// path is its last change) over paths, with extra rev or window arguments,
// and calls found for each first sighting. --relative: the project may sit in
// a subdirectory of the repo, and its cited paths are relative to it.
func scanLog(repoDir string, extra, paths []string, found func(path string, c LastChange)) error {
	seen := map[string]bool{}
	for start := 0; start < len(paths); start += lastChangeBatch {
		batch := paths[start:min(start+lastChangeBatch, len(paths))]
		args := append([]string{"--literal-pathspecs", "log", "--relative", "--no-renames", "--name-only", "--format=%x00%H %ct"}, extra...)
		args = append(append(args, "--"), batch...)
		raw, err := runLog(repoDir, args...)
		if err != nil {
			return err
		}
		for _, block := range strings.Split(raw, "\x00") {
			head, files, _ := strings.Cut(block, "\n")
			sha, ts, ok := strings.Cut(strings.TrimSpace(head), " ")
			secs, err := strconv.ParseInt(ts, 10, 64)
			if !ok || err != nil {
				continue
			}
			for _, f := range strings.Split(files, "\n") {
				if f = strings.TrimSpace(f); f != "" && !seen[f] {
					seen[f] = true
					found(f, LastChange{SHA: sha, At: time.Unix(secs, 0).UTC()})
				}
			}
		}
	}
	return nil
}

func sinceArgs(since time.Time) []string {
	if since.IsZero() {
		return nil
	}
	return []string{"--since=" + strconv.FormatInt(since.Unix(), 10)}
}

func withExists(repoDir string, m map[string]LastChange) {
	for p, c := range m {
		_, err := os.Stat(filepath.Join(repoDir, filepath.FromSlash(p)))
		c.Exists = err == nil
		m[p] = c
	}
}

// LastChanges returns, for each path with history in the repo at repoDir, the
// commit that last touched it (F-0619). One `git log` answers all the paths;
// a path git never saw is absent from the map, and so is one whose last change
// is older than since (zero: no limit) — walking all the history for a path
// filter costs seconds on a large repo, the window costs milliseconds. Without
// a git binary it answers nothing, never an error: the caller's rule stays inert.
func LastChanges(repoDir string, paths []string, since time.Time) (map[string]LastChange, error) {
	out := map[string]LastChange{}
	if gitBin() == "" {
		return out, nil
	}
	err := scanLog(repoDir, sinceArgs(since), usablePaths(paths), func(p string, c LastChange) { out[p] = c })
	if err != nil {
		return nil, err
	}
	withExists(repoDir, out)
	return out, nil
}

// ChangeCache is what a run learned, kept by the caller between runs (the
// project cache, never the backend): the paths asked, their last change in
// the window since, and the HEAD it was computed at.
type ChangeCache struct {
	Head    string
	Since   time.Time
	Looked  map[string]bool
	Changes map[string]LastChange // Exists is not kept: the disk answers it
}

// CachedLastChanges is LastChanges that pays for the history once: when the
// cache was made at an ancestor of HEAD over a window that covers since, one
// log over cachedHEAD..HEAD updates it, and only paths never asked before get
// the windowed lookup. Anything else (no cache, a rewritten history, a
// narrower window) falls back to the full windowed lookup.
func CachedLastChanges(repoDir string, paths []string, since time.Time, c ChangeCache) (map[string]LastChange, ChangeCache, error) {
	if gitBin() == "" {
		return map[string]LastChange{}, ChangeCache{}, nil
	}
	paths = usablePaths(paths)
	head, err := HeadSHA(repoDir)
	if err != nil {
		m, err := LastChanges(repoDir, paths, since)
		return m, ChangeCache{}, err
	}
	covers := c.Head != "" && (c.Since.IsZero() || (!since.IsZero() && !c.Since.After(since)))
	if covers && c.Head != head {
		if _, err := runLog(repoDir, "merge-base", "--is-ancestor", c.Head, head); err != nil {
			covers = false // rewritten history (or a lost commit)
		}
	}
	if !covers {
		c = ChangeCache{Since: since, Looked: map[string]bool{}, Changes: map[string]LastChange{}}
	} else if c.Head != head {
		var known []string
		for _, p := range paths {
			if c.Looked[p] {
				known = append(known, p)
			}
		}
		err := scanLog(repoDir, []string{c.Head + "..HEAD"}, known, func(p string, ch LastChange) { c.Changes[p] = ch })
		if err != nil {
			return nil, ChangeCache{}, err
		}
	}
	var fresh []string
	for _, p := range paths {
		if !c.Looked[p] {
			fresh = append(fresh, p)
		}
	}
	if err := scanLog(repoDir, sinceArgs(c.Since), fresh, func(p string, ch LastChange) { c.Changes[p] = ch }); err != nil {
		return nil, ChangeCache{}, err
	}
	for _, p := range fresh {
		c.Looked[p] = true
	}
	c.Head = head
	out := map[string]LastChange{}
	for _, p := range paths {
		if ch, ok := c.Changes[p]; ok {
			out[p] = ch
		}
	}
	withExists(repoDir, out)
	return out, c, nil
}
