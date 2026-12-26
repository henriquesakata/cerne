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

// DreamFromNotes is the From of a proposal of the pass over the notes (F-0724).
const DreamFromNotes = "notes"

// DreamProof is one piece of evidence of a notes proposal (F-0724): the file,
// the entity or the note it is in, and the words quoted from there. The note
// that already says the same as a repeated one is named with nothing quoted.
type DreamProof struct {
	File   string `json:"file,omitempty"`
	Entity string `json:"entity,omitempty"`
	Note   string `json:"note,omitempty"`
	Text   string `json:"text,omitempty"`
}

// DreamSide is one of the two sides of a "conflict" proposal (F-0735): who says
// it (a note, a decision or an instruction file) and the words quoted from
// there. Other is what the OTHER side becomes if this one holds: the new body
// of a note, with its gist and what it drops, or else the text a person would
// write in the decision or the file.
type DreamSide struct {
	ID      string   `json:"id"`
	Quote   string   `json:"quote"`
	Other   string   `json:"other"`
	Stake   string   `json:"stake,omitempty"` // what follows if this side holds
	Gist    string   `json:"gist,omitempty"`
	Removed []string `json:"removed,omitempty"`
	// Own is what THIS side becomes when each holds in one case (F-0740): its
	// text with that case. Set on both sides with the proposal's When, or on none.
	Own *DreamOwn `json:"own,omitempty"`
}

// DreamOwn is the text one side of a contradiction keeps with the case in which
// it holds: the new body of a note, with its gist and what it drops, or else
// what a person would write in the decision or the file.
type DreamOwn struct {
	Text    string   `json:"text"`
	Gist    string   `json:"gist,omitempty"`
	Removed []string `json:"removed,omitempty"`
}

// UnmarshalJSON reads a wrong shape as empty, so that an answer of a pass is
// not lost for it: the fourth answer is (F-0740).
func (o *DreamOwn) UnmarshalJSON(data []byte) error {
	type shape DreamOwn
	var v shape
	if json.Unmarshal(data, &v) == nil {
		*o = DreamOwn(v)
	}
	return nil
}

// DreamCheck is the check a "check" proposal asks for (F-0736): what it
// confirms, whether it is a test, a lint rule or a hook, the versioned file or
// folder it would go in, what it says on a failure and examples of each, one
// case per line. Warns: it says so and lets go on, instead of refusing.
type DreamCheck struct {
	Rule    string `json:"rule"`
	How     string `json:"how"`
	Where   string `json:"where"`
	Warns   bool   `json:"warns,omitempty"`
	Message string `json:"message"`
	Passes  string `json:"passes"`
	Fails   string `json:"fails"`
}

// DreamFired counts the delivered cards: Cards have a transcript, Matched of
// them ran a command or edited a file the condition calls, NoRecord have none.
type DreamFired struct {
	Cards    int `json:"cards"`
	Matched  int `json:"matched"`
	NoRecord int `json:"no_record"`
}

