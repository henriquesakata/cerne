package app

import (
	"cmp"
	"encoding/json"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/henriquesakata/cerne/internal/domain"
	"github.com/henriquesakata/cerne/internal/lint"
	"github.com/henriquesakata/cerne/internal/stats"
	"github.com/henriquesakata/cerne/internal/store"
)

// MinCardGroup is how many cards with a record a group needs before it is
// compared with another (F-0721).
const MinCardGroup = 8

// UsageTotals is what the records of a set of cards add up to.
type UsageTotals struct {
	NotesShown  int         `json:"notes_shown"`
	NotesCritic int         `json:"notes_sent_to_critic,omitempty"`
	NotesOpened int         `json:"notes_opened"`
	NotesCut    *int        `json:"notes_cut"` // null when no card measured it
	CutCards    int         `json:"cards_with_cut_measured"`
	CutOpened   map[int]int `json:"cut_opened_by_position"`
	Reads       map[int]int `json:"reads_by_search_position"`
}

func newUsageTotals() UsageTotals {
	return UsageTotals{CutOpened: map[int]int{}, Reads: map[int]int{}}
}

func (t *UsageTotals) add(u *CardUsage) {
	t.NotesShown += len(u.Shown)
	t.NotesCritic += len(u.Critic)
	for _, n := range u.Shown {
		if n.Opened {
			t.NotesOpened++
		}
	}
	if u.Cut != nil {
		if t.NotesCut == nil {
			t.NotesCut = new(int)
		}
		*t.NotesCut += *u.Cut
		t.CutCards++
	}
	for _, c := range u.CutOpened {
		t.CutOpened[c.Position]++
	}
	for pos, n := range u.Searches.ReadsByPosition {
		t.Reads[pos] += n
	}
}

// UsageGroup is the totals of the cards that share one condition.
type UsageGroup struct {
	Value  string `json:"value"`
	Cards  int    `json:"cards"`
	TooFew bool   `json:"too_few"`
	UsageTotals
}

// NoteAnswer is the newest cerne note feedback of a card.
type NoteAnswer struct {
	Helped []string `json:"helped"`
	Noise  []string `json:"noise"`
	Star   []string `json:"star,omitempty"` // of Helped (F-0824)
}

// CardOutcome is how a delivery went, read from the backend; nil is not
// measured, never zero.
type CardOutcome struct {
	Returns        *int `json:"returns"`
	Amendments     *int `json:"amendments"`
	CriticPasses   *int `json:"critic_passes"`
	CriticMajors   *int `json:"critic_majors"`
	GauntletRounds *int `json:"gauntlet_rounds"`
	GauntletLosses *int `json:"gauntlet_defeats"`
	// Fixes is the corrections linked within the escape window: a count, or
	// "pending" while the window is open.
	Fixes          any         `json:"fixes"`
	WeightedTokens *float64    `json:"weighted_tokens"`
	NoteFeedback   *NoteAnswer `json:"note_feedback"`
}

// KnowledgeCard is one delivered card: its record, nil with none, beside its
// outcome.
type KnowledgeCard struct {
	ID          string      `json:"id"`
	CompletedAt time.Time   `json:"completed_at"`
	Record      *CardUsage  `json:"record"`
	Outcome     CardOutcome `json:"outcome"`
}

// KnowledgeReport is cerne stats --knowledge (F-0721).
type KnowledgeReport struct {
	With         int             `json:"cards_with_record"`
	Without      int             `json:"cards_without_record"`
	Totals       UsageTotals     `json:"totals"`
	ByVersion    []UsageGroup    `json:"by_version"`
	BySuggestMax []UsageGroup    `json:"by_suggest_max"`
	Cards        []KnowledgeCard `json:"cards"`
	// Unpriced are the models of the listed cards with no weights (F-0776).
	Unpriced []string `json:"models_without_weights,omitempty"`
	// ScoreBands is null when no listed record has table rows, and NoisyRules,
	// of all time, when the answers cannot be read (F-0819).
	ScoreBands *ScoreBands `json:"score_bands"`
	NoisyRules []NoisyRule `json:"noisy_rules"`
}

