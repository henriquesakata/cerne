package skills

import (
	"path/filepath"
	"strings"
)

// InstallBlocker says why `cerne skill install` would leave an agent's file rel
// as it is ("" when it writes it): the pointer docs by the rules of
// writePointer run without writing, a skill or instructions file when a symlink
// is on its path (F-0662).
func InstallBlocker(projDir, rel string) string {
	rel = filepath.ToSlash(rel)
	pointer := rel == "AGENTS.md" || rel == "GEMINI.md"
	why := ""
	if pointer {
		r := writePointer(projDir, rel, "", true)
		if r.Status != StatusSkipped {
			return ""
		}
		why = r.Note
	}
	if link := symlinkOnPath(projDir, rel); link != "" {
		why = link + " is a symlink — not written through"
		if pointer {
			why += "; replace it with a regular file holding its contents"
		}
		return why
	}
	// A line added by hand has no cerne markers, so the row would stay broken:
	// the way out is a file the install can write.
	if before, _, found := strings.Cut(why, "; add this line"); found {
		return before + "; convert it to UTF-8"
	}
	return why
}
