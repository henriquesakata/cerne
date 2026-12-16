package store

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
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
