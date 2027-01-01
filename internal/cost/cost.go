package cost

import (
	"cmp"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/henriquesakata/cerne/internal/domain"
	"github.com/henriquesakata/cerne/internal/models"
	"github.com/henriquesakata/cerne/internal/store"
)

var (
	// ErrUnsupportedHarness refuses a scope holding a session bound under a
	// harness other than Claude Code: no partial number (crit. 13).
	ErrUnsupportedHarness = errors.New("unsupported harness: cerne cost reads Claude Code transcripts, Copilot CLI session logs and Codex rollouts only")
	// ErrTranscriptsUnreadable is a transcript dir or file that exists but
	// cannot be read.
	ErrTranscriptsUnreadable = errors.New("cannot read the session transcripts")
)

// Counters are the four token counters of the transcript's usage block.
type Counters struct {
	Input         int64 `json:"input"`
	CacheCreation int64 `json:"cache_creation"`
	CacheRead     int64 `json:"cache_read"`
	Output        int64 `json:"output"`
	// CacheCreation1h is the part of CacheCreation written for one hour, where
	// the transcript says so (F-0776).
	CacheCreation1h int64 `json:"cache_creation_1h,omitempty"`
}

// like is c as total counts it: a total from before the one-hour split is
// compared, and added up, without it.
func (c Counters) like(total Counters) Counters {
	if total.CacheCreation1h == 0 {
		c.CacheCreation1h = 0
	}
	return c
}

func (c Counters) add(o Counters) Counters {
	return c.with(o, func(a, b int64) int64 { return a + b })
}

func (c Counters) sub(o Counters) Counters {
	return c.with(o, func(a, b int64) int64 { return a - b })
}

func (c Counters) min(o Counters) Counters {
	return c.with(o, func(a, b int64) int64 { return min(a, b) })
}

func (c Counters) max(o Counters) Counters {
	return c.with(o, func(a, b int64) int64 { return max(a, b) })
}

// with combines every counter of c and o with f.
func (c Counters) with(o Counters, f func(a, b int64) int64) Counters {
	return Counters{f(c.Input, o.Input), f(c.CacheCreation, o.CacheCreation), f(c.CacheRead, o.CacheRead),
		f(c.Output, o.Output), f(c.CacheCreation1h, o.CacheCreation1h)}
}

// Report is the token cost of an entity (ID) or, with ID empty, of the whole
// project per entity. Counters, Sidechain, ByModel, Messages and the window
// cover the attributed messages in scope; Unattributed holds the messages of
// the same sessions outside any binding. Every gap is counted, never hidden.
type Report struct {
	ID                        string              `json:"id,omitempty"`
	Reason                    string              `json:"reason,omitempty"`
	Source                    string              `json:"source,omitempty"` // entity view: "transcripts", or "stamp" when its anchor holds more
	Counters                  Counters            `json:"counters"`
	Sidechain                 Counters            `json:"sidechain"`
	ByModel                   map[string]Counters `json:"by_model"`
	ByRole                    map[string]Counters `json:"by_role,omitempty"`       // main, builder, critic, judge, other (F-0384)
	ByEffort                  map[string]Counters `json:"by_effort,omitempty"`     // the efforts the transcripts record (B-0024)
	ModelEfforts              map[string][]string `json:"model_efforts,omitempty"` // model → the efforts it ran at, sorted (B-0024)
	Tools                     *ToolUse            `json:"tools,omitempty"`         // tool calls by role and subagents by type (F-0685); nil: not measured
	Friction                  *Friction           `json:"friction,omitempty"`      // typed messages, interruptions, compactions and re-reads (F-0687); nil: not measured
	Cerne                     *CerneUse           `json:"cerne,omitempty"`         // cerne commands that failed and the text its hooks injected (F-0689); nil: not measured
	*Timing                                       // active, wall and human-wait time, by phase and activity (F-0528); nil: not measured
	Messages                  int                 `json:"messages"`
	Sessions                  int                 `json:"sessions"`
	SessionsWithoutTranscript int                 `json:"sessions_without_transcript"`
	SessionsRecovered         int                 `json:"sessions_recovered"` // of those, read back from a snapshot
	First                     string              `json:"first,omitempty"`
	Last                      string              `json:"last,omitempty"`
	Unattributed              Counters            `json:"unattributed"`
	Entities                  map[string]Counters `json:"entities,omitempty"`              // project view (id == "")
	OtherHarness              []string            `json:"other_harness,omitempty"`         // project view: sessions left out, bound under another harness
	EntityActive              map[string]int64    `json:"entity_active_seconds,omitempty"` // project view: each entity's active time, where measured (F-0528)
	FromStamp                 []string            `json:"from_stamp,omitempty"`            // project view: entities read from their anchor
	Children                  *Rollup             `json:"children,omitempty"`              // epic: its descendants' anchors
	Total                     *Counters           `json:"total,omitempty"`                 // epic: own + children
	Copilot                   *CopilotUsage       `json:"copilot,omitempty"`               // premium requests and checks of the Copilot sessions in scope; nil with none (F-0629)
	Codex                     *CodexUsage         `json:"codex,omitempty"`                 // provenance and checks of the Codex sessions in scope; nil with none (F-0669)
	perEntity                 map[string]*share   // project view: each entity's share, for BackfillEffort's single pass
	// The split by model of the parts above (F-0776): absent from older stamps.
	ByRoleModel         map[string]map[string]Counters `json:"by_role_model,omitempty"`
	ByEffortModel       map[string]map[string]Counters `json:"by_effort_model,omitempty"`
	UnattributedByModel map[string]Counters            `json:"unattributed_by_model,omitempty"`
	// Role → model → effort ("unknown" with none recorded), F-0829: absent from
	// older stamps, and not covering a role the role backfill moved.
	ByRoleModelEffort map[string]map[string]map[string]Counters `json:"by_role_model_effort,omitempty"`
	// Set by Price (F-0776): the weighted tokens, the weights applied and the
	// models the catalog had none for.
	OldSum         bool                  `json:"old_sum,omitempty"` // the total is by the flat weights
	Weighted       float64               `json:"weighted,omitempty"`
	Weights        []models.ModelWeights `json:"weights,omitempty"`
	WithoutWeights []string              `json:"models_without_weights,omitempty"`
}

