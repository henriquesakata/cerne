package app

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/henriquesakata/cerne/internal/project"
	"github.com/henriquesakata/cerne/internal/store"
)

const criticBar = "Barra: só o crítico (nada da mesma classe para comparar)"

// measuredCriticOnly is measuredFeature on a card whose bar is critic only.
func measuredCriticOnly(t *testing.T, repoDir, id string, gauntlet int64) {
	t.Helper()
	measuredFeature(t, repoDir, id, "leve", gauntlet)
	if err := os.WriteFile(FeatureDocPath(repoDir, id, "spec.md"), []byte(adviceSpec("leve", criticBar)), 0o644); err != nil {
		t.Fatal(err)
	}
}

// measure saves full cards of 250 and criticOnly cards of 100 Gauntlet tokens
// each, of 1000.
func measure(t *testing.T, repoDir string, full, criticOnly int) {
	t.Helper()
	for i := range full {
		measuredFeature(t, repoDir, "F-010"+string(rune('0'+i)), "leve", 250)
	}
	for i := range criticOnly {
		measuredCriticOnly(t, repoDir, "F-020"+string(rune('0'+i)), 100)
	}
}

const (
	noSample = "Gauntlet cost: at least two more agents per delivery (a critic and a blind judge), and it grows with the size of the change. " +
		"This project's own figure shows here after 3 measured features "
	fullSample = "Gauntlet cost measured in this project (critic + judge): median 250 weighted tokens per feature, 25% of its cost, over 3 delivered features (flat weights: stamps with no split by model); " +
		"light: 250 tokens, 25% (3 features, flat weights)"
	noCriticSample = "Gauntlet cost: at least one more agent per delivery (a critic), and it grows with the size of the change. " +
		"This project's own figure shows here after 3 measured features "
	seeAbove   = "what the Gauntlet costs is on the line above"
	onlySample = "Gauntlet cost measured in this project, on cards with the critic only: median 100 weighted tokens per feature, 10% of its cost, over 3 delivered features (flat weights: stamps with no split by model)"
)

// clonedProject is a project directory whose backend clone is on disk, empty.
func clonedProject(t *testing.T) (projDir, repoDir string) {
	t.Helper()
	t.Setenv("CERNE_CACHE_DIR", t.TempDir())
	t.Setenv("CERNE_CONFIG_DIR", t.TempDir())
	projDir = t.TempDir()
	if err := project.SaveConfig(projDir, project.Config{ProjectID: "demo", Backend: "/nowhere"}); err != nil {
		t.Fatal(err)
	}
	cache, err := project.CacheDir("demo")
	if err != nil {
		t.Fatal(err)
	}
	repoDir = filepath.Join(cache, "repo")
	if err := store.InitLayout(repoDir, store.Project{Name: "Demo"}); err != nil {
		t.Fatal(err)
	}
	return projDir, repoDir
}

// F-0772 crit. 5, 8
func TestProjectGauntletCostText(t *testing.T) {
	for _, tc := range []struct {
		name             string
		full, criticOnly int
		want             string
	}{
		{"no measured feature", 0, 0, noSample + "(0 of 3 so far)"},
		{"two", 2, 0, noSample + "(2 of 3 so far)"},
		{"two and one critic only", 2, 1, noSample + "(2 of 3 so far; 1 of 3 with the critic only)"},
		{"three", 3, 0, fullSample},
		{"three of each", 3, 3, fullSample + "; cards with the critic only: median 100 weighted tokens per feature, 10% of its cost, over 3 delivered features (flat weights: stamps with no split by model)"},
		{"critic only is enough", 1, 3, onlySample + ". The cost with critic and judge is not measured here yet (1 of 3 features)"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			projDir, repoDir := clonedProject(t)
			measure(t, repoDir, tc.full, tc.criticOnly)
			if got := ProjectGauntletCostText(projDir); got != tc.want {
				t.Errorf("text =\n  %q\nwant\n  %q", got, tc.want)
			}
		})
	}
}

// No project, no clone or an unreadable one: the text without a sample, never
// an error.
// F-0772 crit. 5
func TestProjectGauntletCostTextWithoutAClone(t *testing.T) {
	want := strings.TrimSpace(noSample)
	if got := ProjectGauntletCostText(t.TempDir()); got != want {
		t.Errorf("no project: %q", got)
	}
	projDir, repoDir := clonedProject(t)
	measure(t, repoDir, 3, 0)
	if err := os.WriteFile(filepath.Join(repoDir, "entities", "features", "F-0099.json"), []byte("{"), 0o644); err != nil {
		t.Fatal(err)
	}
	if got := ProjectGauntletCostText(projDir); got != want {
		t.Errorf("unreadable: %q", got)
	}
	if err := os.RemoveAll(repoDir); err != nil {
		t.Fatal(err)
	}
	if got := ProjectGauntletCostText(projDir); got != want {
		t.Errorf("no clone: %q", got)
	}
}

// F-0772 crit. 5, 8
func TestWithGauntletCost(t *testing.T) {
	projDir, repoDir := clonedProject(t)
	measure(t, repoDir, 3, 1)
	got := WithGauntletCost(project.ResolveSettings(projDir), projDir)
	full, only := got.GauntletCost.gauntletSample, got.GauntletCost.CriticOnly
	if full.Features == nil || *full.Features != 3 || full.Needed != 3 || full.Share == nil || *full.Share != 0.25 || full.Tokens == nil || *full.Tokens != 250 {
		t.Errorf("full = %+v", full)
	}
	if only.Features == nil || *only.Features != 1 || only.Needed != 3 || only.Share != nil || only.Tokens != nil {
		t.Errorf("critic only = %+v", only)
	}
	if len(got.Settings) == 0 {
		t.Error("no settings")
	}
}

