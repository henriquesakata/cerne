package gitback

import (
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"

	billy "github.com/go-git/go-billy/v5"
	"github.com/go-git/go-billy/v5/osfs"
	git "github.com/go-git/go-git/v5"
	"github.com/go-git/go-git/v5/config"
	"github.com/go-git/go-git/v5/plumbing"
	"github.com/go-git/go-git/v5/plumbing/cache"
	"github.com/go-git/go-git/v5/plumbing/format/index"
	"github.com/go-git/go-git/v5/storage"
	"github.com/go-git/go-git/v5/storage/filesystem"
	"github.com/go-git/go-git/v5/storage/filesystem/dotgit"
)

const gitDirName = ".git"

// openRepo opens the git repository at dir, tolerating repos whose config
// declares extensions.worktreeConfig — which go-git refuses to open. The cause
// is a case mismatch in go-git: it lowercases the extension name to
// "worktreeconfig" but keys its allow-list as "worktreeConfig", so the match
// always fails and the open errors with "core.repositoryformatversion does not
// support extension: worktreeconfig". Parallel git worktrees (e.g. Claude
// Code's) set exactly that on the shared config, which would otherwise make
// every cerne command that touches such a repo fail (F-0075).
//
// The fast path is plain go-git. Only on the extension error do we rebuild the
// same filesystem storage with Config() wrapped to drop the extensions section
// before go-git validates it. Nothing is ever written back, so the user's real
// .git/config keeps the extension — cerne must never mutate the project's git
// config to work around this.
//
// Linked worktrees (".git" is a "gitdir:" file) skip the fast path entirely:
// go-git's PlainOpen leaks the commondir file handle it opens during
// resolution (dotGitCommonDirectory never closes it, go-git v5.19.1), and on
// Windows that leak keeps .git/worktrees/<name> locked by this process until
// the GC happens to finalize the orphaned file. portedStorage reads the same
// files and closes them.
//
// Every git open in this package routes through openRepo; TestNoRawPlainOpen
// guards that, so a new open site can't silently reintroduce the showstopper.
func openRepo(dir string) (*git.Repository, error) {
	if fi, err := os.Stat(filepath.Join(dir, gitDirName)); err == nil && !fi.IsDir() {
		return openPorted(dir)
	}
	repo, err := git.PlainOpenWithOptions(dir, &git.PlainOpenOptions{EnableDotGitCommonDir: true})
	if IsUnsupportedExtension(err) {
		return openPorted(dir)
	}
	if err != nil {
		return nil, err
	}
	if s, ok := repo.Storer.(*filesystem.Storage); ok {
		repo.Storer = skipHashStorer{s}
	}
	return repo, nil
}

// openPorted opens dir through portedStorage. Extension tolerance stays
// opt-in, mirroring openRepo's fast path: only when go-git refuses the config
// does the wrapper hide the extensions section (F-0075) — any other error
// surfaces unchanged.
func openPorted(dir string) (*git.Repository, error) {
	s, wt, err := portedStorage(dir)
	if err != nil {
		return nil, err
	}
	repo, err := git.Open(s, wt)
	if !IsUnsupportedExtension(err) {
		return repo, err
	}
	return git.Open(extensionTolerantStorer{s}, wt)
}

// IsUnsupportedExtension reports whether err is go-git refusing a repo for an
// extension it doesn't implement — in practice extensions.worktreeConfig set by
// parallel git worktrees. lockcmd uses the same classifier to choose its
// git-binary fallback for the docs.lock merge-driver config write.
func IsUnsupportedExtension(err error) bool {
	return errors.Is(err, git.ErrUnsupportedExtensionRepositoryFormatVersion) ||
		errors.Is(err, git.ErrUnknownExtension)
}

// extensionTolerantStorer is a storage.Storer whose Config() drops the
// extensions section, so git.Open's extension validation can't refuse the repo.
// Every other method delegates unchanged. gitback never calls SetConfig through
// it, so the on-disk config (extension included) is never rewritten.
type extensionTolerantStorer struct {
	storage.Storer
}

func (s extensionTolerantStorer) Config() (*config.Config, error) {
	cfg, err := s.Storer.Config()
	if err != nil {
		return nil, err
	}
	if cfg.Raw != nil {
		cfg.Raw.RemoveSection("extensions")
	}
	return cfg, nil
}

// skipHashStorer reads an index that git wrote without its checksum, which
// go-git refuses as "invalid checksum" (B-0175). index.skipHash, turned on by
// feature.manyFiles, leaves zeros in its place. Any other mismatch is still an
// error. It embeds the concrete storage so go-git keeps finding the optional
// interfaces it looks for (PackfileWriter and others).
type skipHashStorer struct {
	*filesystem.Storage
}