// KnowledgeStats reports the cards first completed at or after since (zero:
// all), epics out. Read-only.
func KnowledgeStats(repoDir string, since, now time.Time) (KnowledgeReport, error) {
	rep := KnowledgeReport{Totals: newUsageTotals(), ByVersion: []UsageGroup{}, BySuggestMax: []UsageGroup{}, Cards: []KnowledgeCard{}}
	events, err := store.ReadEvents(repoDir)
	if err != nil {
		return rep, err
	}
	feats, err := store.LoadAllFeatures(repoDir)
	if err != nil {
		return rep, err
	}
	records, answers := map[string]domain.Event{}, map[string]domain.Event{}
	newest := func(m map[string]domain.Event, ev domain.Event) {
		if !ev.At.Before(m[ev.EntityID].At) {
			m[ev.EntityID] = ev
		}
	}
	for _, ev := range events {
		switch ev.Type {
		case domain.EventCardUsage:
			newest(records, ev)
		case eventNoteFeedback:
			newest(answers, ev)
		}
	}
	bodies, pricer := map[string][]byte{}, NewPricer()
	samples, _, err := samplesFrom(repoDir, events, feats, bodies, pricer)
	if err != nil {
		return rep, err
	}
	listed := NewPricer() // the models of the listed cards only
	passes, _ := criticPassesByID(events)
	byID := map[string]store.Feature{}
	for _, f := range feats {
		byID[f.ID] = f
	}
	versions, limits := map[string]*UsageGroup{}, map[string]*UsageGroup{}
	group := func(m map[string]*UsageGroup, value string, u *CardUsage) {
		g := m[value]
		if g == nil {
			g = &UsageGroup{Value: value, UsageTotals: newUsageTotals()}
			m[value] = g
		}
		g.Cards++
		g.add(u)
	}
	slices.SortFunc(samples, func(a, b stats.ProcessSample) int {
		return cmp.Or(a.CompletedAt.Compare(b.CompletedAt), strings.Compare(a.ID, b.ID))
	})
	for _, s := range samples {
		f, known := byID[s.ID]
		if !known || s.CompletedAt.Before(since) || lint.IsEpic(s.ID, feats) {
			continue
		}
		c := KnowledgeCard{ID: s.ID, CompletedAt: s.CompletedAt}
		var u CardUsage
		if json.Unmarshal([]byte(records[s.ID].Payload["record"]), &u) == nil {
			c.Record = &u
			rep.With++
			rep.Totals.add(&u)
			group(versions, u.Cerne, &u)
			group(limits, strconv.Itoa(u.SuggestMax), &u)
		} else {
			rep.Without++
		}
		o := &c.Outcome
		if w := s.Rework; w != nil {
			amendments := 0
			for _, n := range w.Amendments {
				amendments += n
			}
			o.Returns, o.Amendments = &w.Reverts, &amendments
		}
		if critic := criticOf(passes[s.ID]); critic != nil {
			o.CriticPasses, o.CriticMajors = &critic.Passes, &critic.Majors
		}
		if has, losses := lint.GauntletRounds(bodies[s.ID]); has {
			rounds := len(lint.GauntletRoundList(bodies[s.ID]))
			o.GauntletRounds, o.GauntletLosses = &rounds, &losses
		}
		cost, stamped, err := readCost(repoDir, f, s.CompletedAt, listed)
		if err != nil {
			return rep, err
		}
		if stamped {
			o.WeightedTokens = &cost.Weighted
		}
		o.Fixes = "pending"
		if end := s.CompletedAt.Add(stats.EscapeWindow); !now.Before(end) {
			n := 0
			for _, at := range s.Fixes {
				if at.After(s.CompletedAt) && !at.After(end) {
					n++
				}
			}
			o.Fixes = n
		}
		if ev, ok := answers[s.ID]; ok {
			o.NoteFeedback = &NoteAnswer{answeredNotes(ev.Payload["helped"]), answeredNotes(ev.Payload["noise"]), canonicalList(ev.Payload["star"])}
		}
		rep.Cards = append(rep.Cards, c)
	}
	rep.Unpriced, rep.ScoreBands, rep.NoisyRules = listed.Unpriced(), scoreBands(rep.Cards), noisyRules(repoDir)
	rep.ByVersion = sortedGroups(versions, strings.Compare)
	rep.BySuggestMax = sortedGroups(limits, func(a, b string) int { return cmp.Or(cmp.Compare(len(a), len(b)), strings.Compare(a, b)) })
	return rep, nil
}

// answeredNotes is the ids of a comma-joined payload, never nil.
func answeredNotes(joined string) []string {
	if joined == "" {
		return []string{}
	}
	return strings.Split(joined, ",")
}

// sortedGroups are m's groups by value, each marked when too small to compare.
func sortedGroups(m map[string]*UsageGroup, less func(a, b string) int) []UsageGroup {
	out := []UsageGroup{}
	for _, g := range m {
		g.TooFew = g.Cards < MinCardGroup
		out = append(out, *g)
	}
	slices.SortFunc(out, func(a, b UsageGroup) int { return less(a.Value, b.Value) })
	return out
}