// F-0772 crit. 6
func TestApproveCheckSaysTheCost(t *testing.T) {
	light := func(took string) string {
		return `level light with a named bar: when the tests suffice, a light change can use "Barra: não aplicável (<por que os testes bastam>)" — ` + took
	}
	without := func(took string) string {
		return `level standard with "Barra: não aplicável": a behaviour or contract change usually goes through the Gauntlet — ` + took +
			`; approving accepts the declared justification: "efeito local, coberto por TestX"`
	}
	for _, tc := range []struct {
		name, level, bar string
		full, criticOnly int
		want             []string
	}{
		{"named, none", "leve", namedBar, 0, 0, []string{noSample + "(0 of 3 so far)", light(seeAbove)}},
		{"named, two", "leve", namedBar, 2, 0, []string{noSample + "(2 of 3 so far)", light(seeAbove)}},
		{"named, three", "leve", namedBar, 3, 0, []string{fullSample, light("the Gauntlet took 25% of a light feature's cost here")}},
		{"not applicable, two", "padrão", notApplBar, 2, 0, []string{without(noSample + "(2 of 3 so far)")}},
		{"not applicable, three", "padrão", notApplBar, 3, 0, []string{without("it took 25% of a feature's cost here")}},
		{"critic only, none", "leve", criticBar, 3, 0, []string{noCriticSample + "(0 of 3 so far with the critic only)"}},
		{"critic only, two", "leve", criticBar, 0, 2, []string{noCriticSample + "(2 of 3 so far with the critic only)"}},
		{"critic only, three", "leve", criticBar, 3, 3, []string{onlySample}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			repoDir, projDir, _ := newFeatureBackend(t)
			seedRawCandidateSpec(t, repoDir, "F-0001", completeSections(adviceSpec(tc.level, tc.bar)))
			measure(t, repoDir, tc.full, tc.criticOnly)
			got := ApproveAdvices(repoDir, projDir, "F-0001")
			if len(got) != len(tc.want) {
				t.Fatalf("advice = %+v, want %q", got, tc.want)
			}
			for i, w := range tc.want {
				if got[i].Message != w {
					t.Errorf("advice %d =\n  %q\nwant\n  %q", i, got[i].Message, w)
				}
			}
		})
	}
}

// The queue says why a critic-only card has no judge's verdict, instead of
// "not reported"; a task answers with its parent's bar, and any other value is
// kept.
// F-0772 crit. 2
func TestAcceptQueueCriticOnly(t *testing.T) {
	repoDir, _, _ := newFeatureBackend(t)
	measuredCriticOnly(t, repoDir, "F-0001", 100)
	measuredFeature(t, repoDir, "F-0002", "leve", 100) // no bar: not reported
	measuredFeature(t, repoDir, "F-0003", "leve", 100) // a task of F-0001
	measuredCriticOnly(t, repoDir, "F-0004", 100)      // a verdict stays
	for id, doc := range map[string][2]string{
		"F-0003": {"spec.md", "# t\n\nBarra: herdada de F-0001 (mesma entrega)\n"},
		"F-0004": {"result.md", "# t\n\n## Gauntlet\n\nBarra: x — docs/x.md\nRodada 1 — vitória: \"sim\"\n"},
	} {
		if err := os.WriteFile(FeatureDocPath(repoDir, id, doc[0]), []byte(doc[1]), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	rows, err := AcceptQueue(repoDir)
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]string{}
	for _, r := range rows {
		got[r.ID] = r.Gauntlet
	}
	only := "critic only (the bar asks for no judge)"
	want := map[string]string{"F-0001": only, "F-0002": NotInformed, "F-0003": only, "F-0004": "win"}
	for id, w := range want {
		if got[id] != w {
			t.Errorf("%s gauntlet = %q, want %q", id, got[id], w)
		}
	}
}

// An unread backend gives no count, in the numbers as in the text.
// F-0772 crit. 5
func TestWithGauntletCostWithoutAClone(t *testing.T) {
	projDir := t.TempDir()
	got := WithGauntletCost(project.ResolveSettings(projDir), projDir).GauntletCost
	if got.Features != nil || got.CriticOnly.Features != nil || got.Needed != 3 {
		t.Errorf("cost = %+v, want needed alone", got)
	}
}

// A task answers with the bar of its parent in the check too.
// F-0772 crit. 6, 8
func TestApproveCheckInheritedBar(t *testing.T) {
	for _, tc := range []struct{ name, parentBar, codes, first string }{
		{"critic-only parent", criticBar, "gauntlet-cost", noCriticSample + "(0 of 3 so far with the critic only)"},
		{"named parent", namedBar, "gauntlet-cost,light-with-bar", noSample + "(0 of 3 so far)"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			repoDir, projDir, _ := newFeatureBackend(t)
			for id, bar := range map[string]string{"F-0001": tc.parentBar, "T-0001": "Barra: herdada de F-0001 (mesma entrega)"} {
				p := FeatureDocPath(repoDir, id, "spec.md")
				if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(p, []byte(adviceSpec("leve", bar)), 0o644); err != nil {
					t.Fatal(err)
				}
			}
			got := ApproveAdvices(repoDir, projDir, "T-0001")
			if c := adviceCodes(got); c != tc.codes {
				t.Fatalf("codes = %q, want %q (%+v)", c, tc.codes, got)
			}
			if got[0].Message != tc.first {
				t.Errorf("advice =\n  %q\nwant\n  %q", got[0].Message, tc.first)
			}
		})
	}
}
