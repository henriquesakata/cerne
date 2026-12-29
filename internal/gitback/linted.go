package gitback

import (
	"errors"
	"sort"
	"strings"
)

var errUnwatched = errors.New("gitback: a file can change without git seeing it")

// FilesAside lists every file of workdir whose content HEAD does not settle:
// changed, untracked or ignored. It fails when git cannot settle the rest: no
// git binary, or a tracked symlink or submodule, whose content git does not
// watch from here.
func FilesAside(workdir string) ([]Change, error) {
	if gitBin() == "" {
		return nil, errUnwatched
	}
	index, err := gitRun(workdir, "ls-files", "--stage", "-z")
	if err != nil {
		return nil, err
	}
	for _, mode := range []string{"120000 ", "160000 "} { // a symlink, a submodule
		if strings.HasPrefix(index, mode) || strings.Contains(index, "\x00"+mode) {
			return nil, errUnwatched
		}
	}
	out, err := gitRun(workdir, "status", "--porcelain", "-z", "--untracked-files=all", "--no-renames", "--ignored")
	if err != nil {
		return nil, err
	}
	var changes []Change
	for _, rec := range strings.Split(out, "\x00") {
		if len(rec) < 4 { // "XY " + at least one path byte
			continue
		}
		changes = append(changes, Change{Path: rec[3:], Deleted: rec[0] == 'D' || rec[1] == 'D'})
	}
	sort.Slice(changes, func(i, j int) bool { return changes[i].Path < changes[j].Path })
	return changes, nil
}
