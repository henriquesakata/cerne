package cost

import (
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/henriquesakata/cerne/internal/domain"
	"github.com/henriquesakata/cerne/internal/models"
)

func pricer() *Pricer { return NewPricer(models.Baseline()) }

// F-0776 crit. 2: each part is weighed by its own model's weights.
func TestSumWeighsEachModelByItsOwnWeights(t *testing.T) {
	opus, sonnet := cc(1000, 1000, 1000, 1000), cc(1000, 1000, 1000, 1000)
	p := pricer()
	got := p.Sum(opus.add(sonnet), map[string]Counters{"claude-opus-5-5": opus, "claude-sonnet-5-5": sonnet})
	// opus 1000×(1+1.25+0.05+5) + sonnet 1000×(0.5+0.625+0.025+2.5)
	if want := 7300.0 + 3650.0; got != want {
		t.Fatalf("Sum = %v, want %v", got, want)
	}
	if u := p.Unpriced(); len(u) != 0 {
		t.Fatalf("unpriced = %v", u)
	}
}

// F-0776 crit. 3: a model the catalog has no weights for is weighed by
// today's weights and named.
func TestSumFallsBackToTheOldWeightsAndNamesTheModel(t *testing.T) {
	c := cc(1000, 1000, 1000, 1000)
	p := pricer()
	got := p.Sum(c.add(c), map[string]Counters{"claude-opus-5-5": c, "gpt-x": c})
	if want := 7300.0 + 7350.0; got != want {
		t.Fatalf("Sum = %v, want %v", got, want)
	}
	if u := p.Unpriced(); !slices.Equal(u, []string{"gpt-x"}) {
		t.Fatalf("unpriced = %v", u)
	}
	w := p.Weights()
	if len(w) != 2 || w[0].Model != "claude-opus-5-5" || w[0].Old || w[1].Model != "gpt-x" || !w[1].Old || w[1].Output != 5 {
		t.Fatalf("weights = %+v", w)
	}
}

// F-0776 crit. 5: an old stamp's total is recomputed from its split by model,
// and the stamped text stays as it was.
func TestStampedCardWithASplitByModelIsRecomputed(t *testing.T) {
	repo := t.TempDir()
	doc := resultDoc("F-0001") + "\n## Custo\n\n<!-- cerne:cost v1 " +
		`{"id":"F-0001","counters":{"input":1000,"cache_creation":0,"cache_read":0,"output":1000},` +
		`"by_model":{"claude-sonnet-5-5":{"input":1000,"cache_creation":0,"cache_read":0,"output":1000}}} -->` + "\n"
	writeResult(t, repo, "F-0001", doc)
	r, ok := StampedReport(repo, "F-0001")
	if !ok {
		t.Fatal("no anchor")
	}
	r.Price(pricer())
	if r.Weighted != 3000 { // 1000×0.5 + 1000×2.5
		t.Fatalf("weighted = %v", r.Weighted)
	}
	if got := readResult(t, repo, "F-0001"); got != doc {
		t.Fatalf("the stamp was rewritten:\n%s", got)
	}
}

// F-0776 crit. 6: a new stamp stores the split by model of its parts by role,
// by effort and unattributed, so their sums use each model's weights.
func TestNewStampSplitsItsPartsByModel(t *testing.T) {
	in := fixture(t)
	saveFeature(t, in.RepoDir, "F-0001", domain.StateImplemented)
	bindAt(t, in.CacheDir, "s1", "", "F-0001", at(10))
	writeSession(t, in.Roots[0], "s1",
		tmsg{ts: at(1), id: "m0", req: "r0", model: "claude-sonnet-5-5", c: cc(4, 0, 0, 0)},
		tmsg{ts: at(11), id: "m1", req: "r1", effort: "high", c: cc(10, 0, 0, 0)},
		tmsg{ts: at(12), id: "m2", req: "r2", model: "claude-sonnet-5-5", c: cc(20, 0, 0, 0)}, // no effort recorded
	)
	r := compute(t, in, "F-0001")
	writeResult(t, in.RepoDir, "F-0001", mustStamp(t, resultDoc("F-0001"), r))
	got, _ := StampedReport(in.RepoDir, "F-0001")
	p := pricer()
	for name, parts := range map[string]struct {
		m     map[string]Counters
		split map[string]map[string]Counters
	}{"role": {got.ByRole, got.ByRoleModel}, "effort": {got.ByEffort, got.ByEffortModel}} {
		for k, c := range parts.m {
			if !p.Covers(c, parts.split[k]) {
				t.Errorf("by %s %s: %+v is not covered by %+v", name, k, c, parts.split[k])
			}
		}
		if len(parts.m) == 0 {
			t.Errorf("no breakdown by %s", name)
		}
	}
	if u := got.UnattributedByModel["claude-sonnet-5-5"]; u != cc(4, 0, 0, 0) {
		t.Errorf("unattributed by model = %+v", got.UnattributedByModel)
	}
}

func readResult(t *testing.T, repo, id string) string {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join(repo, "content", "features", id, "result.md"))
	if err != nil {
		t.Fatal(err)
	}
	return string(raw)
}

// F-0776 crit. 6: a split that does not cover the counters is not summed beside
// the flat rest: all of it is flat, in one number and in its parts.
func TestPartlySplitNumberIsAllFlat(t *testing.T) {
	const sonnet = "claude-sonnet-5-5"
	p := NewPricer(models.Baseline())
	total, some := Counters{Output: 2000}, map[string]Counters{sonnet: {Output: 1000}}
	if got := p.Sum(total, some); got != 10000 {
		t.Errorf("sum = %v", got)
	}
	if got := p.ByModel(total, some); got[sonnet] != 5000 || got["unknown"] != 5000 {
		t.Errorf("by model = %v", got)
	}
	if got := p.ByType(total, some); got["output"] != 10000 {
		t.Errorf("by type = %v", got)
	}
}

// F-0776 crit. 6: an epic whose own tokens are split and whose children's are
// not is summed flat, whole, and says so.
func TestPriceOfAPartlySplitEpicIsFlat(t *testing.T) {
	const sonnet = "claude-sonnet-5-5"
	own := Counters{Output: 1000}
	r := Report{Counters: own, ByModel: map[string]Counters{sonnet: own}, Total: &Counters{Output: 2000}, Children: &Rollup{Counters: own}}
	r.Price(NewPricer(models.Baseline()))
	if r.Weighted != 10000 || !r.OldSum || len(r.Weights) != 0 {
		t.Errorf("weighted %v, old %v, weights %v", r.Weighted, r.OldSum, r.Weights)
	}
}
