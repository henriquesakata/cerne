package app

import (
	"encoding/json"
	"path/filepath"
	"time"
)

// hookLogFile is an append-only ndjson at the cache root, like calllog.ndjson
// (F-0668): it stays on this machine, never in the backend.
const hookLogFile = "hooklog.ndjson"

// Hook names in the log (F-0668).
const (
	HookSessionStart = "session-start"
	HookToolNotes    = "tool-notes"
	HookAfterNotes   = "after-notes"
	HookPromptNotes  = "prompt-notes"
	HookGate         = "gate"
	HookStop         = "stop"
	HookSubagent     = "subagent"
	HookBind         = "bind"
	HookProvenance   = "provenance"
)

// HookParts splits a session-start block by where its bytes come from; Other
// is the rest, so the parts always add up to the record's Bytes.
type HookParts struct {
	Rules    int `json:"rules,omitempty"`
	Work     int `json:"work,omitempty"`
	Handoffs int `json:"handoffs,omitempty"`
	Guide    int `json:"guide,omitempty"`
	Channel  int `json:"channel,omitempty"`
	Other    int `json:"other,omitempty"`
}

// HookRecord is one text a hook handed the agent: its size and the notes in
// it, never the text itself.
type HookRecord struct {
	TS      time.Time  `json:"ts"`
	Session string     `json:"session,omitempty"`
	Hook    string     `json:"hook"`
	Event   string     `json:"event"`
	Bytes   int        `json:"bytes"`
	Parts   *HookParts `json:"parts,omitempty"`
	Notes   []string   `json:"notes,omitempty"`
}

// RecordHook appends one line for a hook that handed the agent text. It writes
// nothing for an empty text and swallows every error: the log never changes
// what the hook answers (N-0021).
// ponytail: the file grows without bound, like calllog.ndjson; rotate if it ever matters.
func RecordHook(cacheDir string, rec HookRecord) {
	if rec.Bytes <= 0 || rec.Hook == "" {
		return
	}
	rec.TS = rec.TS.UTC()
	line, err := json.Marshal(rec)
	if err != nil {
		return
	}
	appendNDJSON(filepath.Join(cacheDir, hookLogFile), append(line, '\n'))
}