// Inputs locate what Compute reads.
type Inputs struct {
	CacheDir string // per-project cerne cache: the ledger and the snapshots
	RepoDir  string // backend clone: resolves W- to features
	// ProjectDir is the project's root: the only base a re-read path is made
	// relative to (F-0687). Empty counts the reads and names no path.
	ProjectDir string
	Roots      []string // Claude Code config dirs (ClaudeRoots)
	// CopilotRoots are the Copilot home dirs (CopilotRoots, F-0629); empty
	// reads no Copilot session.
	CopilotRoots []string
	// CodexRoots are the Codex home dirs (CodexRoots, F-0669); empty reads no
	// Codex session.
	CodexRoots []string
}

// CodexUsage is what the Codex sessions in scope add to a report (F-0669):
// where their tokens came from and what the reader could not vouch for. Codex
// reports no price and cerne infers none, so there is no money here.
type CodexUsage struct {
	Sessions           int      `json:"sessions"`
	Files              []string `json:"files,omitempty"`               // the rollouts read, relative to the Codex home's sessions/
	UnverifiedVersions []string `json:"unverified_versions,omitempty"` // CLI versions with no fixture, read the same way; "unknown" when a rollout names none
	Mismatch           []string `json:"mismatch,omitempty"`            // sessions whose last cumulative total disagrees with the responses read
	Skipped            []string `json:"skipped,omitempty"`             // "<rollout>: N": lines and records left out, malformed or incomplete
}

// CopilotUsage is what the Copilot CLI sessions in scope add to a report
// (F-0629): the premium requests apart from the tokens — a request count, the
// sum of the model's multiplier over the calls the user started, never tokens
// and never money — and what the reader could not vouch for.
type CopilotUsage struct {
	PremiumRequests    float64            `json:"premium_requests"`
	ByModel            map[string]float64 `json:"premium_by_model"`
	Unattributed       float64            `json:"premium_unattributed"`
	Sessions           int                `json:"sessions"`
	UnverifiedVersions []string           `json:"unverified_versions,omitempty"` // CLI versions with no fixture, read the same way; "unknown" when a log names none
	Mismatch           []string           `json:"mismatch,omitempty"`            // sessions whose own totals disagree with the calls read
	Unread             []string           `json:"unread,omitempty"`              // sessions with metrics but no usage record: nothing counted
}

// bucket is the per (model, effort, sidechain, role) aggregate of one
// transcript file's messages for one entity.
type bucket struct {
	Model     string    `json:"model"`
	Effort    string    `json:"effort,omitempty"` // "" when the lines record none, or in a snapshot from before B-0024
	Sidechain bool      `json:"sidechain"`
	Role      string    `json:"role,omitempty"` // "" in a snapshot from before F-0384
	Messages  int       `json:"messages"`
	First     time.Time `json:"first"`
	Last      time.Time `json:"last"`
	Counters  Counters  `json:"counters"`
	Premium   float64   `json:"premium,omitempty"` // Copilot (F-0629): the user-started calls' multiplier; never tokens
}

// fileAgg is one transcript file's share of an entity.
type fileAgg struct {
	Messages int      `json:"messages"`
	Buckets  []bucket `json:"buckets"`
	// Active time of the file (F-0528), additive: absent from a snapshot of
	// before it, which then reads as not measured (Timed false).
	Timed  bool             `json:"timed,omitempty"`
	Time   map[string]int64 `json:"time_ms,omitempty"` // phase + "/" + activity → milliseconds, rounded once per key (finish)
	WaitMs int64            `json:"wait_ms,omitempty"` // pauses that end in a prompt
	Spans  [][2]time.Time   `json:"spans,omitempty"`   // main-thread active intervals, united
	// Tool calls of the file (F-0685), additive: absent from a snapshot of
	// before it, which then reads as not measured (Tooled false).
	Tooled bool                           `json:"tooled,omitempty"`
	Tools  map[string]map[string]ToolStat `json:"tools,omitempty"`  // role → tool → stat
	Sub    string                         `json:"sub,omitempty"`    // a subagent file: its type
	Opened bool                           `json:"opened,omitempty"` // this entity opened that subagent
	// Friction of the file (F-0687), additive: nil is not measured.
	Friction *fileFriction `json:"friction,omitempty"`
}

func (f *fileAgg) add(m msg) {
	f.Messages++
	for i := range f.Buckets {
		b := &f.Buckets[i]
		if b.Model == m.model && b.Effort == m.effort && b.Sidechain == m.sidechain && b.Role == m.role {
			b.Messages++
			b.Counters = b.Counters.add(m.c)
			b.Premium += m.premium
			if m.ts.Before(b.First) {
				b.First = m.ts
			}
			if m.ts.After(b.Last) {
				b.Last = m.ts
			}
			return
		}
	}
	f.Buckets = append(f.Buckets, bucket{Model: m.model, Effort: m.effort, Sidechain: m.sidechain, Role: m.role, Messages: 1, First: m.ts, Last: m.ts, Counters: m.c, Premium: m.premium})
}

// aggKey addresses one (entity, session, transcript file) share.
type aggKey struct{ entity, session, file string }

