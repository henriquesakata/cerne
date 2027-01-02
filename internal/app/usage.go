package app

import (
	"sort"
	"strings"
	"time"

	"github.com/henriquesakata/cerne/internal/domain"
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
	// Used counts the deliveries of the period a session read afterwards
	// (F-0692).
	Used int `json:"used"`
}

// NoteUsage is the note delivery side of the report.
type NoteUsage struct {
	TopDelivered []NoteCount `json:"top_delivered"`
	Undelivered  int         `json:"undelivered"`
	// UseSince is when the use measure starts: a delivery before it has no way
	// to show a use, so it is no ignored one. nil: the log has no use line yet.
	// MeasuredDeliveries and MeasuredUsed are the period's totals from there on,
	// over every note, not only the top (F-0692).
	UseSince           *time.Time `json:"use_since,omitempty"`
	MeasuredDeliveries int        `json:"measured_deliveries"`
	MeasuredUsed       int        `json:"measured_used"`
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
	// CallTimes is where the agents' wait on cerne was, as `cerne stats --calls`
	// says it (F-0805).
	CallTimes CallTimes `json:"call_times"`
	// Answers is what the models answering cerne ask spent (F-0828).
	Answers []ModelAnswers `json:"answers"`
	// Dream is the dreaming passes of the period, null while none ever ran
	// (F-0731).
	Dream *DreamReport `json:"dream"`
}

// Usage reports the last days of agent use of the knowledge base: the
// backend's event log, this machine's query, note delivery and call logs. The
// period is days calendar days in the zone of now, today included (F-0702).
func Usage(repoDir, cacheDir string, now time.Time, days int) (UsageReport, error) {
	y, m, d := now.Date()
	since := time.Date(y, m, d-(days-1), 0, 0, 0, 0, now.Location())
	events, err := store.ReadEvents(repoDir)
	if err != nil {
		return UsageReport{}, err
	}
	notes, err := store.LoadAllNotes(repoDir)
	if err != nil {
		return UsageReport{}, err
	}
	k := knowledgeUsage(events, since)
	q := QueryUsage(cacheDir, since)
	q.Searches, q.TopUnread = unreadSearches(cacheDir, since, now)
	q.Unread, q.UnreadOutside = q.Searches.Unread, q.Searches.NoSession
	q.SynonymPairs = synonymPairs(cacheDir, notes, since, q.TopNoResult)
	top, tot := deliveredSince(cacheDir, since, notes)
	calls, times, err := callBlocks(repoDir, cacheDir, since, now, days)
	if err != nil {
		return UsageReport{}, err
	}
	dream, err := periodDreams(repoDir, events, since, time.Date(y, m, d+1, 0, 0, 0, 0, now.Location()))
	if err != nil {
		return UsageReport{}, err
	}
	return UsageReport{
		CallTimes: times,
		Answers:   answerUsage(cacheDir, since),
		Dream:     dream,
		Days:      days,
		Since:     since,
		Knowledge: k,
		Queries:   q,
		Notes:     NoteUsage{TopDelivered: top, Undelivered: len(UndeliveredNoteIDs(cacheDir, notes)), UseSince: tot.UseSince, MeasuredDeliveries: tot.MeasuredDeliveries, MeasuredUsed: tot.MeasuredUsed},
		Calls:     calls,
		Hooks:     HookUsage(cacheDir, since),
		Skills:    SkillUsage(cacheDir, since),
		Tools:     ToolUsage(cacheDir, since),
	}, nil
}

// knowledgeUsage counts the knowledge the events say entered since, and the
// total ever created.
func knowledgeUsage(events []domain.Event, since time.Time) KnowledgeUsage {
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
	return k
}

// callBlocks is the two blocks of the call log, read once for both.
func callBlocks(repoDir, cacheDir string, since, now time.Time, days int) (CallStats, CallTimes, error) {
	log := readCallLog(cacheDir)
	// Both only read the log: side by side, the report does not wait for one
	// after the other.
	var times CallTimes
	var err error
	done := make(chan struct{})
	go func() {
		defer close(done)
		times, err = callSpeed(cacheDir, repoDir, log, since, now)
	}()
	calls := callUsage(cacheDir, log, since)
	calls.Daily = periodDays(calls.Daily, calls.LogSince, since, days)
	<-done
	return calls, times, err
}

// periodDreams is the dreaming passes from since on; nil while none ever ran.
func periodDreams(repoDir string, events []domain.Event, since, until time.Time) (*DreamReport, error) {
	if len(dreamGroups(events)) == 0 {
		return nil, nil
	}
	got, err := DreamPasses(repoDir, events, since, until)
	if err != nil {
		return nil, err
	}
	return &got, nil
}

// deliveredSince ranks the notes by deliveries from since on, most first;
// never nil. The second result carries the period's measured totals.
func deliveredSince(cacheDir string, since time.Time, notes []store.Note) ([]NoteCount, NoteUsage) {
	count, used := map[string]int{}, map[string]int{}
	var tot NoteUsage
	if us := NoteUseSince(cacheDir); !us.IsZero() {
		tot.UseSince = &us
	}
	deliveries, _ := attributeUses(readNoteLog(cacheDir))
	for _, d := range deliveries {
		if _, _, linked := domain.SplitQualifiedID(d.Note); linked || d.TS.Before(since) {
			continue // a linked base's note is not one of the project's (F-0765)
		}
		count[d.Note]++
		if d.Used {
			used[d.Note]++
		}
		if tot.UseSince != nil && (!d.TS.Before(*tot.UseSince) || d.Used) {
			tot.MeasuredDeliveries++
			if d.Used {
				tot.MeasuredUsed++
			}
		}
	}
	title := map[string]string{}
	for _, n := range notes {
		title[n.ID] = n.Title
	}
	out := make([]NoteCount, 0, len(count))
	for id, c := range count {
		out = append(out, NoteCount{id, title[id], c, used[id]})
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
	return out, tot
}
