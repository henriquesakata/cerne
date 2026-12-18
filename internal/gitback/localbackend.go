package gitback

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"time"

	git "github.com/go-git/go-git/v5"
	"github.com/go-git/go-git/v5/config"
	"github.com/go-git/go-git/v5/plumbing"
	"github.com/go-git/go-git/v5/plumbing/transport"
	"github.com/go-git/go-git/v5/storage/memory"
)

// LocalBackendPath resolves a backend that is a filesystem path (absolute,
// relative to baseDir — the .cernerc directory —, ~/… or file://…) to an
// absolute path. A remote URL gives false (F-0643).
func LocalBackendPath(backend, baseDir string) (string, bool) {
	b := fileURLToPath(strings.TrimSpace(backend))
	if b == "" || !isLocalBackend(b) {
		return "", false
	}
	if !filepath.IsAbs(b) && !strings.HasPrefix(b, "~") {
		b = filepath.Join(baseDir, b)
	}
	return filepath.Clean(expandLocal(b)), true
}

// HasRemote reports whether the repository at repoPath (bare or not) has any
// remote configured. It reads the local config only: no network (F-0643).
func HasRemote(repoPath string) (bool, error) {
	repo, err := openRepo(repoPath)
	if err != nil {
		return false, err
	}
	remotes, err := repo.Remotes()
	return len(remotes) > 0, err
}

// RemoteRefs lists the refs of url without cloning it (name -> commit hex).
// An empty repository gives an empty map.
func RemoteRefs(url string) (map[string]string, error) {
	refs := map[string]string{}
	if netFastPath() {
		var out string
		err := runWithNetTimeout("ls-remote", func(ctx context.Context) error {
			cmd := newGitCmd(ctx, "", "ls-remote", url)
			cmd.WaitDelay = 2 * time.Second
			if err := finishGitCmd(cmd, []string{"ls-remote"}); err != nil {
				return err
			}
			out = builderText(cmd.Stdout)
			return nil
		})
		if err != nil {
			return nil, redactErr(wrapAuthHint(err, url), url)
		}
		for _, line := range strings.Split(out, "\n") {
			if sha, ref, ok := strings.Cut(strings.TrimSpace(line), "\t"); ok {
				refs[ref] = sha
			}
		}
		return refs, nil
	}
	auth, err := authFor(url)
	if err != nil {
		return nil, err
	}
	rem := git.NewRemote(memory.NewStorage(), &config.RemoteConfig{Name: remoteName, URLs: []string{url}})
	var list []*plumbing.Reference
	err = runWithNetTimeout("ls-remote", func(ctx context.Context) error {
		l, err := rem.ListContext(ctx, &git.ListOptions{Auth: auth})
		list = l
		return err
	})
	if errors.Is(err, transport.ErrEmptyRemoteRepository) {
		return refs, nil
	}
	if err != nil {
		return nil, redactErr(wrapAuthHint(err, url), url)
	}
	for _, r := range list {
		refs[r.Name().String()] = r.Hash().String()
	}
	return refs, nil
}

// pushAllSpecs are the only refs the backend move publishes: never --mirror,
// which forces and deletes.
var pushAllSpecs = []string{"refs/heads/*:refs/heads/*", "refs/tags/*:refs/tags/*"}

// PushAllTo pushes every branch and tag of the repository at srcRepo to url,
// without force: a destination with another history refuses (F-0643).
func PushAllTo(srcRepo, url string) error {
	if netFastPath() {
		err := gitRunNet(srcRepo, "push", append([]string{"push", "--porcelain", url}, pushAllSpecs...)...)
		if err != nil {
			err = withPushRuleHint(err, remoteText(err.Error()))
		}
		return redactErr(err, url)
	}
	repo, err := openRepo(srcRepo)
	if err != nil {
		return err
	}
	auth, err := authFor(url)
	if err != nil {
		return err
	}
	specs := make([]config.RefSpec, len(pushAllSpecs))
	for i, s := range pushAllSpecs {
		specs[i] = config.RefSpec(s)
	}
	rem := git.NewRemote(repo.Storer, &config.RemoteConfig{Name: remoteName, URLs: []string{url}})
	err = runWithNetTimeout("push", func(ctx context.Context) error {
		var side strings.Builder
		err := rem.PushContext(ctx, &git.PushOptions{RemoteName: remoteName, RefSpecs: specs, Auth: auth, Progress: &side})
		if err == nil || side.Len() == 0 {
			return err
		}
		return withPushRuleHint(errors.Join(err, errors.New(asRemoteLines(side.String()))), remoteText(side.String()))
	})
	if errors.Is(err, git.NoErrAlreadyUpToDate) {
		err = nil
	}
	return redactErr(wrapAuthHint(err, url), url)
}

// SetOriginURL points the origin remote of the clone at workdir to url.
func SetOriginURL(workdir, url string) error {
	repo, err := openRepo(workdir)
	if err != nil {
		return err
	}
	cfg, err := repo.Config()
	if err != nil {
		return err
	}
	rem, ok := cfg.Remotes[remoteName]
	if !ok {
		return os.ErrNotExist
	}
	rem.URLs = []string{url}
	return repo.SetConfig(cfg)
}

// SameBackend reports whether a and b name the same backend (the spellings of
// one remote, or one folder).
func SameBackend(a, b string) bool { return sameBackend(a, b) }

// LocalRefs lists the branches and tags of the repository at repoPath (name ->
// commit hex) from its own files: no process, no network.
func LocalRefs(repoPath string) (map[string]string, error) {
	repo, err := openRepo(repoPath)
	if err != nil {
		return nil, err
	}
	it, err := repo.References()
	if err != nil {
		return nil, err
	}
	refs := map[string]string{}
	err = it.ForEach(func(r *plumbing.Reference) error {
		if n := r.Name(); r.Type() == plumbing.HashReference && (n.IsBranch() || n.IsTag()) {
			refs[n.String()] = r.Hash().String()
		}
		return nil
	})
	return refs, err
}

// RedactURL drops the credentials of a backend URL, for anything printed.
func RedactURL(u string) string { return redactURL(u) }

// redactedError is err with the credentials of one URL taken out of its text;
// Unwrap keeps errors.Is and errors.As working on the cause.
type redactedError struct {
	msg string
	err error
}

func (e redactedError) Error() string { return e.msg }
func (e redactedError) Unwrap() error { return e.err }

// redactErr drops the credentials of url from err's message: git and go-git
// both echo the URL they were given, token included (F-0643).
func redactErr(err error, url string) error {
	if err == nil {
		return nil
	}
	msg := strings.ReplaceAll(err.Error(), url, redactURL(url))
	if _, rest, ok := strings.Cut(url, "://"); ok {
		if auth, _, _ := strings.Cut(rest, "/"); strings.Contains(auth, "@") {
			info := auth[:strings.LastIndex(auth, "@")+1]
			msg = strings.ReplaceAll(msg, info, "")
		}
	}
	return redactedError{msg, err}
}
