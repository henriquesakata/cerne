package app

import (
	"fmt"
	"slices"
	"strings"
	"sync"

	"github.com/henriquesakata/cerne/internal/domain"
	"github.com/henriquesakata/cerne/internal/index"
)

// BaseKinds are the kinds a linked base answers for: knowledge, not the work
// of the other project.
var BaseKinds = []string{"note", "decision", "runbook", "reference", "research"}

// BaseGroup is what one linked base answers to a search, every id carrying the
// base's name.
type BaseGroup struct {
	Base string
	// Items are the lines to show; Left is how many more the base holds.
	Items []index.EntityResult
	Left  int
	// Covers is whether the group covers most of the query (index.CoversQuery).
	Covers bool
	// ByID: the query was an id of the base, so Items is that document,
	// whatever its state.
	ByID  bool
	Swaps []Swap
	// Notice is what the output must say; with no items and Failed it is why
	// the base was not consulted.
	Notice string
	Failed bool
}

// SearchBases is what each base has in force for query, one group per base
// with an answer or with something to say (F-0764): no lock, no network, the
// indexes queried in parallel. The bases that cover the query come first, then
// those that only touch it, then those not consulted, each in the order given.
// At most perBase lines per base and total in all, the covering bases served
// first; a negative cap is none. A query that is an id of a base (plat:N-0136)
// finds that document in that base alone.
func SearchBases(bases []Base, query string, perBase, total int) []BaseGroup {
	name, id, qualified := domain.SplitQualifiedID(query)
	if qualified && slices.ContainsFunc(bases, func(b Base) bool { return b.Name == name }) && !strings.Contains(id, ":") {
		bases = slices.DeleteFunc(slices.Clone(bases), func(b Base) bool { return b.Name != name })
	} else {
		id = ""
	}
	groups := make([]BaseGroup, len(bases))
	var wg sync.WaitGroup
	for i, b := range bases {
		wg.Add(1)
		go func() {
			defer wg.Done()
			groups[i] = searchBase(b, query, id, perBase)
		}()
	}
	wg.Wait()
	rank := func(g BaseGroup) int {
		switch {
		case g.Failed:
			return 2
		case g.Covers:
			return 0
		}
		return 1
	}
	groups = slices.DeleteFunc(groups, func(g BaseGroup) bool { return len(g.Items) == 0 && g.Notice == "" })
	slices.SortStableFunc(groups, func(a, b BaseGroup) int { return rank(a) - rank(b) })
	for i := range groups {
		g := &groups[i]
		n := len(g.Items)
		if perBase >= 0 {
			n = min(n, perBase)
		}
		if total >= 0 {
			n = min(n, total)
			total -= n
		}
		g.Left += len(g.Items) - n
		g.Items = g.Items[:n]
	}
	return groups
}

// searchBase is the whole group of one base, uncapped; perBase is how many of
// its lines say whether it covers the query, as the group shown does.
func searchBase(b Base, query, id string, perBase int) BaseGroup {
	g := BaseGroup{Base: b.Name, Notice: b.Notice, ByID: id != ""}
	if b.RepoDir == "" {
		g.Failed = true
		return g
	}
	items, swaps, err := baseItems(b, query, id)
	if err != nil {
		g.Failed = true
		g.Notice = fmt.Sprintf("base %s was not consulted: its copy could not be searched: %s", b.Name, domain.QualifyIDs(b.Name, err.Error()))
		return g
	}
	if perBase < 0 {
		perBase = 3 // ponytail: the title of an uncapped group is judged as the capped one
	}
	g.Covers = g.ByID || index.CoversQuery(items[:min(len(items), perBase)])
	// Text of a base comes from outside the project: one line each, so it
	// cannot pose as a line of the answer.
	flat := func(s string) string { return strings.Join(strings.Fields(s), " ") }
	line := func(s string) string { return domain.QualifyIDs(b.Name, flat(s)) }
	for i := range items {
		r := &items[i]
		r.EntityID, r.Title, r.Snippet = b.Name+":"+r.EntityID, line(r.Title), domain.QualifyMarkedIDs(b.Name, flat(r.Snippet))
		if r.SupersededBy != "" {
			r.SupersededBy = b.Name + ":" + r.SupersededBy
		}
	}
	for i := range swaps {
		swaps[i].Note, swaps[i].To = b.Name+":"+swaps[i].Note, line(swaps[i].To)
	}
	g.Items = items
	if len(items) > 0 {
		g.Swaps = swaps
	}
	return g
}

func baseItems(b Base, query, id string) (items []index.EntityResult, swaps []Swap, err error) {
	if id != "" {
		items, _, err = index.SearchEntities(b.IndexPath, id, -1)
		return slices.DeleteFunc(items, func(r index.EntityResult) bool {
			return r.EntityID != id || !slices.Contains(BaseKinds, r.Kind)
		}), nil, err
	}
	alt, swaps := ExpandWithGlossary(b.RepoDir, query)
	items, err = currentGroup(b.IndexPath, query, alt, -1)
	return slices.DeleteFunc(items, func(r index.EntityResult) bool { return !slices.Contains(BaseKinds, r.Kind) }), swaps, err
}
