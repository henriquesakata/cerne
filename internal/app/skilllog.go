package app

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"time"

	"github.com/henriquesakata/cerne/internal/skills"
)

// skillLogFile is an append-only ndjson at the cache root, like readlog.ndjson
// (F-0667): it stays on this machine, never in the backend.
const skillLogFile = "skilllog.ndjson"

// skillRecord is one line of the log: a Skill tool call ("call", with the
// skill name only, never its arguments, N-0191) or the skills a session was
// started with ("list").
type skillRecord struct {
	TS      time.Time            `json:"ts"`
	Session string               `json:"session"`
	Kind    string               `json:"kind"`
	Skill   string               `json:"skill,omitempty"`
	Listed  []skills.ListedSkill `json:"listed,omitempty"`
}

// RecordSkillCall appends one line for a Skill tool call. A session id that is
// not a safe file piece, or an empty name, writes nothing; every error is
// swallowed so the hook never changes its answer (N-0021).
// ponytail: the file grows without bound, like readlog.ndjson; rotate if it ever matters.
func RecordSkillCall(cacheDir string, now time.Time, session, skill string) {
	if skill == "" || safeSessionID(session) != nil {
		return
	}
	appendSkillRecord(cacheDir, skillRecord{TS: now.UTC(), Session: session, Kind: "call", Skill: skill})
}

// RecordSkillListing appends one line with the skills a session started with.
func RecordSkillListing(cacheDir string, now time.Time, session string, listed []skills.ListedSkill) {
	if safeSessionID(session) != nil {
		return
	}
	if listed == nil {
		listed = []skills.ListedSkill{}
	}
	appendSkillRecord(cacheDir, skillRecord{TS: now.UTC(), Session: session, Kind: "list", Listed: listed})
}

func appendSkillRecord(cacheDir string, r skillRecord) {
	line, err := json.Marshal(r)
	if err != nil {
		return
	}
	appendNDJSON(filepath.Join(cacheDir, skillLogFile), append(line, '\n'))
}

// readSkillLog is every valid line in file order; a torn line is skipped and a
// missing or unreadable log reads as empty.
func readSkillLog(cacheDir string) []skillRecord {
	raw, err := os.ReadFile(filepath.Join(cacheDir, skillLogFile))
	if err != nil {
		return nil
	}
	var out []skillRecord
	for _, l := range bytes.Split(raw, []byte("\n")) {
		var r skillRecord
		if json.Unmarshal(l, &r) == nil && !r.TS.IsZero() && (r.Kind == "call" || r.Kind == "list") {
			if r.Kind == "list" && r.Listed == nil {
				r.Listed = []skills.ListedSkill{}
			}
			out = append(out, r)
		}
	}
	return out
}