// Compute reads the ledger and the transcripts of the sessions in scope — the
// sessions with a binding that resolves to id, or every ledger session when id
// is "" — and attributes each message to the binding in force at its
// timestamp. No ledger, or no binding for id, is a zero report with Reason.
// An id with children (an epic, F-0027) also sums their stamped anchors.
func Compute(in Inputs, id string) (Report, error) {
	r, err := own(in, id)
	if err != nil || id == "" {
		return r, err
	}
	return r, r.rollup(in.RepoDir)
}

// rollup walks id's descendants in the live parent/child tree (F-0027), at
// every depth, from their results in the backend clone: each stamped node adds
// its own anchor counters — never a stored total, which a descendant stamped
// later would leave stale — and every node without an anchor is named with its
// state, never skipped.
func (r *Report) rollup(repoDir string) error {
	features, err := store.LoadAllFeatures(repoDir)
	if err != nil {
		return err
	}
	byParent := store.ChildrenByParent(features)
	if len(byParent[r.ID]) == 0 {
		return nil
	}
	ro := &Rollup{Stamped: []string{}, Missing: []string{}, ByModel: map[string]Counters{}}
	seen := map[string]bool{r.ID: true}
	var walk func(id string)
	walk = func(id string) {
		for _, c := range byParent[id] {
			if seen[c.ID] {
				continue // a parent cycle in the data: each node counts once
			}
			seen[c.ID] = true
			if a, ok := readAnchor(repoDir, c.ID); ok {
				ro.Counters = ro.Counters.add(a.Counters)
				for m, c := range a.ByModel {
					ro.ByModel[m] = ro.ByModel[m].add(c)
				}
				ro.CopilotPremium += a.CopilotPremium
				ro.Stamped = append(ro.Stamped, c.ID)
			} else {
				ro.Missing = append(ro.Missing, fmt.Sprintf("%s (%s)", c.ID, c.State))
			}
			walk(c.ID)
		}
	}
	walk(r.ID)
	sort.Strings(ro.Stamped)
	sort.Strings(ro.Missing)
	total := r.Counters.add(ro.Counters)
	r.Children, r.Total = ro, &total
	return nil
}

