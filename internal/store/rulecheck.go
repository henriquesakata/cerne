package store

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// ruleChecksSubdir holds, per note, what another agent found when it tried to
// break the rule of a marked check (F-0754). A record of its own, never a field
// of the note: an older cerne that rewrites a note drops what it does not know
// (N-0134).
const ruleChecksSubdir = "entities/rule-checks"

// RuleAttempt is one try at breaking the rule without the check noticing.
type RuleAttempt struct {
	Tried   string `json:"tried"`
	Command string `json:"command"`
	Output  string `json:"output"`
	Caught  bool   `json:"caught"`
	// Bypass is the versioned file in which the try switched the check off,
	// where who reviews the diff sees it (F-0757); "" when the check was on.
	Bypass string `json:"bypass,omitempty"`
}

// Who wrote the mark, as a RuleCheck knows it.
const (
	MarkAuthorOther   = "other"   // known, and not who recorded the check
	MarkAuthorUnknown = "unknown" // the hooks did not see the mark being written
)

// RuleCheck is the last try at one marked file. It holds while the file and the
// note read as they did: FileHash and TextHash.
type RuleCheck struct {
	File       string        `json:"file"`
	FileHash   string        `json:"file_hash"`
	TextHash   string        `json:"text_hash"`
	Caught     bool          `json:"caught"` // every attempt with the check on was
	Attempts   []RuleAttempt `json:"attempts"`
	MarkAuthor string        `json:"mark_author"`
	At         time.Time     `json:"at"`
	By         string        `json:"by"`
	Session    string        `json:"session,omitempty"`
	Agent      string        `json:"agent,omitempty"`
	Provider   string        `json:"provider,omitempty"`
	Model      string        `json:"model,omitempty"`
	// BypassApart says Caught leaves out the attempts with a Bypass; false in a
	// record of before F-0757, where any attempt that went through counts.
	BypassApart bool `json:"bypass_apart,omitempty"`
}

// RuleChecks is the checks of one note, one per marked file.
type RuleChecks struct {
	ID     string      `json:"id"`
	Checks []RuleCheck `json:"checks"`
}

// Of returns the check of file, nil when there is none.
func (c RuleChecks) Of(file string) *RuleCheck {
	for i := range c.Checks {
		if c.Checks[i].File == file {
			return &c.Checks[i]
		}
	}
	return nil
}

// LoadRuleChecks reads the checks of note id; none recorded is no error.
func LoadRuleChecks(backendDir, id string) (RuleChecks, error) {
	c, err := loadEntity[RuleChecks](backendDir, ruleChecksSubdir, id)
	if errors.Is(err, ErrNotFound) {
		return RuleChecks{ID: id}, nil
	}
	return c, err
}

// RuleCheckedNotes are the notes with a check recorded; unreadable is none.
func RuleCheckedNotes(backendDir string) []string {
	files, _ := os.ReadDir(filepath.Join(backendDir, ruleChecksSubdir))
	var ids []string
	for _, f := range files {
		if id, ok := strings.CutSuffix(f.Name(), ".json"); ok {
			ids = append(ids, id)
		}
	}
	return ids
}

// SaveRuleCheck writes k as the check of its file, over the one before.
func SaveRuleCheck(backendDir, id string, k RuleCheck) error {
	c, err := LoadRuleChecks(backendDir, id)
	if err != nil {
		return err
	}
	if old := c.Of(k.File); old != nil {
		*old = k
	} else {
		c.Checks = append(c.Checks, k)
	}
	return saveEntity(backendDir, ruleChecksSubdir, id, c)
}
