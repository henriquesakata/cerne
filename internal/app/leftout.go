package app

import (
	"errors"
	"io/fs"
	"os"
	"sort"
	"strings"

	"github.com/henriquesakata/cerne/internal/doccheck"
	"github.com/henriquesakata/cerne/internal/doclang"
	"github.com/henriquesakata/cerne/internal/domain"
	"github.com/henriquesakata/cerne/internal/store"
)

// LeftOutItem is one exclusion an earlier feature's spec left out on purpose (F-0671).
type LeftOutItem struct {
	FeatureID, FeatureTitle, Text string
	Score                         float64 // TF-IDF cosine against the card's text
}

// maxLeftOut is how many exclusions a card's birth lists.
const maxLeftOut = 3

// LeftOutNear ranks the items of the "Out of scope" section (any catalog
// language) of the specs of approved, in-development, implemented and done
// features against a card's comparison text, and returns the maxLeftOut
// closest with a score above zero. The ranking is RelatedToCard's TF-IDF
// cosine, the corpus being every item. It reads the backend clone only; a
// feature whose spec cannot be read is skipped. except are ids left out (the
// card being born).
func LeftOutNear(repoDir, text string, except []string) ([]LeftOutItem, error) {
	feats, err := store.LoadAllFeatures(repoDir)
	if err != nil {
		return nil, err
	}
	var items []LeftOutItem
	var docs []map[string]int
	for _, f := range feats {
		switch f.State {
		case domain.StateApproved, domain.StateInDevelopment, domain.StateImplemented, domain.StateDone:
		default:
			continue
		}
		if slicesContainsFold(except, f.ID) {
			continue
		}
		spec, err := os.ReadFile(FeatureDocPath(repoDir, f.ID, "spec.md"))
		if errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if err != nil {
			return nil, err
		}
		for _, it := range leftOutItems(spec) {
			items = append(items, LeftOutItem{FeatureID: f.ID, FeatureTitle: f.Title, Text: it})
			docs = append(docs, wordCounts(it))
		}
	}
	scores := tfidfCosine(docs, wordCounts(text))
	var hits []LeftOutItem
	for i, it := range items {
		if scores[i] > 0 {
			it.Score = scores[i]
			hits = append(hits, it)
		}
	}
	sort.SliceStable(hits, func(a, b int) bool {
		if hits[a].Score != hits[b].Score {
			return hits[a].Score > hits[b].Score
		}
		return hits[a].FeatureID < hits[b].FeatureID
	})
	if len(hits) > maxLeftOut {
		hits = hits[:maxLeftOut]
	}
	return hits, nil
}

func slicesContainsFold(ids []string, id string) bool {
	for _, x := range ids {
		if strings.EqualFold(x, id) {
			return true
		}
	}
	return false
}

// leftOutItems splits the out-of-scope section of a spec into items: each
// first-level list line with its continuation lines; the whole section as one
// item when it has no list.
func leftOutItems(spec []byte) []string {
	var body []byte
	for _, l := range doclang.Langs() {
		heading := "## " + doclang.Sections(doclang.Spec, l)[6]
		if b := doccheck.SectionBody(spec, heading); b != nil {
			body = doccheck.StripHTMLComments(b)
			break
		}
	}
	var items, para []string
	cur := -1
	fenced := false
	for _, line := range strings.Split(string(body), "\n") {
		if t := strings.TrimSpace(line); strings.HasPrefix(t, "```") || strings.HasPrefix(t, "~~~") {
			fenced = !fenced
			continue
		}
		if fenced {
			continue // code never starts an item
		}
		switch {
		case strings.HasPrefix(line, "- ") || strings.HasPrefix(line, "* "):
			items = append(items, strings.TrimSpace(line[2:]))
			cur = len(items) - 1
		case strings.TrimSpace(line) == "":
			cur = -1
		case cur >= 0 && strings.HasPrefix(line, " ") || strings.HasPrefix(line, "\t"):
			if !strings.HasPrefix(strings.TrimSpace(line), "- ") && !strings.HasPrefix(strings.TrimSpace(line), "* ") {
				items[cur] += " " + strings.TrimSpace(line)
			}
		default:
			cur = -1
			para = append(para, strings.TrimSpace(line))
		}
	}
	if len(items) == 0 && len(para) > 0 {
		return []string{strings.Join(para, " ")}
	}
	return items
}

// outOfScopeItemRunes caps one item of SpecOutOfScope.
const outOfScopeItemRunes = 120

// SpecOutOfScope is up to maxLeftOut out-of-scope items of feature id's spec,
// each cut at outOfScopeItemRunes: the limits a resume names. Nil when the
// spec is missing or has none.
func SpecOutOfScope(repoDir, id string) []string {
	spec, err := os.ReadFile(FeatureDocPath(repoDir, id, "spec.md"))
	if err != nil {
		return nil
	}
	items := leftOutItems(spec)
	if len(items) > maxLeftOut {
		items = items[:maxLeftOut]
	}
	for i, it := range items {
		if r := []rune(it); len(r) > outOfScopeItemRunes {
			items[i] = string(r[:outOfScopeItemRunes-1]) + "…"
		}
	}
	return items
}