// own is the cost of the sessions bound to id itself (Compute without the
// rollup). Both views read the same universe — every Claude Code session of
// the ledger — and attribute and dedup across it, so a message counts in one
// place only; the entity view then keeps what lands on id, and the
// unattributed messages of its own sessions.
func own(in Inputs, id string) (Report, error) {
	r := Report{ID: id, ByModel: map[string]Counters{}}
	binds, exists, err := readLedger(in.CacheDir)
	if err != nil {
		return r, err
	}
	if !exists {
		r.Reason = "no session bound"
		return r, nil
	}
	events, res := attributorAside(in.RepoDir)
	bySess := map[string][]Bind{}
	for _, b := range binds {
		bySess[b.Session] = append(bySess[b.Session], b)
	}
	var universe, other []string
	inScope := map[string]bool{}
	isCopilot := map[string]bool{} // sessions whose bindings are all copilot (F-0629)
	isCodex := map[string]bool{}   // sessions whose bindings are all codex (F-0669)
	for sess, bs := range bySess {
		claude, copilot, codex, mine := true, true, true, id == ""
		for _, b := range bs {
			claude = claude && b.Harness == HarnessClaudeCode
			copilot = copilot && b.Harness == HarnessCopilot
			codex = codex && b.Harness == HarnessCodex
			mine = mine || res.resolve(b.Entity) == id
		}
		switch {
		case !claude && !copilot && !codex && mine:
			other = append(other, sess)
		case claude || copilot || codex:
			universe = append(universe, sess)
			inScope[sess] = mine
			isCopilot[sess] = copilot
			isCodex[sess] = codex
		}
	}
	sort.Strings(other)
	if id != "" && len(other) > 0 {
		if _, err := events(); err != nil {
			return r, err
		}
		return Report{ID: id, ByModel: map[string]Counters{}},
			fmt.Errorf("%w; bound under another harness: %s", ErrUnsupportedHarness, strings.Join(other, ", "))
	}
	r.OtherHarness = other // project view: left out, named, instead of failing whole
	scoped := 0
	for _, mine := range inScope {
		if mine {
			scoped++
		}
	}
	if scoped == 0 && len(other) == 0 {
		r.Reason = "no session bound"
		if id != "" {
			r.Reason += " to " + id
		}
		_, err = events()
		return r, err
	}
	for _, sess := range universe {
		bs := bySess[sess]
		sort.SliceStable(bs, func(i, j int) bool { return bs[i].TS.Before(bs[j].TS) })
	}
	// Oldest binding first: on a message repeated across sessions, the
	// attributed copy wins, then the oldest session's.
	sort.Slice(universe, func(i, j int) bool {
		a, b := bySess[universe[i]][0].TS, bySess[universe[j]][0].TS
		if !a.Equal(b) {
			return a.Before(b)
		}
		return universe[i] < universe[j]
	})

	claudeSess, files, err := harnessFiles(in, universe, isCopilot, isCodex)
	if err != nil {
		return Report{ID: id, ByModel: map[string]Counters{}}, err
	}
	folds := foldSessions(in.CacheDir, claudeSess, files)
	att, err := events()
	if err != nil {
		return Report{ID: id, ByModel: map[string]Counters{}}, err
	}
	att.res = res // what the scope already resolved
	type owned struct {
		msg
		entity string
	}
	all := make([]owned, 0, countMsgs(folds)) // grown line by line, it is copied again and again
	type timed struct {
		ticks []tick
		spawn map[string]time.Time
	}
	read := map[string]timed{}
	kept := map[string]int{}
	pruned := map[string]bool{}
	for _, sess := range universe {
		if inScope[sess] {
			r.Sessions++
			if isCopilot[sess] {
				r.copilot().Sessions++
			}
			if isCodex[sess] {
				r.codex().Sessions++
			}
		}
		if len(files[sess]) == 0 {
			if inScope[sess] {
				r.SessionsWithoutTranscript++
				pruned[sess] = true
			}
			continue
		}
		var msgs []msg
		var ticks []tick
		switch {
		case isCodex[sess]:
			var check codexCheck
			msgs, ticks, check, err = readCodexSession(sess, files[sess])
			if err == nil && inScope[sess] {
				r.codex().note(sess, files[sess], check)
			}
		case isCopilot[sess]:
			var check copilotCheck
			msgs, ticks, check, err = readCopilotSession(sess, files[sess])
			if err == nil && inScope[sess] {
				r.copilot().note(sess, check)
			}
		default:
			msgs, ticks, err = folds[sess].msgs, folds[sess].ticks, folds[sess].err
		}
		if err != nil {
			return Report{ID: id, ByModel: map[string]Counters{}}, err
		}
		att.pullBack(bySess[sess], ticks)
		spawn := spawnTimes(msgs)
		// Out of scope, nothing of it can land on id. The Copilot and Codex
		// sessions are not timed (F-0629, F-0669).
		if inScope[sess] && !isCopilot[sess] && !isCodex[sess] {
			read[sess] = timed{ticks, spawn}
		}
		for _, m := range msgs {
			var e string
			e, m.role = att.entity(bySess[sess], spawn, m)
			o := owned{m, e}
			if m.key != "" {
				if i, ok := kept[m.key]; ok {
					if all[i].entity == "" && o.entity != "" {
						all[i] = o
					}
					continue
				}
				kept[m.key] = len(all)
			}
			all = append(all, o)
		}
	}

	agg := map[aggKey]*fileAgg{}
	for _, o := range all {
		switch {
		case o.entity == "":
			if inScope[o.session] {
				r.addUnattributed(o.msg)
			}
		case id == "" || o.entity == id:
			k := aggKey{o.entity, o.session, o.file}
			if agg[k] == nil {
				agg[k] = &fileAgg{}
			}
			agg[k].add(o.msg)
		}
	}
	for k, f := range agg {
		f.Timed = !strings.HasPrefix(k.file, "copilot/") && !strings.HasPrefix(k.file, "codex/") // read live, so its time is measured (F-0528); a Copilot or Codex log is not timed
	}
	for _, sess := range universe {
		if t, ok := read[sess]; ok {
			addTimes(agg, att, bySess[sess], t.spawn, sess, t.ticks, func(e string) bool { return id == "" || e == id })
			addTools(agg, att, bySess[sess], t.spawn, sess, t.ticks, func(e string) bool { return id == "" || e == id })
			addFriction(agg, att, bySess[sess], t.spawn, sess, t.ticks, in.ProjectDir, func(e string) bool { return id == "" || e == id })
		}
	}
	r.SessionsRecovered = fuseSnapshots(in.CacheDir, id, inScope, pruned, agg)

	// The anchor in the result is the durable record (C4): an entity whose
	// anchor covers more messages than its transcripts and snapshot still hold
	// (pruned since the stamp) reads from the anchor, and says so.
	byEntity := shares(agg)
	candidates := []string{id}
	if id == "" {
		candidates = nil
		for _, sess := range universe {
			for _, b := range bySess[sess] {
				if e := att.res.resolve(b.Entity); domain.IsFeatureID(e) && !slices.Contains(candidates, e) {
					candidates = append(candidates, e)
				}
			}
		}
	}
	stamped := map[string]bool{}
	for _, e := range candidates {
		if a, ok := readAnchor(in.RepoDir, e); ok && (byEntity[e] == nil || a.Messages > byEntity[e].Messages) {
			byEntity[e], stamped[e] = &a, true
		}
	}
	if id != "" {
		r.Source = "transcripts"
		if s := byEntity[id]; s != nil {
			r.addShare(s)
			if stamped[id] {
				r.Source, r.Sessions, r.Unattributed, r.UnattributedByModel = "stamp", s.Sessions, s.Unattributed, s.UnattributedByModel
			}
		}
		r.unknownRole()
		return r, nil
	}
	r.addEntities(byEntity, stamped)
	r.unknownRole()
	return r, nil
}

// addEntities folds every entity's share into the project view, and names the
// ones read from their stamp.
func (r *Report) addEntities(byEntity map[string]*share, stamped map[string]bool) {
	r.perEntity = byEntity
	for e, s := range byEntity {
		r.addShare(s)
		if r.Entities == nil {
			r.Entities = map[string]Counters{}
		}
		r.Entities[e] = s.Counters
		if s.Timing != nil {
			if r.EntityActive == nil {
				r.EntityActive = map[string]int64{}
			}
			r.EntityActive[e] = s.Timing.ActiveSeconds
		}
		if stamped[e] {
			r.FromStamp = append(r.FromStamp, e)
		}
	}
	sort.Strings(r.FromStamp)
	if r.Friction != nil {
		r.Friction.TopRereads = projectRereads(byEntity)
	}
}

