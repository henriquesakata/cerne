package cli

import (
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
		if _, err := os.Stat(p); err == nil {
			continue
		}
		switch {
		case strings.HasPrefix(rel, "docs/superpowers/specs/"):
			return "cerne holds this project's specs: " + rel + " would be a stray file. " +
				"Register it instead: cerne feature new \"<title>\" --file <spec.md> --facet <facet> --component <component> --capability <capability> --on-behalf \"<the human's words>\", " +
				"or cerne idea new \"<title>\" when it is not a feature yet."
		case strings.HasPrefix(rel, "docs/superpowers/plans/"):
			return "cerne holds this project's plans: " + rel + " would be a stray file. " +
				"Write the plan as plan.md under .docs/current/features/<id>-<slug>/ (cerne pull first), then cerne push."
		}
	}
	return ""
}
