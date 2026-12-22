package skills

import "path/filepath"

// InstallBlocker says why `cerne skill install` would leave an agent's file rel
// as it is ("" when it writes it): the pointer docs by the rules of
// writePointer run without writing, a skill or instructions file when a symlink
// is on its path (F-0662).
func InstallBlocker(projDir, rel string) string {
	switch rel = filepath.ToSlash(rel); rel {
	case "AGENTS.md", "GEMINI.md":
		if r := writePointer(projDir, rel, "", true); r.Status == StatusSkipped {
			return rel + ": " + r.Note
		}
		return ""
	}
	if link := symlinkOnPath(projDir, rel); link != "" {
		return link + " is a symlink — not written through"
	}
	return ""
}
