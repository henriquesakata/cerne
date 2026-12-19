package cli

import (
	"encoding/json"
	"time"

	"github.com/henriquesakata/cerne/internal/app"
	"github.com/henriquesakata/cerne/internal/project"
)

// recordSkillCall logs a Claude Code Skill tool call (F-0667): hour, session
// and skill name. The call's args can carry the user's text and are never read
// (N-0191). Any failure is silence (N-0021).
func recordSkillCall(in hookInput) {
	var ti struct {
		Skill string `json:"skill"`
	}
	if json.Unmarshal(in.ToolInput, &ti) != nil || ti.Skill == "" {
		return
	}
	cfg, _, err := project.LoadConfig(in.CWD)
	if err != nil {
		return
	}
	cacheDir, err := project.CacheDir(cfg.ProjectID)
	if err != nil {
		return
	}
	app.RecordSkillCall(cacheDir, time.Now(), in.SessionID, ti.Skill)
}
