package ask

import (
	"context"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/henriquesakata/cerne/internal/index"
)

const (
	rrfK         = 60 // reciprocal rank fusion constant
	semanticPool = 50 // nearest passages the similarity order is built from
)

// semanticHits embeds the question, completes the vector cache within the
// budget and returns the nearest passages. ok is false when the semantic
// order is unavailable: a failure is reported on opts.Warn in one line and the
// caller answers by keyword only.
func semanticHits(dbPath, query string, opts RetrieveOptions) (hits []index.VectorHit, ok bool) {
	warn := func(format string, a ...any) {
		if opts.Warn != nil {
			fmt.Fprintf(opts.Warn, format+"\n", a...)
		}
	}
	unavailable := func(err error) ([]index.VectorHit, bool) {
		warn("cerne ask: semantic search unavailable (%s); keyword only", strings.Join(strings.Fields(err.Error()), " "))
		return nil, false
	}
	// The budget bounds the question's embedding (a stalled Ollama means
	// keyword only) and what is left of it the cache completion, which never
	// cancels a batch already sent.
	start := time.Now()
	ctx := context.Background()
	if opts.Budget > 0 {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, opts.Budget)
		defer cancel()
	}
	qv, err := opts.Embed(ctx, []string{query})
	if err == nil && len(qv) != 1 {
		err = fmt.Errorf("the embedder returned %d vectors for one text", len(qv))
	}
	if err != nil {
		return unavailable(err)
	}
	rest := time.Duration(0)
	if opts.Budget > 0 {
		rest = max(opts.Budget-time.Since(start), time.Nanosecond)
	}
	done, missing, err := index.EnsureVectors(context.Background(), dbPath, opts.VecPath, opts.Model, opts.Embed, rest)
	if err != nil {
		return unavailable(err)
	}
	if missing > 0 {
		warn("cerne ask: semantic: %d of %d passages embedded; the rest on the next ask, or all now with cerne ask --warm", done, done+missing)
	}
	hits, err = index.Nearest(dbPath, opts.VecPath, opts.Model, qv[0], semanticPool)
	if err != nil {
		return unavailable(err)
	}
	return hits, true
}

// fuseEntities merges the keyword order with the similarity order (an entity
// ranks where its best passage does) by reciprocal rank fusion and keeps the
// first limit. inKeyword marks the entities the keyword order had.
func fuseEntities(dbPath string, kw []index.EntityResult, sem []index.VectorHit, limit int) (out []index.EntityResult, inKeyword map[string]bool, err error) {
	score := map[string]float64{}
	byID := map[string]index.EntityResult{}
	inKeyword = map[string]bool{}
	var order []string
	for i, e := range kw {
		score[e.EntityID] += 1 / float64(rrfK+i+1)
		byID[e.EntityID] = e
		inKeyword[e.EntityID] = true
		order = append(order, e.EntityID)
	}
	seen := map[string]bool{}
	var semOnly []string
	for _, h := range sem {
		if seen[h.EntityID] {
			continue
		}
		score[h.EntityID] += 1 / float64(rrfK+len(seen)+1)
		seen[h.EntityID] = true
		if !inKeyword[h.EntityID] {
			semOnly = append(semOnly, h.EntityID)
			order = append(order, h.EntityID)
		}
	}
	meta, err := index.EntityResults(dbPath, semOnly)
	if err != nil {
		return nil, nil, err
	}
	for _, id := range semOnly {
		if r, ok := meta[id]; ok {
			byID[id] = index.EntityResult{Result: r}
		}
	}
	sort.SliceStable(order, func(i, j int) bool { return score[order[i]] > score[order[j]] })
	for _, id := range order {
		if e, ok := byID[id]; ok && len(out) < limit {
			out = append(out, e)
		}
	}
	return out, inKeyword, nil
}

// entityPassages picks up to maxPassages windows of one entity: its keyword
// windows (when the keyword order had it) and its similarity windows, fused by
// rank per window.
func entityPassages(dbPath, id, query string, kwOK bool, sem []index.VectorHit, semantic bool) ([]Passage, error) {
	type unit struct {
		text string
		pos  int
	}
	score := map[unit]float64{}
	kwSet, semSet := map[unit]bool{}, map[unit]bool{}
	var order []unit
	add := func(u unit, rank int) {
		if _, ok := score[u]; !ok {
			order = append(order, u)
		}
		score[u] += 1 / float64(rrfK+rank+1)
	}
	if kwOK {
		ps, err := index.TopPassages(dbPath, id, query, maxPassages)
		if err != nil {
			return nil, err
		}
		for i, p := range ps {
			u := unit{p.Text, p.Pos}
			kwSet[u] = true
			add(u, i)
		}
	}
	if semantic {
		i := 0
		for _, h := range sem {
			if u := (unit{h.Text, h.Pos}); h.EntityID == id && !semSet[u] {
				semSet[u] = true
				add(u, i)
				i++
			}
		}
	}
	sort.SliceStable(order, func(i, j int) bool { return score[order[i]] > score[order[j]] })
	order = order[:min(len(order), maxPassages)]
	out := make([]Passage, len(order))
	for i, u := range order {
		m := "keyword"
		switch {
		case kwSet[u] && semSet[u]:
			m = "both"
		case semSet[u]:
			m = "semantic"
		}
		out[i] = Passage{Text: u.text, Pos: u.pos, Match: m}
	}
	return out, nil
}
