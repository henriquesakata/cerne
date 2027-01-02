package gauntlet

import (
	"bufio"
	"cmp"
	"errors"
	"fmt"
	"io"
	"os/exec"
	"regexp"
	"strconv"
	"strings"

	"github.com/henriquesakata/cerne/internal/domain"
	"github.com/henriquesakata/cerne/internal/gitback"
	"github.com/henriquesakata/cerne/internal/telemetry"
)

// ErrNoBase means no base ref could be found for the diff.
var ErrNoBase = errors.New("no diff base found (origin/<pin_branch>, origin/HEAD and main are all missing); pass --base <ref>")

// ErrNotGitRepo means the project directory is not inside a git work tree.
var ErrNotGitRepo = errors.New("not a git repository")

// ErrBadBase means the explicit --base does not name a commit.
var ErrBadBase = errors.New("base ref not found")

// ErrBadRef means the explicit --ref does not name a commit.
var ErrBadRef = errors.New("ref not found")

// defaultExcludes are paths that are noise for a critic: the embedded UI build
// and the docs pin.
var defaultExcludes = []string{"ui/dist", "docs.lock"}

func runGit(dir string, args ...string) (string, error) {
	defer telemetry.Git()()
	cmd := exec.Command("git", gitback.CheckoutArgs(args...)...)
	cmd.Dir = dir
	out, err := cmd.Output()
	if err != nil {
		var ee *exec.ExitError
		if errors.As(err, &ee) {
			return "", fmt.Errorf("git %s: %w: %s", args[0], err, strings.TrimSpace(string(ee.Stderr)))
		}
		return "", fmt.Errorf("git %s: %w", args[0], err)
	}
	return string(out), nil
}

// resolveBase validates dir as a git work tree and resolves base: an explicit
// one must name a commit; an empty one is the first that exists of
// origin/<pinBranch>, origin/HEAD, main; none → ErrNoBase.
func resolveBase(dir, base, pinBranch string) (string, error) {
	if out, e := runGit(dir, "rev-parse", "--is-inside-work-tree"); e != nil || strings.TrimSpace(out) != "true" {
		return "", ErrNotGitRepo
	}
	if base != "" {
		if _, e := runGit(dir, "rev-parse", "--verify", "--quiet", base+"^{commit}"); e != nil {
			return "", fmt.Errorf("%w: %s", ErrBadBase, base)
		}
		return base, nil
	}
	cands := []string{"origin/HEAD", "main"}
	if pinBranch != "" {
		cands = append([]string{"origin/" + pinBranch}, cands...)
	}
	for _, c := range cands {
		if _, e := runGit(dir, "rev-parse", "--verify", "--quiet", c+"^{commit}"); e == nil {
			return c, nil
		}
	}
	return "", ErrNoBase
}

func excludeArgs(excludes []string) []string {
	var out []string
	for _, e := range append(append([]string{}, defaultExcludes...), excludes...) {
		out = append(out, ":!"+e)
	}
	return out
}

// diffArgs is how every diff of the bundle, and the table read beside them, is
// asked of git, so that the user's config (relative paths, no renames) cannot
// make them disagree on which files there are and what they are called.
func diffArgs(cmd string, excludes []string, rev ...string) []string {
	args := []string{cmd, "--no-color", "--no-ext-diff", "--no-textconv", "-M", "--no-relative", "--src-prefix=a/", "--dst-prefix=b/"}
	args = append(append(args, rev...), "--", ".")
	return append(args, excludeArgs(excludes)...)
}

