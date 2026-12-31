package cli

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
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
				"Register it with cerne feature new \"<title>\" --file <spec.md>, plus " + provenanceHint + ". " + draftHint +
				" Add tags and a capability only if the project uses them (cerne tags, cerne capability list). " +
				"Or use cerne idea new \"<title>\" when it is not a feature yet."
		case hasPrefixFold(rel, "docs/superpowers/plans/"):
			return "cerne holds this project's plans: " + rel + " would be a stray file. " +
				"A plan belongs to an approved feature: register the feature first if it has no id (cerne feature new \"<title>\" --file <spec.md>, plus " + provenanceHint + "), " +
				"and get it approved (cerne next <id> says who does it; cerne feature approve <id> creates plan.md, unless the card needs no plan: a light feature, or a standard one under gates.plan = advanced). " +
				"Then cerne pull, edit .docs/current/features/<id>-<slug>/plan.md, and cerne push. " + draftHint
		}
	}
	return ""
}

// caseFoldFS is true where the disk is case-insensitive (macOS, Windows); a
// var so the test covers both branches.
var caseFoldFS = runtime.GOOS == "darwin" || runtime.GOOS == "windows"

// hasPrefixFold matches the prefix, ignoring case only on a case-insensitive
// disk, where Docs/Superpowers/ is the same folder.
func hasPrefixFold(s, prefix string) bool {
	if !caseFoldFS {
		return strings.HasPrefix(s, prefix)
	}
	return len(s) >= len(prefix) && strings.EqualFold(s[:len(prefix)], prefix)
}

// provenanceHint keeps an agent from inventing a human quote.
const provenanceHint = `--on-behalf "<the human's literal words>" when the human in this session asked for the work, or --origin agent when the idea is yours (never invent a quote)`

// draftHint says where the draft goes, since its only target was just denied.
const draftHint = "Write the draft outside docs/superpowers (a temp file) or pipe it on stdin."
