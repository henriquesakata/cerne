package cost

import (
	"sort"
	"strings"
	"time"
)

// ToolStat is what one tool did for an entity in one role (F-0685): the calls
// it made, how many failed, and what the results returned to the context —
// bytes of text, and images apart. Names and sizes only, never an input or a
// result (N-0191).
type ToolStat struct {
	Calls  int   `json:"calls"`
	Failed int   `json:"failed,omitempty"`
	Bytes  int64 `json:"bytes,omitempty"`
	Images int   `json:"images,omitempty"`
}

func (a ToolStat) add(b ToolStat) ToolStat {
	return ToolStat{a.Calls + b.Calls, a.Failed + b.Failed, a.Bytes + b.Bytes, a.Images + b.Images}
}

// SubagentStat is the subagents of one type an entity opened, and the tool
// calls they made.
type SubagentStat struct {
	Count int `json:"count"`
	Calls int `json:"calls"`
}

// ToolUse is the tool measure of an entity: role → tool → stat, and the
// subagents by type. nil is "not measured" (a stamp from before F-0685, or a
// harness whose sessions are not read for it), never zero.
type ToolUse struct {
	ByRole    map[string]map[string]ToolStat `json:"by_role"`
	Subagents map[string]SubagentStat        `json:"subagents,omitempty"`
}

// unknownTool names a result whose call the transcript no longer shows.
const unknownTool = "unknown"

// subagentKind is the type a subagent without an agentType is counted under.
const subagentKind = "subagent"

// addTools measures the calls of one session's ticks into agg, per (entity,
// session, file) like addTimes: a call counts for the entity and role that
// attribution gives the message that made it, and its failure and returned
// volume for the same, whenever the result arrives. want says which entities
// are collected.
func addTools(agg map[aggKey]*fileAgg, att attributor, binds []Bind, spawn map[string]time.Time, sess string, ticks []tick, want func(entity string) bool) {
	type owner struct{ entity, role, file, name string }
	owners := map[string]owner{} // tool_use id → who made the call
	touched := map[string]map[string]bool{}
	file := func(e, rel string) *fileAgg {
		k := aggKey{e, sess, rel}
		if agg[k] == nil {
			agg[k] = &fileAgg{}
		}
		f := agg[k]
		f.Tooled = true
		if touched[rel] == nil {
			touched[rel] = map[string]bool{}
		}
		touched[rel][e] = true
		return f
	}
	bump := func(o owner, d ToolStat) {
		if o.entity == "" || !want(o.entity) {
			return
		}
		f := file(o.entity, o.file)
		if f.Tools == nil {
			f.Tools = map[string]map[string]ToolStat{}
		}
		if f.Tools[o.role] == nil {
			f.Tools[o.role] = map[string]ToolStat{}
		}
		f.Tools[o.role][o.name] = f.Tools[o.role][o.name].add(d)
	}
	for _, k := range ticks {
		if k.typ != tickAssistant {
			continue
		}
		e, role := att.entity(binds, spawn, k.m)
		for _, c := range k.calls {
			o := owner{e, role, k.m.file, c.name}
			if o.name == "" {
				o.name = unknownTool
			}
			owners[c.id] = o
			bump(o, ToolStat{Calls: 1})
		}
	}
	for _, k := range ticks {
		for _, r := range k.results {
			o, ok := owners[r.id]
			d := ToolStat{Bytes: r.bytes, Images: r.images}
			if r.failed {
				d.Failed = 1
			}
			if !ok { // the call is not in the transcript: counted on its own line, never dropped
				e, role := att.entity(binds, spawn, k.m)
				o, d.Calls = owner{e, role, k.m.file, unknownTool}, 1
			}
			bump(o, d)
		}
	}
	// A subagent file: its type on every share that touched it, and the
	// subagent opened once, by the entity its first line belongs to.
	first := map[string]tick{}
	for _, k := range ticks {
		if rel := k.m.file; strings.Contains(rel, "/subagents/") {
			if f, ok := first[rel]; !ok || k.m.ts.Before(f.m.ts) {
				first[rel] = k
			}
		}
	}
	rels := make([]string, 0, len(first))
	for rel := range first {
		rels = append(rels, rel)
	}
	sort.Strings(rels)
	for _, rel := range rels {
		k := first[rel]
		kind := k.m.kind
		if kind == "" {
			kind = subagentKind
		}
		if e, _ := att.entity(binds, spawn, k.m); e != "" && want(e) {
			file(e, rel).Opened = true
		}
		for e := range touched[rel] {
			agg[aggKey{e, sess, rel}].Sub = kind
		}
	}
}

// foldTools adds one file's measure to s.
func (s *share) foldTools(_ string, f *fileAgg) {
	if !f.Tooled {
		return
	}
	if s.Tools == nil {
		s.Tools = &ToolUse{ByRole: map[string]map[string]ToolStat{}}
	}
	calls := 0
	for role, tools := range f.Tools {
		if s.Tools.ByRole[role] == nil {
			s.Tools.ByRole[role] = map[string]ToolStat{}
		}
		for name, st := range tools {
			s.Tools.ByRole[role][name] = s.Tools.ByRole[role][name].add(st)
			calls += st.Calls
		}
	}
	if f.Sub == "" {
		return
	}
	if s.Tools.Subagents == nil {
		s.Tools.Subagents = map[string]SubagentStat{}
	}
	sa := s.Tools.Subagents[f.Sub]
	sa.Calls += calls
	if f.Opened {
		sa.Count++
	}
	s.Tools.Subagents[f.Sub] = sa
}

// merge adds o to t and returns the result, a copy; nil only when both are.
func (t *ToolUse) merge(o *ToolUse) *ToolUse {
	if o == nil {
		return t
	}
	out := &ToolUse{ByRole: map[string]map[string]ToolStat{}}
	for _, x := range []*ToolUse{t, o} {
		if x == nil {
			continue
		}
		for role, tools := range x.ByRole {
			if out.ByRole[role] == nil {
				out.ByRole[role] = map[string]ToolStat{}
			}
			for name, st := range tools {
				out.ByRole[role][name] = out.ByRole[role][name].add(st)
			}
		}
		for kind, sa := range x.Subagents {
			if out.Subagents == nil {
				out.Subagents = map[string]SubagentStat{}
			}
			out.Subagents[kind] = SubagentStat{out.Subagents[kind].Count + sa.Count, out.Subagents[kind].Calls + sa.Calls}
		}
	}
	return out
}
