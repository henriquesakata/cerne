package cost

import (
	"crypto/sha256"
	"encoding/hex"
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
	Prompts     int            `json:"prompts,omitempty"`
	Interrupts  int            `json:"interrupts,omitempty"`
	Compactions int            `json:"compactions,omitempty"`
	Reads       int            `json:"reads,omitempty"`
	Rereads     int            `json:"rereads,omitempty"`
	Paths       map[string]int `json:"paths,omitempty"` // project-relative path → re-reads
	// Files are short hashes of the files read, so the card's distinct files
	// are a union over its sessions. A hash, never a path, and only in the
	// local snapshot: the anchor keeps the count.
	Files map[string]bool `json:"files,omitempty"`
}

// topRereads is how many re-read paths an anchor keeps (the owner's call:
// enough to name the offenders, little enough to stay small).
const topRereads = 5

// worktreeSegRe is the `.claude/worktrees/<name>` a file read inside a
// worktree under the project carries: the layout of the project, not the
// worktree's name, is the path.
var worktreeSegRe = regexp.MustCompile(`/\.claude/worktrees/[^/]+(/|$)`)

// normPath is path cleaned and without its worktree segment, so a file and its
// copy in a worktree are one; "" for a relative or home-relative (`~`) path,
// which says nothing about where it is.
func normPath(path string) string {
	if path == "" || strings.HasPrefix(path, "~") || !filepath.IsAbs(path) {
		return ""
	}
	return worktreeSegRe.ReplaceAllString(filepath.Clean(path), "/")
}

// relPath is path made relative to the project root, and "" when the root is
// unknown or the path lies outside it: a path outside the project is never
// kept by name (N-0191). The root is never the line's cwd, which a `cd` moves
// and a session started above the project puts far above it.
func relPath(path, root string) string {
	n, r := normPath(path), normPath(root)
	if n == "" || r == "" {
		return ""
	}
	rel, err := filepath.Rel(r, n)
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return ""
	}
	return filepath.ToSlash(rel)
}

// addFriction measures the typed messages, interruptions, compactions and
// reads of one session's ticks into agg, per (entity, session, file) like
// addTools: each line counts for the entity the binding in force gives it. A
// read of a path already read in the same context of the session (the main
// thread, or one agent) is a re-read; what was read is remembered for every
// entity, so the number never depends on which entities want collects. Only
// the main thread's messages, interruptions and compactions count. root is the
// project root the re-read paths are named against. A Copilot log is not
// measured.
func addFriction(agg map[aggKey]*fileAgg, att attributor, binds []Bind, spawn map[string]time.Time, sess string, ticks []tick, root string, want func(entity string) bool) {
	ts := slices.Clone(ticks)
	sort.SliceStable(ts, func(i, j int) bool { return ts[i].m.ts.Before(ts[j].m.ts) })
	seen := map[string]bool{}
	for _, k := range ts {
		if strings.HasPrefix(k.m.file, "copilot/") {
			continue
		}
		e, _ := att.entity(binds, spawn, k.m)
		var f *fileFriction
		if e != "" && want(e) {
			ak := aggKey{e, sess, k.m.file}
			if agg[ak] == nil {
				agg[ak] = &fileAgg{}
			}
			if agg[ak].Friction == nil {
				agg[ak].Friction = &fileFriction{}
			}
			f = agg[ak].Friction
		}
		main := k.m.agent == "" && !k.m.sidechain
		switch k.typ {
		case tickPrompt:
			switch {
			case f == nil || !main:
			case k.interrupt:
				f.Interrupts++
			case k.typed:
				f.Prompts++
			}
		case tickCompact:
			if main {
				// The main context was compacted: reading again is legitimate. The
				// subagents' contexts are their own.
				for key := range seen {
					if strings.HasPrefix(key, "\x00") {
						delete(seen, key)
					}
				}
				if f != nil {
					f.Compactions++
				}
			}
		case tickAssistant:
			for _, c := range k.calls {
				if c.name != "Read" {
					continue
				}
				key, again, file := normPath(c.path), false, ""
				if key == "" {
					key = c.path // a relative or home path has no place to name, yet it is one file
				}
				if key != "" {
					sum := sha256.Sum256([]byte(key))
					file = hex.EncodeToString(sum[:8])
					key = k.m.agent + "\x00" + key
					again = seen[key]
					seen[key] = true
				}
				if f == nil {
					continue
				}
				f.Reads++
				if file != "" {
					if f.Files == nil {
						f.Files = map[string]bool{}
					}
					f.Files[file] = true
				}
				switch {
				case c.path == "", !again:
				default:
					f.Rereads++
					if rel := relPath(c.path, root); rel != "" {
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
func (s *share) foldFriction(file string, f *fileAgg) {
	if f.Friction == nil {
		// A file without the measure (a snapshot from before) would undercount the
		// entity: it reads as not measured. A Copilot log is never measured.
		s.noFriction = s.noFriction || !strings.HasPrefix(file, "copilot/")
		return
	}
	if s.Friction == nil {
		s.Friction, s.rereads, s.files = &Friction{}, map[string]int{}, map[string]bool{}
	}
	s.Friction.Prompts += f.Friction.Prompts
	s.Friction.Interrupts += f.Friction.Interrupts
	s.Friction.Compactions += f.Friction.Compactions
	s.Friction.Reads += f.Friction.Reads
	for h := range f.Friction.Files {
		s.files[h] = true
	}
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

// projectRereads is the project's most re-read paths: each path summed over
// every card, then cut once (B-0186). Cutting per card first would lose the
// path re-read a little in many of them. A share read from an anchor has only
// the paths the anchor kept.
func projectRereads(byEntity map[string]*share) []PathCount {
	sum := map[string]int{}
	for _, s := range byEntity {
		switch {
		case s.Friction == nil: // not measured
		case s.rereads != nil:
			for p, n := range s.rereads {
				sum[p] += n
			}
		default:
			for _, p := range s.Friction.TopRereads {
				sum[p.Path] += p.Count
			}
		}
	}
	return topPaths(sum, topRereads)
}

// merge adds o to f and returns the result, a copy; nil only when both are.
// Two cut lists do not add up to the list of both, so the sum has no
// TopRereads: projectRereads makes it from the shares.
func (f *Friction) merge(o *Friction) *Friction {
	if o == nil {
		return f
	}
	if f == nil {
		c := *o
		return &c
	}
	return &Friction{f.Prompts + o.Prompts, f.Interrupts + o.Interrupts, f.Compactions + o.Compactions, f.Reads + o.Reads, f.DistinctFiles + o.DistinctFiles, f.Rereads + o.Rereads, nil}
}
