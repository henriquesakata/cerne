package cost

import (
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strings"
	"time"
)

// PathCount is a file path and how many times it was read again.
type PathCount struct {
	Path  string `json:"path"`
	Count int    `json:"count"`
}

// Friction is what an entity cost the person and the context (F-0687): the
// messages they typed, the interruptions, the compactions, and the reads and
// re-reads of files. nil is "not measured", never zero.
type Friction struct {
	Prompts       int         `json:"prompts"`
	Interrupts    int         `json:"interrupts"`
	Compactions   int         `json:"compactions"`
	Reads         int         `json:"reads"`
	DistinctFiles int         `json:"distinct_files"`
	Rereads       int         `json:"rereads"`
	TopRereads    []PathCount `json:"top_rereads,omitempty"`
}

// fileFriction is one transcript file's friction (F-0687), kept in the
// snapshot: counts and the in-project paths read again, never a text.
type fileFriction struct {
	Prompts       int            `json:"prompts,omitempty"`
	Interrupts    int            `json:"interrupts,omitempty"`
	Compactions   int            `json:"compactions,omitempty"`
	Reads         int            `json:"reads,omitempty"`
	DistinctFiles int            `json:"distinct_files,omitempty"`
	Rereads       int            `json:"rereads,omitempty"`
	Paths         map[string]int `json:"paths,omitempty"` // project-relative path → re-reads
}

// topRereads is how many re-read paths an anchor keeps (the owner's call:
// enough to name the offenders, little enough to stay small).
const topRereads = 5

// worktreeRe is the prefix of a file read inside a worktree under the
// project: the layout of the project, not the worktree's name, is the path.
var worktreeRe = regexp.MustCompile(`^\.claude/worktrees/[^/]+/`)

// relPath is path made relative to the project the session ran in — its cwd,
// or the project above it when that is a worktree under `.claude/worktrees` —
// and "" when it lies outside (or is a home-relative `~` path): a path outside
// the project is never kept by name (N-0191).
func relPath(path, cwd string) string {
	if path == "" || cwd == "" || strings.HasPrefix(path, "~") {
		return ""
	}
	if i := strings.Index(cwd, "/.claude/worktrees/"); i > 0 {
		cwd = cwd[:i]
	}
	if !filepath.IsAbs(path) {
		path = filepath.Join(cwd, path)
	}
	rel, err := filepath.Rel(cwd, path)
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return ""
	}
	return worktreeRe.ReplaceAllString(filepath.ToSlash(rel), "")
}

// addFriction measures the typed messages, interruptions, compactions and
// reads of one session's ticks into agg, per (entity, session, file) like
// addTools: each line counts for the entity the binding in force gives it. A
// read of a path already read in the session (any of its files) is a re-read.
// A Copilot log is not measured.
func addFriction(agg map[aggKey]*fileAgg, att attributor, binds []Bind, spawn map[string]time.Time, sess string, ticks []tick, want func(entity string) bool) {
	ts := slices.Clone(ticks)
	sort.SliceStable(ts, func(i, j int) bool { return ts[i].m.ts.Before(ts[j].m.ts) })
	seen := map[string]bool{}
	for _, k := range ts {
		if strings.HasPrefix(k.m.file, "copilot/") {
			continue
		}
		e, _ := att.entity(binds, spawn, k.m)
		if e == "" || !want(e) {
			continue
		}
		ak := aggKey{e, sess, k.m.file}
		if agg[ak] == nil {
			agg[ak] = &fileAgg{}
		}
		if agg[ak].Friction == nil {
			agg[ak].Friction = &fileFriction{}
		}
		f := agg[ak].Friction
		main := k.m.agent == "" && !k.m.sidechain
		switch k.typ {
		case tickPrompt:
			switch {
			case k.interrupt && main:
				f.Interrupts++
			case k.human && main:
				f.Prompts++
			}
		case tickCompact:
			f.Compactions++
		case tickAssistant:
			for _, c := range k.calls {
				if c.name != "Read" {
					continue
				}
				f.Reads++
				switch {
				case c.path == "":
				case !seen[c.path]:
					seen[c.path] = true
					f.DistinctFiles++
				default:
					f.Rereads++
					if rel := relPath(c.path, c.cwd); rel != "" {
						if f.Paths == nil {
							f.Paths = map[string]int{}
						}
						f.Paths[rel]++
					}
				}
			}
		}
	}
}

// foldFriction adds one file's measure to s.
func (s *share) foldFriction(f *fileAgg) {
	if f.Friction == nil {
		return
	}
	if s.Friction == nil {
		s.Friction, s.rereads = &Friction{}, map[string]int{}
	}
	s.Friction.Prompts += f.Friction.Prompts
	s.Friction.Interrupts += f.Friction.Interrupts
	s.Friction.Compactions += f.Friction.Compactions
	s.Friction.Reads += f.Friction.Reads
	s.Friction.DistinctFiles += f.Friction.DistinctFiles
	s.Friction.Rereads += f.Friction.Rereads
	for p, n := range f.Friction.Paths {
		s.rereads[p] += n
	}
}

// topPaths keeps the n most re-read paths, most first, ties by path.
func topPaths(m map[string]int, n int) []PathCount {
	out := make([]PathCount, 0, len(m))
	for p, c := range m {
		out = append(out, PathCount{p, c})
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Count != out[j].Count {
			return out[i].Count > out[j].Count
		}
		return out[i].Path < out[j].Path
	})
	if len(out) > n {
		out = out[:n]
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

// merge adds o to f and returns the result, a copy; nil only when both are.
func (f *Friction) merge(o *Friction) *Friction {
	if o == nil {
		return f
	}
	if f == nil {
		c := *o
		return &c
	}
	out := &Friction{f.Prompts + o.Prompts, f.Interrupts + o.Interrupts, f.Compactions + o.Compactions, f.Reads + o.Reads, f.DistinctFiles + o.DistinctFiles, f.Rereads + o.Rereads, nil}
	m := map[string]int{}
	for _, x := range [][]PathCount{f.TopRereads, o.TopRereads} {
		for _, p := range x {
			m[p.Path] += p.Count
		}
	}
	out.TopRereads = topPaths(m, topRereads)
	return out
}