// ChangedFiles lists the files of the bundle's diff (F-0780), each as its
// names relative to dir: of <base>...<ref> ("" is HEAD), or of commits when
// there are any. A renamed file has its new and its old name; names met again
// in a later commit are the same file.
func ChangedFiles(dir, base, ref string, commits []Commit, excludes []string) ([][]string, error) {
	cmd, revs := "diff", []string{base + "..." + cmp.Or(ref, "HEAD")}
	if len(commits) > 0 {
		cmd, revs = "show", []string{"--format="}
		for _, c := range commits {
			revs = append(revs, c.Sha)
		}
	}
	out, err := runGit(dir, diffArgs(cmd, excludes, append([]string{"--name-status", "-z"}, revs...)...)...)
	if err != nil {
		return nil, err
	}
	prefix, err := RepoPrefix(dir)
	if err != nil {
		return nil, err
	}
	return namedFiles(strings.Split(out, "\x00"), prefix), nil
}

// namedFiles groups by file the fields of `--name-status -z`: a status, then
// one path, or the old and the new one of a rename.
func namedFiles(fields []string, prefix string) [][]string {
	var files [][]string
	file := map[string]int{} // name -> its index in files
	for i := 0; i < len(fields); i++ {
		status := strings.TrimLeft(fields[i], "\n")
		if status == "" {
			continue
		}
		n := 1
		if status[0] == 'R' || status[0] == 'C' {
			n = 2
		}
		var names []string
		for ; n > 0 && i+1 < len(fields); n-- {
			i++
			names = append(names, strings.TrimPrefix(fields[i], prefix))
		}
		at := len(files)
		for _, name := range names {
			if seen, ok := file[name]; ok {
				at = seen
			}
		}
		if at == len(files) {
			files = append(files, nil)
		}
		for _, name := range names {
			if _, ok := file[name]; !ok {
				file[name] = at
				files[at] = append(files[at], name)
			}
		}
	}
	return files
}

// ResolveRef checks that ref names a commit in dir and returns its SHA;
// otherwise ErrBadRef (F-0592): the one door a --ref goes through.
func ResolveRef(dir, ref string) (string, error) {
	out, err := runGit(dir, "rev-parse", "--verify", "--quiet", ref+"^{commit}")
	if err != nil {
		return "", fmt.Errorf("%w: %s", ErrBadRef, ref)
	}
	return strings.TrimSpace(out), nil
}

// Diff returns `git diff <base>...HEAD` in dir minus the default and extra
// excludes, and the base ref used (see resolveBase).
func Diff(dir, base, pinBranch string, excludes []string) (diff, usedBase string, err error) {
	return DiffAt(dir, base, pinBranch, excludes, "")
}

// DiffAt is Diff to ref instead of HEAD ("" is HEAD): the delivery of a
// branch read without checking it out (F-0592).
func DiffAt(dir, base, pinBranch string, excludes []string, ref string) (diff, usedBase string, err error) {
	if ref == "" {
		ref = "HEAD"
	}
	base, err = resolveBase(dir, base, pinBranch)
	if err != nil {
		return "", "", err
	}
	out, err := runGit(dir, diffArgs("diff", excludes, base+"..."+ref)...)
	return out, base, err
}

// commitsBetween lists the subject and message of each non-merge commit of
// <merge-base of base and head>..head.
func commitsBetween(dir, base, head string) ([][2]string, error) {
	mb, err := runGit(dir, "merge-base", base, head)
	if err != nil {
		return nil, err
	}
	log, err := runGit(dir, "log", "--no-merges", "--format=%s%x00%B%x1e", strings.TrimSpace(mb)+".."+head)
	if err != nil {
		return nil, err
	}
	var commits [][2]string
	for _, rec := range strings.Split(log, "\x1e") {
		if subject, msg, ok := strings.Cut(strings.TrimLeft(rec, "\n"), "\x00"); ok {
			commits = append(commits, [2]string{subject, msg})
		}
	}
	return commits, nil
}

func citedBy(commits [][2]string, id string) bool {
	for _, c := range commits {
		if own, _ := ownCommit(c[0], c[1], id); own {
			return true
		}
	}
	return false
}

// CitesID reports whether a non-merge commit between the merge-base of base
// and head and head is card id's, by the rule of FeatureCommits (ownCommit).
func CitesID(dir, base, head, id string) (bool, error) {
	commits, err := commitsBetween(dir, base, head)
	return citedBy(commits, id), err
}

