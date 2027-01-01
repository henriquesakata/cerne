package app

import (
	"cmp"
	"maps"
	"slices"
	"strings"

	"github.com/henriquesakata/cerne/internal/cost"
	"github.com/henriquesakata/cerne/internal/stats"
)

// ComparedRoles are the roles the comparison offers; the first is the default.
var ComparedRoles = []string{"builder", "critic", "judge", "main"}

// mostShare is the part of a role's cost that puts a card in one pair's group.
const mostShare = 0.8

// RoleCombos lists every role, model and effort that worked on the card of r,
// by role and then the costliest first, each weighed by its model (F-0829).
func RoleCombos(r cost.Report, p *cost.Pricer) []CostCombo {
	out := []CostCombo{}
	roles := slices.Collect(maps.Keys(r.ByRole))
	order := func(role string) int {
		if i := slices.Index([]string{"builder", "critic", "judge", "main", "other", "unknown"}, role); i >= 0 {
			return i
		}
		return len(roles) + 6
	}
	slices.SortFunc(roles, func(a, b string) int { return cmp.Or(order(a)-order(b), strings.Compare(a, b)) })
	for _, role := range roles {
		rows, _ := roleRows(r, role, p)
		out = append(out, rows...)
	}
	if len(roles) == 0 && r.Counters != (cost.Counters{}) { // no role at all: one unmeasured row
		out = append(out, CostCombo{Role: "unknown", Weighted: cost.OldWeighted(r.Counters), Share: 1})
	}
	return out
}

// roleRows is role's combinations on the card of r: the stamp's own where they
// cover the role, else its split by model, with the model's one effort. With
// neither, split is false: one unnamed row, in the flat sum.
func roleRows(r cost.Report, role string, p *cost.Pricer) (rows []CostCombo, split bool) {
	total := r.ByRole[role]
	row := func(model, effort string, w float64) {
		rows = append(rows, CostCombo{Role: role, Model: model, Effort: effort, Weighted: w})
	}
	pairs := map[string]cost.Counters{}
	for model, efforts := range r.ByRoleModelEffort[role] {
		for effort, c := range efforts {
			pairs[model+"\x00"+effort] = c
		}
	}
	switch byModel := r.ByRoleModel[role]; {
	case len(pairs) > 0 && p.Covers(total, pairs):
		for key, c := range pairs {
			model, effort, _ := strings.Cut(key, "\x00")
			row(model, effort, p.Weigh(model, c))
		}
		split = true
	case len(byModel) > 0 && p.Covers(total, byModel):
		for model, c := range byModel {
			effort := "unknown"
			if es := r.ModelEfforts[model]; len(es) == 1 {
				effort = es[0]
			}
			row(model, effort, p.Weigh(model, c))
		}
		split = true
	default:
		row("", "", cost.OldWeighted(total))
	}
	slices.SortFunc(rows, func(a, b CostCombo) int {
		return cmp.Or(cmp.Compare(b.Weighted, a.Weighted), strings.Compare(a.Model, b.Model), strings.Compare(a.Effort, b.Effort))
	})
	var sum float64
	for _, c := range rows {
		sum += c.Weighted
	}
	for i := range rows {
		if sum > 0 {
			rows[i].Share = rows[i].Weighted / sum
		}
	}
	return rows, split
}

// roleModels compares, for each role, the cards of fs (sorted by completion)
// by the model and effort that did it (F-0829). level is the screen's filter.
func roleModels(level string, fs []CostFeature, reports map[string]cost.Report, rework map[string]*stats.Rework, minSample int) map[string]RoleComparison {
	p := NewPricer()
	out := map[string]RoleComparison{}
	for _, role := range ComparedRoles {
		out[role] = compareRole(role, level, fs, reports, rework, minSample, p)
	}
	return out
}

// roleLevel is the level the role is compared within: the filter's, else the
// one with more measured cards, a tie by the last delivered.
func roleLevel(filter, role string, fs []CostFeature, rows map[string][]CostCombo) string {
	if filter != "" {
		if filter == "unknown" {
			return ""
		}
		return filter
	}
	n, most, level := map[string]int{}, 0, ""
	for _, f := range fs {
		if f.Level != "" && rows[f.ID] != nil {
			n[f.Level]++
			most = max(most, n[f.Level])
		}
	}
	for _, f := range fs { // the last one of a tied level wins
		if rows[f.ID] != nil && f.Level != "" && n[f.Level] == most {
			level = f.Level
		}
	}
	return level
}

