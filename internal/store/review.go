package store

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
)

// reviewDirs maps a kind a review applies to onto its content directory.
var reviewDirs = map[string]string{"note": "notes", "runbook": "runbooks", "decision": "decisions", "reference": "references"}

// ReviewContentHash is the hash of what a reviewer read for entity id of kind
// (note, runbook, decision or, for F-0623, reference): the body and the errata. A missing file
// counts as empty, so the hash is stable for an entity with no errata.
func ReviewContentHash(repoDir, kind, id string) (string, error) {
	h := sha256.New()
	for _, p := range []string{
		filepath.Join(repoDir, "content", reviewDirs[kind], id+".md"),
		errataPath(repoDir, id),
	} {
		data, err := os.ReadFile(p)
		if err != nil && !errors.Is(err, fs.ErrNotExist) {
			return "", err
		}
		h.Write(data)
		h.Write([]byte{0})
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}
