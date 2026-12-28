package gitback

import (
	"bufio"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/henriquesakata/cerne/internal/gitaddr"
)

// ErrForeignClone marks a cache clone whose origin is not the backend the
// project declares (F-0434).
var ErrForeignClone = errors.New("cache clone belongs to another backend")

// ErrUnverifiableClone marks a cache clone whose origin cannot be read (no
// origin remote, unreadable config): it cannot be proven to be ours (F-0434).
var ErrUnverifiableClone = errors.New("cache clone origin cannot be verified")

// CheckOrigin refuses a clone in repoDir whose origin is another backend. The
// cache is keyed by project_id only, so two projects sharing an id would share
// one clone; the clone is never touched here (the cache dir also holds rooms
// and messages), the caller just stops.
func CheckOrigin(repoDir, backend string) error {
	origin, err := readOrigin(repoDir)
	if err != nil {
		return fmt.Errorf("%w: %s: %v", ErrUnverifiableClone, repoDir, err)
	}
	if sameBackend(origin, backend) {
		return nil
	}
	return fmt.Errorf("%w: the cache clone at %s has origin %s but this project declares backend %s. "+
		"If this checkout's .cernerc still names the backend from before a 'cerne backend move', bring in the commit that changed .cernerc and docs.lock (git pull or merge): see cerne guide \"move a local backend to a remote\". "+
		"Otherwise two projects share one project_id: give this project its own CERNE_CACHE_DIR or a distinct project_id",
		ErrForeignClone, repoDir, redactURL(origin), redactURL(backend))
}

// ErrBranchMismatch marks a cache clone on another branch than the one the
// project's git.backend_branch names (F-0557): writing there would publish to
// the old branch.
var ErrBranchMismatch = errors.New("cache clone is on another backend branch")

// CheckBranch refuses a clone in repoDir whose checked-out branch is not
// want. Like CheckOrigin it never touches the clone: the cache is derived, so
// the fix is deleting it, once nothing local is left unpublished.
func CheckBranch(repoDir, want string) error {
	cur, err := cloneBranch(repoDir)
	if err != nil {
		return err
	}
	if cur == want {
		return nil
	}
	if cur == "" {
		cur = "(detached HEAD)"
	}
	return fmt.Errorf("%w: the cache clone at %s is on %s but this project's git.backend_branch is %s; "+
		"check that nothing there is unpublished (git -C %s log origin/%s..), then delete %s: the next cerne command clones %s",
		ErrBranchMismatch, repoDir, cur, want, repoDir, cur, repoDir, want)
}

// cloneBranch reads the branch HEAD names straight from .git/HEAD (no repo
// open: CheckBranch runs on every command); "" when detached. A gitfile
// (worktree) falls back to go-git.
func cloneBranch(repoDir string) (string, error) {
	data, err := os.ReadFile(filepath.Join(repoDir, ".git", "HEAD"))
	if err != nil {
		if fi, serr := os.Stat(filepath.Join(repoDir, ".git")); serr == nil && !fi.IsDir() {
			return CurrentBranch(repoDir)
		}
		return "", err
	}
	ref, ok := strings.CutPrefix(strings.TrimSpace(string(data)), "ref: refs/heads/")
	if !ok {
		return "", nil
	}
	return ref, nil
}

// readOrigin reads remote "origin"'s url straight from .git/config (no repo
// open: this runs on every command). A relative origin is relative to the
// clone, as git runs inside it. A gitfile (worktree) falls back to go-git.
func readOrigin(repoDir string) (string, error) {
	f, err := os.Open(filepath.Join(repoDir, ".git", "config"))
	if err != nil {
		if fi, serr := os.Stat(filepath.Join(repoDir, ".git")); serr == nil && !fi.IsDir() {
			return OriginURL(repoDir)
		}
		return "", err
	}
	defer f.Close()
	in := false
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if strings.HasPrefix(line, "[") {
			in = strings.EqualFold(strings.Join(strings.Fields(strings.Trim(line, "[]")), " "), `remote "origin"`)
			continue
		}
		if k, v, ok := strings.Cut(line, "="); ok && in && strings.EqualFold(strings.TrimSpace(k), "url") {
			v = strings.Trim(strings.TrimSpace(v), `"`)
			if v != "" {
				if isLocalBackend(v) && !filepath.IsAbs(v) && !strings.HasPrefix(v, "~") && !strings.HasPrefix(v, "file://") {
					v = filepath.Join(repoDir, v)
				}
				return v, nil
			}
		}
	}
	if err := sc.Err(); err != nil {
		return "", err
	}
	return "", errors.New("no origin url")
}

// redactURL drops the userinfo of a scheme URL (a token must not reach an
// error message or an HTTP body) and the password of an scp-form one. The
// authority ends at the first "/", so an "@" in the path stays intact.
func redactURL(u string) string {
	if scheme, rest, ok := strings.Cut(u, "://"); ok {
		auth, path, hasPath := strings.Cut(rest, "/")
		auth = auth[strings.LastIndex(auth, "@")+1:]
		if hasPath {
			return scheme + "://" + auth + "/" + path
		}
		return scheme + "://" + auth
	}
	if at := strings.Index(u, "@"); at > 0 && !strings.Contains(u[:at], "/") {
		if c := strings.Index(u[:at], ":"); c >= 0 {
			return u[:c] + u[at:]
		}
	}
	return u
}

// isLocalBackend is IsLocalPath plus Windows drive paths, and a user-less scp
// form (host:path) is a remote.
func isLocalBackend(u string) bool { return gitaddr.IsLocal(u) }

func sameBackend(a, b string) bool {
	a, b = fileURLToPath(strings.TrimSpace(a)), fileURLToPath(strings.TrimSpace(b))
	la, lb := isLocalBackend(a), isLocalBackend(b)
	if la != lb {
		return false
	}
	if !la {
		return canonRemote(a) == canonRemote(b)
	}
	a, b = expandLocal(a), expandLocal(b)
	if fa, err := os.Stat(a); err == nil {
		if fb, err := os.Stat(b); err == nil && os.SameFile(fa, fb) {
			return true // symlinks, case-insensitive volumes
		}
	}
	return filepath.Clean(a) == filepath.Clean(b)
}

func fileURLToPath(u string) string { return gitaddr.FileURLToPath(u) }

func expandLocal(u string) string { return gitaddr.ExpandLocal(u) }

// canonRemote folds the spellings of one remote of one scheme; the host and
// path rule is gitaddr's, shared with the linked bases (F-0763).
func canonRemote(u string) string {
	scheme, hostPath, ok := gitaddr.HostPath(u)
	if !ok {
		return strings.TrimRight(u, "/")
	}
	return scheme + "://" + hostPath
}
