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
	"github.com/henriquesakata/cerne/internal/store"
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
	sent     [][]byte // the texts the command was given (--file, stdin)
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
	app.DocsWritten = func(repoDir, parent string, paths []string) {
		r.mu.Lock()
		defer r.mu.Unlock()
		r.stageErr = errors.Join(r.stageErr, r.add(cmd, repoDir, parent, paths))
	}
	beforeFlush, beforeRead := renewNow, bodyRead
	renewNow = func() { r.flush(cmd) }
	bodyRead = func(text []byte) { r.sent = append(r.sent, text) }
	return func() {
		app.DocsWritten, renewNow, bodyRead = before, beforeFlush, beforeRead
		r.flush(cmd)
	}
}

// renewNow applies what the running command staged so far: a text about to say
// whether a .docs/ file is there calls it first.
var renewNow = func() {}

// bodyRead is told each text a command is given, by --file or stdin: the .docs/
// copy it came from is sent, even when what is stored differs (F-0805).
var bodyRead = func([]byte) {}

// pointAtCopies is app.PointAtCopies once what was written is under .docs/.
func pointAtCopies(projDir string, f store.Feature, text string) string {
	renewNow()
	return app.PointAtCopies(projDir, f, text)
}

// flush applies the staged documents and forgets them.
func (r *docsRenewal) flush(cmd *cobra.Command) {
	r.mu.Lock()
	defer r.mu.Unlock()
	err := r.stageErr
	if r.renewal != nil {
		left, applyErr := r.apply()
		err = errors.Join(err, applyErr)
		for _, rel := range left {
			fmt.Fprintf(cmd.ErrOrStderr(), "note: .docs/%s was left as it was, without what this command wrote: it has an edit not sent, or its text changed elsewhere since the last pull ('cerne pull' merges them)\n", rel)
		}
		r.renewal.Close()
	}
	r.renewal, r.stageErr = nil, nil
	if err != nil {
		fmt.Fprintf(cmd.ErrOrStderr(), "warning: the .docs/ copy was not renewed: %v; run cerne pull\n", err)
	}
}

// add stages the paths written to the clone at repoDir, which the caller has
// locked. A project never pulled, or another one's clone, is left alone.
func (r *docsRenewal) add(cmd *cobra.Command, repoDir, parent string, paths []string) error {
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
	var before func(string) ([]byte, bool, error)
	if len(r.sent) == 0 {
		before = func(path string) ([]byte, bool, error) { return gitback.FileBlobAt(repoDir, parent, path) }
	}
	return r.renewal.Add(repoDir, paths, before, cfg.DefaultScope, okf, manifest)
}

// renewLock is the lock apply takes; a test counts it.
var renewLock = gitback.WithLock

// apply puts what was staged under .docs/, under the lock a pull takes, and
// names the copies left for an edit not sent. A write of no document (a work's
// log, a feedback) waits for no lock.
func (r *docsRenewal) apply() (left []string, err error) {
	if manifest, err := project.LoadManifest(r.projDir); err != nil || r.renewal.Empty(manifest) {
		return nil, err
	}
	err = renewLock(gitback.LockPath(r.repoDir), func() error {
		manifest, err := project.LoadManifest(r.projDir)
		if err != nil {
			return err
		}
		before := maps.Clone(manifest)
		if left, err = r.renewal.Apply(filepath.Join(r.projDir, ".docs"), manifest, r.sent); err != nil {
			return err
		}
		if maps.Equal(before, manifest) {
			return nil
		}
		return project.SaveManifest(r.projDir, manifest)
	})
	return left, err
}
