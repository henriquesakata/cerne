package cli

import (
	"errors"
	"fmt"
	"maps"
	"path/filepath"
	"sync"

	"github.com/spf13/cobra"

	"github.com/henriquesakata/cerne/internal/app"
	"github.com/henriquesakata/cerne/internal/gitback"
	"github.com/henriquesakata/cerne/internal/materialize"
	"github.com/henriquesakata/cerne/internal/project"
)

// renewingDocs makes every command under c end by renewing the .docs/ copy of
// what it wrote (F-0805), a command that fails after writing included.
func renewingDocs(c *cobra.Command) {
	for _, sub := range c.Commands() {
		if run := sub.RunE; run != nil {
			sub.RunE = func(cmd *cobra.Command, args []string) error {
				defer collectWrites(cmd)()
				return run(cmd, args)
			}
		}
		renewingDocs(sub)
	}
}

// docsRenewal is the .docs/ of one project being renewed.
type docsRenewal struct {
	mu       sync.Mutex
	projDir  string
	repoDir  string
	renewal  *materialize.Renewal
	stageErr error
}

// collectWrites stages what cmd writes; the returned func renews the local
// copies. The long-running servers are left out: nobody reads .docs/ from
// their end.
func collectWrites(cmd *cobra.Command) (renew func()) {
	if cmd.Name() == "ui" || cmd.Name() == "serve" || cmd.Name() == "mcp" {
		return func() {}
	}
	r := &docsRenewal{}
	before := app.DocsWritten
	app.DocsWritten = func(repoDir string, paths []string) {
		r.mu.Lock()
		defer r.mu.Unlock()
		r.stageErr = errors.Join(r.stageErr, r.add(cmd, repoDir, paths))
	}
	return func() {
		app.DocsWritten = before
		err := r.stageErr
		if r.renewal != nil {
			defer r.renewal.Close()
			err = errors.Join(err, r.apply())
		}
		if err != nil {
			fmt.Fprintf(cmd.ErrOrStderr(), "warning: the .docs/ copy was not renewed: %v; run cerne pull\n", err)
		}
	}
}

// add stages the paths written to the clone at repoDir, which the caller has
// locked. A project never pulled, or another one's clone, is left alone.
func (r *docsRenewal) add(cmd *cobra.Command, repoDir string, paths []string) error {
	dir, _ := cmd.Flags().GetString("dir")
	if dir == "" {
		dir = "."
	}
	cfg, projDir, err := project.LoadConfig(dir)
	if err != nil {
		return err
	}
	cacheDir, err := project.CacheDir(cfg.ProjectID)
	if err != nil || filepath.Join(cacheDir, "repo") != repoDir {
		return err
	}
	manifest, err := project.LoadManifest(projDir)
	if err != nil || len(manifest) == 0 {
		return err
	}
	if r.renewal == nil {
		r.renewal, r.projDir, r.repoDir = materialize.NewRenewal(), projDir, repoDir
	}
	_, okf := manifest["index.md"]
	return r.renewal.Add(repoDir, paths, cfg.DefaultScope, okf, manifest)
}

// renewLock is the lock apply takes; a test counts it.
var renewLock = gitback.WithLock

// apply puts what was staged under .docs/, under the lock a pull takes. A
// write of no document (a work's log, a feedback) waits for no lock.
func (r *docsRenewal) apply() error {
	if manifest, err := project.LoadManifest(r.projDir); err != nil || r.renewal.Empty(manifest) {
		return err
	}
	return renewLock(gitback.LockPath(r.repoDir), func() error {
		manifest, err := project.LoadManifest(r.projDir)
		if err != nil {
			return err
		}
		before := maps.Clone(manifest)
		if err := r.renewal.Apply(filepath.Join(r.projDir, ".docs"), manifest); err != nil {
			return err
		}
		if maps.Equal(before, manifest) {
			return nil
		}
		return project.SaveManifest(r.projDir, manifest)
	})
}
