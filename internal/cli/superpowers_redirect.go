package cli

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
)

// superpowersRedirect returns the deny reason when one of paths is a file that
// does not exist yet under docs/superpowers/specs/ or docs/superpowers/plans/
// of projDir (F-0540), and "" otherwise. Existing files stay editable.
func superpowersRedirect(projDir string, paths []string) string {
	for _, p := range paths {
		rel, err := filepath.Rel(projDir, p)
		if err != nil {
			continue
		}
		rel = filepath.ToSlash(rel)
		if _, err := os.Stat(p); !errors.Is(err, fs.ErrNotExist) {
			continue // exists, or unknown (fail-open, N-0021)
		}
		switch {
		case hasPrefixFold(rel, "docs/superpowers/specs/"):
			return "cerne holds this project's specs: " + rel + " would be a stray file. " +
				"Register it with cerne feature new \"<title>\" --file <spec.md>, plus " + provenanceHint + ". " +
				"Add tags and a capability only if the project uses them (cerne tags, cerne capability list). " +
				"Or use cerne idea new \"<title>\" when it is not a feature yet."
		case hasPrefixFold(rel, "docs/superpowers/plans/"):
			return "cerne holds this project's plans: " + rel + " would be a stray file. " +
				"Plans live in the feature. Register the feature first if it has no id (cerne feature new \"<title>\" --file <spec.md>, plus " + provenanceHint + "). " +
				"Then cerne pull, write .docs/current/features/<id>-<slug>/plan.md, and cerne push."
		}
	}
	return ""
}

// hasPrefixFold matches the prefix ignoring case: macOS and Windows disks are
// case-insensitive, so Docs/Superpowers/ is the same folder there.
func hasPrefixFold(s, prefix string) bool {
	return len(s) >= len(prefix) && strings.EqualFold(s[:len(prefix)], prefix)
}

// provenanceHint keeps an agent from inventing a human quote.
const provenanceHint = `--on-behalf "<the human's literal words>" when a person asked for it, or --origin agent when the idea is yours (never invent a quote)`
