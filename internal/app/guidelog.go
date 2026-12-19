package app

import (
	"sort"
	"time"
)

// GuideMiss is a guide question that did not help (F-0666 crit. 3): the
// next failed agent call of its session, within readWindow, came after it.
type GuideMiss struct {
	Query   string    `json:"query"`          // the latest variant asked
	First   string    `json:"first"`          // <origin>:<title> of its first section; "" for none
	Command string    `json:"cmd"`            // the call that failed
	Word    string    `json:"word,omitempty"` // as in CallError
	Class   string    `json:"class"`
	Count   int       `json:"count"`
	Last    time.Time `json:"last"`
}

// guideUnhelpful pairs each guide question of an agent session, from since on,
// with the first failed call of the same session after it: within readWindow,
// before the session's next guide question, and not a human gate (it has its
// own lists). A failure so counts for the last question before it. Pairs are
// grouped by question, command, word and class, the most repeated first, then
// the most recent, at most topQueries; never nil.
// ponytail: subagents inherit the parent's session (sessionenv.go), so a
// subagent's failure can land on the parent's question; the query log is read
// twice per report (here and in QueryUsage). Split the session if it matters.
func guideUnhelpful(queries []QueryRecord, calls []CallRecord, since time.Time) []GuideMiss {
	asked := map[string][]QueryRecord{}
	for _, q := range queries {
		if q.Command == "guide" && q.Actor == "agent" && q.Session != "" && !q.TS.Before(since) {
			asked[q.Session] = append(asked[q.Session], q)
		}
	}
	failed := map[string][]CallRecord{}
	for _, c := range calls {
		if c.Session != "" && c.failed() && c.Class != CallHumanGate {
			failed[c.Session] = append(failed[c.Session], c)
		}
	}
	type key struct{ q, cmd, word, class string }
	groups := map[key]*GuideMiss{}
	for sess, qs := range asked {
		sort.SliceStable(qs, func(i, j int) bool { return qs[i].TS.Before(qs[j].TS) })
		for i, q := range qs {
			end := q.TS.Add(readWindow)
			if i+1 < len(qs) && qs[i+1].TS.Before(end) {
				end = qs[i+1].TS // a failure after the next question is the next one's
			}
			var hit *CallRecord
			for j := range failed[sess] {
				c := &failed[sess][j]
				if c.TS.After(q.TS) && !c.TS.After(end) && (hit == nil || c.TS.Before(hit.TS)) {
					hit = c
				}
			}
			if hit == nil {
				continue
			}
			first := ""
			if len(q.Top) > 0 {
				first = q.Top[0]
			}
			k := key{normalizeQuery(q.Query), hit.Command, hit.Word, hit.Class}
			g := groups[k]
			if g == nil {
				g = &GuideMiss{Command: hit.Command, Word: hit.Word, Class: hit.Class}
				groups[k] = g
			}
			g.Count++
			if !hit.TS.Before(g.Last) {
				g.Last, g.Query, g.First = hit.TS, q.Query, first
			}
		}
	}
	out := make([]GuideMiss, 0, len(groups))
	for _, g := range groups {
		out = append(out, *g)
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
