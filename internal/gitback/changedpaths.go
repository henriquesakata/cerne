package gitback

import (
	"errors"
	"fmt"
	"slices"
	"sort"
	"strings"

	"github.com/go-git/go-git/v5/plumbing"
)

// ErrNoBaseline is the sentinel for ChangedPaths when the from/to commit cannot
// be resolved — an empty or unknown SHA, or a repo with no such history. The
// drift-suspect lint rule (F-0113) treats it as "no baseline yet" and stays
// inert rather than failing the whole lint.
var ErrNoBaseline = errors.New("no drift baseline")

// ChangedPaths returns the slash-separated paths (relative to the repo root)
// whose blob differs between the fromSHA and toSHA commits of the repo at
// repoDir — added, modified, or deleted files — sorted and de-duplicated. An
// empty or unresolvable fromSHA/toSHA yields ErrNoBaseline. A renamed file is
// both of its paths. It diffs the two commit trees directly, so it is a pure
// function of (repo, from, to): through one git process, or go-git with no
// binary (F-0805).
func ChangedPaths(repoDir, fromSHA, toSHA string) ([]string, error) {
	if fromSHA == "" || toSHA == "" {
		return nil, fmt.Errorf("%w: empty commit sha", ErrNoBaseline)
	}
	if gitBin() != "" {
		return execChangedPaths(repoDir, fromSHA, toSHA)
	}
	repo, err := openRepo(repoDir)
	if err != nil {
		return nil, err
	}
	fromCommit, err := repo.CommitObject(plumbing.NewHash(fromSHA))
	if err != nil {
		return nil, fmt.Errorf("%w: from %s: %v", ErrNoBaseline, fromSHA, err)
	}
	toCommit, err := repo.CommitObject(plumbing.NewHash(toSHA))
	if err != nil {
		return nil, fmt.Errorf("%w: to %s: %v", ErrNoBaseline, toSHA, err)
	}
	fromTree, err := fromCommit.Tree()
	if err != nil {
		return nil, err
	}
	toTree, err := toCommit.Tree()
	if err != nil {
		return nil, err
	}
	changes, err := fromTree.Diff(toTree)
	if err != nil {
		return nil, err
	}
	seen := make(map[string]bool, len(changes))
	for _, c := range changes {
		// Both sides: go-git pairs a rename, and one side is empty on an add
		// or a removal.
		for _, name := range []string{c.From.Name, c.To.Name} {
			if name != "" {
				seen[name] = true
			}
		}
	}
	paths := make([]string, 0, len(seen))
	for p := range seen {
		paths = append(paths, p)
	}
	sort.Strings(paths)
	return paths, nil
}

// execChangedPaths is ChangedPaths via `git diff-tree`, which reads no user
// setting about renames or quoting. A sha that is not a whole object name is
// unknown here as it is to go-git.
func execChangedPaths(repoDir, fromSHA, toSHA string) ([]string, error) {
	for _, sha := range []string{fromSHA, toSHA} {
		if len(sha) < 40 || !isHexSHA(sha) {
			return nil, fmt.Errorf("%w: %q is not a commit sha", ErrNoBaseline, sha)
		}
	}
	out, err := gitRun(repoDir, "diff-tree", "-r", "-z", "--name-only", "--no-renames", fromSHA, toSHA)
	if err != nil {
		if strings.Contains(err.Error(), "bad object") {
			return nil, fmt.Errorf("%w: %w", ErrNoBaseline, err)
		}
		return nil, err
	}
	paths := slices.DeleteFunc(strings.Split(out, "\x00"), func(p string) bool { return p == "" })
	sort.Strings(paths)
	return paths, nil
}
