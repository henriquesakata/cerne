package store

import (
	"cmp"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"
)

// Dream proposal statuses (F-0618).
const (
	DreamOpen     = "open"
	DreamAccepted = "accepted"
	DreamRejected = "rejected"
)

// DreamExcerpt is a piece of what a session said, with the session's id.
type DreamExcerpt struct {
	Session string `json:"session"`
	Text    string `json:"text"`
	// URL is the review comment's link when Session is a PR ("pr:<n>", F-0632).
	URL string `json:"url,omitempty"`
	// Machine is the anonymous id of the machine whose digest the excerpt
	// quotes, when it is not the one that ran the pass (F-0633).
	Machine string `json:"machine,omitempty"`
}

// DreamProposal is one change to the notes that a pass over the session
// transcripts proposes (F-0618).
type DreamProposal struct {
	N            int            `json:"n"`
	Kind         string         `json:"kind"`
	Scope        string         `json:"scope"`
	Title        string         `json:"title,omitempty"`
	Target       string         `json:"target,omitempty"`
	Line         string         `json:"line,omitempty"`
	Text         string         `json:"text"`
	Reason       string         `json:"reason"`
	Count        int            `json:"count"`
	Sessions     []string       `json:"sessions"`
	Excerpts     []DreamExcerpt `json:"excerpts"`
	Status       string         `json:"status"`
	CreatedAt    time.Time      `json:"created_at"`
	DecidedAt    time.Time      `json:"decided_at,omitzero"`
	DecidedBy    string         `json:"decided_by,omitempty"`
	RejectReason string         `json:"reject_reason,omitempty"`
}

func readDream(path string) ([]DreamProposal, error) {
	data, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var list []DreamProposal
	if err := json.Unmarshal(data, &list); err != nil {
		return nil, fmt.Errorf("%s: %w", filepath.Base(path), err)
	}
	slices.SortFunc(list, func(a, b DreamProposal) int { return a.N - b.N })
	return list, nil
}

func writeDream(path string, list []DreamProposal) error {
	list = slices.Clone(list)
	slices.SortFunc(list, func(a, b DreamProposal) int { return a.N - b.N })
	return writeJSONFile(filepath.Dir(path), filepath.Base(path), list)
}

func dreamProposalsPath(repoDir string) string {
	return filepath.Join(repoDir, "dream", "proposals.json")
}

func dreamPersonalPath(cacheDir string) string {
	return filepath.Join(cacheDir, "dream-personal.json")
}

// LoadDreamProposals reads dream/proposals.json sorted by n; a missing file
// is an empty queue.
func LoadDreamProposals(repoDir string) ([]DreamProposal, error) {
	return readDream(dreamProposalsPath(repoDir))
}

// SaveDreamProposals writes dream/proposals.json atomically, sorted by n.
func SaveDreamProposals(repoDir string, list []DreamProposal) error {
	return writeDream(dreamProposalsPath(repoDir), list)
}

// LoadPersonalDream reads the personal proposals kept in the project's local
// cache, never in the backend (F-0618).
func LoadPersonalDream(cacheDir string) ([]DreamProposal, error) {
	return readDream(dreamPersonalPath(cacheDir))
}

// SavePersonalDream writes them.
func SavePersonalDream(cacheDir string, list []DreamProposal) error {
	return writeDream(dreamPersonalPath(cacheDir), list)
}

// DreamDigest is the clean digest of one session, shared through the backend
// so a pass on another machine counts the session too (F-0633).
type DreamDigest struct {
	Machine string    `json:"machine"` // the anonymous id of F-0442, never a login or a host
	Session string    `json:"session"`
	Date    time.Time `json:"date"`   // when the session was written: the window is read from it
	RanBy   string    `json:"ran_by"` // the actor that ran the pass that shared it
	Text    string    `json:"text"`
}

// ErrDreamDigestID: a machine or session id that is not a plain file name.
var ErrDreamDigestID = errors.New("not a valid dream digest id")

// ErrDreamDigestTooBig: a shared digest over the size cap is not read.
var ErrDreamDigestTooBig = errors.New("dream digest over the size cap")