// Delivery is what the risk gate reads of the checkout at a directory
// (F-0516): the ref it diffs against, the merge-base and HEAD commits, and the
// files changed between them.
type Delivery struct {
	Ref        string      // the base ref resolved (see resolveBase)
	Base, Head string      // the merge-base of Ref and HEAD, and HEAD, as SHAs
	Files      []string    // changed from Base to HEAD, from the repository root, no excludes; a rename as its old and its new path
	commits    [][2]string // subject and message of each non-merge commit of Base..HEAD
	Dirty      []string    // files that differ from HEAD (staged, unstaged or untracked, not ignored), but the project's own docs.lock and .docs/
	HeadRef    string      // the ref the delivery was read at; "" is the checkout
	Prefix     string      // dir from the repository root, with a trailing slash; "" at the root
}

// ReadDelivery reads the delivery checked out at dir against the default
// branch (see resolveBase), once for every card a complete measures.
func ReadDelivery(dir, pinBranch string) (Delivery, error) {
	return ReadDeliveryAt(dir, pinBranch, "")
}

// ReadDeliveryAt is ReadDelivery for ref ("" is the checkout): with a ref the
// delivery is the commit, so nothing uncommitted in the checkout counts and
// Dirty stays empty (F-0592).
func ReadDeliveryAt(dir, pinBranch, ref string) (Delivery, error) {
	base, err := resolveBase(dir, "", pinBranch)
	if err != nil {
		return Delivery{}, err
	}
	head := "HEAD"
	if ref != "" {
		head = ref
	}
	d := Delivery{Ref: base, HeadRef: ref}
	if d.Base, err = runGit(dir, "merge-base", base, head); err != nil {
		return Delivery{}, err
	}
	if d.Head, err = runGit(dir, "rev-parse", "--verify", head+"^{commit}"); err != nil {
		return Delivery{}, err
	}
	if d.Prefix, err = runGit(dir, "rev-parse", "--show-prefix"); err != nil {
		return Delivery{}, err
	}
	d.Base, d.Head, d.Prefix = strings.TrimSpace(d.Base), strings.TrimSpace(d.Head), strings.TrimSpace(d.Prefix)
	// --no-relative: a diff.relative config would drop the files outside dir.
	out, err := runGit(dir, "diff", "--name-only", "--no-renames", "--no-relative", "-z", d.Base, d.Head)
	if err != nil {
		return Delivery{}, err
	}
	for _, f := range strings.Split(out, "\x00") {
		if f != "" {
			d.Files = append(d.Files, f)
		}
	}
	if d.commits, err = commitsBetween(dir, d.Base, d.Head); err != nil {
		return Delivery{}, err
	}
	if ref != "" {
		return d, nil
	}
	// Untracked files count: the test marks are read from the tree.
	status, err := runGit(dir, "status", "--porcelain=v1", "-z", "--untracked-files=all", "--no-renames")
	if err != nil {
		return Delivery{}, err
	}
	for _, e := range strings.Split(status, "\x00") {
		// cerne's own pin and projection, at the root or the project dir, are never the delivery.
		if p := e[min(3, len(e)):]; p != "" && p != "docs.lock" && p != d.Prefix+"docs.lock" && !strings.HasPrefix(p, d.Prefix+".docs/") {
			d.Dirty = append(d.Dirty, p)
		}
	}
	return d, nil
}

// Cites reports whether a commit of the delivery is card id's, by the rule
// of FeatureCommits (ownCommit).
func (d Delivery) Cites(id string) bool { return citedBy(d.commits, id) }

// TreeFile is a file of a commit's tree: its path from the repository root,
// its size, its object name and its git mode.
type TreeFile struct {
	Path, Object, Mode string
	Size               int64
}

