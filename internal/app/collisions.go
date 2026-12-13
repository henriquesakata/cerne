package app

import (
	"cmp"
	"slices"
	"time"

	"github.com/henriquesakata/cerne/internal/domain"
	"github.com/henriquesakata/cerne/internal/gauntlet"
	"github.com/henriquesakata/cerne/internal/store"
)

// Collision is one epic whose live children change the same files (F-0600):
// the order to merge them in, each shared file with the children that change
// it (in that order), and the live children no branch was found for.
type Collision struct {
	Epic     string       `json:"epic"`
	Order    []string     `json:"order"`
	Files    []SharedFile `json:"files"`
	NoBranch []string     `json:"no_branch"`
}

// SharedFile is a file two or more children of one epic change.
type SharedFile struct {
	Path     string   `json:"path"`
	Features []string `json:"features"`
}

// EpicCollisions lists, by epic id, the epics whose live children — direct
// children in development or implemented — change the same files on their
// branches (gauntlet.FeatureBranchFiles). The order puts implemented first,
// then the earliest first start (a child never started last), then the id;
// only the children that share a file are in it. An epic with fewer than two live children asks git nothing;
// any git failure is no collision.
func EpicCollisions(projDir, pinBranch string, features []store.Feature, events []domain.Event) []Collision {
	live := map[string][]store.Feature{}
	var ids []string
	for epic, children := range store.ChildrenByParent(features) {
		kids := slices.DeleteFunc(slices.Clone(children), func(f store.Feature) bool {
			return f.State != domain.StateInDevelopment && f.State != domain.StateImplemented
		})
		if len(kids) < 2 {
			continue
		}
		live[epic] = kids
		for _, k := range kids {
			ids = append(ids, k.ID)
		}
	}
	if len(ids) == 0 {
		return nil
	}
	files, _, err := gauntlet.FeatureBranchFiles(projDir, pinBranch, ids)
	if err != nil {
		return nil
	}
	start := map[string]time.Time{}
	for _, e := range events {
		if t, seen := start[e.EntityID]; e.Type == eventTypes[domain.ActionStart] && (!seen || e.At.Before(t)) {
			start[e.EntityID] = e.At
		}
	}
	var out []Collision
	for epic, kids := range live {
		slices.SortFunc(kids, func(a, b store.Feature) int {
			return cmp.Or(
				cmp.Compare(mergeRank(a.State), mergeRank(b.State)),
				compareStart(start[a.ID], start[b.ID]),
				cmp.Compare(a.ID, b.ID))
		})
		byPath := map[string][]string{}
		c := Collision{Epic: epic, NoBranch: []string{}}
		for _, k := range kids {
			fs, found := files[k.ID]
			if !found {
				c.NoBranch = append(c.NoBranch, k.ID)
			}
			for _, p := range fs {
				byPath[p] = append(byPath[p], k.ID)
			}
		}
		for p, who := range byPath {
			if len(who) > 1 {
				c.Files = append(c.Files, SharedFile{Path: p, Features: who})
			}
		}
		if len(c.Files) == 0 {
			continue
		}
		slices.SortFunc(c.Files, func(a, b SharedFile) int {
			return cmp.Or(cmp.Compare(len(b.Features), len(a.Features)), cmp.Compare(a.Path, b.Path))
		})
		for _, k := range kids {
			if slices.ContainsFunc(c.Files, func(f SharedFile) bool { return slices.Contains(f.Features, k.ID) }) {
				c.Order = append(c.Order, k.ID)
			}
		}
		slices.Sort(c.NoBranch)
		out = append(out, c)
	}
	slices.SortFunc(out, func(a, b Collision) int { return cmp.Compare(a.Epic, b.Epic) })
	return out
}

// compareStart orders two first starts, the earliest first; a child never
// started (zero) comes after any started one.
func compareStart(a, b time.Time) int {
	if a.IsZero() != b.IsZero() {
		if a.IsZero() {
			return 1
		}
		return -1
	}
	return a.Compare(b)
}

// mergeRank: an implemented child merges before one still in development.
func mergeRank(s domain.FeatureState) int {
	if s == domain.StateImplemented {
		return 0
	}
	return 1
}
