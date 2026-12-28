package app

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/henriquesakata/cerne/internal/gitaddr"
	"github.com/henriquesakata/cerne/internal/gitback"
	"github.com/henriquesakata/cerne/internal/index"
	"github.com/henriquesakata/cerne/internal/project"
)

// Linked bases (F-0763). Each has a read-only copy of its own, one per address
// and branch on the machine, apart from any project's cache:
//
//	<cache>/linked/<sum>/current      the name of the generation in use
//	<cache>/linked/<sum>/gen-*/repo   its files
//	<cache>/linked/<sum>/gen-*/index-<schema>.db
//	<cache>/linked/<sum>/lock         one update at a time
//	<cache>/linked/<sum>/failed.json  why the last update failed
//
// An update builds a whole generation and swaps the pointer, so a reader sees
// the old state or the new one and takes no lock.

var (
	// ErrBaseBusy: another update of the copy is running; this one gave up.
	ErrBaseBusy = errors.New("another update of this base is running")
	// ErrNotABackend: the address holds no cerne documentation on that branch.
	ErrNotABackend = errors.New("not a cerne backend")
)

// Base is a linked base as it can be read now.
type Base struct {
	project.LinkedBase
	// RepoDir and IndexPath are the copy to read; both "" when there is none,
	// and then nothing may be said about what the base holds.
	RepoDir   string
	IndexPath string
	// SyncedAt is when the copy last matched the backend.
	SyncedAt time.Time
	// Notice is what the output that uses the base must say; "" when current.
	Notice string
}

// baseHeartbeat is how often an update renews its lock: a first copy may last
// longer than the age at which a lock is stolen.
var baseHeartbeat = 20 * time.Second

// OpenBases is the bases the project at projDir links, in order of priority,
// each opened on the copy this machine has: no lock, no network. notices are
// the lines the output that uses them must print, a refused list included.
func OpenBases(projDir string) (bases []Base, notices []string) {
	root := projectRoot(projDir)
	list, err := project.LinkedBases(root)
	if err != nil {
		return nil, []string{"linked bases not read: " + err.Error()}
	}
	for _, lb := range list {
		b := openBase(root, lb)
		if b.Notice != "" {
			notices = append(notices, b.Notice)
		}
		bases = append(bases, b)
	}
	return bases, notices
}

func openBase(projDir string, lb project.LinkedBase) Base {
	b := Base{LinkedBase: lb}
	dir, err := baseDir(projDir, lb)
	if err != nil {
		b.Notice = fmt.Sprintf("base %s was not consulted: %v", lb.Name, err)
		return b
	}
	why := failureReason(dir)
	gen := currentGen(dir)
	repoDir, db := filepath.Join(gen, "repo"), genIndex(gen)
	if gen == "" || !exists(db) {
		switch {
		case why != "":
		case gen != "":
			why = "its copy was made by another version of cerne; run 'cerne pull'"
		default:
			why = "this machine has no copy of it yet; run 'cerne pull'"
		}
		b.Notice = fmt.Sprintf("base %s was not consulted: %s", lb.Name, why)
		return b
	}
	b.RepoDir, b.IndexPath = repoDir, db
	b.SyncedAt, _ = gitback.SyncedAt(repoDir)
	if why != "" {
		b.Notice = fmt.Sprintf("base %s could not be updated (%s); the copy in use is from %s", lb.Name, why, CopyDate(b.SyncedAt))
	}
	return b
}

// CopyDate is how the date of a copy is printed.
func CopyDate(t time.Time) string { return t.UTC().Format("2006-01-02 15:04 UTC") }

// RefreshBase brings the copy of lb up to its backend, using the address this
// project names; the first call makes the copy. It does not wait for another
// update of the same copy (ErrBaseBusy), and records why it failed.
func RefreshBase(projDir string, lb project.LinkedBase) error {
	projDir = projectRoot(projDir)
	dir, err := baseDir(projDir, lb)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	url := lb.Backend
	if p, ok := gitback.LocalBackendPath(url, projDir); ok {
		url = p
	}
	lock := filepath.Join(dir, "lock")
	err = gitback.WithLockWait(lock, 0, func() error {
		stop := make(chan struct{})
		defer close(stop)
		go keepFresh(lock, baseHeartbeat, stop)
		err := updateCopy(dir, url, lb.Branch)
		recordFailure(dir, err)
		return err
	})
	if errors.Is(err, gitback.ErrLockTimeout) {
		return fmt.Errorf("%w: %s", ErrBaseBusy, lb.Name)
	}
	return err
}

func keepFresh(path string, every time.Duration, stop <-chan struct{}) {
	t := time.NewTicker(every)
	defer t.Stop()
	for {
		select {
		case <-stop:
			return
		case now := <-t.C:
			_ = os.Chtimes(path, now, now)
		}
	}
}

