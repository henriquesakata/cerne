package app

import (
	"errors"
	"fmt"
	"slices"
	"sort"
	"strings"

	"github.com/henriquesakata/cerne/internal/doccheck"
	"github.com/henriquesakata/cerne/internal/doclang"
	"github.com/henriquesakata/cerne/internal/domain"
	"github.com/henriquesakata/cerne/internal/dupmatch"
	"github.com/henriquesakata/cerne/internal/store"
)

// RelatedItem is an active idea or an open pending a new card may carry (F-0647).
type RelatedItem struct {
	ID, Kind, Title string // Kind: "idea" | "pending"
	From            string // the pending's origin; "" for an idea
	ByTitle         bool   // the F-0147 title guard matched
	Found, Total    int    // significant words of the item's title found in the text / in the title
}

// maxRelated is how many related items a card's birth lists.
const maxRelated = 5

// RelatedToCard lists the active ideas and open pendings related to a card:
// by the F-0147 title guard or by the F-0576 content rule (at least two
// significant words of the item's title, and half of them, in text). At most
// maxRelated come back, ordered guard > ratio > words > id, and more counts the
// rest. It reads only entities/ideas and entities/pendings: no index, no
// network, no LLM. except are ids left out (the ones a promotion linked).
func RelatedToCard(repoDir, title, text string, except []string) (shown []RelatedItem, more int, err error) {
	ideas, err := store.LoadAllIdeas(repoDir)
	if err != nil {
		return nil, 0, err
	}
	pendings, err := store.LoadAllPendings(repoDir)
	if err != nil {
		return nil, 0, err
	}
	skip := map[string]bool{}
	for _, id := range except {
		skip[id] = true
	}
	have := significantWords(text)
	var hits []RelatedItem
	consider := func(id, kind, itemTitle, from string) {
		if skip[id] {
			return
		}
		it := RelatedItem{ID: id, Kind: kind, Title: itemTitle, From: from, ByTitle: dupmatch.SimilarTitles(title, itemTitle)}
		for w := range significantWords(itemTitle) {
			it.Total++
			if have[w] {
				it.Found++
			}
		}
		if it.ByTitle || (it.Found >= 2 && it.Found*2 >= it.Total) {
			hits = append(hits, it)
		}
	}
	for _, i := range ideas {
		if i.State == domain.IdeaActive {
			consider(i.ID, "idea", i.Title, "")
		}
	}
	for _, p := range pendings {
		if p.State == domain.PendingOpen {
			consider(p.ID, "pending", p.Title, p.From)
		}
	}
	sort.SliceStable(hits, func(a, b int) bool {
		x, y := hits[a], hits[b]
		if x.ByTitle != y.ByTitle {
			return x.ByTitle
		}
		if rx, ry := ratio(x), ratio(y); rx != ry {
			return rx > ry
		}
		if x.Found != y.Found {
			return x.Found > y.Found
		}
		return x.ID < y.ID
	})
	if len(hits) > maxRelated {
		return hits[:maxRelated], len(hits) - maxRelated, nil
	}
	return hits, 0, nil
}

func ratio(it RelatedItem) float64 {
	if it.Total == 0 {
		return 0
	}
	return float64(it.Found) / float64(it.Total)
}

// ComparisonText is the card's title plus the Problem section of its spec
// (Context for a bug), in any catalog language; the title alone without one.
func ComparisonText(title, specBody string, bug bool) string {
	kind := doclang.Spec
	if bug {
		kind = doclang.Bug
	}
	for _, l := range doclang.Langs() {
		heading := "## " + doclang.Sections(kind, l)[0]
		if sec := doccheck.SectionBody([]byte(specBody), heading); len(strings.TrimSpace(string(sec))) > 0 {
			return title + "\n" + string(sec)
		}
	}
	return title
}

// ErrBirthLink refuses a --link id a card cannot carry at birth.
var ErrBirthLink = errors.New("cannot link at birth")

// linkableAtBirth normalizes the ids a creation links at birth (upper case,
// no repeats) and refuses the first that is not an existing active idea (I-)
// or open pending (P-), naming the id and its state. It runs before the id is
// spent, so a bad id mints nothing.
func linkableAtBirth(repoDir string, links []string) ([]string, error) {
	var out []string
	for _, raw := range links {
		id := strings.ToUpper(strings.TrimSpace(raw))
		if id == "" || slices.Contains(out, id) {
			continue
		}
		switch {
		case strings.HasPrefix(id, "I-"):
			if _, err := CanonicalIdeaID(id); err != nil {
				return nil, fmt.Errorf("%w: %v", ErrBirthLink, err)
			}
			i, err := store.LoadIdea(repoDir, id)
			if errors.Is(err, store.ErrNotFound) {
				return nil, fmt.Errorf("%w: %s does not exist", ErrBirthLink, id)
			} else if err != nil {
				return nil, err
			}
			if i.State != domain.IdeaActive {
				return nil, fmt.Errorf("%w: %s is %s (only an active idea links)", ErrBirthLink, id, i.State)
			}
		case strings.HasPrefix(id, "P-"):
			if _, err := canonPendingID(id); err != nil {
				return nil, fmt.Errorf("%w: %v", ErrBirthLink, err)
			}
			p, err := store.LoadPending(repoDir, id)
			if errors.Is(err, store.ErrNotFound) {
				return nil, fmt.Errorf("%w: %s does not exist", ErrBirthLink, id)
			} else if err != nil {
				return nil, err
			}
			if p.State != domain.PendingOpen {
				return nil, fmt.Errorf("%w: %s is %s (only an open pending links)", ErrBirthLink, id, p.State)
			}
		default:
			return nil, fmt.Errorf("%w: %q is neither an idea (I-NNNN) nor a pending (P-NNNN) id", ErrBirthLink, raw)
		}
		out = append(out, id)
	}
	return out, nil
}

// linkAtBirth links the validated ids to the card just written, in the
// creation's own commit.
func linkAtBirth(repoDir string, f *store.Feature, links []string) error {
	for _, id := range links {
		if strings.HasPrefix(id, "I-") {
			i, err := store.LoadIdea(repoDir, id)
			if err != nil {
				return err
			}
			if err := linkIdeaLocked(repoDir, f, &i); err != nil {
				return err
			}
			continue
		}
		p, err := store.LoadPending(repoDir, id)
		if err != nil {
			return err
		}
		if _, err := linkPendingLocked(repoDir, *f, p); err != nil {
			return err
		}
	}
	return nil
}
