package app

import (
	"bytes"
	"encoding/json"
	"math"
	"os"
	"path/filepath"
	"sort"
	"time"

	"github.com/henriquesakata/cerne/internal/stats"
	"github.com/henriquesakata/cerne/internal/telemetry"
)

// hookLogFile is an append-only ndjson at the cache root, like calllog.ndjson
// (F-0668): it stays on this machine, never in the backend.
const hookLogFile = "hooklog.ndjson"

// Hook names in the log (F-0668).
const (
	HookSessionStart = "session-start"
	HookToolNotes    = "tool-notes"
	HookAfterNotes   = "after-notes"
	HookRequestNotes = "prompt-notes" // not HookPromptNotes: the prompt-builder guard matches "Prompt"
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
	Project  int `json:"project,omitempty"`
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
	// Millis is how long the process had run when it handed the text over, or
	// when it ended with none (F-0805); absent on a line written before.
	Millis int `json:"ms,omitempty"`
	// Version and Measures are as in a CallRecord, up to the same instant.
	Version  string              `json:"version,omitempty"`
	Measures *telemetry.Measures `json:"measures,omitempty"`
}

// slowHookMillis is from how long a run that handed over nothing is kept.
const slowHookMillis = 1000

// RecordHook appends one line for a hook that handed the agent text, or one
// that took 1 s or more and handed over none (F-0805), which is no delivery.
// It writes nothing for any other empty text and swallows every error: the log never changes
// what the hook answers (N-0021).
// ponytail: the file grows without bound, like calllog.ndjson; rotate if it ever matters.
func RecordHook(cacheDir string, rec HookRecord) {
	if rec.Hook == "" || rec.Bytes <= 0 && rec.Millis < slowHookMillis {
		return
	}
	rec.TS = rec.TS.UTC()
	line, err := json.Marshal(rec)
	if err != nil {
		return
	}
	appendNDJSON(filepath.Join(cacheDir, hookLogFile), append(line, '\n'))
}

// HookStat is one hook (or one part of the start block) over a period: in how
// many sessions it spoke, the median and maximum bytes per session, the total
// and how many of its lines had no session.
type HookStat struct {
	Name      string `json:"name"`
	Sessions  int    `json:"sessions"`
	Median    int    `json:"median"`
	Max       int    `json:"max"`
	Total     int    `json:"total"`
	NoSession int    `json:"no_session"`
}

// HookStats is the hook log over a period (F-0668): the same numbers over the
// sum of all hooks per session, then one row per hook and one per part of the
// session-start block. Hooks and Parts are never nil.
type HookStats struct {
	Sessions  int        `json:"sessions"`
	Median    int        `json:"median"`
	Max       int        `json:"max"`
	Total     int        `json:"total"`
	NoSession int        `json:"no_session"`
	Hooks     []HookStat `json:"hooks"`
	Parts     []HookStat `json:"parts"`
	// LogSince is the first line of the log on this machine; nil without one.
	LogSince *time.Time `json:"log_since"`
}

// hookBytes sums bytes per session; lines without one only reach the total.
type hookBytes struct {
	bySession map[string]int
	total     int
	noSession int
}

func (h *hookBytes) add(sess string, n int) {
	if h.bySession == nil {
		h.bySession = map[string]int{}
	}
	h.total += n
	if sess == "" {
		h.noSession++
		return
	}
	h.bySession[sess] += n
}

func (h *hookBytes) stat(name string) HookStat {
	st := HookStat{Name: name, Sessions: len(h.bySession), Total: h.total, NoSession: h.noSession}
	var v []float64
	for _, n := range h.bySession {
		v = append(v, float64(n))
		st.Max = max(st.Max, n)
	}
	st.Median = int(math.Round(stats.Median(v)))
	return st
}

// partNames is the order the start block's parts come in.
var partNames = []string{"rules", "work", "handoffs", "guide", "channel", "other"}

func (p HookParts) sizes() []int {
	return []int{p.Rules, p.Work, p.Handoffs, p.Guide, p.Channel, p.Other}
}

// HookUsage aggregates the hook log from since on. A torn line is skipped and
// a missing or unreadable log reads as empty.
func HookUsage(cacheDir string, since time.Time) HookStats {
	st := HookStats{Hooks: []HookStat{}, Parts: []HookStat{}}
	var all hookBytes
	hooks := map[string]*hookBytes{}
	parts := make([]hookBytes, len(partNames))
	raw, _ := os.ReadFile(filepath.Join(cacheDir, hookLogFile))
	for _, l := range bytes.Split(raw, []byte("\n")) {
		var r HookRecord
		if json.Unmarshal(l, &r) != nil || r.TS.IsZero() || r.Bytes <= 0 { // an empty run is no delivery
			continue
		}
		if st.LogSince == nil {
			ts := r.TS
			st.LogSince = &ts
		}
		if r.TS.Before(since) {
			continue
		}
		all.add(r.Session, r.Bytes)
		if hooks[r.Hook] == nil {
			hooks[r.Hook] = &hookBytes{}
		}
		hooks[r.Hook].add(r.Session, r.Bytes)
		if r.Hook == HookSessionStart && r.Parts != nil {
			for i, n := range r.Parts.sizes() {
				if n > 0 {
					parts[i].add(r.Session, n)
				}
			}
		}
	}
	top := all.stat("")
	st.Sessions, st.Median, st.Max, st.Total, st.NoSession = top.Sessions, top.Median, top.Max, top.Total, top.NoSession
	for name, h := range hooks {
		st.Hooks = append(st.Hooks, h.stat(name))
	}
	sort.Slice(st.Hooks, func(i, j int) bool {
		if a, b := st.Hooks[i], st.Hooks[j]; a.Total != b.Total {
			return a.Total > b.Total
		}
		return st.Hooks[i].Name < st.Hooks[j].Name
	})
	for i, name := range partNames {
		if parts[i].total > 0 {
			st.Parts = append(st.Parts, parts[i].stat(name))
		}
	}
	return st
}