// RepoPrefix is dir's path from the repository root, with a trailing slash;
// "" at the root.
func RepoPrefix(dir string) (string, error) {
	out, err := runGit(dir, "rev-parse", "--show-prefix")
	return strings.TrimSpace(out), err
}

// TreeFiles lists the files of ref's tree under sub, a path from the
// repository root ("" is all of it), with their paths from the root
// (F-0592): what TrackedFiles lists of the checkout, for a commit nobody
// checked out.
func TreeFiles(dir, ref, sub string) ([]TreeFile, error) {
	args := []string{"ls-tree", "-r", "-z", "--long", "--full-tree", ref}
	if sub != "" {
		args = append(args, "--", sub)
	}
	out, err := runGit(dir, args...)
	if err != nil {
		return nil, err
	}
	var files []TreeFile
	for _, rec := range strings.Split(out, "\x00") {
		meta, path, ok := strings.Cut(rec, "\t")
		f := strings.Fields(meta)
		if !ok || len(f) != 4 || f[1] != "blob" { // a submodule has no blob
			continue
		}
		size, _ := strconv.ParseInt(f[3], 10, 64)
		files = append(files, TreeFile{Path: path, Object: f[2], Mode: f[0], Size: size})
	}
	return files, nil
}

// ReadBlobs returns the content of each object, in order, through one
// `git cat-file --batch`.
func ReadBlobs(dir string, objects []string) ([][]byte, error) {
	defer telemetry.Git()()
	cmd := exec.Command("git", "cat-file", "--batch")
	cmd.Dir = dir
	cmd.Stdin = strings.NewReader(strings.Join(objects, "\n") + "\n")
	pipe, err := cmd.StdoutPipe()
	if err != nil {
		return nil, err
	}
	if err := cmd.Start(); err != nil {
		return nil, err
	}
	r := bufio.NewReader(pipe)
	blobs := make([][]byte, 0, len(objects))
	for range objects {
		var sha, typ string
		var size int
		line, err := r.ReadString('\n')
		if err == nil {
			_, err = fmt.Sscanf(line, "%s %s %d", &sha, &typ, &size)
		}
		var b []byte
		if err == nil {
			b = make([]byte, size+1) // the newline that closes the content
			_, err = io.ReadFull(r, b)
		}
		if err != nil {
			_ = cmd.Wait()
			return nil, fmt.Errorf("git cat-file: %w", err)
		}
		blobs = append(blobs, b[:size])
	}
	return blobs, cmd.Wait()
}

// TrackedFiles lists the files git tracks under dir, relative to it: the
// tree the risk gate reads test marks from (F-0516).
func TrackedFiles(dir string) ([]string, error) {
	out, err := runGit(dir, "ls-files", "-z")
	if err != nil {
		return nil, err
	}
	var files []string
	for _, f := range strings.Split(out, "\x00") {
		if f != "" {
			files = append(files, f)
		}
	}
	return files, nil
}

// ErrNoFeatureCommits means no non-merge commit on the base cites the id.
var ErrNoFeatureCommits = errors.New("no commit cites the feature in its message")

type noFeatureCommitsError struct{ base, id string }

func (e noFeatureCommitsError) Error() string {
	return "no commit on " + e.base + " cites " + e.id + " in its message"
}

func (e noFeatureCommitsError) Is(target error) bool { return target == ErrNoFeatureCommits }

// Commit is a feature commit as listed on stderr: short sha and subject.
type Commit struct{ Sha, Subject, Other string }

// citesID reports whether msg holds id as a whole word: before it the start or
// a char that is no letter, digit or hyphen; after it the end or a non-digit.
func citesID(msg, id string) bool {
	msg = domain.WithoutBaseIDs(msg)
	for off := 0; ; {
		i := strings.Index(msg[off:], id)
		if i < 0 {
			return false
		}
		start, end := off+i, off+i+len(id)
		okBefore := start == 0 || !isIDChar(msg[start-1])
		okAfter := end == len(msg) || msg[end] < '0' || msg[end] > '9'
		if okBefore && okAfter {
			return true
		}
		off = start + 1
	}
}

