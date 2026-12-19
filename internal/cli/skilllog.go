package cli

import (
	"encoding/json"
	"os"
	"time"

	"github.com/henriquesakata/cerne/internal/app"
	"github.com/henriquesakata/cerne/internal/project"
	"github.com/henriquesakata/cerne/internal/skills"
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
	cfg, projDir, err := project.LoadConfig(in.CWD)
	if err != nil || !cloneIsOurs(cfg, projDir) { // F-0434: a foreign clone gets nothing written
		return
	}
	cacheDir, err := project.CacheDir(cfg.ProjectID)
	if err != nil {
		return
	}
	if !claimToolUse(cacheDir, "skill-call", in) { // the plugin layer of the same call
		return
	}
	app.RecordSkillCall(cacheDir, time.Now(), in.SessionID, ti.Skill)
}

// recordSkillListing logs the skills the session started with, read from the
// project and user folders (F-0667). Silent on any failure.
func recordSkillListing(cfg project.Config, projDir, session string) {
	cacheDir, err := project.CacheDir(cfg.ProjectID)
	if err != nil {
		return
	}
	home, _ := os.UserHomeDir()
	app.RecordSkillListing(cacheDir, time.Now(), session, skills.Listed(projDir, home))
}
