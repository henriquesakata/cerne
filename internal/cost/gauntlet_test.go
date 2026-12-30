package cost

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/henriquesakata/cerne/internal/domain"
	"github.com/henriquesakata/cerne/internal/store"
)

// stampedFeature saves id in state with a spec at level (none when "") and a
// result stamped with total as its counters and roles as its role breakdown.
func stampedFeature(t *testing.T, repo, id string, state domain.FeatureState, level string, total Counters, roles map[string]Counters) {
	t.Helper()
	saveFeature(t, repo, id, state)
	r := stampReport(id, total, 10)
	r.ByRole = roles
	writeResult(t, repo, id, mustStamp(t, resultDoc(id), r))
	if level != "" {
		spec := "---\ncerne_id: " + id + "\n---\n\n# t\n\n**Nível:** " + level + " — porquê\n"
		if err := os.WriteFile(filepath.Join(repo, "content", "features", id, "spec.md"), []byte(spec), 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

// TestGauntletCostStats (F-0390 crit. 1): the critic + judge share of every
// implemented or done feature stamped with those roles, in weighted tokens
// (input 1, cache_creation 1.25, cache_read 0.1, output 5) — the median
// overall and per level, each enough from 3 features.
func TestGauntletCostStats(t *testing.T) {
	repo := t.TempDir()
	in := func(n int64) Counters { return cc(n, 0, 0, 0) }
	// Gauntlet 100 (critic input) + 100 (judge output 20 × 5) = 200 of 1000.
	stampedFeature(t, repo, "F-0001", domain.StateImplemented, "leve", in(1000),
		map[string]Counters{"builder": in(800), "critic": in(100), "judge": cc(0, 0, 0, 20)})
	// Critic cache_creation 80 × 1.25 = 100 of 1000.
	stampedFeature(t, repo, "F-0002", domain.StateDone, "leve", in(1000),
		map[string]Counters{"critic": cc(0, 80, 0, 0)})
	// Judge cache_read 3000 × 0.1 = 300 of 2000.
	stampedFeature(t, repo, "F-0003", domain.StateImplemented, "padrão", in(2000),
		map[string]Counters{"judge": cc(0, 0, 3000, 0)})
	// 300 of 1000.
	stampedFeature(t, repo, "F-0004", domain.StateDone, "leve", in(1000),
		map[string]Counters{"critic": in(300)})
	// No level line: counted overall only. 400 of 1000.
	stampedFeature(t, repo, "F-0008", domain.StateImplemented, "", in(1000),
		map[string]Counters{"critic": in(400)})
	// Out: no critic nor judge; not delivered; delivered with no anchor.
	stampedFeature(t, repo, "F-0005", domain.StateImplemented, "leve", in(1000), map[string]Counters{"builder": in(1000)})
	stampedFeature(t, repo, "F-0006", domain.StateInDevelopment, "leve", in(1000), map[string]Counters{"critic": in(900)})
	saveFeature(t, repo, "F-0007", domain.StateImplemented)
	// Out: an anchor that does not parse; an anchor stamped before F-0384, with no by_role.
	saveFeature(t, repo, "F-0009", domain.StateImplemented)
	writeResult(t, repo, "F-0009", resultDoc("F-0009")+"\n## Custo\n\n<!-- cerne:cost v1 {not json} -->\n")
	stampedFeature(t, repo, "F-0010", domain.StateDone, "leve", in(1000), nil)

	got, err := GauntletCostStats(repo, pricer())
	if err != nil {
		t.Fatal(err)
	}
	want := GauntletSample{Features: 5, Enough: true, MedianTokens: 300, MedianShare: 0.2, OldSum: true}
	if got.GauntletSample != want {
		t.Errorf("overall = %+v, want %+v", got.GauntletSample, want)
	}
	if l, want := got.ByLevel["leve"], (GauntletSample{Features: 3, Enough: true, MedianTokens: 200, MedianShare: 0.2, OldSum: true}); l != want {
		t.Errorf("leve = %+v, want %+v", l, want)
	}
	if p := got.ByLevel["padrão"]; p.Enough || p.Features != 1 || p.MedianTokens != 0 || p.MedianShare != 0 {
		t.Errorf("padrão = %+v, want 1 feature, not enough, no number", p)
	}
}

// TestGauntletCostStatsNotEnough (F-0390 crit. 1): with fewer than 3 measured
// features no number is invented.
func TestGauntletCostStatsNotEnough(t *testing.T) {
	repo := t.TempDir()
	stampedFeature(t, repo, "F-0001", domain.StateImplemented, "leve", cc(1000, 0, 0, 0), map[string]Counters{"critic": cc(100, 0, 0, 0)})
	stampedFeature(t, repo, "F-0002", domain.StateDone, "leve", cc(1000, 0, 0, 0), map[string]Counters{"judge": cc(100, 0, 0, 0)})
	got, err := GauntletCostStats(repo, pricer())
	if err != nil {
		t.Fatal(err)
	}
	if got.Enough || got.Features != 2 || got.MedianTokens != 0 || got.MedianShare != 0 {
		t.Errorf("overall = %+v, want 2 features, not enough, no number", got.GauntletSample)
	}
	if l := got.ByLevel["leve"]; l.Enough || l.MedianTokens != 0 {
		t.Errorf("leve = %+v, want not enough", l)
	}
	empty, err := GauntletCostStats(t.TempDir(), pricer())
	if err != nil || empty.Enough || empty.Features != 0 {
		t.Errorf("empty backend = %+v, %v; want zero, not enough", empty, err)
	}
}

// erratumCusto appends an erratum to id carrying a "## Custo" block of total
// with roles.
func erratumCusto(t *testing.T, repo, id string, total Counters, roles map[string]Counters, day int) {
	t.Helper()
	r := stampReport(id, total, 10)
	r.ByRole = roles
	blk, err := block(r)
	if err != nil {
		t.Fatal(err)
	}
	if err := store.AppendErrata(repo, id, "Custo por papel.\n\n"+blk, "tl", time.Date(2026, 11, day, 0, 0, 0, 0, time.UTC)); err != nil {
		t.Fatal(err)
	}
}

// TestGauntletCostStatsReadsTheNewestAnchor (F-0396 crit. 7): a feature whose
// result has no roles but whose errata carries a "## Custo" anchor with them
// counts, and between several anchors the last one wins — so three features
// backfilled by errata give the advice its number.
func TestGauntletCostStatsReadsTheNewestAnchor(t *testing.T) {
	repo := t.TempDir()
	in := func(n int64) Counters { return cc(n, 0, 0, 0) }
	for i, id := range []string{"F-0001", "F-0002", "F-0003"} {
		stampedFeature(t, repo, id, domain.StateDone, "leve", in(1000), nil)
		erratumCusto(t, repo, id, in(1000), map[string]Counters{"critic": in(int64(100 * (i + 1)))}, 12)
	}
	// F-0003: a later erratum corrects the number.
	erratumCusto(t, repo, "F-0003", in(1000), map[string]Counters{"critic": in(500)}, 13)

	got, err := GauntletCostStats(repo, pricer())
	if err != nil {
		t.Fatal(err)
	}
	want := GauntletSample{Features: 3, Enough: true, MedianTokens: 200, MedianShare: 0.2, OldSum: true}
	if got.GauntletSample != want {
		t.Errorf("overall = %+v, want %+v", got.GauntletSample, want)
	}
	if got.ByLevel["leve"] != want {
		t.Errorf("leve = %+v, want %+v", got.ByLevel["leve"], want)
	}
}

// TestGauntletCostStatsSplitsCriticOnly (F-0772): a card whose bar is critic
// only has its own sample, so neither median pulls the other.
// F-0772 crit. 8
func TestGauntletCostStatsSplitsCriticOnly(t *testing.T) {
	repo := t.TempDir()
	in := func(n int64) Counters { return cc(n, 0, 0, 0) }
	for i, id := range []string{"F-0001", "F-0002", "F-0003"} {
		stampedFeature(t, repo, id, domain.StateDone, "leve", in(1000), map[string]Counters{"critic": in(400), "judge": in(int64(100 * (i + 1)))})
	}
	for i, id := range []string{"F-0004", "F-0005", "F-0006"} {
		stampedFeature(t, repo, id, domain.StateDone, "leve", in(1000), map[string]Counters{"critic": in(int64(10 * (i + 1)))})
		spec := "---\ncerne_id: " + id + "\n---\n\n# t\n\n**Nível:** leve — porquê\n\nBarra: só o crítico (sem par)\n"
		if err := os.WriteFile(filepath.Join(repo, "content", "features", id, "spec.md"), []byte(spec), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	got, err := GauntletCostStats(repo, pricer())
	if err != nil {
		t.Fatal(err)
	}
	full := GauntletSample{Features: 3, Enough: true, MedianTokens: 600, MedianShare: 0.6, OldSum: true}
	if got.GauntletSample != full || got.ByLevel["leve"] != full {
		t.Errorf("overall = %+v, leve = %+v, want %+v", got.GauntletSample, got.ByLevel["leve"], full)
	}
	if want := (GauntletSample{Features: 3, Enough: true, MedianTokens: 20, MedianShare: 0.02, OldSum: true}); got.CriticOnly != want {
		t.Errorf("critic only = %+v, want %+v", got.CriticOnly, want)
	}
}

// A task that inherits its bar belongs to the sample of the bar that speaks
// for it: its parent's.
// F-0772 crit. 8
func TestGauntletCostStatsInheritedBar(t *testing.T) {
	for name, parentBar := range map[string]string{"critic only": "Barra: só o crítico (sem par)", "named": "Barra: o jeito de hoje — docs/x.md"} {
		t.Run(name, func(t *testing.T) {
			repo := t.TempDir()
			spec := func(id, bar string) {
				t.Helper()
				dir := filepath.Join(repo, "content", "features", id)
				if err := os.MkdirAll(dir, 0o755); err != nil {
					t.Fatal(err)
				}
				body := "---\ncerne_id: " + id + "\n---\n\n# t\n\n**Nível:** leve — porquê\n\n" + bar + "\n"
				if err := os.WriteFile(filepath.Join(dir, "spec.md"), []byte(body), 0o644); err != nil {
					t.Fatal(err)
				}
			}
			spec("F-0001", parentBar)
			for _, id := range []string{"T-0001", "T-0002", "T-0003"} {
				stampedFeature(t, repo, id, domain.StateDone, "", cc(1000, 0, 0, 0), map[string]Counters{"critic": cc(100, 0, 0, 0)})
				spec(id, "Barra: herdada de F-0001 (mesma entrega)")
			}
			got, err := GauntletCostStats(repo, pricer())
			if err != nil {
				t.Fatal(err)
			}
			full, only := 3, 0
			if name == "critic only" {
				full, only = 0, 3
			}
			if got.Features != full || got.CriticOnly.Features != only || got.ByLevel["leve"].Features != full {
				t.Errorf("full = %d, critic only = %d, leve = %d; want %d, %d, %d",
					got.Features, got.CriticOnly.Features, got.ByLevel["leve"].Features, full, only, full)
			}
		})
	}
}

// F-0776 crit. 2, 6, 8: cards stamped with the split by model are summed by
// each model's weights; while too few have it, all are summed by the flat
// ones, and the sample says so.
func TestGauntletSampleNeverMixesTheTwoSums(t *testing.T) {
	old := costPoint{oldTokens: 10, oldShare: 0.1}
	newer := costPoint{tokens: 100, share: 0.5, oldTokens: 20, oldShare: 0.2, priced: true}
	if got := medianSample([]costPoint{old, newer, newer}); !got.OldSum || got.MedianTokens != 20 || got.Features != 3 {
		t.Errorf("two priced of three = %+v", got)
	}
	// F-0776 crit. 6: the priced cards alone are the sample only with min_sample
	// (8) of them; before that no older card is dropped.
	few := []costPoint{newer, newer, newer}
	many := []costPoint{newer, newer, newer, newer, newer, newer, newer}
	for range 97 {
		few, many = append(few, old), append(many, old)
	}
	if got := medianSample(few); !got.OldSum || got.Features != 100 {
		t.Errorf("three priced of a hundred = %+v", got)
	}
	if got := medianSample(many); !got.OldSum || got.Features != 104 {
		t.Errorf("seven priced = %+v", got)
	}
	if got := medianSample(append(many, newer)); got.OldSum || got.MedianTokens != 100 || got.Features != 8 {
		t.Errorf("eight priced = %+v", got)
	}
	if got := medianSample([]costPoint{newer, newer, newer}); got.OldSum || got.MedianTokens != 100 {
		t.Errorf("all priced = %+v", got)
	}
}
