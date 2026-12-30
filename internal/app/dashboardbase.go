package app

import (
	"cmp"
	"errors"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/henriquesakata/cerne/internal/domain"
	"github.com/henriquesakata/cerne/internal/lint"
	"github.com/henriquesakata/cerne/internal/models"
	"github.com/henriquesakata/cerne/internal/stats"
	"github.com/henriquesakata/cerne/internal/store"
)

// The least data each block needs, and when the strip says the base is hardly
// consulted (F-0708).
const (
	dashTop           = 5
	dashMinSearches   = 8  // the period's searches before their fate is charted
	dashMinWorks      = 2  // measured works before their spend is charted
	dashRarelyItems   = 20 // live items from which a base ought to be consulted
	dashRarelyQueries = 8  // and the agent searches under which it hardly is
)

// liveItem is one knowledge item still in force.
type liveItem struct {
	kind       string
	components []string
	created    time.Time
}

// liveKnowledge is the live items of every knowledge kind, and the notes and
// runbooks it had to read for that.
func liveKnowledge(repoDir string) ([]liveItem, []store.Note, []store.Runbook, error) {
	notes, err1 := store.LoadAllNotes(repoDir)
	refs, err2 := store.LoadAllReferences(repoDir)
	decs, err3 := store.LoadAllDecisions(repoDir)
	rbs, err4 := store.LoadAllRunbooks(repoDir)
	research, err5 := store.LoadAllResearch(repoDir)
	if err := errors.Join(err1, err2, err3, err4, err5); err != nil {
		return nil, nil, nil, err
	}
	var out []liveItem
	for _, n := range notes {
		if n.State == domain.NoteActive {
			out = append(out, liveItem{"note", n.Components, n.CreatedAt})
		}
	}
	for _, r := range refs {
		if r.State == domain.ReferenceCurrent {
			out = append(out, liveItem{"reference", r.Components, r.CreatedAt})
		}
	}
	for _, d := range decs {
		if d.State == domain.DecisionActive {
			out = append(out, liveItem{"decision", d.Components, d.CreatedAt})
		}
	}
	for _, r := range rbs {
		if r.State == domain.RunbookActive {
			out = append(out, liveItem{"runbook", r.Components, r.CreatedAt})
		}
	}
	for _, q := range research {
		out = append(out, liveItem{"research", q.Components, q.CreatedAt})
	}
	return out, notes, rbs, nil
}

