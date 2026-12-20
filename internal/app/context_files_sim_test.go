package app

import (
	"math"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strconv"
	"strings"
	"testing"

	"github.com/henriquesakata/cerne/internal/domain"
	"github.com/henriquesakata/cerne/internal/index"
	"github.com/henriquesakata/cerne/internal/store"
)

// todaysFiles ranks the files block by counting the sharing features (the
// weight before F-0680), for the simulation to compare against startFiles.
func todaysFiles(root string, f store.Feature, feats []store.Feature, cites map[string][]string, n int) []string {
	sharing := map[string]bool{}
	for _, g := range feats {
		if g.ID != f.ID && (g.State == domain.StateImplemented || g.State == domain.StateDone) && slices.ContainsFunc(g.Components, func(c string) bool { return slices.Contains(f.Components, c) }) {
			sharing[g.ID] = true
		}
	}
	type cand struct {
		path  string
		score float64
	}
	var cands []cand
	for p, ids := range cites {
		mine := 0
		for _, id := range ids {
			if sharing[id] {
				mine++
			}
		}
		if s := float64(mine) * math.Log(float64(n+1)/float64(len(ids)+1)); s > 0 {
			cands = append(cands, cand{p, s})
		}
	}
	sort.Slice(cands, func(i, j int) bool {
		if cands[i].score != cands[j].score {
			return cands[i].score > cands[j].score
		}
		return cands[i].path < cands[j].path
	})
	var out []string
	for _, c := range cands {
		if len(out) == filesShown {
			break
		}
		if st, err := os.Stat(filepath.Join(root, filepath.FromSlash(c.path))); err == nil && st.Mode().IsRegular() {
			out = append(out, c.path)
		}
	}
	return out
}

// F-0680 crit. 5: the replay of the spec's simulation on a real backend. Run
// it with CERNE_F0680_CACHE (the cache dir holding repo/ and index.db) and
// CERNE_F0680_ROOT (the cerne tree); it skips without them.
func TestF0680Simulation(t *testing.T) {
	cache, root := os.Getenv("CERNE_F0680_CACHE"), os.Getenv("CERNE_F0680_ROOT")
	if cache == "" || root == "" {
		t.Skip("set CERNE_F0680_CACHE and CERNE_F0680_ROOT to replay the simulation")
	}
	all, err := store.LoadAllFeatures(filepath.Join(cache, "repo"))
	if err != nil {
		t.Fatal(err)
	}
	db := filepath.Join(cache, "index.db")
	cites, _, err := index.ChangedFiles(db)
	if err != nil || len(cites) == 0 {
		t.Fatalf("index: %v, %d paths", err, len(cites))
	}
	num := func(id string) int {
		v, _ := strconv.Atoi(id[2:])
		if id[0] != 'F' {
			return 1 << 30
		}
		return v
	}
	cited := map[string]map[string]bool{} // the files each feature cites that exist in the tree
	for p, ids := range cites {
		if st, err := os.Stat(filepath.Join(root, filepath.FromSlash(p))); err != nil || !st.Mode().IsRegular() {
			continue
		}
		for _, id := range ids {
			if cited[id] == nil {
				cited[id] = map[string]bool{}
			}
			cited[id][p] = true
		}
	}
	hits := func(files []string, id string) (h int) {
		for _, p := range files {
			if cited[id][p] {
				h++
			}
		}
		return h
	}
	var total, sampled, was, now, better int
	var worse []string
	for _, f := range all {
		if !strings.HasPrefix(f.ID, "F-") || num(f.ID) < 550 || num(f.ID) > 675 || len(cited[f.ID]) < 3 ||
			(f.State != domain.StateImplemented && f.State != domain.StateDone) {
			continue
		}
		// before is every feature with a lower number, in the state and with the
		// components it has today, not when f was delivered: only the id order
		// stands in for "before".
		var before []store.Feature
		for _, g := range all {
			if num(g.ID) < num(f.ID) {
				before = append(before, g)
			}
		}
		// Only the past counts: the cites and N of the results before f.
		past, seen := map[string][]string{}, map[string]bool{}
		for p, ids := range cites {
			for _, id := range ids {
				if num(id) < num(f.ID) {
					past[p] = append(past[p], id)
					seen[id] = true
				}
			}
		}
		var got []string
		for _, c := range rankFiles(past, len(seen), root, f, before) {
			got = append(got, c.Path)
		}
		a, b := hits(todaysFiles(root, f, before, past, len(seen)), f.ID), hits(got, f.ID)
		sampled++
		total += len(cited[f.ID])
		was, now = was+a, now+b
		if b > a {
			better++
		} else if b < a {
			worse = append(worse, f.ID+" "+strconv.Itoa(a)+"->"+strconv.Itoa(b))
		}
	}
	t.Logf("cited %d, features %d, hits today %d, hits by rarity %d, better %d, worse %d %v", total, sampled, was, now, better, len(worse), worse)
	// The spec's prototype ranked the top 8 before the existence filter (149
	// hits today); the block filters first, which lifts today's count. The
	// owner chose the sum with up to 3 features losing a hit (F-0680 crit. 5).
	if now <= was || len(worse) > 3 {
		t.Fatalf("rarity must beat the count with at most 3 features losing: %d vs %d, lost %v", now, was, worse)
	}
}
