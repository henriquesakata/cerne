package app

import (
	"errors"
	"fmt"
	"strings"

	"github.com/henriquesakata/cerne/internal/gitback"
	"github.com/henriquesakata/cerne/internal/store"
)

// dreamShareMaxRunes cuts a digest before it goes to the backend: a session's
// digest is a few KB, and one file must stay under store.DreamDigestMaxBytes
// (4 bytes a rune at the worst).
const dreamShareMaxRunes = 12000

// shareText is what leaves the machine for a session: the digest already
// redacted when the pass was built, redacted once more and cut. Never the
// transcript (F-0633).
func shareText(text string) string {
	text = RedactSecrets(text)
	if r := []rune(text); len(r) > dreamShareMaxRunes {
		return string(r[:dreamShareMaxRunes]) + "\n[cut]\n"
	}
	return text
}

// ShareDreamDigests writes to the backend, under dream/digests/<machine>/, the
// digest of each local session of the pass that is not there yet, in one
// commit, and returns how many it wrote. A PR summary and a digest that came
// from another machine are never written (F-0633).
func ShareDreamDigests(repoDir, projDir string, pass DreamPass) (int, error) {
	machine, ranBy := MachineActor(), EventActor()
	var fresh []store.DreamDigest
	for _, s := range pass.Sessions {
		if s.Machine != "" || strings.HasPrefix(s.ID, "pr:") || store.HasDreamDigest(repoDir, machine, s.ID) {
			continue
		}
		fresh = append(fresh, store.DreamDigest{Machine: machine, Session: s.ID, Date: s.Date, RanBy: ranBy, Text: shareText(s.Text)})
	}
	if len(fresh) == 0 {
		return 0, nil
	}
	err := MutateAndSnapshot(repoDir, projDir, func() (string, error) {
		for _, d := range fresh {
			if err := store.SaveDreamDigest(repoDir, d); err != nil {
				return "", err
			}
		}
		return fmt.Sprintf("cerne: dream digests of %s (%d)", machine, len(fresh)), nil
	})
	if err != nil {
		return 0, err
	}
	return len(fresh), nil
}

// AddRemoteDreamDigests adds to the pass the digests other machines shared,
// dated inside its window, as sessions that name their machine. It never
// fails: a backend that cannot be refreshed leaves it reading the clone as it
// is, and a digest that cannot be read is left out and named in RemoteWhy
// (F-0633).
func AddRemoteDreamDigests(pass *DreamPass, repoDir string) {
	var why []string
	if err := refreshBackend(repoDir); err != nil {
		why = append(why, "backend not refreshed: "+reasonOf(err))
	}
	got, bad, err := store.LoadDreamDigests(repoDir, MachineActor(), pass.Since, pass.Until)
	if err != nil {
		why = append(why, "digests unreadable: "+reasonOf(err))
	}
	have := map[string]bool{}
	for _, s := range pass.Sessions {
		have[s.ID] = true
	}
	for _, d := range got {
		if have[d.Session] || strings.TrimSpace(d.Text) == "" {
			continue // a session copied between machines counts once
		}
		have[d.Session] = true
		pass.Remote++
		pass.Sessions = append(pass.Sessions, DreamSession{ID: d.Session, Text: shareText(d.Text), Date: d.Date, Machine: d.Machine, RanBy: d.RanBy})
	}
	if len(bad) > 0 {
		pass.RemoteLeftOut = len(bad)
		why = append(why, "left out: "+strings.Join(bad, ", "))
	}
	pass.RemoteWhy = strings.Join(why, "; ")
}

// refreshBackend brings the clone up to origin when it is behind, so a pass
// sees the digests another machine pushed since this one last wrote.
func refreshBackend(repoDir string) error {
	return gitback.WithLock(gitback.LockPath(repoDir), func() error {
		base, err := gitback.HeadSHA(repoDir)
		if err != nil {
			return err
		}
		_, err = fastForwardToOrigin(nil, repoDir, base)
		return err
	})
}

// ForgetDreamDigests removes this machine's shared digests from the backend's
// current state, in one commit: one session's, or all when session is "". It
// returns the sessions removed; none is no commit. The history of the backend
// still holds what was removed (F-0633).
func ForgetDreamDigests(repoDir, projDir, session string) ([]string, error) {
	var gone []string
	err := mutateAndSnapshotLatest(repoDir, projDir, func() (string, error) {
		var err error
		if gone, err = store.DeleteDreamDigests(repoDir, MachineActor(), session); err != nil {
			return "", err
		}
		return fmt.Sprintf("cerne: dream forget %s (%d)", MachineActor(), len(gone)), nil
	})
	if errors.Is(err, gitback.ErrNothingToCommit) {
		return nil, nil
	}
	return gone, err
}
