package app

import (
	"fmt"
	"os"
	"path/filepath"

	"github.com/henriquesakata/cerne/internal/lint"
	"github.com/henriquesakata/cerne/internal/project"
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
