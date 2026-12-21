package app

import (
	"github.com/henriquesakata/cerne/internal/index"
	"github.com/henriquesakata/cerne/internal/store"
)

// ExperienceText is the experience document of a delivered card: everything its
// Precedent holds, texts whole, "" when nothing was measured (F-0697). It is
// the text the search index holds, never stored in the backend.
func ExperienceText(p Precedent) string {
	if p.Rework == nil && p.Critic == nil && p.Rounds == nil && p.CerneFailures == nil && len(p.Notes) == 0 {
		return ""
	}
	return p.render(0)
}

func init() {
	index.Experience = func(repoDir string, f store.Feature) string {
		p, err := PrecedentOf(repoDir, f.ID)
		if err != nil { // fail open: a card that cannot be read has no experience
			return ""
		}
		return ExperienceText(p)
	}
}
