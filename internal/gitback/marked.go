package gitback

import (
	"errors"
	"slices"
	"strings"

	"github.com/go-git/go-git/v5/plumbing"
	"github.com/go-git/go-git/v5/plumbing/object"
	"github.com/go-git/go-git/v5/plumbing/storer"
)

// UnsentMarked tells where a write must go back to when the history of from
// ("" for HEAD) holds a commit the remote branch does not have whose message
// has a line starting with mark: the remote branch, or the parent of the
// deepest such commit when an unsent commit without the mark lies below it.
// "" when there is none. It reads only: no git process, no network.
// ponytail: a clone that diverged with no mark walks the history once per
// call; cache the merge base if such a clone ever becomes common.
func UnsentMarked(workdir, from, mark string) (string, error) {
	repo, err := openRepo(workdir)
	if err != nil {
		return "", err
	}
	branch, err := headBranch(repo, workdir)
	if err != nil {
		return "", err
	}
	remote, err := repo.Reference(plumbing.NewRemoteReferenceName(remoteName, branch), true)
	if errors.Is(err, plumbing.ErrReferenceNotFound) {
		return "", nil // nothing was ever sent: there is no branch to go back to
	}
	if err != nil {
		return "", err
	}
	start := plumbing.NewHash(from)
	if from == "" {
		head, err := repo.Head()
		if errors.Is(err, plumbing.ErrReferenceNotFound) {
			return "", nil
		}
		if err != nil {
			return "", err
		}
		start = head.Hash()
	}
	if start == remote.Hash() {
		return "", nil
	}
	theirs, err := repo.CommitObject(remote.Hash())
	if err != nil {
		return "", err
	}
	c, err := repo.CommitObject(start)
	if err != nil {
		return "", err
	}
	below, target, err := deepestMarked(c, theirs, mark)
	if err != nil {
		return "", err
	}
	if below != nil && target == below.Hash.String() {
		return remote.Hash().String(), nil
	}
	return target, nil
}

// deepestMarked walks first parents from c down to the first commit theirs has,
// below (nil when the walk ends at a root), and returns the parent of the last
// commit on the way whose message has a line starting with mark.
func deepestMarked(c, theirs *object.Commit, mark string) (below *object.Commit, target string, err error) {
	for {
		sent, err := c.IsAncestor(theirs)
		if err != nil || sent {
			return c, target, err
		}
		if c.NumParents() == 0 {
			return nil, target, nil
		}
		if strings.Contains("\n"+c.Message, "\n"+mark) {
			target = c.ParentHashes[0].String()
		}
		if c, err = c.Parent(0); err != nil {
			return nil, "", err
		}
	}
}

// CommitHasLine reports whether a commit of tip's history, down to since
// (exclusive), has line as a whole line of its message. A since that is not in
// that history, or "", searches all of it.
func CommitHasLine(workdir, tip, since, line string) (bool, error) {
	repo, err := openRepo(workdir)
	if err != nil {
		return false, err
	}
	c, err := repo.CommitObject(plumbing.NewHash(tip))
	if err != nil {
		return false, err
	}
	found := false
	err = object.NewCommitPreorderIter(c, nil, []plumbing.Hash{plumbing.NewHash(since)}).ForEach(func(c *object.Commit) error {
		if found = slices.Contains(strings.Split(c.Message, "\n"), line); found {
			return storer.ErrStop
		}
		return nil
	})
	return found, err
}