// DreamDigestMaxBytes caps one shared digest file, on write and on read.
const DreamDigestMaxBytes = 64 * 1024

var dreamDigestID = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]{0,127}$`)

func dreamDigestPath(repoDir, machine, session string) (string, error) {
	if !dreamDigestID.MatchString(machine) || !dreamDigestID.MatchString(session) {
		return "", fmt.Errorf("%w: %q / %q", ErrDreamDigestID, machine, session)
	}
	return filepath.Join(repoDir, "dream", "digests", machine, session+".json"), nil
}

// HasDreamDigest reports whether the backend already holds that digest.
func HasDreamDigest(repoDir, machine, session string) bool {
	p, err := dreamDigestPath(repoDir, machine, session)
	if err != nil {
		return false
	}
	_, err = os.Stat(p)
	return err == nil
}

// SaveDreamDigest writes dream/digests/<machine>/<session>.json.
func SaveDreamDigest(repoDir string, d DreamDigest) error {
	p, err := dreamDigestPath(repoDir, d.Machine, d.Session)
	if err != nil {
		return err
	}
	return writeJSONFile(filepath.Dir(p), filepath.Base(p), d)
}

// LoadDreamDigests reads the shared digests of every machine but skip, dated
// from since to until by the date in the record, never by file time. A file
// that cannot be read (over the size cap, not JSON, a date out of line with
// its path) is left out and named in bad.
func LoadDreamDigests(repoDir, skip string, since, until time.Time) (out []DreamDigest, bad []string, err error) {
	root := filepath.Join(repoDir, "dream", "digests")
	machines, err := os.ReadDir(root)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil, nil
	}
	if err != nil {
		return nil, nil, err
	}
	for _, m := range machines {
		if !m.IsDir() || m.Name() == skip {
			continue
		}
		files, err := os.ReadDir(filepath.Join(root, m.Name()))
		if err != nil {
			bad = append(bad, m.Name())
			continue
		}
		for _, f := range files {
			name := m.Name() + "/" + f.Name()
			d, err := readDreamDigest(filepath.Join(root, m.Name(), f.Name()))
			switch {
			case err != nil || d.Machine != m.Name() || d.Session+".json" != f.Name():
				bad = append(bad, name)
			case !d.Date.Before(since) && !d.Date.After(until):
				out = append(out, d)
			}
		}
	}
	slices.SortFunc(out, func(a, b DreamDigest) int {
		return cmp.Or(strings.Compare(a.Machine, b.Machine), strings.Compare(a.Session, b.Session))
	})
	return out, bad, nil
}

func readDreamDigest(path string) (d DreamDigest, err error) {
	info, err := os.Stat(path)
	if err != nil {
		return d, err
	}
	if info.Size() > DreamDigestMaxBytes {
		return d, ErrDreamDigestTooBig
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return d, err
	}
	return d, json.Unmarshal(data, &d)
}

// DeleteDreamDigests removes this machine's shared digests from the working
// tree: one session's, or all when session is "". It returns the sessions it
// removed; an absent digest is not an error.
func DeleteDreamDigests(repoDir, machine, session string) ([]string, error) {
	if !dreamDigestID.MatchString(machine) {
		return nil, fmt.Errorf("%w: %q", ErrDreamDigestID, machine)
	}
	dir := filepath.Join(repoDir, "dream", "digests", machine)
	if session != "" {
		p, err := dreamDigestPath(repoDir, machine, session)
		if err != nil {
			return nil, err
		}
		if err := os.Remove(p); errors.Is(err, fs.ErrNotExist) {
			return nil, nil
		} else if err != nil {
			return nil, err
		}
		return []string{session}, nil
	}
	files, err := os.ReadDir(dir)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var gone []string
	for _, f := range files {
		if err := os.Remove(filepath.Join(dir, f.Name())); err != nil {
			return gone, err
		}
		gone = append(gone, strings.TrimSuffix(f.Name(), ".json"))
	}
	return gone, nil
}
