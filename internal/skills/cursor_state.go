package skills

import "github.com/henriquesakata/cerne/internal/hooks"

// CursorSkillState compares the authoring skill under .cursor/skills with the
// embed: SKILL.md and every reference (hooks.FileOK / FileDivergent / FileMissing).
func CursorSkillState(projDir string) string { return GuideState(projDir, hooks.ProviderCursor) }
