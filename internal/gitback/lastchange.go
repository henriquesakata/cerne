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

// LastChanges returns, for each path with history in the repo at repoDir, the
// commit that last touched it (F-0619). One `git log` answers all the paths;
// a path git never saw is absent from the map, and so is one whose last change
// is older than since (zero: no limit) — walking all the history for a path
// filter costs seconds on a large repo, the window costs milliseconds. Without a git binary it
// answers nothing, never an error: the caller's rule stays inert.
func LastChanges(repoDir string, paths []string, since time.Time) (map[string]LastChange, error) {
	out := map[string]LastChange{}
	if gitBin() == "" {
		return out, nil
	}
	// A path outside the repo (absolute, ~, ..) or not a path at all (a remote
	// URL) would make git fail the whole call: only repo-relative ones go in.
	paths = slices.DeleteFunc(slices.Clone(paths), func(p string) bool {
		return strings.HasPrefix(p, "/") || strings.HasPrefix(p, "~") || strings.Contains(p, "..") || strings.Contains(p, ":")
	})
	for start := 0; start < len(paths); start += lastChangeBatch {
		batch := paths[start:min(start+lastChangeBatch, len(paths))]
		args := []string{"--literal-pathspecs", "log", "--no-renames", "--name-only", "--format=%x00%H %ct"}
		if !since.IsZero() {
			args = append(args, "--since="+strconv.FormatInt(since.Unix(), 10))
		}
		args = append(append(args, "--"), batch...)
		raw, err := runLog(repoDir, args...)
		if err != nil {
			return nil, err
		}
		// Newest commit first: the first sighting of a path is its last change.
		for _, block := range strings.Split(raw, "\x00") {
			head, files, _ := strings.Cut(block, "\n")
			sha, ts, ok := strings.Cut(strings.TrimSpace(head), " ")
			secs, err := strconv.ParseInt(ts, 10, 64)
			if !ok || err != nil {
				continue
			}
			for _, f := range strings.Split(files, "\n") {
				if f = strings.TrimSpace(f); f == "" {
					continue
				}
				if _, seen := out[f]; !seen {
					_, statErr := os.Stat(filepath.Join(repoDir, filepath.FromSlash(f)))
					out[f] = LastChange{SHA: sha, At: time.Unix(secs, 0).UTC(), Exists: statErr == nil}
				}
			}
		}
	}
	return out, nil
}