func compareRole(role, filter string, fs []CostFeature, reports map[string]cost.Report, rework map[string]*stats.Rework, minSample int, p *cost.Pricer) RoleComparison {
	rows := map[string][]CostCombo{} // the measured cards only
	for _, f := range fs {
		if r := reports[f.ID]; r.ByRole[role] != (cost.Counters{}) {
			if got, split := roleRows(r, role, p); split {
				rows[f.ID] = got
			}
		}
	}
	out := RoleComparison{Level: roleLevel(filter, role, fs, rows), Groups: []RoleGroup{}}
	members := map[[2]string][]CostFeature{} // {model, effort}; {"", ""} is mixed
	for _, f := range fs {
		r := reports[f.ID]
		switch {
		case f.Level == "":
			out.Excluded.NoLevel++
		case out.Level != "" && f.Level != out.Level:
			out.Excluded.OtherLevel++
		case len(r.ByRoleModel) == 0 || r.ByRole[role] != (cost.Counters{}) && rows[f.ID] == nil:
			out.Excluded.NoSplit++
		case rows[f.ID] == nil:
			out.Excluded.NoRole++
		default:
			out.Entered++
			key := [2]string{}
			if top := rows[f.ID][0]; top.Share >= mostShare-1e-9 {
				key = [2]string{top.Model, top.Effort}
			}
			members[key] = append(members[key], f)
		}
	}
	comparable := 0
	for key, cards := range members {
		g := measureGroup(cards, rows, rework)
		g.Model, g.Effort, g.Small = key[0], key[1], g.N < minSample
		if groupRank(g) == 0 {
			comparable++
		}
		out.Groups = append(out.Groups, g)
	}
	out.Comparable = comparable >= 2
	slices.SortFunc(out.Groups, func(a, b RoleGroup) int {
		return cmp.Or(groupRank(a)-groupRank(b), b.N-a.N, strings.Compare(a.Model, b.Model), strings.Compare(a.Effort, b.Effort))
	})
	return out
}

// groupRank orders the groups: with a sample, small, then mixed and unknown
// effort, which are no group to compare.
func groupRank(g RoleGroup) int {
	switch {
	case g.Model == "":
		return 2
	case g.Effort == "unknown":
		return 3
	case g.Small:
		return 1
	}
	return 0
}

// measureGroup measures cards: each measure over the ones that have it, nil with
// none.
func measureGroup(cards []CostFeature, rows map[string][]CostCombo, rework map[string]*stats.Rework) RoleGroup {
	g := RoleGroup{N: len(cards), Cards: []RoleCard{}}
	var costs, times []float64
	for _, f := range cards {
		c := RoleCard{ID: f.ID, Title: f.Title, Pairs: rows[f.ID]}
		for _, pair := range c.Pairs {
			c.Weighted += pair.Weighted
		}
		costs = append(costs, c.Weighted)
		g.Sum += c.Weighted
		if t := f.Time; t != nil {
			sec := t.ActiveSeconds
			if t.Sidechain != nil {
				sec += t.Sidechain.ActiveSeconds
			}
			c.AgentSeconds = &sec
			times = append(times, float64(sec))
		}
		if w := rework[f.ID]; w != nil {
			total := w.Total()
			c.Rework = &total
			g.Rework = g.Rework.add(total > 0)
		}
		if f.Critic != nil {
			g.Critic = g.Critic.add(f.Critic.Majors > 0)
		}
		if f.HasGauntlet {
			g.Judge = g.Judge.add(f.Defeats > 0)
		}
		g.Cards = append(g.Cards, c)
	}
	g.Median = stats.Median(costs)
	if len(times) > 0 {
		g.Time = &RoleTime{Median: stats.Median(times), N: len(times)}
	}
	return g
}

// add counts one card that has the record; nil is no card yet.
func (p *RolePart) add(with bool) *RolePart {
	if p == nil {
		p = &RolePart{}
	}
	p.Of++
	p.With += count(with)
	return p
}

// RoleComparison is what each model and effort cost in one role (F-0829).
type RoleComparison struct {
	Level      string       `json:"level"` // "" with no measured card
	Entered    int          `json:"entered"`
	Excluded   RoleExcluded `json:"excluded"`
	Comparable bool         `json:"comparable"`
	Groups     []RoleGroup  `json:"groups"`
}

// RoleExcluded counts the cards left out, each by the first reason that holds.
type RoleExcluded struct {
	NoLevel    int `json:"no_level"`
	OtherLevel int `json:"other_level"`
	NoSplit    int `json:"no_split"`
	NoRole     int `json:"no_role"`
}

// RoleGroup is the cards one model and effort did the role on.
type RoleGroup struct {
	Model  string     `json:"model"`
	Effort string     `json:"effort"`
	N      int        `json:"n"`
	Small  bool       `json:"small"`
	Median float64    `json:"median"`
	Sum    float64    `json:"sum"`
	Time   *RoleTime  `json:"time"`
	Rework *RolePart  `json:"rework"`
	Critic *RolePart  `json:"critic"`
	Judge  *RolePart  `json:"judge"`
	Cards  []RoleCard `json:"cards"`
}

// RoleTime is the median agent time of the N cards that have it.
type RoleTime struct {
	Median float64 `json:"median"`
	N      int     `json:"n"`
}

// RolePart is With of the Of cards that have the record.
type RolePart struct {
	With int `json:"with"`
	Of   int `json:"of"`
}

// RoleCard is one card of a group.
type RoleCard struct {
	ID           string      `json:"id"`
	Title        string      `json:"title"`
	Weighted     float64     `json:"weighted"`
	AgentSeconds *int64      `json:"agent_seconds"`
	Rework       *int        `json:"rework"`
	Pairs        []CostCombo `json:"pairs"`
}

// CostCombo is one role, model and effort that worked on a card.
type CostCombo struct {
	Role     string  `json:"role"`
	Model    string  `json:"model"`
	Effort   string  `json:"effort"`
	Weighted float64 `json:"weighted"`
	Share    float64 `json:"share"`
}
