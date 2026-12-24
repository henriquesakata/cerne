package app

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/henriquesakata/cerne/internal/skills"
)

// skillLogFile is an append-only ndjson at the cache root, like readlog.ndjson
// (F-0667): it stays on this machine, never in the backend.
const skillLogFile = "skilllog.ndjson"

// maxSkillName bounds a name at write: a longer one is not a skill's name
// (Claude Code caps them far lower) and is dropped, not truncated into a
// different skill.
const maxSkillName = 200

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
	if skill == "" || len(skill) > maxSkillName || safeSessionID(session) != nil {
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

// readSkillLog is every valid line from since on in file order, plus the time
// of the first valid line of the log (the report's LogSince); a torn line is
// skipped and a missing or unreadable log reads as empty. A line older than
// since is not decoded past its time, so a long log costs one cheap pass.
// ponytail: still a full scan of the file; an index or rotation if it ever matters.
func readSkillLog(cacheDir string, since time.Time) (first *time.Time, out []skillRecord) {
	raw, err := os.ReadFile(filepath.Join(cacheDir, skillLogFile))
	if err != nil {
		return nil, nil
	}
	for _, l := range bytes.Split(raw, []byte("\n")) {
		if first != nil {
			var h struct {
				TS time.Time `json:"ts"`
			}
			if json.Unmarshal(l, &h) == nil && h.TS.Before(since) {
				continue
			}
		}
		var r skillRecord
		if json.Unmarshal(l, &r) != nil || r.TS.IsZero() || (r.Kind != "call" && r.Kind != "list") || (r.Kind == "call" && r.Skill == "") {
			continue
		}
		if first == nil {
			ts := r.TS
			first = &ts
		}
		if r.TS.Before(since) {
			continue
		}
		r.Listed = slices.DeleteFunc(r.Listed, func(l skills.ListedSkill) bool { return l.Name == "" })
		if r.Kind == "list" && r.Listed == nil {
			r.Listed = []skills.ListedSkill{}
		}
		out = append(out, r)
	}
	return first, out
}

// SkillCount is one skill in the usage report: the sessions that listed it in
// the period, the calls it got, and what its listing costs (name plus
// description bytes, from the last listing; 0 for a skill called but never
// listed, such as a plugin's). Removed marks a skill listed in the period but
// not in its latest listing (F-0681): it no longer costs a session anything.
type SkillCount struct {
	Name     string `json:"name"`
	Scope    string `json:"scope"`
	ID       string `json:"id"`
	Sessions int    `json:"sessions"`
	Calls    int    `json:"calls"`
	Bytes    int    `json:"bytes"`
	Removed  bool   `json:"removed"`
}

// SkillStats is the Skills block of the usage report.
type SkillStats struct {
	// Sessions is how many sessions started in the period with a listing.
	Sessions int `json:"sessions"`
	// Skills: the listed and never called first (by bytes), then the called.
	Skills []SkillCount `json:"skills"`
	// Unused counts the listed and never called, removed ones aside;
	// UnusedBytes sums their bytes.
	Unused      int `json:"unused"`
	UnusedBytes int `json:"unused_bytes"`
	// LogSince is the first line of the log on this machine; nil without one.
	LogSince *time.Time `json:"log_since"`
	// Demote tells whether this build has `cerne skill demote`; the server fills it.
	Demote bool `json:"demote"`
}

// SkillUsage aggregates the skill log from since on. A session counts once per
// skill however often its start was logged (resume, compact).
func SkillUsage(cacheDir string, since time.Time) SkillStats {
	st := SkillStats{Skills: []SkillCount{}}
	by := map[string]*SkillCount{}
	seen := map[string]map[string]bool{} // skill -> sessions that listed it
	listed := map[string]bool{}
	last := map[string]time.Time{}  // skill -> time of the listing its bytes come from
	var latest []skills.ListedSkill // the period's latest listing (F-0681)
	var latestTS time.Time
	get := func(name string) *SkillCount {
		if by[name] == nil {
			by[name] = &SkillCount{Name: name}
		}
		return by[name]
	}
	first, recs := readSkillLog(cacheDir, since)
	st.LogSince = first
	for _, r := range recs {
		if r.Kind == "call" {
			get(r.Skill).Calls++
			continue
		}
		listed[r.Session] = true
		if !r.TS.Before(latestTS) {
			latest, latestTS = r.Listed, r.TS
		}
		inRecord := map[string]bool{}
		for _, l := range r.Listed {
			if inRecord[l.Name] { // project first: its row wins over the user's, and a root listed twice counts once
				continue
			}
			inRecord[l.Name] = true
			c := get(l.Name)
			if seen[l.Name] == nil {
				seen[l.Name] = map[string]bool{}
			}
			seen[l.Name][r.Session] = true
			if !r.TS.Before(last[l.Name]) {
				last[l.Name] = r.TS
				c.Bytes, c.Scope, c.ID = l.Bytes, l.Scope, l.ID
			}
		}
	}
	st.Sessions = len(listed)
	for name, c := range by {
		c.Sessions = len(seen[name])
		c.Removed = c.Sessions > 0 && !slices.ContainsFunc(latest, func(l skills.ListedSkill) bool { return l.Name == name })
		if c.Sessions > 0 && c.Calls == 0 && !c.Removed {
			st.Unused++
			st.UnusedBytes += c.Bytes
		}
		st.Skills = append(st.Skills, *c)
	}
	never := func(c SkillCount) bool { return c.Sessions > 0 && c.Calls == 0 }
	slices.SortFunc(st.Skills, func(a, b SkillCount) int {
		switch {
		case never(a) != never(b):
			if never(a) {
				return -1
			}
			return 1
		case never(a) && a.Bytes != b.Bytes:
			return b.Bytes - a.Bytes
		case a.Calls != b.Calls:
			return b.Calls - a.Calls
		}
		return strings.Compare(a.Name, b.Name)
	})
	return st
}