func (s skipHashStorer) Index() (*index.Index, error) {
	// go-git checks the checksum last, so idx is complete when only that failed.
	idx, err := s.Storage.Index()
	if errors.Is(err, index.ErrInvalidChecksum) && s.indexHasNoChecksum() {
		return idx, nil
	}
	return idx, err
}

func (s skipHashStorer) indexHasNoChecksum() bool {
	f, err := s.Filesystem().Open("index")
	if err != nil {
		return false
	}
	defer f.Close()
	var sum plumbing.Hash
	if _, err := f.Seek(-int64(len(sum)), io.SeekEnd); err != nil {
		return false
	}
	_, err = io.ReadFull(f, sum[:])
	return err == nil && sum.IsZero()
}

// portedStorage builds the same filesystem storage PlainOpenWithOptions would,
// porting go-git's own .git resolution (a real directory vs a linked-worktree
// "gitdir:" file, plus the worktree commondir) for the no-detect case cerne
// always uses — workdir is always an exact repo root. Unlike go-git's
// resolution it closes every file it reads (the leak openRepo routes around).
func portedStorage(dir string) (storage.Storer, billy.Filesystem, error) {
	wt := osfs.New(dir)
	fi, err := wt.Stat(gitDirName)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil, git.ErrRepositoryNotExists
		}
		return nil, nil, err
	}

	var dot billy.Filesystem
	if fi.IsDir() {
		dot, err = wt.Chroot(gitDirName)
	} else {
		dot, err = dotGitFileToFS(dir, wt)
	}
	if err != nil {
		return nil, nil, err
	}

	repoFS := dot
	common, err := commonDirFS(dot)
	if err != nil {
		return nil, nil, err
	}
	if common != nil {
		repoFS = dotgit.NewRepositoryFilesystem(dot, common)
	}

	return skipHashStorer{filesystem.NewStorage(repoFS, cache.NewObjectLRUDefault())}, wt, nil
}

// dotGitFileToFS resolves a linked worktree's .git file ("gitdir: <path>") to
// the real git directory filesystem. Ported from go-git's
// dotGitFileToOSFilesystem (the no-detect path).
func dotGitFileToFS(dir string, fs billy.Filesystem) (billy.Filesystem, error) {
	f, err := fs.Open(gitDirName)
	if err != nil {
		return nil, err
	}
	defer f.Close()

	b, err := io.ReadAll(f)
	if err != nil {
		return nil, err
	}
	const prefix = "gitdir: "
	line := string(b)
	if !strings.HasPrefix(line, prefix) {
		return nil, errors.New(".git file has no gitdir: prefix")
	}
	gitdir := strings.TrimSpace(strings.Split(line[len(prefix):], "\n")[0])
	if filepath.IsAbs(gitdir) {
		return osfs.New(gitdir), nil
	}
	return osfs.New(fs.Join(dir, gitdir)), nil
}

// commonDirFS resolves a worktree's shared git directory from its "commondir"
// file; nil when absent (a normal, non-worktree repo). Ported from go-git's
// dotGitCommonDirectory.
func commonDirFS(fs billy.Filesystem) (billy.Filesystem, error) {
	f, err := fs.Open("commondir")
	if os.IsNotExist(err) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	defer f.Close()

	b, err := io.ReadAll(f)
	if err != nil {
		return nil, err
	}
	if len(b) == 0 {
		return nil, nil
	}
	path := strings.TrimSpace(string(b))
	var common billy.Filesystem
	if filepath.IsAbs(path) {
		common = osfs.New(path)
	} else {
		common = osfs.New(filepath.Join(fs.Root(), path))
	}
	if _, err := common.Stat(""); err != nil {
		if os.IsNotExist(err) {
			return nil, git.ErrRepositoryIncomplete
		}
		return nil, err
	}
	return common, nil
}

// openProjectRepo opens the repository a project folder lives in, climbing to
// the nearest ancestor holding .git (B-0125: a .cernerc may sit in a subfolder
// of the repository). Only project-side readers use it; openRepo stays exact,
// so a backend cache clone never resolves to a parent repository.
func openProjectRepo(dir string) (*git.Repository, error) {
	for d := dir; ; {
		if _, err := os.Stat(filepath.Join(d, gitDirName)); err == nil {
			return openRepo(d)
		}
		up := filepath.Dir(d)
		if up == d {
			return openRepo(dir) // none found: the usual ErrRepositoryNotExists
		}
		d = up
	}
}