// DreamProposal is one change to the notes that a pass over the session
// transcripts (F-0618), or over the notes themselves (F-0724), proposes.
type DreamProposal struct {
	N        int            `json:"n"`
	Kind     string         `json:"kind"`
	Scope    string         `json:"scope"`
	Title    string         `json:"title,omitempty"`
	Target   string         `json:"target,omitempty"`
	Line     string         `json:"line,omitempty"`
	Text     string         `json:"text"`
	Reason   string         `json:"reason"`
	Count    int            `json:"count"`
	Sessions []string       `json:"sessions"`
	Excerpts []DreamExcerpt `json:"excerpts"`
	// Components a new note takes, as the proposal named them (F-0698); the
	// accept keeps only those the project uses.
	Components []string `json:"components,omitempty"`
	// The fields of the pass over the notes (F-0724), absent from a proposal of
	// the sessions: where it came from, why a note leaves (in-code, outdated,
	// duplicate), the evidence, what the new text drops, the new note's gist,
	// and the ReviewContentHash of each note it depends on when the pass read it.
	From       string            `json:"from,omitempty"`
	Why        string            `json:"why,omitempty"`
	Proof      []DreamProof      `json:"proof,omitempty"`
	Removed    []string          `json:"removed,omitempty"`
	Gist       string            `json:"gist,omitempty"`
	NoteHashes map[string]string `json:"note_hashes,omitempty"`
	// A "trigger" proposal of the pass over the notes (F-0732): the whole new
	// lists, nil for one that stays and empty for one that is cleared, and the
	// lists the pass read.
	NewWhen       *[]string `json:"new_when,omitempty"`
	NewComponents *[]string `json:"new_components,omitempty"`
	// The delivered cards that needed the note of a "trigger" proposal and did
	// not get it, and those that learned again what it says (F-0748).
	Missed    []string `json:"missed,omitempty"`
	Relearned []string `json:"relearned,omitempty"`
	// Where the new condition of a "trigger" proposal would have fired in the
	// past (F-0748); nil when the proposal gives none that a command or a file
	// calls.
	Fired *DreamFired `json:"fired,omitempty"`
	// A "runbook" proposal of a note that mixes a decision with a procedure
	// (F-0734): the text that stays as a note, shortened, with Gist its gist.
	// Title and Text are the runbook's.
	Keeps            string    `json:"keeps,omitempty"`
	WhenBefore       []string  `json:"when_before,omitempty"`
	ComponentsBefore []string  `json:"components_before,omitempty"`
	Status           string    `json:"status"`
	CreatedAt        time.Time `json:"created_at"`
	DecidedAt        time.Time `json:"decided_at,omitzero"`
	DecidedBy        string    `json:"decided_by,omitempty"`
	RejectReason     string    `json:"reject_reason,omitempty"`

	// A "conflict" proposal of the pass over the notes (F-0735): what the person
	// is asked and the two sides. Target holds only the sides that are notes.
	Question string      `json:"question,omitempty"`
	Settle   string      `json:"settle,omitempty"` // how to find out which side holds
	Sides    []DreamSide `json:"sides,omitempty"`
	// When is the case that decides which side holds, when each holds in one
	// (F-0740); "" without the fourth answer.
	When string `json:"when,omitempty"`

	// A "check" proposal of the pass over the notes (F-0736): Target is the
	// note and Proof quotes the rule in it.
	Check *DreamCheck `json:"check,omitempty"`

	// A "lessons" proposal (F-0752): Target is the component, Text the page.
	Lessons *DreamLessons `json:"lessons,omitempty"`
}

// DreamLessons is what the pass of a lessons page read: every card, when, and
// the hash of the page then in force, "" with none.
type DreamLessons struct {
	Cards []string  `json:"cards"`
	Until time.Time `json:"until"`
	Base  string    `json:"base,omitempty"`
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

// PersonalDreamStamp changes whenever the personal queue is written, "" while
// it has no file: the cerne ui watcher follows it, for that queue moves no HEAD
// (F-0723).
func PersonalDreamStamp(cacheDir string) string {
	fi, err := os.Stat(dreamPersonalPath(cacheDir))
	if err != nil {
		return ""
	}
	return fmt.Sprint(fi.ModTime().UnixNano(), fi.Size())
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

// ValidDreamDigestID reports whether id can be a machine or session file name.
func ValidDreamDigestID(id string) bool { return dreamDigestID.MatchString(id) }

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
// that cannot be read (a link, over the size cap, not JSON, a date out of line
// with its path, a folder that is not a machine id) is left out and named in
// bad, with its reason.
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
		switch {
		case m.Name() == skip:
			continue
		case !dreamMachineShape.MatchString(m.Name()):
			bad = append(bad, m.Name()+" (not a machine id)")
			continue
		case !m.IsDir():
			bad = append(bad, m.Name()+" (not a regular folder)")
			continue
		}
		files, err := os.ReadDir(filepath.Join(root, m.Name()))
		if err != nil {
			bad = append(bad, m.Name()+" (unreadable)")
			continue
		}
		for _, f := range files {
			name := m.Name() + "/" + f.Name()
			d, err := readDreamDigest(filepath.Join(root, m.Name(), f.Name()))
			switch {
			case err != nil:
				bad = append(bad, name+" ("+dreamDigestWhy(err)+")")
			case d.Machine != m.Name() || d.Session+".json" != f.Name():
				bad = append(bad, name+" (does not match its path)")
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

// ErrDreamDigestNotRegular: a digest that is a link or anything but a file.
var ErrDreamDigestNotRegular = errors.New("not a regular file")

// dreamMachineShape is exactly what domain.MachinePseudonym produces.
var dreamMachineShape = regexp.MustCompile(`^m-[0-9a-f]{8}$`)

func dreamDigestWhy(err error) string {
	switch {
	case errors.Is(err, ErrDreamDigestTooBig):
		return "over the size cap"
	case errors.Is(err, ErrDreamDigestNotRegular):
		return "not a regular file"
	}
	return "unreadable"
}

func readDreamDigest(path string) (d DreamDigest, err error) {
	info, err := os.Lstat(path)
	if err != nil {
		return d, err
	}
	if !info.Mode().IsRegular() {
		return d, ErrDreamDigestNotRegular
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