// dashBase fills the indicators and blocks of a project with no feature flow:
// what enters the base (the event log), what is in it, and what this machine's
// logs say the agents did with it.
func dashBase(rep *DashboardReport, p dashPeriod, repoDir string, events []domain.Event, now time.Time) ([]store.Note, error) {
	cacheDir := filepath.Dir(repoDir)
	items, notes, rbs, err := liveKnowledge(repoDir)
	if err != nil {
		return nil, err
	}
	works, err := store.LoadAllWorks(repoDir)
	if err != nil {
		return nil, err
	}
	out := &DashboardBase{LiveTotal: len(items), Created: p.cols.empty(), ClosedWorks: p.cols.empty(),
		Themes: []DashboardTheme{}, Kinds: []DashboardKind{}, Notes: []NoteCount{},
		WorkSpend: []DashboardColumn{}, TopWorks: []DashboardItem{}, Changes: []stats.Marker{},
		Agents: []DashboardAgent{}, Skills: []DashboardSkill{}, Runbooks: []DashboardRunbook{}, Gaps: []Gap{},
		Attention: DashboardAttention{StalledRuns: []string{}}}
	rep.Base = out

	var created dashSample
	for _, ev := range events {
		kind, action, _ := strings.Cut(ev.Type, ".")
		if action != "created" || !slices.Contains(usageKinds, kind) {
			continue
		}
		created.add(p.side(ev.At), 1)
		p.cols.add(out.Created, ev.At, kind, 1)
	}
	rep.Indicators["new_knowledge"] = created.indicator(p.known, countValue)
	dashThemes(out, items, p.since)

	if err := dashWorks(rep, p, repoDir, works); err != nil {
		return nil, err
	}
	agentSearches := dashSearches(rep, p, cacheDir, now)

	top, tot := deliveredSince(cacheDir, p.since, notes)
	out.Notes, out.UseSince = top[:min(len(top), dashTop)], tot.UseSince
	for _, a := range ToolUsage(cacheDir, p.since).Agents {
		out.Agents = append(out.Agents, DashboardAgent{a.Agent, a.Calls, a.Failed})
	}
	for _, s := range SkillUsage(cacheDir, p.since).Skills {
		if s.Calls > 0 {
			out.Skills = append(out.Skills, DashboardSkill{s.Name, s.Calls})
		}
	}
	slices.SortFunc(out.Skills, func(a, b DashboardSkill) int {
		return cmp.Or(b.Calls-a.Calls, strings.Compare(a.Name, b.Name))
	})
	out.Skills = out.Skills[:min(len(out.Skills), dashTop)]
	if out.Runbooks, err = dashRunbooks(repoDir, p, works, rbs); err != nil {
		return nil, err
	}

	gaps := Gaps(cacheDir, now, rep.Days).Gaps
	out.Gaps = gaps[:min(len(gaps), dashTop)]
	out.Attention.Unanswered = len(gaps)
	out.Attention.RarelyQueried = len(items) >= dashRarelyItems && agentSearches < dashRarelyQueries
	for _, n := range notes {
		if NoteUnreviewed(repoDir, n) {
			out.Attention.UnreviewedNotes++
		}
	}
	stalled, err := lint.RunStalledFindings(repoDir, works)
	if err != nil {
		return nil, err
	}
	for _, f := range stalled {
		out.Attention.StalledRuns = append(out.Attention.StalledRuns, f.Entity)
	}
	return notes, nil
}

// dashThemes counts the live items by kind and by component, keeping the five
// components with the most.
func dashThemes(out *DashboardBase, items []liveItem, since time.Time) {
	kinds, themes := map[string]int{}, map[string]*DashboardTheme{}
	for _, it := range items {
		kinds[it.kind]++
		for _, c := range slices.Compact(slices.Sorted(slices.Values(it.components))) {
			th := themes[c]
			if th == nil {
				th = &DashboardTheme{Component: c}
				themes[c] = th
			}
			th.N++
			if !it.created.Before(since) {
				th.New++
			}
		}
	}
	for k, n := range kinds {
		out.Kinds = append(out.Kinds, DashboardKind{k, n})
	}
	slices.SortFunc(out.Kinds, func(a, b DashboardKind) int { return cmp.Or(b.N-a.N, strings.Compare(a.Kind, b.Kind)) })
	for _, th := range themes {
		out.Themes = append(out.Themes, *th)
	}
	slices.SortFunc(out.Themes, func(a, b DashboardTheme) int {
		return cmp.Or(b.N-a.N, strings.Compare(a.Component, b.Component))
	})
	out.Themes = out.Themes[:min(len(out.Themes), dashTop)]
}