// updateCopy is RefreshBase under the copy's lock.
func updateCopy(dir, url, branch string) error {
	refs, err := gitback.RemoteRefs(url)
	if err != nil {
		return err
	}
	sha := refs["refs/heads/"+branch]
	if sha == "" {
		return fmt.Errorf("%w: no branch %s there", ErrNotABackend, branch)
	}
	old := currentGen(dir)
	var oldRepo, oldHead string
	if old != "" {
		oldRepo = filepath.Join(old, "repo")
		oldHead, _ = gitback.HeadSHA(oldRepo)
		if oldHead == sha && exists(genIndex(old)) {
			gitback.MarkSynced(oldRepo)
			return nil
		}
	}
	gen, err := os.MkdirTemp(dir, "gen-*")
	if err != nil {
		return err
	}
	swapped := false
	defer func() {
		if !swapped {
			_ = os.RemoveAll(gen)
		}
	}()
	repo := filepath.Join(gen, "repo")
	if err := fillRepo(repo, oldRepo, url, branch, sha); err != nil {
		return err
	}
	if !exists(filepath.Join(repo, "project.json")) {
		return fmt.Errorf("%w: branch %s holds no project.json", ErrNotABackend, branch)
	}
	if err := fillIndex(genIndex(gen), repo, old, oldHead); err != nil {
		return err
	}
	gitback.MarkSynced(repo)
	if err := project.WriteFileAtomic(dir, "current", []byte(filepath.Base(gen))); err != nil {
		return err
	}
	swapped = true
	// The one just replaced stays for who is still reading it. A failure to
	// delete (Windows, an open file) is left for the next swap.
	gens, _ := filepath.Glob(filepath.Join(dir, "gen-*"))
	for _, g := range gens {
		if g != gen && g != old {
			_ = os.RemoveAll(g)
		}
	}
	return nil
}

// fillRepo puts the backend's sha at repo: from the copy in use when there is
// one, so only what changed travels, else a clone.
func fillRepo(repo, oldRepo, url, branch, sha string) error {
	if oldRepo == "" {
		return gitback.CloneBranch(url, repo, branch)
	}
	if err := gitback.CloneBranch(oldRepo, repo, branch); err != nil {
		return err
	}
	if err := gitback.SetOriginURL(repo, url); err != nil {
		return err
	}
	if err := gitback.Fetch(repo); err != nil {
		return err
	}
	return gitback.ResetHard(repo, sha)
}

// fillIndex writes repo's index at db: the previous one plus what changed, or
// whole when there is none of this schema.
func fillIndex(db, repo, oldGen, oldHead string) error {
	if oldGen != "" && oldHead != "" {
		data, err := os.ReadFile(genIndex(oldGen))
		if err == nil && os.WriteFile(db, data, 0o644) == nil {
			head, err := gitback.HeadSHA(repo)
			if err != nil {
				return err
			}
			if gitback.WithLock(gitback.LockPath(repo), func() error { return updateIndex(repo, db, oldHead, head) }) == nil {
				return nil
			}
		}
	}
	return RebuildIndex(repo, db, time.Now())
}

// baseDir is the folder of lb's copy: the identity of a base is its normalized
// address and its branch.
func baseDir(projDir string, lb project.LinkedBase) (string, error) {
	root, err := project.CacheDir("linked")
	if err != nil {
		return "", err
	}
	sum := sha256.Sum256([]byte(gitaddr.Normalize(lb.Backend, projDir) + "\n" + lb.Branch))
	return filepath.Join(root, hex.EncodeToString(sum[:8])), nil
}

// projectRoot is the folder of the .cernerc at or above dir, where a relative
// backend starts.
func projectRoot(dir string) string {
	if _, root, err := project.LoadConfig(dir); err == nil {
		return root
	}
	return dir
}

func currentGen(dir string) string {
	data, err := os.ReadFile(filepath.Join(dir, "current"))
	name := strings.TrimSpace(string(data))
	if err != nil || !strings.HasPrefix(name, "gen-") || name != filepath.Base(name) {
		return ""
	}
	return filepath.Join(dir, name)
}

func genIndex(gen string) string { return filepath.Join(gen, "index-"+index.Schema()+".db") }

func exists(path string) bool {
	_, err := os.Stat(path)
	return !errors.Is(err, fs.ErrNotExist)
}

type baseFailure struct {
	At     time.Time `json:"at"`
	Reason string    `json:"reason"`
}

// recordFailure keeps why the last update failed, in one line, until one
// succeeds. gitback's errors already carry no credential.
func recordFailure(dir string, err error) {
	path := filepath.Join(dir, "failed.json")
	if err == nil {
		_ = os.Remove(path)
		return
	}
	reason := strings.Join(strings.Fields(err.Error()), " ")
	if data, merr := json.Marshal(baseFailure{time.Now().UTC(), reason}); merr == nil {
		_ = project.WriteFileAtomic(dir, "failed.json", data)
	}
}

func failureReason(dir string) string {
	var f baseFailure
	data, err := os.ReadFile(filepath.Join(dir, "failed.json"))
	if err != nil || json.Unmarshal(data, &f) != nil {
		return ""
	}
	return f.Reason
}
