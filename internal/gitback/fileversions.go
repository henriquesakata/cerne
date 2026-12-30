package gitback

import (
	"bytes"
	"context"
	"errors"
	"slices"
	"strconv"
	"strings"
	"time"
)

// FileVersion is one commit that changed a file (F-0714).
type FileVersion struct {
	SHA     string
	At      time.Time
	Subject string
	Content []byte   // the file after the commit; nil when it removed it
	Before  []byte   // the file in the commit's first parent; nil when absent
	Events  []string // the lines the commit added under events/
}

// FileVersions returns the versions of path in the history of HEAD, newest
// first; limit (0: all) keeps the newest ones and no merge. Both sides of two writes made in
// parallel are versions; a merge is one only when its file is neither side's.
// A limit skips every merge, that one too: cerne never makes one in a backend.
func FileVersions(repoDir, path string, limit int) ([]FileVersion, error) {
	if gitBin() == "" {
		return nil, errors.New("no git binary to read the history with")
	}
	args := []string{"--literal-pathspecs", "log", "--full-history", "--date-order", "--no-renames", "--format=%H%x09%ct%x09%P%x09%s"}
	if limit > 0 {
		args = append(args, "--no-merges", "-n", strconv.Itoa(limit))
	}
	raw, err := gitRun(repoDir, append(args, "--", path)...)
	if err != nil || raw == "" {
		return nil, err
	}
	var vs []FileVersion
	var parents [][]string
	var specs []string
	for _, line := range strings.Split(raw, "\n") {
		f := strings.SplitN(line, "\t", 4)
		if len(f) != 4 {
			continue
		}
		secs, err := strconv.ParseInt(f[1], 10, 64)
		if err != nil {
			return nil, err
		}
		ps := strings.Fields(f[2])
		vs = append(vs, FileVersion{SHA: f[0], At: time.Unix(secs, 0).UTC(), Subject: f[3]})
		parents = append(parents, ps)
		for _, rev := range append([]string{f[0]}, ps...) {
			specs = append(specs, rev+":./"+path)
		}
	}
	blobs, err := catFiles(repoDir, specs)
	if err != nil {
		return nil, err
	}
	var out []FileVersion
	var shas []string
	for i, v := range vs {
		ps := parents[i]
		v.Content, blobs = blobs[0], blobs[1:]
		sides := blobs[:len(ps)]
		blobs = blobs[len(ps):]
		if len(sides) > 0 {
			v.Before = sides[0]
		}
		if len(sides) > 1 && slices.ContainsFunc(sides, func(b []byte) bool { return bytes.Equal(b, v.Content) }) {
			continue
		}
		out = append(out, v)
		shas = append(shas, v.SHA)
	}
	added, err := addedLines(repoDir, shas, "events")
	if err != nil {
		return nil, err
	}
	for i := range out {
		out[i].Events = added[out[i].SHA]
	}
	return out, nil
}

// ReadBlobs reads each "<sha>:<path>" of the repo at repoDir, nil for one the
// commit does not have: all of them through one git process, or one by one on
// go-git with no binary (F-0805).
func ReadBlobs(repoDir string, specs []string) ([][]byte, error) {
	if len(specs) == 0 {
		return nil, nil
	}
	if gitBin() != "" {
		return catFiles(repoDir, specs)
	}
	out := make([][]byte, len(specs))
	for i, spec := range specs {
		sha, path, _ := strings.Cut(spec, ":")
		data, _, err := FileBlobAt(repoDir, sha, path)
		if err != nil {
			return nil, err
		}
		out[i] = data
	}
	return out, nil
}

// catFiles reads each "<rev>:<path>" through one git process; nil for one that
// does not exist. The bytes are exact: gitRun would trim them.
func catFiles(repoDir string, specs []string) ([][]byte, error) {
	cmd := newGitCmd(context.Background(), repoDir, "cat-file", "--batch")
	cmd.Stdin = strings.NewReader(strings.Join(specs, "\n") + "\n")
	if err := finishGitCmd(cmd, []string{"cat-file", "--batch"}); err != nil {
		return nil, err
	}
	rest := builderText(cmd.Stdout)
	out := make([][]byte, 0, len(specs))
	for range specs {
		head, tail, ok := strings.Cut(rest, "\n")
		if !ok {
			return nil, errors.New("git cat-file: short output")
		}
		rest = tail
		if strings.HasSuffix(head, " missing") {
			out = append(out, nil)
			continue
		}
		size, err := strconv.Atoi(head[strings.LastIndexByte(head, ' ')+1:])
		if err != nil || size+1 > len(rest) {
			return nil, errors.New("git cat-file: unexpected output: " + head)
		}
		out = append(out, []byte(rest[:size]))
		rest = rest[size+1:]
	}
	return out, nil
}

// addedLines maps each commit of shas to the lines it added under dir.
func addedLines(repoDir string, shas []string, dir string) (map[string][]string, error) {
	out := map[string][]string{}
	if len(shas) == 0 {
		return out, nil
	}
	// The commits go on stdin: a long history would overflow the command line.
	args := []string{"log", "--no-walk=unsorted", "-p", "-U0", "--no-renames", "--no-color", "--no-ext-diff", "--no-textconv", "--format=%x00%H", "--stdin", "--", dir}
	cmd := newGitCmd(context.Background(), repoDir, args...)
	cmd.Stdin = strings.NewReader(strings.Join(shas, "\n") + "\n")
	if err := finishGitCmd(cmd, args); err != nil {
		return nil, err
	}
	for _, block := range strings.Split(strings.TrimRight(builderText(cmd.Stdout), "\n"), "\x00") {
		sha, diff, _ := strings.Cut(block, "\n")
		for _, l := range strings.Split(diff, "\n") {
			if added, ok := strings.CutPrefix(l, "+"); ok && !strings.HasPrefix(added, "++ ") {
				out[sha] = append(out[sha], added)
			}
		}
	}
	return out, nil
}

// FileCommitsSince is the set of commits of HEAD that changed path and are not
// in the history of sha.
func FileCommitsSince(repoDir, sha, path string) (map[string]bool, error) {
	raw, err := gitRun(repoDir, "--literal-pathspecs", "log", "--full-history", "--format=%H", sha+"..HEAD", "--", path)
	if err != nil {
		return nil, err
	}
	out := map[string]bool{}
	for _, s := range strings.Fields(raw) {
		out[s] = true
	}
	return out, nil
}
