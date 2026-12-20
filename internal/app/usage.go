package app

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/henriquesakata/cerne/internal/store"
)

// usageKinds are the knowledge kinds the report counts.
var usageKinds = []string{"note", "reference", "runbook", "decision", "research"}

// topNotes is how many of the most delivered notes the report keeps.
const topNotes = 10

// ActorCount splits a count between agents and humans.
type ActorCount struct {
	Agent int `json:"agent"`
	Human int `json:"human"`
}

// KnowledgeUsage is the knowledge the backend's event log says entered in the
// period, by kind and actor, with the corrections and the checks (F-0590).
type KnowledgeUsage struct {
	Created    map[string]ActorCount `json:"created"`
	Superseded int                   `json:"superseded"`
	Kept       int                   `json:"kept"`
	// Total is every knowledge entity ever created, any period.
	Total int `json:"total"`
}

// NoteCount is one note and how many times it reached an agent in the period.
type NoteCount struct {
	ID    string `json:"id"`
	Title string `json:"title"`
	Count int    `json:"count"`
}

// NoteUsage is the note delivery side of the report.
type NoteUsage struct {
	TopDelivered []NoteCount `json:"top_delivered"`
	Undelivered  int         `json:"undelivered"`
}

// UsageReport is GET /api/usage: one block per source, so a new source adds a
// block without touching the others.
type UsageReport struct {
	Days      int            `json:"days"`
	Since     time.Time      `json:"since"`
	Knowledge KnowledgeUsage `json:"knowledge"`
	Queries   QueryStats     `json:"queries"`
	Notes     NoteUsage      `json:"notes"`
	Calls     CallStats      `json:"calls"`
	Hooks     HookStats      `json:"hooks"`
	Skills    SkillStats     `json:"skills"`
	Tools     ToolStats      `json:"tools"`
}

// Usage reports the last days of agent use of the knowledge base: the
// backend's event log, this machine's query, note delivery and call logs.
func Usage(repoDir, cacheDir string, now time.Time, days int) (UsageReport, error) {
	since := now.Add(-time.Duration(days) * 24 * time.Hour)
	events, err := store.ReadEvents(repoDir)
	if err != nil {
		return UsageReport{}, err
	}
	notes, err := store.LoadAllNotes(repoDir)
	if err != nil {
		return UsageReport{}, err
	}
	k := KnowledgeUsage{Created: map[string]ActorCount{}}
	for _, kind := range usageKinds {
		k.Created[kind] = ActorCount{}
	}
	for _, ev := range events {
		kind, action, _ := strings.Cut(ev.Type, ".")
		if _, ok := k.Created[kind]; !ok {
			continue
		}
		if action == "created" {
			k.Total++
		}
		if ev.At.Before(since) {
			continue
		}
		switch action {
		case "created":
			c := k.Created[kind]
			if isAgentActor(ev.Actor) {
				c.Agent++
			} else {
				c.Human++
			}
			k.Created[kind] = c
		case "superseded":
			k.Superseded++
		case "kept":
			k.Kept++
		}
	}
	q := QueryUsage(cacheDir, since)
	q.Unread, q.UnreadOutside, q.TopUnread = unreadSearches(cacheDir, since, now)
	q.SynonymPairs = synonymPairs(cacheDir, notes, since, q.TopNoResult)
	return UsageReport{
		Days:      days,
		Since:     since,
		Knowledge: k,
		Queries:   q,
		Notes:     NoteUsage{TopDelivered: deliveredSince(cacheDir, since, notes), Undelivered: len(UndeliveredNoteIDs(cacheDir, notes))},
		Calls:     CallUsage(cacheDir, since),
		Hooks:     HookUsage(cacheDir, since),
		Skills:    SkillUsage(cacheDir, since),
		Tools:     ToolUsage(cacheDir, since),
	}, nil
}

// deliveredSince ranks the notes by deliveries from since on, most first;
// never nil.
func deliveredSince(cacheDir string, since time.Time, notes []store.Note) []NoteCount {
	count := map[string]int{}
	if raw, err := os.ReadFile(filepath.Join(cacheDir, deliveryFile)); err == nil {
		for _, l := range bytes.Split(raw, []byte("\n")) {
			var d noteDelivery
			if json.Unmarshal(l, &d) == nil && d.Note != "" && !d.TS.Before(since) {
				count[d.Note]++
			}
		}
	}
	title := map[string]string{}
	for _, n := range notes {
		title[n.ID] = n.Title
	}
	out := make([]NoteCount, 0, len(count))
	for id, c := range count {
		out = append(out, NoteCount{id, title[id], c})
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Count != out[j].Count {
			return out[i].Count > out[j].Count
		}
		return out[i].ID < out[j].ID
	})
	if len(out) > topNotes {
		out = out[:topNotes]
	}
	return out
}