// ownCommit is the rule that makes a commit id's: its message cites id as a
// whole word, and its subject cites id or no other feature. A commit whose
// subject names another feature while only the body mentions id belongs to
// that feature, returned as other. FeatureCommits and ReadDelivery share it.
func ownCommit(subject, msg, id string) (own bool, other string) {
	if !citesID(msg, id) {
		return false, ""
	}
	if !citesID(subject, id) {
		if other = otherFeatureID(subject, id); other != "" {
			return false, other
		}
	}
	return true, ""
}

// isIDChar: a char that glues to an id before it (branch and URL paths included).
func isIDChar(c byte) bool {
	return c == '-' || c == '/' || c >= '0' && c <= '9' || c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z'
}

var featureIDRe = regexp.MustCompile(domain.FeatureIDPrefix() + `-\d+`)

// otherFeatureID returns the first feature id in subject, as a whole word,
// that is not id; "" when there is none.
func otherFeatureID(subject, id string) string {
	for _, loc := range featureIDRe.FindAllStringIndex(domain.WithoutBaseIDs(subject), -1) {
		if loc[0] > 0 && isIDChar(subject[loc[0]-1]) {
			continue
		}
		if o := subject[loc[0]:loc[1]]; o != id {
			return o
		}
	}
	return ""
}

// FeatureCommits returns, oldest first, the diff of every non-merge commit
// reachable from the base whose message cites id as a whole word, each opened
// by `commit <short sha> <subject>`, minus the default and extra excludes; the
// commits themselves; the commits left out because their subject cites another
// feature while only the body cites id (Other holds that id); and the base used. None → ErrNoFeatureCommits.
func FeatureCommits(dir, base, pinBranch, id string, excludes []string) (diff string, commits, skipped []Commit, usedBase string, err error) {
	base, err = resolveBase(dir, base, pinBranch)
	if err != nil {
		return "", nil, nil, "", err
	}
	log, err := runGit(dir, "log", "--no-merges", "--reverse", "--format=%H%x00%h%x00%s%x00%B%x1e", base)
	if err != nil {
		return "", nil, nil, "", err
	}
	var b strings.Builder
	for _, rec := range strings.Split(log, "\x1e") {
		f := strings.SplitN(strings.TrimLeft(rec, "\n"), "\x00", 4)
		if len(f) < 4 {
			continue
		}
		if own, other := ownCommit(f[2], f[3], id); !own {
			if other != "" {
				skipped = append(skipped, Commit{Sha: f[1], Subject: f[2], Other: other})
			}
			continue
		}
		out, err := runGit(dir, diffArgs("show", excludes, "--format=commit %h %s", f[0])...)
		if err != nil {
			return "", nil, nil, "", err
		}
		b.WriteString(out)
		commits = append(commits, Commit{Sha: f[1], Subject: f[2]})
	}
	if len(commits) == 0 {
		return "", nil, nil, "", noFeatureCommitsError{base, id}
	}
	return b.String(), commits, skipped, base, nil
}

// Head is the SHA of ref in dir ("" is HEAD); ErrBadRef when it names no commit.
func Head(dir, ref string) (string, error) {
	return ResolveRef(dir, cmp.Or(ref, "HEAD"))
}

// DeltaDiff is `git diff <from>..<to>` in dir minus the default and extra
// excludes (F-0594): what changed since a pass. from must name a commit; to
// is a ref ("" is HEAD).
func DeltaDiff(dir, from, to string, excludes []string) (string, error) {
	if _, err := runGit(dir, "rev-parse", "--verify", "--quiet", from+"^{commit}"); err != nil {
		return "", fmt.Errorf("%w: %s", ErrBadBase, from)
	}
	to, err := Head(dir, to)
	if err != nil {
		return "", err
	}
	return runGit(dir, diffArgs("diff", excludes, from+".."+to)...)
}
