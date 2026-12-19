package app

import (
	"errors"
	"fmt"
	"math"
	"slices"
	"sort"
	"strings"

	"github.com/henriquesakata/cerne/internal/doccheck"
	"github.com/henriquesakata/cerne/internal/doclang"
	"github.com/henriquesakata/cerne/internal/domain"
	"github.com/henriquesakata/cerne/internal/store"
)

// RelatedItem is an active idea, an open pending or a research a new card may carry (F-0647, F-0673).
type RelatedItem struct {
	ID, Kind, Title string  // Kind: "idea" | "pending" | "research"
	From            string  // the pending's origin; "" for an idea
	Score           float64 // TF-IDF cosine between the card's text and the item's title
}

// maxRelated is how many candidates a card's birth lists.
const maxRelated = 5

// RelatedToCard ranks the active ideas and open pendings against a card's
// comparison text and returns the maxRelated closest with a score above zero:
// candidates for the agent to filter, not a verdict.
//
// The score is the cosine of two TF-IDF vectors over the F-0576 words (the
// same stopwords and stems, occurrences counted): the card's text and the
// item's title. The weight of a word is count x ln((N+1)/(df+1)), N being every
// idea and pending of the backend in any state and df how many have the word in
// the title. It reads only entities/ideas and entities/pendings: no index, no
// network, no LLM. except are ids left out (the ones a promotion linked).
func RelatedToCard(repoDir, text string, except []string) ([]RelatedItem, error) {
	ideas, err := store.LoadAllIdeas(repoDir)
	if err != nil {
		return nil, err
	}
	pendings, err := store.LoadAllPendings(repoDir)
	if err != nil {
		return nil, err
	}
	research, err := store.LoadAllResearch(repoDir)
	if err != nil {
		return nil, err
	}
	type entry struct {
		RelatedItem
		open bool
	}
	var all []entry
	var docs []map[string]int
	for _, i := range ideas {
		all = append(all, entry{RelatedItem{ID: i.ID, Kind: "idea", Title: i.Title}, i.State == domain.IdeaActive})
		docs = append(docs, wordCounts(i.Title))
	}
	for _, p := range pendings {
		all = append(all, entry{RelatedItem{ID: p.ID, Kind: "pending", Title: p.Title, From: p.From}, p.State == domain.PendingOpen})
		docs = append(docs, wordCounts(p.Title))
	}
	for _, q := range research { // no lifecycle: every research counts (F-0673)
		all = append(all, entry{RelatedItem{ID: q.ID, Kind: "research", Title: q.Title}, true})
		docs = append(docs, wordCounts(q.Title))
	}
	scores := tfidfCosine(docs, wordCounts(text))
	skip := map[string]bool{}
	for _, id := range except {
		skip[id] = true
	}
	var hits []RelatedItem
	for i, e := range all {
		if !e.open || skip[e.ID] || scores[i] <= 0 {
			continue
		}
		e.Score = scores[i]
		hits = append(hits, e.RelatedItem)
	}
	sort.SliceStable(hits, func(a, b int) bool {
		if hits[a].Score != hits[b].Score {
			return hits[a].Score > hits[b].Score
		}
		return hits[a].ID < hits[b].ID
	})
	if len(hits) > maxRelated {
		hits = hits[:maxRelated]
	}
	return hits, nil
}

// tfidfCosine scores every doc (its word counts) against the query by the
// cosine of their TF-IDF vectors: the weight of a word is count x
// ln((N+1)/(df+1)), N being len(docs) and df how many docs have the word. A
// doc with no word in common scores zero.
func tfidfCosine(docs []map[string]int, query map[string]int) []float64 {
	df := map[string]int{}
	for _, d := range docs {
		for w := range d {
			df[w]++
		}
	}
	n := float64(len(docs))
	weigh := func(counts map[string]int) (w map[string]float64, norm float64) {
		w = make(map[string]float64, len(counts))
		for t, c := range counts {
			v := float64(c) * math.Log((n+1)/float64(df[t]+1))
			w[t] = v
			norm += v * v
		}
		return w, math.Sqrt(norm)
	}
	q, qNorm := weigh(query)
	out := make([]float64, len(docs))
	for i, counts := range docs {
		d, dNorm := weigh(counts)
		dot := 0.0
		for t, v := range d {
			dot += v * q[t]
		}
		if dot > 0 && qNorm > 0 && dNorm > 0 {
			out[i] = dot / (qNorm * dNorm)
		}
	}
	return out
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
