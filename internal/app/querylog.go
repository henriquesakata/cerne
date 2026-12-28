package app

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/henriquesakata/cerne/internal/slug"
)

// queryLogFile is an append-only ndjson at the cache root, like
// notedelivery.ndjson (F-0590): it stays on this machine, never in the backend.
const queryLogFile = "querylog.ndjson"

// QueryRecord is one search or ask as the log keeps it.
type QueryRecord struct {
	TS      time.Time `json:"ts"`
	Command string    `json:"cmd"`
	Channel string    `json:"channel"`
	Actor   string    `json:"actor"`
	Query   string    `json:"query"`
	Results int       `json:"results"`
	Top     []string  `json:"top,omitempty"`
	// Session is the Claude Code session of who searched (ClaudeSession,
	// F-0602): it ties a search to the reads that followed it. "" when none,
	// as in every line written before it.
	Session string `json:"session,omitempty"`
	// Current is the ids of the group in force a search opened with, and
	// Details whether it asked for the whole answer (F-0720); both absent in
	// every line written before them.
	Current []string `json:"current,omitempty"`
	Details bool     `json:"details,omitempty"`
	// Shown is every id a search showed, in order: the group in force, then
	// the list (F-0721). Absent in every line written before it, and in an
	// ask or a guide question.
	Shown []string `json:"shown,omitempty"`
}

// RecordQuery appends one line for a search or ask that answered: cmd is
// search or ask, channel cli, mcp or ui, actor agent or human, n the number of
// results and top their first ids (three kept). The text goes through
// ClipExcerpt: secrets redacted, cut at 300 characters (F-0666), because the
// guide is where an agent pastes an error. It swallows every error: the
// log never changes the answer nor the exit code.
// ponytail: the file grows without bound, like notedelivery.ndjson; rotate if it ever matters.
func RecordQuery(cacheDir string, now time.Time, cmd, channel, actor, text string, n int, top []string) {
	RecordSessionQuery(cacheDir, now, "", cmd, channel, actor, text, n, top)
}

// RecordSessionQuery is RecordQuery with the session of who searched
// (F-0602), "" for none.
func RecordSessionQuery(cacheDir string, now time.Time, session, cmd, channel, actor, text string, n int, top []string) {
	record(cacheDir, QueryRecord{TS: now.UTC(), Command: cmd, Channel: channel, Actor: actor, Query: text, Results: n, Top: top, Session: session})
}

// RecordSearch is RecordSessionQuery for a search of the terminal or the MCP
// tool, with the ids of the group in force and whether it asked for the whole
// answer (F-0720). order is the ids as they were shown, when that is not
// current then top (the linked bases' groups, F-0764).
func RecordSearch(cacheDir string, now time.Time, session, channel, actor, text string, n int, top, current []string, details bool, order ...string) {
	if len(order) == 0 {
		order = slices.Concat(current, top)
	}
	var shown []string
	for _, id := range order {
		if !slices.Contains(shown, id) {
			shown = append(shown, id)
		}
	}
	record(cacheDir, QueryRecord{now.UTC(), "search", channel, actor, text, n, top, session, current, details, shown})
}

func record(cacheDir string, q QueryRecord) {
	if len(q.Top) > 3 {
		q.Top = q.Top[:3]
	}
	q.Query = ClipExcerpt(q.Query)
	line, err := json.Marshal(q)
	if err != nil {
		return
	}
	appendNDJSON(filepath.Join(cacheDir, queryLogFile), append(line, '\n'))
}

// QueryCount is one query text in the usage report: how many times it ran in
// the period and when it last did.
type QueryCount struct {
	Query string    `json:"query"`
	Count int       `json:"count"`
	Last  time.Time `json:"last"`
}

// SearchOutcomes is what each search of the period led to (F-0702); the five
// parts add up to Total. NoSession and Pending are the unmeasured ones: no
// session to follow, or the read window still open.
type SearchOutcomes struct {
	Total     int `json:"total"`
	Read      int `json:"read"`
	Unread    int `json:"unread"`
	NoResult  int `json:"no_result"`
	NoSession int `json:"no_session"`
	Pending   int `json:"pending"`
}

// QueryStats is the query log over a period (F-0590).
type QueryStats struct {
	Total       int            `json:"total"`
	NoResult    int            `json:"no_result"`
	ByCommand   map[string]int `json:"by_command"`
	ByChannel   map[string]int `json:"by_channel"`
	ByActor     map[string]int `json:"by_actor"`
	Top         []QueryCount   `json:"top"`
	TopNoResult []QueryCount   `json:"top_no_result"`
	// LogSince is the first line of the log on this machine; nil without one.
	LogSince *time.Time `json:"log_since"`
	// Searches is filled by Usage (readlog.go).
	Searches SearchOutcomes `json:"searches"`
	// AgentLast is the newest agent query, in any period; nil without one.
	AgentLast *time.Time `json:"agent_last"`
	// Unread is the searches with results that led to no read (F-0602) and
	// UnreadOutside those with no session, left out of that count; Usage
	// fills them and TopUnread (readlog.go).
	Unread        int           `json:"unread"`
	UnreadOutside int           `json:"unread_outside"`
	TopUnread     []UnreadCount `json:"top_unread"`
	// SynonymPairs is the words a session searched with no result and then
	// found and read with (F-0603); Usage fills it (synonyms.go).
	SynonymPairs []SynonymPair `json:"synonym_pairs"`
	// GuideNoSection is the guide questions with no section (F-0666): out of
	// TopNoResult, whose answer is a note.
	GuideNoSection []QueryCount `json:"guide_no_section"`
}