// dashWorks counts every closed work, and charts what they cost by the rule of
// the costs screen's Works tab once two of the period's have a measure.
func dashWorks(rep *DashboardReport, p dashPeriod, repoDir string, works []store.Work) error {
	out := rep.Base
	var closed, spend dashSample
	var charted []*store.WorkCost
	for _, w := range works {
		closed := w.State == domain.WorkDone || w.State == domain.WorkAbandoned
		if closed && w.Cost != nil && p.shows(workEnd(w)) && costStaysOnWork(w) {
			charted = append(charted, w.Cost)
		}
	}
	pricer, weights := worksSums(charted, nil)
	out.Unpriced = slices.ContainsFunc(weights, func(w models.ModelWeights) bool { return w.Old })
	cols := p.cols.empty()
	top := []DashboardItem{}
	for _, w := range works {
		if w.State != domain.WorkDone && w.State != domain.WorkAbandoned {
			continue
		}
		end := workEnd(w)
		side := p.side(end)
		closed.add(side, 1)
		p.cols.add(out.ClosedWorks, end, "work", 1)
		if w.Cost == nil || w.Cost.Unmeasured != "" || !costStaysOnWork(w) {
			continue
		}
		weighted, _, _ := workWeighted(pricer, w.Cost)
		out.OldSumWorks += count(p.shows(end) && noSplit(pricer, w.Cost))
		spend.add(side, weighted)
		p.cols.add(cols, end, "work", weighted)
		if side == 1 {
			top = append(top, DashboardItem{ID: w.ID, Title: w.Title, Weighted: weighted})
		}
	}
	rep.Indicators["works_closed"] = closed.indicator(p.known, countValue)
	if len(spend.cur) < dashMinWorks {
		return nil
	}
	rep.Indicators["work_spend"] = spend.indicator(p.known, valueOf(sum))
	out.WorkSpend, out.TopWorks = cols, costliestItems(top)
	decs, err := store.LoadAllDecisions(repoDir)
	if err != nil {
		return err
	}
	for _, m := range processMarkers(decs) {
		if !m.At.Before(p.cols.first) {
			out.Changes = append(out.Changes, m)
		}
	}
	return nil
}

// dashSearches fills the agents' searches and questions and the share of
// searches that led to a read (the usage screen's rule, over every search), and
// returns the period's agent count. A guide question is not one: the guide is
// the manual in the binary. The period before is known only if the log began
// before it.
func dashSearches(rep *DashboardReport, p dashPeriod, cacheDir string, now time.Time) int {
	queries := readQueries(cacheDir)
	known := len(queries) > 0 && !queries[0].TS.After(p.prevSince)
	var asked dashSample
	for _, q := range queries {
		if q.Actor == "agent" && q.Command != "guide" {
			asked.add(p.side(q.TS), 1)
		}
	}
	agents := len(asked.cur)
	fate, _ := unreadSearches(cacheDir, p.since, now)
	fateBoth, _ := unreadSearches(cacheDir, p.prevSince, now)
	share := func(read, total int) *float64 {
		if total == 0 {
			return nil
		}
		return floatp(float64(read) / float64(total))
	}
	rep.Indicators["searches"] = asked.indicator(known, countValue)
	read := DashboardIndicator{Value: share(fate.Read, fate.Total), N: fate.Total}
	if known {
		n := fateBoth.Total - fate.Total
		read.Previous, read.PreviousN = share(fateBoth.Read-fate.Read, n), &n
	}
	rep.Indicators["search_read_share"] = read
	if fate.Total >= dashMinSearches {
		rep.Base.Searches = &fate
	}
	return agents
}

// dashRunbooks is the five runbooks most run in the period, with how many runs
// departed from them by the rule of 'runbook report'.
func dashRunbooks(repoDir string, p dashPeriod, works []store.Work, rbs []store.Runbook) ([]DashboardRunbook, error) {
	title := map[string]string{}
	for _, rb := range rbs {
		title[rb.ID] = rb.Title
	}
	by := map[string]*DashboardRunbook{}
	for _, w := range works {
		if p.side(w.CreatedAt) != 1 {
			continue
		}
		run, err := store.LoadRun(repoDir, w.ID)
		if errors.Is(err, store.ErrNotFound) {
			continue
		}
		if err != nil {
			return nil, err
		}
		r := by[run.Runbook]
		if r == nil {
			r = &DashboardRunbook{ID: run.Runbook, Title: title[run.Runbook]}
			by[run.Runbook] = r
		}
		r.Runs++
		if len(RunDeviations(run)) > 0 {
			r.Deviated++
		}
	}
	out := []DashboardRunbook{}
	for _, r := range by {
		out = append(out, *r)
	}
	slices.SortFunc(out, func(a, b DashboardRunbook) int {
		return cmp.Or(b.Runs-a.Runs, b.Deviated-a.Deviated, strings.Compare(a.ID, b.ID))
	})
	return out[:min(len(out), dashTop)], nil
}