// harnessFiles lists the logs of sessions, each under its own harness's home,
// and which of the sessions are Claude Code's.
func harnessFiles(in Inputs, sessions []string, isCopilot, isCodex map[string]bool) (claudeSess []string, files map[string][]tfile, err error) {
	var copilotSess, codexSess []string
	for _, sess := range sessions {
		switch {
		case isCopilot[sess]:
			copilotSess = append(copilotSess, sess)
		case isCodex[sess]:
			codexSess = append(codexSess, sess)
		default:
			claudeSess = append(claudeSess, sess)
		}
	}
	files, err = sessionFiles(in.Roots, claudeSess)
	if err != nil {
		return nil, nil, err
	}
	copilotFiles, err := copilotSessionFiles(in.CopilotRoots, copilotSess)
	if err != nil {
		return nil, nil, err
	}
	maps.Copy(files, copilotFiles)
	var codexFiles map[string][]tfile
	if len(codexSess) > 0 { // the walk of the Codex home only runs when the ledger has a Codex session (N-0276)
		if codexFiles, err = codexSessionFiles(in.CodexRoots, codexSess); err != nil {
			return nil, nil, err
		}
	}
	maps.Copy(files, codexFiles)
	return claudeSess, files, nil
}

// copilot is the report's Copilot block, allocated on first use.
func (r *Report) copilot() *CopilotUsage {
	if r.Copilot == nil {
		r.Copilot = &CopilotUsage{ByModel: map[string]float64{}}
	}
	return r.Copilot
}

// codex is the report's Codex block, allocated on first use.
func (r *Report) codex() *CodexUsage {
	if r.Codex == nil {
		r.Codex = &CodexUsage{}
	}
	return r.Codex
}

// note records which rollouts session sess was read from and what the reader
// could not vouch for in them.
func (c *CodexUsage) note(sess string, files []tfile, k codexCheck) {
	for _, f := range files {
		if !slices.Contains(c.Files, strings.TrimPrefix(f.rel, "codex/")) {
			c.Files = append(c.Files, strings.TrimPrefix(f.rel, "codex/"))
		}
	}
	sort.Strings(c.Files)
	if !slices.Contains(codexFixtureVersions, k.version) && !slices.Contains(c.UnverifiedVersions, k.version) {
		c.UnverifiedVersions = append(c.UnverifiedVersions, k.version)
		sort.Strings(c.UnverifiedVersions)
	}
	if k.mismatch {
		c.Mismatch = append(c.Mismatch, sess)
		sort.Strings(c.Mismatch)
	}
	for _, f := range k.skippedIn {
		c.Skipped = append(c.Skipped, fmt.Sprintf("%s: %d", strings.TrimPrefix(f.rel, "codex/"), f.n))
	}
	sort.Strings(c.Skipped)
}

// note records what the reader could not vouch for in session sess.
func (c *CopilotUsage) note(sess string, k copilotCheck) {
	if !copilotVersionVerified(k.version) && !slices.Contains(c.UnverifiedVersions, k.version) {
		c.UnverifiedVersions = append(c.UnverifiedVersions, k.version)
		sort.Strings(c.UnverifiedVersions)
	}
	if k.mismatch {
		c.Mismatch = append(c.Mismatch, sess)
		sort.Strings(c.Mismatch)
	}
	if k.unread {
		c.Unread = append(c.Unread, sess)
		sort.Strings(c.Unread)
	}
}

// Harnesses names the harnesses whose logs this report read, in a fixed
// order: claude-code, copilot, then codex (F-0629, F-0669).
func (r Report) Harnesses() []string {
	var out []string
	others := 0
	if r.Copilot != nil {
		others += r.Copilot.Sessions
	}
	if r.Codex != nil {
		others += r.Codex.Sessions
	}
	if r.Sessions > others || (r.Copilot == nil && r.Codex == nil) {
		out = append(out, HarnessClaudeCode)
	}
	if r.Copilot != nil {
		out = append(out, HarnessCopilot)
	}
	if r.Codex != nil {
		out = append(out, HarnessCodex)
	}
	return out
}

// unknownRole names the share of the counters no role covers — buckets
// harvested, or anchors stamped, before F-0384 — as the "unknown" role, so a
// breakdown never reads as complete when it is not. A cost with no role at
// all has no breakdown to complete.
// The effort breakdown (B-0024) gets the same "unknown" share: lines from
// before Claude Code recorded the effort.
func (r *Report) unknownRole() {
	unknownShare(r.ByRole, r.Counters)
	unknownShare(r.ByEffort, r.Counters)
	unknownSplit(r.ByRole, r.ByRoleModel, r.ByModel)
	unknownSplit(r.ByEffort, r.ByEffortModel, r.ByModel)
}

// unknownShare names the part of total that breakdown m does not cover as its
// "unknown" key; an empty breakdown stays empty.
func unknownShare(m map[string]Counters, total Counters) {
	if len(m) == 0 {
		return
	}
	var sum Counters
	for _, c := range m {
		sum = sum.add(c)
	}
	if gap := total.sub(sum); gap != (Counters{}) {
		m["unknown"] = gap
	}
}

// readAnchor reads the newest anchor of id (newestCusto).
func readAnchor(repoDir, id string) (share, bool) {
	_, a, _, ok := newestCusto(repoDir, id)
	return a, ok
}

// newestCusto is the newest "## Custo" section of id with a parseable anchor:
// the last erratum entry carrying one, else the result's own (F-0396 — the
// result of a done feature is immutable, so a backfill lands in its errata).
// section is the block as written; inResult tells where it lives.
func newestCusto(repoDir, id string) (section string, a share, inResult, ok bool) {
	return newestCustoIn(repoDir, id, func() ([]byte, error) {
		return os.ReadFile(filepath.Join(repoDir, "content", "features", id, "result.md"))
	})
}

