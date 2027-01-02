package cli

import (
	"encoding/json"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/henriquesakata/cerne/internal/app"
	"github.com/henriquesakata/cerne/internal/cost"
	"github.com/henriquesakata/cerne/internal/domain"
	"github.com/henriquesakata/cerne/internal/server"
	"github.com/henriquesakata/cerne/internal/store"
)

// seedWorked delivers card id now, stamped with the builder's input tokens by
// model and effort.
func seedWorked(t *testing.T, repoDir, id, parent string, builder map[string]map[string]int64) {
	t.Helper()
	now := time.Now().UTC().Add(-time.Hour)
	if err := store.SaveFeature(repoDir, store.Feature{ID: id, Title: "Card " + id, State: domain.StateImplemented, Parent: parent, CreatedAt: now, UpdatedAt: now}); err != nil {
		t.Fatal(err)
	}
	for _, ev := range []domain.Event{{ID: "n" + id, EntityID: id, Type: "feature.created", At: now}, {ID: "d" + id, EntityID: id, Type: "feature.completed", At: now}} {
		if err := store.AppendEvent(repoDir, ev); err != nil {
			t.Fatal(err)
		}
	}
	r := cost.Report{ID: id, Messages: 100, Sessions: 1, ByModel: map[string]cost.Counters{}, ByRole: map[string]cost.Counters{},
		ByRoleModel:       map[string]map[string]cost.Counters{"builder": {}},
		ByRoleModelEffort: map[string]map[string]map[string]cost.Counters{"builder": {}},
		Timing:            &cost.Timing{ActiveSeconds: 7800}}
	for model, efforts := range builder {
		r.ByRoleModelEffort["builder"][model] = map[string]cost.Counters{}
		for effort, n := range efforts {
			r.Counters.Input += n
			r.ByModel[model] = cost.Counters{Input: r.ByModel[model].Input + n}
			r.ByRole["builder"] = cost.Counters{Input: r.ByRole["builder"].Input + n}
			r.ByRoleModel["builder"][model] = cost.Counters{Input: r.ByRoleModel["builder"][model].Input + n}
			r.ByRoleModelEffort["builder"][model][effort] = cost.Counters{Input: n}
		}
	}
	body, err := cost.Stamp("# "+id+"\n\n## Resultado\n\nOk.\n", r)
	if err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(repoDir, "content", "features", id)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	for name, text := range map[string]string{"result.md": body, "spec.md": "# x\n\n**Nível:** padrão\n"} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

const (
	cmpOpus   = "claude-opus-5-5"
	cmpSonnet = "claude-sonnet-5-5"
)

// F-0829 crit. 17: the command gives the screen's numbers, as JSON and text.
func TestCostCompareIsTheScreensBlock(t *testing.T) {
	t.Setenv("CERNE_CONFIG_DIR", t.TempDir())
	projDir, _, repoDir := setupProject(t)
	seedWorked(t, repoDir, "F-0001", "", map[string]map[string]int64{cmpOpus: {"high": 1000}})
	seedWorked(t, repoDir, "F-0002", "", map[string]map[string]int64{cmpOpus: {"high": 3000}})
	commitBackend(t, repoDir)

	rec := httptest.NewRecorder()
	server.New(repoDir, projDir, "").ServeHTTP(rec, httptest.NewRequest("GET", "http://127.0.0.1/api/costs", nil))
	var api struct {
		Since      string                        `json:"since"`
		Until      string                        `json:"until"`
		RoleModels map[string]app.RoleComparison `json:"role_models"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &api); err != nil || len(api.RoleModels["builder"].Groups) != 1 {
		t.Fatalf("api: %v %s", err, rec.Body)
	}
	out, err := execCerne(t, "cost", "compare", "--json", "--dir", projDir)
	if err != nil {
		t.Fatalf("compare: %v\n%s", err, out)
	}
	var got struct {
		Role      string `json:"role"`
		Since     string `json:"since"`
		Until     string `json:"until"`
		MinSample int    `json:"min_sample"`
		app.RoleComparison
	}
	if err := json.Unmarshal([]byte(out), &got); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	if got.Role != "builder" || got.Since != api.Since || got.Until != api.Until || got.MinSample != 8 ||
		!reflect.DeepEqual(got.RoleComparison, api.RoleModels["builder"]) {
		t.Fatalf("command %+v\nscreen %s %s %+v", got, api.Since, api.Until, api.RoleModels["builder"])
	}

	text, err := execCerne(t, "cost", "compare", "--role", "builder", "--level", "padrão", "--dir", projDir)
	if err != nil {
		t.Fatalf("compare text: %v\n%s", err, text)
	}
	for _, want := range []string{"builder", "padrão", "2 of 2 cards entered", cmpOpus + " · high (few cards)",
		"role cost median 2000 · sum 4000 · 2 cards", "agent time median 2h 10min",
		"rework 0 of 2", "critic major finding not measured", "judge defeat not measured",
		"agent time, rework, critic finding and judge defeat are of the whole card, not of the role",
		"Not enough to compare yet", "not drawn at random"} {
		if !strings.Contains(strings.ToLower(text), strings.ToLower(want)) {
			t.Errorf("no %q in:\n%s", want, text)
		}
	}
	none, err := execCerne(t, "cost", "compare", "--role", "judge", "--dir", projDir)
	if err != nil || !strings.Contains(none, "No card measured in this role") || !strings.Contains(none, "2 without this role") || strings.Contains(none, "another level") {
		t.Errorf("none measured: %v\n%s", err, none)
	}
	bad, err := execCerne(t, "cost", "compare", "--role", "dev", "--dir", projDir)
	if err == nil || !strings.Contains(err.Error(), "builder, critic, judge or main") {
		t.Errorf("unknown role: %v\n%s", err, bad)
	}
}

// F-0829 crit. 6: the time measured on fewer cards than the group's is said.
func TestCostCompareSaysHowManyCardsWereTimed(t *testing.T) {
	text := renderedCompare(t, app.RoleComparison{Level: "padrão", Entered: 3, Groups: []app.RoleGroup{
		{Model: cmpOpus, Effort: "high", N: 3, Time: &app.RoleTime{Median: 60, N: 2}}, {N: 1}}})
	for _, want := range []string{"agent time median 1min (2 of 3 cards measured)", "mixed", "agent time not measured"} {
		if !strings.Contains(text, want) {
			t.Errorf("no %q in:\n%s", want, text)
		}
	}
}

// F-0829 crit. 17: a group of one card is "1 card".
func TestCostCompareCountsOneCard(t *testing.T) {
	text := renderedCompare(t, app.RoleComparison{Level: "padrão", Entered: 1, Groups: []app.RoleGroup{{Model: cmpOpus, Effort: "high", N: 1}}})
	if !strings.Contains(text, "· 1 card\n") || strings.Contains(text, "1 cards") {
		t.Errorf("one card in:\n%s", text)
	}
}

func renderedCompare(t *testing.T, c app.RoleComparison) string {
	t.Helper()
	var b strings.Builder
	renderComparison(&b, "builder", 8, c)
	return b.String()
}

// F-0829 crit. 16: `cost <id>` lists the combinations, the page's numbers on
// the same stamp; with no stamp, the ones so far; an epic, its own.
func TestCostListsTheCombinations(t *testing.T) {
	t.Setenv("CERNE_CONFIG_DIR", t.TempDir())
	projDir, _, repoDir := setupProject(t)
	t.Setenv("CLAUDE_CONFIG_DIR", t.TempDir())
	seedWorked(t, repoDir, "F-0001", "", map[string]map[string]int64{cmpOpus: {"high": 1000, "low": 2400}, cmpSonnet: {"medium": 13200}})
	commitBackend(t, repoDir)
	// a session this machine no longer holds: the command reads the stamp
	costBind(t, filepath.Dir(repoDir), "sess-gone", "F-0001", "2026-11-01T10:01:00Z")
	page, err := app.FeatureCost(repoDir, "F-0001")
	if err != nil {
		t.Fatal(err)
	}
	type listed struct {
		Source string          `json:"source"`
		Combos []app.CostCombo `json:"combos"`
	}
	read := func(id string) listed {
		out, err := execCerne(t, "cost", id, "--json", "--dir", projDir)
		if err != nil {
			t.Fatalf("cost %s --json: %v\n%s", id, err, out)
		}
		var l listed
		if err := json.Unmarshal([]byte(out), &l); err != nil {
			t.Fatalf("%v\n%s", err, out)
		}
		return l
	}
	if got := read("F-0001"); got.Source != "stamp" || !reflect.DeepEqual(got.Combos, page.Combos) {
		t.Fatalf("command %+v\npage %+v", got, page.Combos)
	}
	text, err := execCerne(t, "cost", "F-0001", "--dir", projDir)
	if err != nil {
		t.Fatalf("cost: %v\n%s", err, text)
	}
	for _, want := range []string{"Who worked on this card (from the stamp; weighted tokens by each model's weights",
		"  builder  claude-sonnet-5-5 · medium  6600  66%", "  builder  claude-opus-5-5 · low  2400  24%", "  builder  claude-opus-5-5 · high  1000  10%"} {
		if !strings.Contains(text, want) {
			t.Errorf("no %q in:\n%s", want, text)
		}
	}
}

// F-0829 crit. 16: a card with no stamp, and an epic.
func TestCostCombinationsWithoutStampAndOfAnEpic(t *testing.T) {
	t.Setenv("CERNE_CONFIG_DIR", t.TempDir())
	projDir, repoDir := costProject(t, domain.StateInDevelopment)
	text, err := execCerne(t, "cost", "F-0001", "--dir", projDir)
	if err != nil {
		t.Fatalf("cost: %v\n%s", err, text)
	}
	want := []string{"Who worked on this card (from the transcripts", "  main  claude-opus-5-5 · unknown effort  ", "  other  claude-sonnet-5 · unknown effort  "}
	seedWorked(t, repoDir, "F-0002", "F-0001", map[string]map[string]int64{cmpSonnet: {"medium": 100}})
	commitBackend(t, repoDir)
	epic, err := execCerne(t, "cost", "F-0001", "--dir", projDir)
	if err != nil {
		t.Fatalf("epic: %v\n%s", err, epic)
	}
	for _, w := range want {
		if !strings.Contains(text, w) || !strings.Contains(epic, w) {
			t.Errorf("no %q in:\n%s\nepic:\n%s", w, text, epic)
		}
	}
	if !strings.Contains(epic, "Children, at every depth") || strings.Contains(epic, "  builder  ") {
		t.Errorf("the epic lists its children's combinations:\n%s", epic)
	}
}

// F-0829 crit. 16: a card stamped with no role still lists its cost.
func TestCostListsACardWithNoRole(t *testing.T) {
	t.Setenv("CERNE_CONFIG_DIR", t.TempDir())
	projDir, _, repoDir := setupProject(t)
	t.Setenv("CLAUDE_CONFIG_DIR", t.TempDir())
	seedWorked(t, repoDir, "F-0001", "", nil)
	body, err := cost.Stamp("# F-0001\n\n## Resultado\n\nOk.\n", cost.Report{ID: "F-0001", Messages: 100, Sessions: 1, Counters: cost.Counters{Input: 700}})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(repoDir, "content", "features", "F-0001", "result.md"), []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	commitBackend(t, repoDir)
	costBind(t, filepath.Dir(repoDir), "sess-gone", "F-0001", "2026-11-01T10:01:00Z")
	text, err := execCerne(t, "cost", "F-0001", "--dir", projDir)
	if err != nil || !strings.Contains(text, "  unknown  not measured  700  100%  (old sum, the same weights for every model)") ||
		strings.Contains(text, "each model's weights") {
		t.Errorf("%v\n%s", err, text)
	}
}

// F-0829 crit. 17: a reversed period is refused, as the screen's is.
func TestCostCompareRefusesAReversedPeriod(t *testing.T) {
	projDir, _, _ := setupProject(t)
	out, err := execCerne(t, "cost", "compare", "--since", "2027-02-01", "--until", "2027-01-01", "--dir", projDir)
	if err == nil || !strings.Contains(err.Error(), "since is after until") {
		t.Errorf("%v\n%s", err, out)
	}
}

// F-0829 crit. 17: a level no spec writes is refused with the list; the
// English name of one is read as it.
func TestCostCompareRefusesAnUnknownLevel(t *testing.T) {
	projDir, _, _ := setupProject(t)
	out, err := execCerne(t, "cost", "compare", "--level", "bogus", "--dir", projDir)
	if err == nil || !strings.Contains(err.Error(), "leve, padrão, avançado or unknown") {
		t.Errorf("%v\n%s", err, out)
	}
	for _, level := range []string{"standard", "padrão", "unknown"} {
		if out, err := execCerne(t, "cost", "compare", "--level", level, "--dir", projDir); err != nil {
			t.Errorf("%s: %v\n%s", level, err, out)
		}
	}
	if out, _ := execCerne(t, "cost", "compare", "--level", "standard", "--dir", projDir); !strings.Contains(out, "level: padrão") && !strings.Contains(out, "level: none") {
		t.Errorf("standard: %s", out)
	}
}
