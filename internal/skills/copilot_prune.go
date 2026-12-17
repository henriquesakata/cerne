package skills

import (
	"errors"
	"os"
	"path/filepath"
	"strings"

	"github.com/henriquesakata/cerne/internal/gitback"
	"github.com/henriquesakata/cerne/internal/hooks"
)

const githubSkills = ".github/skills"

// dupe is a managed skill folder left in .github/skills while Copilot reads
// .claude/skills: removable unless the project's git tracks it or a symlink
// reaches it, in which case note says the manual step.
type dupe struct {
	name, rel, note string
}

// copilotDupes lists the managed folders in .github/skills (the names of All()
// and Optional(), and learned-* with the managed marker) when Copilot's
// destination is .claude/skills. Other names are never listed (F-0630).
func copilotDupes(projDir string) []dupe {
	if copilotRelDir(projDir) != ".claude/skills" {
		return nil
	}
	entries, err := os.ReadDir(filepath.Join(projDir, filepath.FromSlash(githubSkills)))
	if err != nil {
		return nil
	}
	managed := map[string]bool{}
	for _, s := range All() {
		managed[s.Name] = true
	}
	for _, n := range optionalNames {
		managed[n] = true
	}
	var out []dupe
	var rels []string
	for _, e := range entries {
		rel := githubSkills + "/" + e.Name()
		if !managed[e.Name()] && !(strings.HasPrefix(e.Name(), learnedPrefix) && isManagedLearned(filepath.Join(projDir, filepath.FromSlash(rel)))) {
			continue
		}
		// Only a copy Copilot can read in .claude/skills makes this one a
		// duplicate: a skipped delivery there leaves it the only guide.
		if _, err := os.Stat(filepath.Join(projDir, ".claude", "skills", e.Name(), "SKILL.md")); err != nil {
			continue
		}
		d := dupe{name: e.Name(), rel: rel}
		if link := symlinkOnPath(projDir, rel); link != "" {
			d.note = link + " is a symlink — not removed through; delete " + rel + " by hand"
		}
		out = append(out, d)
		if d.note == "" {
			rels = append(rels, rel)
		}
	}
	tracked, err := gitback.Tracked(projDir, rels)
	switch {
	case errors.Is(err, gitback.ErrNotRepo):
	case err != nil:
		for i := range out {
			if out[i].note == "" {
				out[i].note = "cannot tell whether git tracks " + out[i].rel + " (" + err.Error() + ") — delete it by hand if it is a copy"
			}
		}
	default:
		for i := range out {
			for _, tr := range tracked {
				if tr == out[i].rel {
					out[i].note = out[i].rel + " is tracked by git — run `git rm -r " + out[i].rel + "` and commit; Copilot reads .claude/skills"
				}
			}
		}
	}
	return out
}

// copilotDuplicates names the removable duplicates, for Stale.
func copilotDuplicates(projDir string) []string {
	var out []string
	for _, d := range copilotDupes(projDir) {
		if d.note == "" {
			out = append(out, d.name)
		}
	}
	return out
}

// pruneCopilotDuplicates deletes the managed copies from .github/skills once
// Copilot reads .claude/skills, so no skill loads twice (F-0630). The folder
// itself stays: it marks Copilot as detected.
func pruneCopilotDuplicates(projDir string) []Result {
	var out []Result
	for _, d := range copilotDupes(projDir) {
		res := Result{Skill: d.name, Path: d.rel, Agent: hooks.ProviderCopilot, Status: StatusSkipped, Note: d.note}
		if d.note == "" {
			if err := os.RemoveAll(filepath.Join(projDir, filepath.FromSlash(d.rel))); err != nil {
				res.Note = "could not delete (" + err.Error() + ") — delete " + d.rel + " by hand"
			} else {
				res.Status = StatusRemoved
			}
		}
		out = append(out, res)
	}
	return out
}