// topQueries is how many queries each list of the report keeps.
const topQueries = 10

// readQueries is every valid line of the log, in file order; a torn line is
// skipped and a missing or unreadable log reads as empty.
func readQueries(cacheDir string) []QueryRecord {
	out, _ := decodeLines(filepath.Join(cacheDir, queryLogFile), time.Time{}, loggedQuery)
	return out
}

// answeredQueries is readQueries for the usage reports, where a search that
// counted nothing did answer when its session then read a line of a linked
// base it showed.
func answeredQueries(cacheDir string) []QueryRecord {
	reads := map[string][]readRecord{}
	for _, r := range readReads(cacheDir) {
		reads[r.Session] = append(reads[r.Session], r)
	}
	queries := readQueries(cacheDir)
	for i, q := range queries {
		if q.Results == 0 && q.Session != "" && baseLineRead(q, reads[q.Session]) {
			queries[i].Results = 1
		}
	}
	return queries
}

// baseLineRead is whether reads opened a line of a linked base that q showed.
// A base that only touches the question counts no result, so that the question
// stays a gap, though its lines may be what answered (F-0764).
func baseLineRead(q QueryRecord, reads []readRecord) bool {
	return followed(q, slices.DeleteFunc(slices.Clone(reads), func(r readRecord) bool { return !strings.Contains(r.ID, ":") }))
}

// loggedQuery tells a line of the query log from any other JSON.
func loggedQuery(q QueryRecord) bool { return q.Command != "" }

// queryVariant is a query as the report shows it: lower case, edge spaces
// dropped, inner runs of spaces made one.
func queryVariant(q string) string {
	return strings.Join(strings.Fields(strings.ToLower(q)), " ")
}

// normalizeQuery is the form two queries are compared by: queryVariant with
// the accents folded too (F-0603), as the search's tokenizer ignores them.
func normalizeQuery(q string) string {
	return slug.Fold(queryVariant(q))
}

// queryGroup is one line of a report list while it is counted, with the
// variants typed: the line shows the most frequent, the first on a tie.
type queryGroup struct {
	QueryCount
	variants map[string]int
}

// QueryUsage aggregates the queries from since on.
func QueryUsage(cacheDir string, since time.Time) QueryStats {
	st := QueryStats{ByCommand: map[string]int{}, ByChannel: map[string]int{}, ByActor: map[string]int{}}
	all, none, guideNone := map[string]*queryGroup{}, map[string]*queryGroup{}, map[string]*queryGroup{}
	for i, q := range answeredQueries(cacheDir) {
		if i == 0 {
			ts := q.TS
			st.LogSince = &ts
		}
		if q.Actor == "agent" && (st.AgentLast == nil || q.TS.After(*st.AgentLast)) {
			ts := q.TS
			st.AgentLast = &ts
		}
		if q.TS.Before(since) {
			continue
		}
		st.Total++
		st.ByCommand[q.Command]++
		st.ByChannel[q.Channel]++
		st.ByActor[q.Actor]++
		countQuery(all, q.Query, q.TS)
		if q.Results == 0 {
			st.NoResult++
			if q.Command == "guide" {
				countQuery(guideNone, q.Query, q.TS)
			} else {
				countQuery(none, q.Query, q.TS)
			}
		}
	}
	st.Top, st.TopNoResult = rankQueries(all), rankQueries(none)
	st.GuideNoSection = rankQueries(guideNone)
	return st
}

// countQuery counts text, run at ts, on its line of m.
func countQuery(m map[string]*queryGroup, text string, ts time.Time) {
	v := queryVariant(text)
	key := slug.Fold(v)
	c := m[key]
	if c == nil {
		c = &queryGroup{QueryCount{Query: v}, map[string]int{}}
		m[key] = c
	}
	c.Count++
	if c.variants[v]++; c.variants[v] > c.variants[c.Query] {
		c.Query = v
	}
	if ts.After(c.Last) {
		c.Last = ts
	}
}

// rankQueries is the most repeated first, then the most recent, then by text;
// at most topQueries, never nil.
func rankQueries(m map[string]*queryGroup) []QueryCount {
	out := make([]QueryCount, 0, len(m))
	for _, c := range m {
		out = append(out, c.QueryCount)
	}
	sort.Slice(out, func(i, j int) bool {
		a, b := out[i], out[j]
		if a.Count != b.Count {
			return a.Count > b.Count
		}
		if !a.Last.Equal(b.Last) {
			return a.Last.After(b.Last)
		}
		return a.Query < b.Query
	})
	if len(out) > topQueries {
		out = out[:topQueries]
	}
	return out
}

// RecentQueries is the newest n queries, newest first; never nil.
func RecentQueries(cacheDir string, n int) []QueryRecord {
	all := readQueries(cacheDir)
	sort.SliceStable(all, func(i, j int) bool { return all[i].TS.After(all[j].TS) })
	if len(all) > n {
		all = all[:n]
	}
	if all == nil {
		all = []QueryRecord{}
	}
	return all
}

// QueryLogSize is the query log's size in bytes, 0 when it is missing: the
// cerne ui watcher sends the queries event when it grows.
func QueryLogSize(cacheDir string) int64 {
	fi, err := os.Stat(filepath.Join(cacheDir, queryLogFile))
	if err != nil {
		return 0
	}
	return fi.Size()
}
