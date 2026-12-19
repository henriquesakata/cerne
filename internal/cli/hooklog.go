package cli

import (
	"time"

	"github.com/henriquesakata/cerne/internal/app"
	"github.com/henriquesakata/cerne/internal/project"
)

// recordHook logs what a hook just handed the agent (F-0668): its size and
// the notes in it, never the text. Silent on any failure (N-0021).
func recordHook(dir string, in hookInput, format string, rec app.HookRecord) {
	if !deliversContext(format) || rec.Bytes <= 0 {
		return
	}
	cfg, projDir, err := project.LoadConfig(dir)
	if err != nil || !cloneIsOurs(cfg, projDir) { // F-0434: another backend's clone
		return
	}
	cacheDir, err := project.CacheDir(cfg.ProjectID)
	if err != nil {
		return
	}
	if p := rec.Parts; p != nil { // Other is the rest, so the parts add up to Bytes
		p.Other = max(0, rec.Bytes-(p.Rules+p.Work+p.Handoffs+p.Guide+p.Channel))
	}
	rec.Session, rec.TS = in.SessionID, time.Now()
	app.RecordHook(cacheDir, rec)
}
