package app

import (
	"slices"
	"strings"

	"github.com/henriquesakata/cerne/internal/gitback"
)

// requestMark starts the line of a commit message that carries the code of the
// queued request the commit applies (F-0806).
const requestMark = "Cerne-Request: "

// dropOrphan takes the clone at repoDir back to the remote branch when it holds
// an unsent commit of a queued request: its process died before the push, and
// the request, still in the queue, is applied again (F-0806). What is
// uncommitted stays. The caller holds the clone's lock.
func dropOrphan(repoDir string) error {
	to, err := gitback.UnsentMarked(repoDir, "", requestMark)
	if err != nil || to == "" {
		return err
	}
	head, err := gitback.HeadSHA(repoDir)
	if err != nil {
		return err
	}
	dirty, err := captureChanges(repoDir)
	if err != nil {
		return err
	}
	if err := offOrphan(repoDir, head, to, dirty); err != nil {
		return err
	}
	if err := gitback.ResetHard(repoDir, to); err != nil {
		return err
	}
	return writeChanges(repoDir, dirty)
}

// leaveOrphan is the base a caller's changes are reconciled over: base itself,
// or where to go back to when base is a queued request's unsent commit, whose
// event log lines then leave the changes read from it.
func leaveOrphan(repoDir, base string, changes []FileChange) (string, error) {
	if base == "" {
		return "", nil
	}
	to, err := gitback.UnsentMarked(repoDir, base, requestMark)
	if err != nil || to == "" {
		return base, err
	}
	return to, offOrphan(repoDir, base, to, changes)
}

// offOrphan rewrites, in changes authored on the commit from, each event log
// as the one of to plus the lines the change added: the lines from has and to
// does not are the dropped commit's and go nowhere.
func offOrphan(repoDir, from, to string, changes []FileChange) error {
	for i, ch := range changes {
		if ch.Deleted || !isAppendOnly(ch.Path) {
			continue
		}
		had, _, err := gitback.FileBlobAt(repoDir, from, ch.Path)
		if err != nil {
			return err
		}
		keep, _, err := gitback.FileBlobAt(repoDir, to, ch.Path)
		if err != nil {
			return err
		}
		dropped := strings.Split(string(had), "\n")
		kept := strings.Split(string(keep), "\n")
		added := slices.DeleteFunc(strings.Split(string(ch.Content), "\n"), func(l string) bool {
			return slices.Contains(dropped, l) && !slices.Contains(kept, l)
		})
		changes[i].Content = unionMergeNDJSON(nil, keep, []byte(strings.Join(added, "\n")))
	}
	return nil
}
