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
	"slices"
	"strings"
	"time"

	"github.com/henriquesakata/cerne/internal/domain"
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
	// errBaseBusy: another update of the copy is running; this one gave up.
	errBaseBusy = errors.New("another update of this base is running")
	// errNotABackend: the address holds no cerne documentation on that branch.
	errNotABackend = errors.New("not a cerne backend")
	// ErrNoSuchBase: the project links no base of that name.
	ErrNoSuchBase = errors.New("no linked base of that name")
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
	// State and Reason are what Notice is made of (F-0768); FailedAt is when the
	// update that gave Reason was tried.
	State, Reason string
	FailedAt      time.Time
}

// baseHeartbeat is how often an update renews its lock: a first copy may last
// longer than the age at which a lock is stolen.
var baseHeartbeat = 20 * time.Second

// afterBaseCopy is what a test changes while a link copies.
var afterBaseCopy = func() {}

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

// BaseNameWarning is what is said of a base linked before its name was kept for
// cerne (F-0791); "" for any other.
func BaseNameWarning(name string) string {
	if name != domain.OriginName {
		return ""
	}
	return fmt.Sprintf("base %s: the name is now kept for origin:N-0006, an id of the project a promoted note came from; unlink it (cerne backend unlink %s) and link it under another name", name, name)
}

func openBase(projDir string, lb project.LinkedBase) Base {
	b := Base{LinkedBase: lb}
	dir, err := baseDir(projDir, lb)
	if err != nil {
		return b.because(baseNoCopy, err.Error())
	}
	last := lastFailure(dir)
	why := last.Reason
	b.FailedAt = last.At
	gen := currentGen(dir)
	repoDir, db := filepath.Join(gen, "repo"), genIndex(gen)
	if gen == "" || !exists(db) {
		if why == "" && gen != "" {
			return b.because(baseOtherVersion, "")
		}
		return b.because(baseNoCopy, why)
	}
	b.RepoDir, b.IndexPath = repoDir, db
	b.SyncedAt, _ = gitback.SyncedAt(repoDir)
	if why != "" {
		return b.because(baseUpdateFailed, why)
	}
	return b
}

// The states of a base that is not current.
const (
	baseNoCopy       = "no_copy"
	baseOtherVersion = "other_version"
	baseUpdateFailed = "update_failed"
)

// because is b in state, with the sentence of its Notice.
func (b Base) because(state, reason string) Base {
	b.State, b.Reason = state, reason
	switch {
	case state == baseUpdateFailed:
		b.Notice = fmt.Sprintf("base %s could not be updated (%s); the copy in use is from %s", b.Name, reason, CopyDate(b.SyncedAt))
		return b
	case state == baseOtherVersion:
		reason = "its copy was made by another version of cerne; run 'cerne pull'"
	case reason == "":
		reason = "this machine has no copy of it yet; 'cerne pull' and 'cerne next' make one"
	}
	b.Notice = fmt.Sprintf("base %s was not consulted: %s", b.Name, reason)
	return b
}

// CopyDate is how the date of a copy is printed.
func CopyDate(t time.Time) string { return t.UTC().Format("2006-01-02 15:04 UTC") }

// LinkBase adds a base to the project at projDir: every refusal of the list
// first, then the access, the copy and its index, and only then the line in
// .cernerc. A step that fails records nothing. A person's act: the caller
// checks CheckHumanSetting.
func LinkBase(projDir, name, url, branch string) (Base, error) {
	if err := project.CheckNewBaseName(name); err != nil {
		return Base{}, err
	}
	root := projectRoot(projDir)
	rows, err := baseRows(root)
	if err != nil {
		return Base{}, err
	}
	row := map[string]string{"name": name, "backend": url, "branch": branch}
	rows = append(rows, row)
	if err := project.CheckSettingValue(root, project.BasesSetting, project.ScopeProject, rows); err != nil {
		return Base{}, err
	}
	if branch == "" {
		branch = "main"
	}
	lb := project.LinkedBase{Name: name, Backend: url, Branch: branch}
	// A link that fails records no failure: the copy may be one another project
	// of the machine already reads.
	if err := refreshBase(root, lb, false); err != nil {
		return Base{}, fmt.Errorf("base %s not linked, nothing was recorded: %w", name, &accessError{err})
	}
	afterBaseCopy()
	// Read again: the first copy takes long, and the list may have changed.
	if rows, err = baseRows(root); err != nil {
		return Base{}, err
	}
	rows = append(rows, row)
	if err := project.SetSettingValue(root, project.BasesSetting, project.ScopeProject, rows); err != nil {
		return Base{}, err
	}
	return openBase(root, lb), nil
}

