package app

import (
	"slices"
	"strings"

	"github.com/henriquesakata/cerne/internal/domain"
	"github.com/henriquesakata/cerne/internal/store"
)

// precedentMax caps the precedents of a package (F-0696).
const precedentMax = 3

// precedentPick is a delivered card chosen as a precedent and why: the shared
// cited paths, else the shared components.
type precedentPick struct {
	f   store.Feature
	why string
}

// pickPrecedents chooses up to precedentMax delivered cards (implemented or
// done, never an epic or the card itself) like the card id: the most cited
// paths in common, then the most components in common, then the newest. A card
// sharing neither is no precedent. Only the candidates' documents are read.
//
// ponytail: reads the spec and plan of every delivered card; an index of cited
// paths if the backend grows past a few thousand cards.
func pickPrecedents(repoDir, id string, specPaths, components []string) []precedentPick {
	feats, err := store.LoadAllFeatures(repoDir)
	if err != nil {
		return nil // fail open: the package goes on without precedents
	}
	parents := map[string]bool{}
	for _, f := range feats {
		parents[f.Parent] = true
	}
	type scored struct {
		precedentPick
		paths, comps int
	}
	var cands []scored
	for _, f := range feats {
		if f.ID == id || parents[f.ID] || f.State != domain.StateImplemented && f.State != domain.StateDone {
			continue
		}
		docs := realDocs(repoDir, f.ID)
		var sharedP, sharedC []string
		for _, p := range citedPaths(docs["spec"] + "\n" + docs["plan"]) {
			if slices.Contains(specPaths, p) {
				sharedP = append(sharedP, p)
			}
		}
		for _, c := range f.Components {
			if slices.Contains(components, c) {
				sharedC = append(sharedC, c)
			}
		}
		if len(sharedP)+len(sharedC) == 0 {
			continue
		}
		slices.Sort(sharedC)
		why := strings.Join(sharedC, ", ")
		if len(sharedP) > 0 {
			why = strings.Join(sharedP, ", ")
		}
		cands = append(cands, scored{precedentPick{f, why}, len(sharedP), len(sharedC)})
	}
	slices.SortFunc(cands, func(a, b scored) int {
		switch {
		case a.paths != b.paths:
			return b.paths - a.paths
		case a.comps != b.comps:
			return b.comps - a.comps
		case !a.f.UpdatedAt.Equal(b.f.UpdatedAt):
			return b.f.UpdatedAt.Compare(a.f.UpdatedAt)
		}
		return strings.Compare(b.f.ID, a.f.ID)
	})
	var out []precedentPick
	for _, c := range cands[:min(len(cands), precedentMax)] {
		out = append(out, c.precedentPick)
	}
	return out
}
