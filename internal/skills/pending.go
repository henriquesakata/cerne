package skills

import (
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/henriquesakata/cerne/internal/hooks"
	"github.com/henriquesakata/cerne/internal/project"
)

// InstructionsPath is the file behind one of the names Stale gives Copilot's
// instructions files, "" for any other name.
func InstructionsPath(name string) string {
	switch name {
	case "copilot instructions":
		return targets[hooks.ProviderCopilot].instructions
	case "copilot review instructions":
		return copilotReviewFile
	}
	return ""
}

// Pending is what InstallExcept to these agents would rewrite, create or
// delete, project-relative and slash-separated: the caller holds back the ones
// the project's git tracks (B-0183). Retired and duplicate folders are not
// listed: their removal already keeps a tracked one. It only reads.
func Pending(projDir string, agents ...hooks.Provider) []string {
	out := StaleFolders(projDir, agents...)
	if slices.Contains(agents, hooks.ProviderCopilot) {
		if CopilotInstructionsState(projDir) == hooks.FileDivergent {
			out = append(out, targets[hooks.ProviderCopilot].instructions)
		}
		if CopilotReviewState(projDir) == hooks.FileDivergent {
			out = append(out, copilotReviewFile)
		}
	}
	if !project.SuperpowersOff(projDir) {
		return out
	}
	roots := []string{".claude/skills"}
	for _, t := range targets {
		if t.skillsDir != "" {
			roots = append(roots, t.skillsDir)
		}
	}
	slices.Sort(roots)
	for _, root := range slices.Compact(roots) {
		for _, name := range optionalNames {
			if _, err := os.Lstat(filepath.Join(projDir, filepath.FromSlash(root), name)); err == nil {
				out = append(out, root+"/"+name)
			}
		}
	}
	return out
}

// LearnedPending is Pending for the learned-* folders: the ones SyncLearned or
// RemoveLearned would rewrite or delete.
func LearnedPending(projDir string, items []Learned) []string {
	on := project.LearnedSkills(projDir)
	want := map[string]string{}
	if on {
		want = WantLearned(items)
	}
	_, err := os.Stat(filepath.Join(projDir, ".claude", "skills"))
	claude := err == nil
	var out []string
	for _, root := range []string{".claude/skills", ".cursor/skills", githubSkills} {
		entries, _ := os.ReadDir(filepath.Join(projDir, filepath.FromSlash(root)))
		for _, e := range entries {
			if !e.IsDir() || !strings.HasPrefix(e.Name(), learnedPrefix) {
				continue
			}
			dir := filepath.Join(projDir, filepath.FromSlash(root), e.Name())
			body, wanted := want[e.Name()]
			pruned := root == ".cursor/skills" && claude // a second copy goes
			switch {
			case wanted && !pruned && sameFile(filepath.Join(dir, "SKILL.md"), body):
			case !wanted && !on && !isManagedLearned(dir):
			default:
				out = append(out, root+"/"+e.Name())
			}
		}
	}
	return out
}