// newestCustoIn is newestCusto with the result read by the caller's result.
func newestCustoIn(repoDir, id string, result func() ([]byte, error)) (section string, a share, inResult, ok bool) {
	read := func(doc string) (string, share, bool) {
		start, end, raw, found := custoSection(doc)
		var a share
		if !found || raw == "" || json.Unmarshal([]byte(raw), &a) != nil {
			return "", share{}, false
		}
		return doc[start:end], a, true
	}
	if errata, err := store.LoadErrata(repoDir, id); err == nil {
		items := store.ParseErrataItems(errata)
		for i := len(items) - 1; i >= 0; i-- {
			if section, a, ok := read(items[i].Text); ok {
				return section, a, false, true
			}
		}
	}
	raw, err := result()
	if err != nil {
		return "", share{}, false, false
	}
	section, a, ok = read(string(raw))
	return section, a, true, ok
}

// fuseSnapshots folds the harvested snapshots into the live shares, per
// (entity, session, file): the snapshot replaces the live read only when it
// saw more messages (a file pruned or truncated since) — replace, never sum:
// a live transcript holds everything its snapshot saw. id "" reads every
// snapshot. Returns how many pruned sessions came back from a snapshot.
func fuseSnapshots(cacheDir, id string, inScope, pruned map[string]bool, agg map[aggKey]*fileAgg) int {
	ids := []string{id}
	if id == "" {
		ids = snapshotIDs(cacheDir)
	}
	recovered := map[string]bool{}
	for _, e := range ids {
		for sess, ss := range loadSnapshot(cacheDir, e).Sessions {
			if ss == nil || !inScope[sess] {
				continue
			}
			for rel, f := range ss.Files {
				k := aggKey{e, sess, rel}
				if f != nil && (agg[k] == nil || f.Messages > agg[k].Messages) {
					agg[k] = f
					if pruned[sess] {
						recovered[sess] = true
					}
				}
			}
		}
	}
	return len(recovered)
}

// shares folds the per-file shares into one share per entity.
func shares(agg map[aggKey]*fileAgg) map[string]*share {
	out := map[string]*share{}
	for k, f := range agg {
		s := out[k.entity]
		if s == nil {
			s = &share{ID: k.entity, ByModel: map[string]Counters{}}
			out[k.entity] = s
		}
		s.foldTiming(k.file, f)
		s.foldTools(k.file, f)
		s.foldFriction(k.file, f)
		for _, b := range f.Buckets {
			s.Counters = s.Counters.add(b.Counters)
			if b.Sidechain {
				s.Sidechain = s.Sidechain.add(b.Counters)
			}
			s.ByModel[b.Model] = s.ByModel[b.Model].add(b.Counters)
			if b.Premium > 0 {
				s.CopilotPremium += b.Premium
				if s.CopilotPremiumByModel == nil {
					s.CopilotPremiumByModel = map[string]float64{}
				}
				s.CopilotPremiumByModel[b.Model] += b.Premium
			}
			s.addBreakdowns(b)
			s.Messages += b.Messages
			s.widen(b.First.UTC().Format(time.RFC3339), b.Last.UTC().Format(time.RFC3339))
		}
	}
	for _, s := range out {
		if s.Timing != nil {
			s.Timing.finish()
		}
		if s.noFriction {
			s.Friction = nil
		}
		if s.Friction != nil {
			s.Friction.DistinctFiles = len(s.files)
			s.Friction.TopRereads = topPaths(s.rereads, topRereads)
		}
		// ponytail: a card with no tool call and no subagent reads as not measured —
		// a session with no call is rarer than a transcript with no tool_use lines.
		if s.Tools != nil && len(s.Tools.ByRole) == 0 && len(s.Tools.Subagents) == 0 {
			s.Tools = nil
		}
	}
	return out
}

// addBreakdowns counts bucket b on its role and effort, each with its split
// by model (F-0776).
func (s *share) addBreakdowns(b bucket) {
	if b.Role != "" {
		if s.ByRole == nil {
			s.ByRole = map[string]Counters{}
		}
		s.ByRole[b.Role] = s.ByRole[b.Role].add(b.Counters)
		s.ByRoleModel = addModel(s.ByRoleModel, b.Role, b.Model, b.Counters)
		s.ByRoleModelEffort = addCombo(s.ByRoleModelEffort, b.Role, b.Model, cmp.Or(b.Effort, "unknown"), b.Counters)
	}
	if b.Effort != "" {
		if s.ByEffort == nil {
			s.ByEffort = map[string]Counters{}
		}
		s.ByEffort[b.Effort] = s.ByEffort[b.Effort].add(b.Counters)
		s.ByEffortModel = addModel(s.ByEffortModel, b.Effort, b.Model, b.Counters)
		s.ModelEfforts = addEfforts(s.ModelEfforts, b.Model, b.Effort)
	}
}

// addUnattributed counts message m, outside any binding, on the report.
func (r *Report) addUnattributed(m msg) {
	r.Unattributed = r.Unattributed.add(m.c)
	if r.UnattributedByModel == nil {
		r.UnattributedByModel = map[string]Counters{}
	}
	r.UnattributedByModel[m.model] = r.UnattributedByModel[m.model].add(m.c)
	if m.premium > 0 {
		r.copilot().Unattributed += m.premium
	}
}

// addEfforts records that model ran at efforts, keeping each model's list
// sorted and unique; a nil m is allocated.
func addEfforts(m map[string][]string, model string, efforts ...string) map[string][]string {
	if m == nil {
		m = map[string][]string{}
	}
	for _, e := range efforts {
		if i, found := slices.BinarySearch(m[model], e); !found {
			m[model] = slices.Insert(m[model], i, e)
		}
	}
	return m
}

// widen stretches the [First, Last] window (same-format RFC3339 UTC strings
// order as their instants).
func (s *share) widen(first, last string) {
	if first != "" && (s.First == "" || first < s.First) {
		s.First = first
	}
	if last > s.Last {
		s.Last = last
	}
}

