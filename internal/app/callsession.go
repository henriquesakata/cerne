package app

import (
	"sort"
	"time"
)

// CallSessions is what only the order of an agent's calls shows (F-0664): the
// same failure again, the call after a refusal, how sessions begin.
type CallSessions struct {
	NoSession    int            `json:"no_session"`    // agent calls in the period with no session
	Repeated     []CallError    `json:"repeated"`      // crit. 2; Count = times it failed again
	AfterRefusal []AfterRefusal `json:"after_refusal"` // crit. 3
	Sessions     int            `json:"sessions"`      // crit. 4: agent sessions with a call in the period
	StartedRight int            `json:"started_right"` // ...whose first call was next or context
	OtherStarts  []CallCount    `json:"other_starts"`  // first calls of the others, most common first
}

// AfterRefusal is the call that followed a gate refusal in its session.
type AfterRefusal struct {
	Command string `json:"cmd"`
	Class   string `json:"class"`
	Next    string `json:"next"` // "" when the session called cerne no more
	Count   int    `json:"count"`
}

// CallCount is a command and how many times it came up.
type CallCount struct {
	Command string `json:"cmd"`
	Count   int    `json:"count"`
}

// callForm is the command as the agent typed it: the path and, for an unknown
// command, the word that completes it.
func callForm(c CallRecord) string {
	if c.Word != "" && c.Class == CallUnknownCommand {
		return c.Command + " " + c.Word
	}
	return c.Command
}

// callSessions reads the agent calls of the whole log (oldest first within a
// session) and reports the period from since on. Only agent lines count.
// ponytail: subagents share the parent's session (sessionenv.go), so their
// calls interleave in "the next call" and "the first call"; no way to tell them apart.
func callSessions(calls []CallRecord, since time.Time) CallSessions {
	out := CallSessions{Repeated: []CallError{}, AfterRefusal: []AfterRefusal{}, OtherStarts: []CallCount{}}
	bySession := map[string][]CallRecord{}
	var order []string
	for _, c := range calls {
		if c.Actor != "agent" {
			continue
		}
		if c.Session == "" {
			if !c.TS.Before(since) {
				out.NoSession++
			}
			continue
		}
		if _, ok := bySession[c.Session]; !ok {
			order = append(order, c.Session)
		}
		bySession[c.Session] = append(bySession[c.Session], c)
	}
	rep := map[CallError]*CallError{}
	refused := map[AfterRefusal]int{}
	others := map[string]int{}
	for _, id := range order {
		rows := bySession[id]
		sort.SliceStable(rows, func(i, j int) bool { return rows[i].TS.Before(rows[j].TS) })
		last := map[CallError]time.Time{} // the latest failure of each kind
		inPeriod := false
		for i, c := range rows {
			if c.TS.Before(since) {
				if !c.OK {
					last[CallError{Command: c.Command, Class: c.Class, Word: c.Word}] = c.TS
				}
				continue
			}
			inPeriod = true
			if c.OK {
				continue
			}
			key := CallError{Command: c.Command, Class: c.Class, Word: c.Word}
			if prev, ok := last[key]; ok && c.TS.Sub(prev) <= readWindow {
				key.Suggestion = c.Suggestion
				e := rep[key]
				if e == nil {
					e = &key
					rep[key] = e
				}
				e.Count++
				if c.TS.After(e.Last) {
					e.Last = c.TS
				}
			}
			last[CallError{Command: c.Command, Class: c.Class, Word: c.Word}] = c.TS
			if c.Class == CallHumanGate || c.Class == CallGateDocument {
				next := ""
				if i+1 < len(rows) {
					next = callForm(rows[i+1])
				}
				refused[AfterRefusal{Command: c.Command, Class: c.Class, Next: next}]++
			}
		}
		if !inPeriod {
			continue
		}
		out.Sessions++
		if first := rows[0]; first.Command == "next" || first.Command == "context" {
			out.StartedRight++
		} else {
			others[callForm(first)]++
		}
	}
	out.Repeated = rankCallErrors(rep)
	for a, n := range refused {
		a.Count = n
		out.AfterRefusal = append(out.AfterRefusal, a)
	}
	sort.Slice(out.AfterRefusal, func(i, j int) bool {
		a, b := out.AfterRefusal[i], out.AfterRefusal[j]
		if a.Count != b.Count {
			return a.Count > b.Count
		}
		return a.Command+" "+a.Class+" "+a.Next < b.Command+" "+b.Class+" "+b.Next
	})
	if len(out.AfterRefusal) > topCallErrors {
		out.AfterRefusal = out.AfterRefusal[:topCallErrors]
	}
	for c, n := range others {
		out.OtherStarts = append(out.OtherStarts, CallCount{Command: c, Count: n})
	}
	sort.Slice(out.OtherStarts, func(i, j int) bool {
		a, b := out.OtherStarts[i], out.OtherStarts[j]
		if a.Count != b.Count {
			return a.Count > b.Count
		}
		return a.Command < b.Command
	})
	if len(out.OtherStarts) > topCallErrors {
		out.OtherStarts = out.OtherStarts[:topCallErrors]
	}
	return out
}