// UnlinkBase takes a base off the list; the last one takes the key with it.
// The copy stays: other projects of the machine may read it.
func UnlinkBase(projDir, name string) error {
	root := projectRoot(projDir)
	rows, err := baseRows(root)
	if err != nil {
		return err
	}
	left := slices.DeleteFunc(slices.Clone(rows), func(r map[string]string) bool { return r["name"] == name })
	if len(left) == len(rows) {
		return fmt.Errorf("%w: %s", ErrNoSuchBase, name)
	}
	if len(left) == 0 {
		return project.UnsetSetting(root, project.BasesSetting, project.ScopeProject)
	}
	return project.SetSettingValue(root, project.BasesSetting, project.ScopeProject, left)
}

// ponytail: every write of the list is read here, then stored by
// SetSettingValue, with no lock across the two: two writes a few ms apart (two
// windows, or the page and the command) can lose one. The way out is to compute
// the new list under .cernerc.lock, inside editTOMLFile.
//
// baseRows is the stored list as it is written; a list the registry refuses is
// an error, so a write never replaces what it could not read.
func baseRows(root string) ([]map[string]string, error) {
	if _, err := project.LinkedBases(root); err != nil {
		return nil, fmt.Errorf("%w; fix the list by hand, or remove it with 'cerne settings unset %s --scope project'", &listError{err}, project.BasesSetting)
	}
	for _, s := range project.ResolveSettings(root).Settings {
		if s.ID == project.BasesSetting {
			rows, _ := s.Value.([]map[string]string)
			return slices.Clone(rows), nil
		}
	}
	return nil, nil
}

// RefreshBase brings the copy of lb up to its backend, using the address this
// project names; the first call makes the copy. It does not wait for another
// update of the same copy (errBaseBusy), and records why it failed.
func RefreshBase(projDir string, lb project.LinkedBase) error {
	return refreshBase(projDir, lb, true)
}

func refreshBase(projDir string, lb project.LinkedBase, keepFailure bool) error {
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
		if err == nil || keepFailure {
			recordFailure(dir, err)
		}
		return err
	})
	if errors.Is(err, gitback.ErrLockTimeout) {
		return fmt.Errorf("%w: %s", errBaseBusy, lb.Name)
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
		return fmt.Errorf("%w: no branch %s there", errNotABackend, branch)
	}
	old := currentGen(dir)
	var oldRepo, oldHead string
	if old != "" {
		oldRepo = filepath.Join(old, "repo")
		oldHead, _ = gitback.HeadSHA(oldRepo)
		built := exists(genIndex(old))
		switch {
		case (Base{IndexPath: genIndex(old)}).IndexFailed() || built && !index.HasWorks(genIndex(old)):
			oldHead = "" // a broken index is built anew, never copied
		case built && oldHead == sha:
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
		return fmt.Errorf("%w: branch %s holds no project.json", errNotABackend, branch)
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
			if gitback.WithLock(gitback.LockPath(repo), func() error { _, err := updateIndex(repo, db, oldHead, head); return err }) == nil {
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

// lastFailure is the update that failed since one last succeeded; zero with none.
func lastFailure(dir string) baseFailure {
	var f baseFailure
	data, err := os.ReadFile(filepath.Join(dir, "failed.json"))
	if err != nil || json.Unmarshal(data, &f) != nil {
		return baseFailure{}
	}
	return f
}