// addShare folds an entity's share into the report.
func (r *Report) addShare(s *share) {
	r.Counters = r.Counters.add(s.Counters)
	r.Sidechain = r.Sidechain.add(s.Sidechain)
	for m, c := range s.ByModel {
		r.ByModel[m] = r.ByModel[m].add(c)
	}
	for role, c := range s.ByRole {
		if r.ByRole == nil {
			r.ByRole = map[string]Counters{}
		}
		r.ByRole[role] = r.ByRole[role].add(c)
	}
	for e, c := range s.ByEffort {
		if r.ByEffort == nil {
			r.ByEffort = map[string]Counters{}
		}
		r.ByEffort[e] = r.ByEffort[e].add(c)
	}
	r.ByRoleModel, r.ByEffortModel = addSplit(r.ByRoleModel, s.ByRoleModel), addSplit(r.ByEffortModel, s.ByEffortModel)
	r.addCombos(s.ByRoleModelEffort)
	for m, es := range s.ModelEfforts {
		r.ModelEfforts = addEfforts(r.ModelEfforts, m, es...)
	}
	r.Timing = r.Timing.merge(s.Timing)
	r.Tools = r.Tools.merge(s.Tools)
	r.Friction = r.Friction.merge(s.Friction)
	if r.ID != "" { // the project view has no one card's logs to sum
		r.Cerne = s.Cerne
	}
	if s.CopilotPremium > 0 {
		c := r.copilot()
		c.PremiumRequests += s.CopilotPremium
		for m, v := range s.CopilotPremiumByModel {
			c.ByModel[m] += v
		}
	}
	r.Messages += s.Messages
	w := share{First: r.First, Last: r.Last}
	w.widen(s.First, s.Last)
	r.First, r.Last = w.First, w.Last
}

// governing is the binding in force for m: the last retro binding of m's
// subagent, whatever its instant (F-0384); else the last binding of m's own
// subagent at or before m.ts; else, for a subagent, the main thread's binding
// in force at its first message (spawned is that instant — a background
// subagent keeps the entity it was launched for when the main thread rebinds
// meanwhile, C2; a nested one inherits the main thread's); else, on the main
// thread, its last binding at or before m.ts. false when none, or when m.ts is
// unreadable. binds are sorted by TS.
func governing(binds []Bind, m msg, spawned time.Time) (Bind, bool) {
	if m.ts.IsZero() {
		return Bind{}, false
	}
	at := m.ts
	if m.agent != "" && !spawned.IsZero() && spawned.Before(at) {
		at = spawned
	}
	var main, own, retro *Bind
	for i, b := range binds {
		switch {
		case b.Retro:
			if b.Agent != "" && b.Agent == m.agent {
				retro = &binds[i]
			}
		case b.start(m.agent).After(m.ts):
		case b.Agent == "" && !b.start(m.agent).After(at):
			main = &binds[i]
		case b.Agent != "" && b.Agent == m.agent:
			own = &binds[i]
		}
	}
	if retro != nil {
		return *retro, true
	}
	if own != nil {
		return *own, true
	}
	if main != nil {
		return *main, true
	}
	return Bind{}, false
}

// start is the instant b begins governing agent's messages ("" is the main
// thread): a Turn bind's pulled-back start (pullBack), else its own TS. A
// subagent launched before TS with the previous card still open keeps that card
// (C2, B-0188): for it b begins at TS.
func (b Bind) start(agent string) time.Time {
	if b.from.IsZero() || agent != "" && b.prevOpen {
		return b.TS
	}
	return b.from
}

// pullBack gives each Turn bind of the main thread (binds sorted by TS) the
// start of its claim: the last human prompt of the session before it (never
// another session's message or a task notice: they wake the session, no person
// asked), but never before the previous main bind, nor before the close of the
// card it bound (B-0188) — so the card a session switches to owns the turn that
// led to the switch, tokens and time alike (F-0528 crit. 9). A bind without a
// prompt before it, or without Turn (an older ledger line), claims from its own
// TS.
func (a attributor) pullBack(binds []Bind, ticks []tick) {
	var prompts []time.Time
	for _, k := range ticks {
		if k.typ == tickPrompt && k.human && k.m.agent == "" && !k.m.sidechain {
			prompts = append(prompts, k.m.ts)
		}
	}
	slices.SortFunc(prompts, func(a, b time.Time) int { return a.Compare(b) })
	var prev *Bind
	for i := range binds {
		b := &binds[i]
		if b.Agent != "" || b.Retro {
			continue
		}
		if b.Turn {
			if j, _ := slices.BinarySearchFunc(prompts, b.TS, func(p, t time.Time) int { return p.Compare(t) }); j > 0 {
				from := prompts[j-1]
				if prev != nil {
					floor := prev.TS
					if c, ok := a.closeOf(*prev); ok && !c.After(b.TS) {
						floor = c
					} else {
						b.prevOpen = true
					}
					if floor.After(from) {
						from = floor
					}
				}
				if from.Before(b.TS) {
					b.from = from
				}
			}
		}
		prev = b
	}
}

// spawnTimes maps each subagent of a session to its first message's ts.
func spawnTimes(msgs []msg) map[string]time.Time {
	first := map[string]time.Time{}
	for _, m := range msgs {
		if m.agent != "" && !m.ts.IsZero() && (first[m.agent].IsZero() || m.ts.Before(first[m.agent])) {
			first[m.agent] = m.ts
		}
	}
	return first
}

