package skills

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"github.com/henriquesakata/cerne/internal/hooks"
)

// copilotRel returns the project-relative skill dir and instructions path.
func copilotRel(projDir string) (skillDir, instructions string) {
	return copilotRelDir(projDir) + "/" + guideName, targets[hooks.ProviderCopilot].instructions
}

// CopilotSkillState compares the authoring skill under .github/skills with the
// embed: SKILL.md and every reference (hooks.FileOK / FileDivergent /
// FileMissing).
func CopilotSkillState(projDir string) string { return GuideState(projDir, hooks.ProviderCopilot) }

// GuideState compares the authoring skill in agent p's skills folder with the
// embed: SKILL.md and every reference (hooks.FileOK / FileDivergent /
// FileMissing).
func GuideState(projDir string, p hooks.Provider) string {
	s := authoringSkill()
	base := filepath.Join(GuideDir(projDir, p), guideName)
	if _, err := os.Stat(filepath.Join(base, "SKILL.md")); errors.Is(err, fs.ErrNotExist) {
		return hooks.FileMissing
	}
	if !sameFile(filepath.Join(base, "SKILL.md"), s.Content) {
		return hooks.FileDivergent
	}
	for _, r := range s.References {
		if !sameFile(filepath.Join(base, filepath.FromSlash(r.RelPath)), r.Content) {
			return hooks.FileDivergent
		}
	}
	return hooks.FileOK
}

// CopilotGuidePath is the project-relative path of the authoring guide Copilot
// reads (F-0630).
func CopilotGuidePath(projDir string) string {
	return copilotRelDir(projDir) + "/" + guideName + "/SKILL.md"
}

// PointerState reads agent p's pointer doc (AGENTS.md, GEMINI.md): no file or
// no cerne block is missing, a block that does not name the guide's path is
// divergent. An unreadable file fails open (ok).
func PointerState(projDir string, p hooks.Provider) string {
	t := targets[p]
	raw, err := os.ReadFile(filepath.Join(projDir, t.pointer))
	if errors.Is(err, fs.ErrNotExist) {
		return hooks.FileMissing
	}
	if err != nil {
		return hooks.FileOK
	}
	start, end, found, ok := scanBlock(raw)
	switch {
	case ok && !found:
		return hooks.FileMissing
	case ok && strings.Contains(string(raw[start:end]), "`"+t.skillsDir+"/"+guideName+"/SKILL.md`"):
		return hooks.FileOK
	}
	return hooks.FileDivergent
}

// CopilotInstructionsState compares .github/instructions/cerne.instructions.md
// with its render.
func CopilotInstructionsState(projDir string) string {
	rel, ins := copilotRel(projDir)
	return instructionsState(filepath.Join(projDir, filepath.FromSlash(ins)), copilotInstructions(rel+"/SKILL.md"))
}

// CopilotReviewState compares the code-review instructions file with its
// render (F-0639).
func CopilotReviewState(projDir string) string {
	return instructionsState(filepath.Join(projDir, filepath.FromSlash(copilotReviewFile)), copilotReviewInstructions())
}

func instructionsState(path, content string) string {
	if _, err := os.Stat(path); errors.Is(err, fs.ErrNotExist) {
		return hooks.FileMissing
	}
	if !sameFile(path, content) {
		return hooks.FileDivergent
	}
	return hooks.FileOK
}
