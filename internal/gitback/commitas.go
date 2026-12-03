package gitback

import (
	"errors"
	"fmt"
)

// CommitAs is whose identity the commits cerne writes carry (F-0557).
type CommitAs int

const (
	// AsCerne is the fixed, unsigned "cerne" <cerne@local>: the default, so
	// no personal email reaches a shared backend.
	AsCerne CommitAs = iota
	// AsUser is the user.name and user.email of the git config, signed by
	// git per commit.gpgsign, gpg.format and user.signingkey — for a host that
	// requires verified signatures. Only the git binary signs, so it needs one.
	AsUser
)

// ErrNoCommitIdentity: AsUser was asked, but there is no git binary to commit
// with, or the git config seen from the repository has no user.email.
var ErrNoCommitIdentity = errors.New("cannot commit as the git user")

// commitAsSection/commitAsKey hold the choice in the backend clone's own
// .git/config ([cerne] commitas = user): the app layer syncs it from .cernerc
// before every write (SetCommitAs), so the commit primitives keep their
// signatures and read it here.
const (
	commitAsSection = "cerne"
	commitAsKey     = "commitas"
)

// SetCommitAs records as in repoDir's own git config, writing only when the
// stored choice differs. AsCerne removes the key, so a clone that never opted
// in keeps a config byte for byte as before.
func SetCommitAs(repoDir string, as CommitAs) error {
	cur, err := commitAsOf(repoDir)
	if err != nil {
		return err
	}
	if cur == as {
		return nil
	}
	repo, err := openRepo(repoDir)
	if err != nil {
		return err
	}
	cfg, err := repo.Config()
	if err != nil {
		return err
	}
	sec := cfg.Raw.Section(commitAsSection)
	if as == AsUser {
		sec.SetOption(commitAsKey, "user")
	} else {
		sec.RemoveOption(commitAsKey)
		if len(sec.Options) == 0 && len(sec.Subsections) == 0 {
			cfg.Raw.RemoveSection(commitAsSection)
		}
	}
	return repo.SetConfig(cfg)
}

// commitAsOf reads the choice SetCommitAs stored in repoDir's git config.
func commitAsOf(repoDir string) (CommitAs, error) {
	repo, err := openRepo(repoDir)
	if err != nil {
		return AsCerne, err
	}
	cfg, err := repo.Config()
	if err != nil {
		return AsCerne, err
	}
	if cfg.Raw.Section(commitAsSection).Option(commitAsKey) == "user" {
		return AsUser, nil
	}
	return AsCerne, nil
}

// requireUserIdentity refuses AsUser where it cannot be honored: no git binary
// (go-git does not sign with every key type, and cerne does not reimplement
// signing), or no user.email as git resolves it in workdir — git would
// otherwise invent one from the host name and the host would reject it later.
func requireUserIdentity(workdir string) error {
	if gitBin() == "" {
		return fmt.Errorf("%w: git.commit_as = \"user\" needs the git binary, and none was found", ErrNoCommitIdentity)
	}
	email, err := gitRun(workdir, "config", "user.email")
	if err != nil && !exitedWith(err, 1) { // exit 1 = the key is unset
		return err
	}
	if email == "" {
		return fmt.Errorf("%w: git config has no user.email for %s; set it globally (git config --global user.email ...) "+
			"or in this repository (git -C %s config user.email ...) — an includeIf by directory does not reach cerne's cache clone",
			ErrNoCommitIdentity, workdir, workdir)
	}
	return nil
}

// commitArgs are the `git commit` arguments for as. AsCerne is byte for byte
// what cerne always ran: the fixed identity and --no-gpg-sign, which keeps a
// user's own commit.gpgsign (and its pinentry) out of cerne's commits.
func commitArgs(as CommitAs, msg string) []string {
	if as == AsUser {
		return []string{"commit", "--no-verify", "-m", msg}
	}
	return []string{
		"-c", "user.name=cerne", "-c", "user.email=cerne@local",
		"commit", "--no-verify", "--no-gpg-sign", "-m", msg,
	}
}
