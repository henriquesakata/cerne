package app

import (
	"sort"
	"time"
)

// Gap is one query that found nothing in the window and has not found
// anything since (F-0604).
type Gap struct {
	Query string    `json:"query"`
	Count int       `json:"count"`
	First time.Time `json:"first"`
	Last  time.Time `json:"last"`
}

// GapsReport is the unanswered queries of the last Days days.
type GapsReport struct {
	Days  int       `json:"days"`
	Since time.Time `json:"since"`
	Gaps  []Gap     `json:"gaps"`
	// Filled is how many queries left the list because the same query found
	// results after its last miss.
	Filled int `json:"filled"`
	// LogSince is the first line of the log on this machine; nil without one.
	LogSince *time.Time `json:"log_since"`
}

// Gaps lists the queries with no result from the last days days. A query
// leaves the list when the same normalized text found results after its last
// miss; Filled counts them.
func Gaps(cacheDir string, now time.Time, days int) GapsReport {
	r := GapsReport{Days: days, Since: now.AddDate(0, 0, -days), Gaps: []Gap{}}
	byKey := map[string]*Gap{}
	lastHit := map[string]time.Time{}
	for i, q := range readQueries(cacheDir) {
		if i == 0 {
			ts := q.TS
			r.LogSince = &ts
		}
		key := normalizeQuery(q.Query)
		if q.Results > 0 {
			if q.TS.After(lastHit[key]) {
				lastHit[key] = q.TS
			}
			continue
		}
		if q.TS.Before(r.Since) {
			continue
		}
		g := byKey[key]
		if g == nil {
			g = &Gap{Query: key, First: q.TS, Last: q.TS}
			byKey[key] = g
		}
		g.Count++
		if q.TS.Before(g.First) {
			g.First = q.TS
		}
		if q.TS.After(g.Last) {
			g.Last = q.TS
		}
	}
	for key, g := range byKey {
		if lastHit[key].After(g.Last) {
			r.Filled++
			continue
		}
		r.Gaps = append(r.Gaps, *g)
	}
	sort.Slice(r.Gaps, func(i, j int) bool {
		a, b := r.Gaps[i], r.Gaps[j]
		if a.Count != b.Count {
			return a.Count > b.Count
		}
		if !a.Last.Equal(b.Last) {
			return a.Last.After(b.Last)
		}
		return a.Query < b.Query
	})
	return r
}
