package app

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"os"
	"path/filepath"

	"github.com/henriquesakata/cerne/internal/gitback"
	"github.com/henriquesakata/cerne/internal/lint"
	"github.com/henriquesakata/cerne/internal/project"
	"github.com/henriquesakata/cerne/internal/store"
)

// lintReuseFile holds, in the project cache, what the last lint read from each
// document (F-0777). It is recomputable, so it never goes to the backend.
const lintReuseFile = "lint-reuse.json"

// lintBuild identifies this cerne binary, the version of every rule: what
// another build kept is dropped, so changing a rule needs no number to bump.
var lintBuild = func() string {
	exe, err := os.Executable()
	if err != nil {
		return ""
	}
	st, err := os.Stat(exe)
	if err != nil {
		return ""
	}
	return fmt.Sprintf("%d.%d", st.Size(), st.ModTime().UnixNano())
}

// lintReuseAt is the folder of the file and the stamp it must carry; ok is
// false when there is nothing safe to key it by.
func lintReuseAt(cfg project.Config) (dir, stamp string, ok bool) {
	build := lintBuild()
	if build == "" || cfg.ProjectID == "" {
		return "", "", false
	}
	dir, err := project.CacheDir(cfg.ProjectID)
	if err != nil {
		return "", "", false
	}
	return dir, build + " " + cfg.Backend, true
}

// OpenLintReuse reads what the last lint of this project kept; nil, or empty,
// when there is nothing to reuse. It never fails: the lint computes instead.
func OpenLintReuse(cfg project.Config) *lint.Reuse {
	dir, stamp, ok := lintReuseAt(cfg)
	if !ok {
		return nil
	}
	data, _ := os.ReadFile(filepath.Join(dir, lintReuseFile))
	return lint.LoadReuse(data, stamp)
}

// SaveLintReuse writes what this run used, by rename: two runs at once leave a
// whole file. Best effort.
func SaveLintReuse(cfg project.Config, r *lint.Reuse) {
	dir, _, ok := lintReuseAt(cfg)
	if !ok || r == nil {
		return
	}
	if data, err := r.Encode(); err == nil {
		_ = project.WriteFileAtomic(dir, lintReuseFile, data)
	}
}

// BackendState names the files of the backend clone at repoDir: its commit
// plus the content of whatever it does not settle. git finds that without this
// process reading a document. "" when repoDir is not a clone, git fails or a
// file there can change unseen.
func BackendState(repoDir string) string {
	store.Forget() // what is read next belongs to this state
	if _, err := os.Stat(filepath.Join(repoDir, ".git")); err != nil {
		return "" // git would answer for a repository above it
	}
	head, err := gitback.HeadSHA(repoDir)
	if err != nil {
		return ""
	}
	changes, err := gitback.FilesAside(repoDir)
	if err != nil {
		return ""
	}
	h := sha256.New()
	fmt.Fprintf(h, "%s\n", head)
	for _, c := range changes {
		data, err := os.ReadFile(filepath.Join(repoDir, filepath.FromSlash(c.Path)))
		if err != nil && !c.Deleted {
			return ""
		}
		fmt.Fprintf(h, "%q %t %x\n", c.Path, c.Deleted, sha256.Sum256(data))
	}
	return hex.EncodeToString(h.Sum(nil))
}