// closeEvents end a binding: the work finished, or the feature leaving
// in_development (complete, supersede; the others cannot follow a start and
// are listed so no terminal move is ever missed).
var closeEvents = map[string]bool{
	"work.done": true, "work.abandoned": true,
	"feature.completed": true, "feature.superseded": true, "feature.rejected": true,
	"feature.accepted": true, "feature.reverted": true,
}

// attributor decides the entity each message counts on: the governing
// binding, capped at the close of the entity it bound (C1) — the ledger has
// no unbind line, the event log already knows when the work or feature ended.
type attributor struct {
	res    resolver
	closes map[string][]time.Time // bound id → its close events, ascending
	life   map[string][]lifeMove  // entity → its lifecycle events, ascending (F-0528)
}

func newAttributor(repoDir string) (attributor, error) {
	events, err := store.ReadEvents(repoDir)
	if err != nil {
		return attributor{}, err
	}
	closes := map[string][]time.Time{}
	life := map[string][]lifeMove{}
	for _, ev := range events {
		if closeEvents[ev.Type] {
			closes[ev.EntityID] = append(closes[ev.EntityID], ev.At)
		}
		if _, ok := lifeEvents[ev.Type]; ok {
			life[ev.EntityID] = append(life[ev.EntityID], lifeMove{ev.At, ev.Type})
		}
	}
	for _, ts := range closes {
		sort.Slice(ts, func(i, j int) bool { return ts[i].Before(ts[j]) })
	}
	for _, evs := range life {
		sort.SliceStable(evs, func(i, j int) bool { return evs[i].at.Before(evs[j].at) })
	}
	return attributor{res: newResolver(repoDir), closes: closes, life: life}, nil
}

// attributorAside starts reading the event log and returns what waits for it:
// the transcripts are read meanwhile (B-0184). res is its resolver, which needs
// no event.
func attributorAside(repoDir string) (get func() (attributor, error), res resolver) {
	res = newResolver(repoDir)
	get = sync.OnceValues(func() (attributor, error) {
		att, err := newAttributor(repoDir)
		att.res = res
		return att, err
	})
	go get()
	return get, res
}

// entity is m's entity and role under its session's binds (sorted by TS) and
// subagent spawn times; "" when no binding governs m or the bound entity had
// closed by m's timestamp.
func (a attributor) entity(binds []Bind, spawn map[string]time.Time, m msg) (id, role string) {
	b, ok := a.inForce(binds, m, spawn[m.agent])
	if !ok {
		return "", ""
	}
	return a.res.resolve(b.Entity), roleOf(b, m)
}

// inForce is the bind m counts on: the governing one while its entity is open;
// else, for what no bind holds (B-0191), the first Earlier bind made after m (a
// subagent: after it was spawned). What another bind holds is never taken.
func (a attributor) inForce(binds []Bind, m msg, spawned time.Time) (Bind, bool) {
	if b, ok := governing(binds, m, spawned); ok && !a.closed(b, m.ts) {
		return b, true
	}
	at := m.ts
	if m.agent != "" && !spawned.IsZero() && spawned.Before(at) {
		at = spawned
	}
	for _, b := range binds {
		if b.Earlier && b.Agent == "" && !at.IsZero() && at.Before(b.TS) {
			return b, true
		}
	}
	return Bind{}, false
}

// roleOf is m's role under its governing bind b (F-0384): the bind's role;
// else, on a subagent, its agentType (dev → builder) or a `git commit` in its
// Bash calls (F-0601, whatever else it read), then what its transcript
// says it was (classifyRole, F-0396: judge or critic), then code-reviewer →
// critic, any other or none → other; else main.
func roleOf(b Bind, m msg) string {
	switch {
	case b.Role != "":
		return b.Role
	case m.agent == "":
		return "main"
	case m.kind == "dev" || m.committed:
		return "builder"
	case m.class != "":
		return m.class
	case m.kind == "code-reviewer":
		return "critic"
	}
	return "other"
}

// closeOf is the first close of b's entity at or after b began.
func (a attributor) closeOf(b Bind) (time.Time, bool) {
	for _, c := range a.closes[b.Entity] {
		if !c.Before(b.TS) {
			return c, true
		}
	}
	return time.Time{}, false
}

// closed reports whether b's entity closed after b began and at or before t.
func (a attributor) closed(b Bind, t time.Time) bool {
	c, ok := a.closeOf(b)
	return ok && !t.Before(c)
}

// resolver maps a bound id to the entity its tokens count on.
type resolver struct {
	cards func() map[string]string // W- with exactly one feature-shaped ref → that feature
}

// newResolver reads the works once, when the first W- is asked for; several
// goroutines may share it.
func newResolver(repoDir string) resolver {
	return resolver{sync.OnceValue(func() map[string]string {
		works, _ := store.LoadReadableWorks(repoDir) // one that does not read stays itself
		cards := map[string]string{}
		for _, w := range works {
			refs := slices.DeleteFunc(slices.Clone(w.Refs), func(ref string) bool { return !domain.IsFeatureID(ref) })
			if len(refs) == 1 {
				cards[w.ID] = refs[0]
			}
		}
		return cards
	})}
}

// resolve: an F-/E-/T- is itself; a W- with exactly one feature-shaped ref is
// that feature; any other W- stays itself, seen only in the project view —
// ambiguity never becomes a guess.
func (r resolver) resolve(id string) string {
	if id == "" || domain.IsFeatureID(id) {
		return id
	}
	return cmp.Or(r.cards()[id], id)
}

// Roles lists r's roles, sorted, when one is not main: a main-thread-only cost
// has no per-role view to show (F-0384).
func (r Report) Roles() []string {
	if _, main := r.ByRole["main"]; len(r.ByRole) == 0 || main && len(r.ByRole) == 1 {
		return nil
	}
	return slices.Sorted(maps.Keys(r.ByRole))
}
