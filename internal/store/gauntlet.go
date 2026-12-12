package store

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
)

// GauntletPass is one pass of the critic over a feature (F-0594): its number,
// the HEAD of the project repository it was recorded at, when, and the
// builder's notes for that pass alone.
type GauntletPass struct {
	N     int    `json:"n"`
	Head  string `json:"head"`
	At    string `json:"at"`
	Notes string `json:"notes"`
}

// GauntletHistory is content/gauntlet/<id>.json: the passes of one feature.
type GauntletHistory struct {
	ID     string         `json:"id"`
	Passes []GauntletPass `json:"passes"`
}

func gauntletDir(repoDir string) string { return filepath.Join(repoDir, "content", "gauntlet") }

// SaveGauntlet writes content/gauntlet/<id>.json atomically.
func SaveGauntlet(repoDir string, h GauntletHistory) error {
	return writeJSONFile(gauntletDir(repoDir), h.ID+".json", h)
}

// LoadGauntlet reads the history of feature id; ErrNotFound without a record.
func LoadGauntlet(repoDir, id string) (GauntletHistory, error) {
	var h GauntletHistory
	data, err := os.ReadFile(filepath.Join(gauntletDir(repoDir), id+".json"))
	if errors.Is(err, fs.ErrNotExist) {
		return h, fmt.Errorf("%w: gauntlet history %s", ErrNotFound, id)
	}
	if err != nil {
		return h, err
	}
	return h, json.Unmarshal(data, &h)
}
