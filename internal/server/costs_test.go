package server

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/henriquesakata/cerne/internal/app"
	"github.com/henriquesakata/cerne/internal/cost"
	"github.com/henriquesakata/cerne/internal/domain"
	"github.com/henriquesakata/cerne/internal/store"
)

// costSeed is one fixture feature of the costs screen (F-0391).
type costSeed struct {
	id, parent string
	completed  time.Time
	level      string // the spec's Nível line; "" writes no spec
	agent      string // the result's Agente line; "" writes none
	gauntlet   string // the result's Gauntlet section body
	provider   string // a doc write's provider (F-0375); "" records none
	report     *cost.Report
}

func seedCosts(t *testing.T, repoDir string, seeds []costSeed) {
	t.Helper()
	for _, s := range seeds {
		f := store.Feature{ID: s.id, Title: "Feature " + s.id, Parent: s.parent, State: domain.StateImplemented, CreatedAt: s.completed, UpdatedAt: s.completed}
		if err := store.SaveFeature(repoDir, f); err != nil {
			t.Fatalf("SaveFeature: %v", err)
		}
		if !s.completed.IsZero() { // a zero completion seeds no feature.completed
			if err := store.AppendEvent(repoDir, domain.Event{ID: "c" + s.id, EntityID: s.id, Type: "feature.completed", At: s.completed}); err != nil {
				t.Fatalf("AppendEvent: %v", err)
			}
		}
		if s.provider != "" {
			ev := domain.Event{ID: "w" + s.id, EntityID: s.id, Type: "feature.doc_edited", At: s.completed,
				Payload: map[string]string{"doc": "result", "provider": s.provider, "source": "llm-config"}}
			if err := store.AppendEvent(repoDir, ev); err != nil {
				t.Fatalf("AppendEvent: %v", err)
			}
		}
		dir := filepath.Join(repoDir, "content", "features", s.id)
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatalf("MkdirAll: %v", err)
		}
		if s.level != "" {
			spec := "# " + s.id + "\n\n**Tipo:** Novo recurso\n**Nível:** " + s.level + " — porque sim\n\n## Problema\n"
			if err := os.WriteFile(filepath.Join(dir, "spec.md"), []byte(spec), 0o644); err != nil {
				t.Fatalf("WriteFile: %v", err)
			}
		}
		body := "# " + s.id + "\n\n"
		if s.agent != "" {
			body += "**Agente:** " + s.agent + "\n\n"
		}
		body += "## Resultado\n\nEntregue.\n"
		if s.gauntlet != "" {
			body += "\n## Gauntlet\n\n" + s.gauntlet + "\n"
		}
		if s.report != nil {
			var err error
			if body, err = cost.Stamp(body, *s.report); err != nil {
				t.Fatalf("Stamp: %v", err)
			}
		}
		if err := os.WriteFile(filepath.Join(dir, "result.md"), []byte(body), 0o644); err != nil {
			t.Fatalf("WriteFile: %v", err)
		}
	}
}

func costDay(m time.Month, d int) time.Time { return time.Date(2026, m, d, 12, 0, 0, 0, time.UTC) }

// seedCostsFixture: W40 holds F-0001..F-0003 (weighted 100, 200, 600), W41
// only the unstamped F-0004, W42 F-0006 (1000) and the epic F-0007; F-0005
// sits after the period. D-0001 marks a change inside it, D-0002 after it.
func seedCostsFixture(t *testing.T, repoDir string) {
	t.Helper()
	opus, sonnet := "claude-opus-5-5", "claude-sonnet-5-5"
	seedCosts(t, repoDir, []costSeed{
		{id: "F-0001", completed: costDay(9, 29), level: "leve", agent: opus + " · esforço high",
			gauntlet: "Barra: x\nRodada 1 — derrota: \"a\"\nRodada 2 — vitória: \"b\"",
			report: &cost.Report{ID: "F-0001", Counters: cost.Counters{Input: 50, Output: 10}, Messages: 3, Sessions: 1,
				ByModel: map[string]cost.Counters{opus: {Input: 50, Output: 10}},
				ByRole:  map[string]cost.Counters{"builder": {Input: 50}, "critic": {Output: 6}, "judge": {Output: 4}}}},
		{id: "F-0002", completed: costDay(9, 30), level: "padrão", agent: sonnet + " · esforço desconhecido", provider: "openai",
			gauntlet: "Barra: x\nRodada 1 — vitória: \"a\"",
			report: &cost.Report{ID: "F-0002", Counters: cost.Counters{CacheRead: 2000}, Messages: 2, Sessions: 1,
				ByModel: map[string]cost.Counters{sonnet: {CacheRead: 2000}},
				ByRole:  map[string]cost.Counters{"main": {CacheRead: 1000}, "builder": {CacheRead: 1000}},
				// B-0024: measured in the transcripts, it beats the declared "desconhecido".
				ByEffort:     map[string]cost.Counters{"medium": {CacheRead: 600}, "xhigh": {CacheRead: 1200}},
				ModelEfforts: map[string][]string{sonnet: {"medium", "xhigh"}}}},
		{id: "F-0003", completed: costDay(10, 1), level: "avançado",
			report: &cost.Report{ID: "F-0003", Counters: cost.Counters{CacheCreation: 480}, Messages: 1, Sessions: 1,
				ByModel: map[string]cost.Counters{"gpt-5": {CacheCreation: 480}}}},
		{id: "F-0004", completed: costDay(10, 6), level: "leve"},
		{id: "F-0005", completed: costDay(10, 25),
			report: &cost.Report{ID: "F-0005", Counters: cost.Counters{Input: 9}, Messages: 1, Sessions: 1, ByModel: map[string]cost.Counters{opus: {Input: 9}}}},
		{id: "F-0006", parent: "F-0007", completed: costDay(10, 13), agent: opus + " · esforço medium",
			gauntlet: "Barra: dispensada por decisão humana (D-0009)",
			report: &cost.Report{ID: "F-0006", Counters: cost.Counters{Input: 1000}, Messages: 4, Sessions: 1,
				ByModel: map[string]cost.Counters{opus: {Input: 1000}},
				ByRole:  map[string]cost.Counters{"builder": {Input: 700}, "other": {Input: 200}}}},
		{id: "F-0007", completed: costDay(10, 14),
			report: &cost.Report{ID: "F-0007", Counters: cost.Counters{Input: 5}, Messages: 1, Sessions: 1, ByModel: map[string]cost.Counters{opus: {Input: 5}}}},
	})
	for _, d := range []store.Decision{
		{ID: "D-0001", Title: "Modelo novo do dev", CreatedAt: costDay(10, 2)},
		{ID: "D-0002", Title: "Fora do período", CreatedAt: costDay(11, 2)},
	} {
		d.State, d.Facets, d.Components = domain.DecisionActive, []string{"process"}, []string{"metric"}
		if err := store.SaveDecision(repoDir, d); err != nil {
			t.Fatalf("SaveDecision: %v", err)
		}
	}
}

func getCosts(t *testing.T, repoDir, projDir, query string) app.CostsReport {
	t.Helper()
	rec := httptest.NewRecorder()
	New(repoDir, projDir, "proj").ServeHTTP(rec, localRequest(http.MethodGet, "/api/costs"+query, nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /api/costs%s = %d: %s", query, rec.Code, rec.Body.String())
	}
	var r app.CostsReport
	if err := json.Unmarshal(rec.Body.Bytes(), &r); err != nil {
		t.Fatalf("decode: %v", err)
	}
	return r
}

func costIDs(r app.CostsReport) []string {
	var ids []string
	for _, f := range r.Features {
		ids = append(ids, f.ID)
	}
	return ids
}

const costsPeriod = "?since=2026-09-28&until=2026-10-18"

// Crit. 1, 2, 3, 7: the period's stamped features, the weighted mean and
// median, the weekly series, the role composition and the coverage.
func TestCostsAggregates(t *testing.T) {
	repoDir, projDir := newBackend(t)
	seedCostsFixture(t, repoDir)
	r := getCosts(t, repoDir, projDir, costsPeriod)

	if got, want := costIDs(r), []string{"F-0001", "F-0002", "F-0003", "F-0006"}; !slices.Equal(got, want) {
		t.Fatalf("features = %v, want %v (no anchor, epic and out-of-period left out)", got, want)
	}
	if r.Since != "2026-09-28" || r.Until != "2026-10-18" {
		t.Errorf("period = %s..%s", r.Since, r.Until)
	}
	// F-0776 crit. 3: F-0002's cache reads are Sonnet 5.5's, 2000 × 0.025 = 50.
	if r.Mean != 437.5 || r.Median != 350 {
		t.Errorf("mean, median = %v, %v; want 437.5, 350", r.Mean, r.Median)
	}
	if len(r.ModelWeights) == 0 || r.ModelWeights[0].Output <= 0 { // F-0776 crit. 7
		t.Errorf("model weights = %+v", r.ModelWeights)
	}
	if len(r.Weeks) != 2 || r.Weeks[0].Week != "2026-W40" || r.Weeks[0].N != 3 || r.Weeks[0].Median != 100 || r.Weeks[0].Mean != 250 ||
		r.Weeks[1].Week != "2026-W42" || r.Weeks[1].N != 1 || r.Weeks[1].Median != 1000 {
		t.Errorf("weeks = %+v, want W40 (n 3, median 100, mean 250) and W42 (n 1, 1000)", r.Weeks)
	}
	if want := map[string]float64{"builder": 850, "critic": 30, "judge": 20, "main": 100, "other": 200, "unknown": 700}; !mapsEqual(r.Roles, want) {
		t.Errorf("roles = %v, want %v", r.Roles, want)
	}
	want := app.CostCoverage{Delivered: 6, Stamped: 4, Epics: 1, Level: 3, Model: 4, Effort: 3, Vendor: 3, Roles: 3, Matched: 4}
	if r.Coverage != want {
		t.Errorf("coverage = %+v, want %+v", r.Coverage, want)
	}
	if len(r.Markers) != 1 || r.Markers[0].ID != "D-0001" || r.Markers[0].Verdict == "" || r.MinSample == 0 {
		t.Errorf("markers = %+v, want D-0001 alone, with its before/after verdict", r.Markers)
	}
}

// Crit. 4, 7: each row carries its level, weighted cost, Gauntlet share,
// rounds, defeats, effort (measured, else declared — B-0024) and the vendors
// its data names.
func TestCostsRows(t *testing.T) {
	repoDir, projDir := newBackend(t)
	seedCostsFixture(t, repoDir)
	r := getCosts(t, repoDir, projDir, costsPeriod)
	if len(r.Features) != 4 {
		t.Fatalf("features = %v", costIDs(r))
	}
	f1, f2, f3, f6 := r.Features[0], r.Features[1], r.Features[2], r.Features[3]
	if f1.Level != "leve" || f1.Weighted != 100 || f1.Rounds != 2 || f1.Defeats != 1 || !f1.HasGauntlet ||
		f1.GauntletShare == nil || *f1.GauntletShare != 0.5 || !slices.Equal(f1.Efforts, []string{"high"}) || f1.EffortSource != "declared" ||
		f1.ByRole["critic"].Output != 6 || f1.WeightedByModel["claude-opus-5-5"] != 100 || !slices.Equal(f1.Vendors, []string{"anthropic"}) {
		t.Errorf("F-0001 = %+v", f1)
	}
	if !slices.Equal(f2.Efforts, []string{"xhigh", "medium"}) || f2.EffortSource != "measured" ||
		f2.WeightedByEffort["xhigh"] != 120 || !slices.Equal(f2.ModelEfforts["claude-sonnet-5-5"], []string{"medium", "xhigh"}) || f2.WeightedByEffort["unknown"] != 20 || f2.ByEffort["medium"].CacheRead != 600 ||
		f2.GauntletShare == nil || *f2.GauntletShare != 0 || !slices.Equal(f2.Vendors, []string{"anthropic"}) {
		t.Errorf("F-0002 = %+v, want measured efforts xhigh then medium (heaviest first), 20 unknown, Gauntlet share 0, vendor anthropic only", f2)
	}
	if f3.EffortSource != "unknown" || len(f3.Efforts) != 0 || f3.WeightedByEffort["unknown"] != 600 || f3.GauntletShare != nil || f3.WeightedByRole["unknown"] != 600 || len(f3.Vendors) != 0 || f3.HasGauntlet {
		t.Errorf("F-0003 = %+v, want no Gauntlet share, all of it unknown role, no vendor, no Gauntlet", f3)
	}
	if f6.Level != "" || f6.WeightedByRole["unknown"] != 100 || f6.HasGauntlet || f6.Rounds != 0 {
		t.Errorf("F-0006 = %+v, want no level and the uncovered 100 as unknown role", f6)
	}
	if !f1.CompletedAt.Equal(costDay(9, 29)) || f1.State != domain.StateImplemented || f1.Title != "Feature F-0001" {
		t.Errorf("F-0001 identity = %s %s %s", f1.Title, f1.State, f1.CompletedAt)
	}
}

// Crit. 7: every filter narrows every view; the options list only values the
// period holds (no vendor without data) and stay put while filtering.
func TestCostsFilters(t *testing.T) {
	repoDir, projDir := newBackend(t)
	seedCostsFixture(t, repoDir)
	for _, c := range []struct {
		query string
		want  []string
	}{
		{"&level=leve", []string{"F-0001"}},
		{"&level=unknown", []string{"F-0006"}},
		{"&model=claude-opus-5-5", []string{"F-0001", "F-0006"}},
		{"&vendor=openai", nil},
		{"&vendor=anthropic", []string{"F-0001", "F-0002", "F-0006"}},
		{"&effort=high", []string{"F-0001"}},
		{"&effort=xhigh", []string{"F-0002"}},
		{"&effort=medium", []string{"F-0002", "F-0006"}},
		{"&effort=unknown", []string{"F-0003"}},
		{"&vendor=anthropic&effort=unknown", nil},
	} {
		r := getCosts(t, repoDir, projDir, costsPeriod+c.query)
		if got := costIDs(r); !slices.Equal(got, c.want) {
			t.Errorf("%s: features = %v, want %v", c.query, got, c.want)
		}
		if r.Coverage.Matched != len(c.want) || r.Coverage.Stamped != 4 {
			t.Errorf("%s: coverage = %+v, want matched %d of 4", c.query, r.Coverage, len(c.want))
		}
		n := 0
		for _, w := range r.Weeks {
			n += w.N
		}
		if n != len(c.want) {
			t.Errorf("%s: weeks hold %d features, want %d", c.query, n, len(c.want))
		}
		if !slices.Equal(r.Options.Vendors, []app.CostOption{{Value: "anthropic", N: 3}}) {
			t.Errorf("%s: vendor options = %+v, want anthropic 3 alone", c.query, r.Options.Vendors)
		}
	}
	r := getCosts(t, repoDir, projDir, costsPeriod+"&effort=high")
	if r.Mean != 100 || r.Roles["critic"] != 30 || r.Roles["main"] != 0 {
		t.Errorf("effort=high: mean %v, roles %v — the aggregates must follow the filter", r.Mean, r.Roles)
	}
	wantEfforts := []app.CostOption{{Value: "high", N: 1}, {Value: "medium", N: 2}, {Value: "xhigh", N: 1}, {Value: "unknown", N: 1}}
	if !slices.Equal(r.Options.Efforts, wantEfforts) {
		t.Errorf("effort options = %+v, want %+v", r.Options.Efforts, wantEfforts)
	}
	wantLevels := []app.CostOption{{Value: "leve", N: 1}, {Value: "padrão", N: 1}, {Value: "avançado", N: 1}, {Value: "unknown", N: 1}}
	if !slices.Equal(r.Options.Levels, wantLevels) {
		t.Errorf("level options = %+v, want %+v", r.Options.Levels, wantLevels)
	}
	wantModels := []app.CostOption{{Value: "claude-opus-5-5", N: 2}, {Value: "claude-sonnet-5-5", N: 1}, {Value: "gpt-5", N: 1}}
	if !slices.Equal(r.Options.Models, wantModels) {
		t.Errorf("model options = %+v, want %+v", r.Options.Models, wantModels)
	}
}

// Crit. 1: with no since/until the period is the last 8 weeks, today included.
func TestCostsDefaultPeriod(t *testing.T) {
	repoDir, projDir := newBackend(t)
	now := time.Now().UTC()
	in := cost.Report{Counters: cost.Counters{Input: 10}, Messages: 1, Sessions: 1, ByModel: map[string]cost.Counters{}}
	seedCosts(t, repoDir, []costSeed{
		{id: "F-0001", completed: now.Add(-time.Hour), report: &in},
		{id: "F-0002", completed: now.AddDate(0, 0, -60), report: &in},
	})
	r := getCosts(t, repoDir, projDir, "")
	today := now.Format(time.DateOnly)
	if r.Until != today || r.Since != now.AddDate(0, 0, -55).Format(time.DateOnly) {
		t.Errorf("default period = %s..%s, want 8 weeks ending %s", r.Since, r.Until, today)
	}
	if got := costIDs(r); !slices.Equal(got, []string{"F-0001"}) {
		t.Errorf("features = %v, want only F-0001", got)
	}
}

// Crit. 8: no stamped feature is a 200 with empty lists, never a made-up number.
func TestCostsEmpty(t *testing.T) {
	repoDir, projDir := newBackend(t)
	seedCosts(t, repoDir, []costSeed{{id: "F-0001", completed: costDay(10, 1)}})
	rec := httptest.NewRecorder()
	New(repoDir, projDir, "proj").ServeHTTP(rec, localRequest(http.MethodGet, "/api/costs"+costsPeriod, nil))
	body := rec.Body.String()
	for _, want := range []string{`"features":\s*\[\]`, `"weeks":\s*\[\]`, `"markers":\s*\[\]`, `"delivered":\s*1,`, `"stamped":\s*0,`, `"mean":\s*0,`} {
		if !regexp.MustCompile(want).MatchString(body) {
			t.Errorf("body lacks %s: %s", want, body)
		}
	}
}

func TestCostsBadPeriod(t *testing.T) {
	repoDir, projDir := newBackend(t)
	for _, q := range []string{"?since=2026-13-01", "?until=ontem", "?since=2026-10-02&until=2026-10-01"} {
		rec := httptest.NewRecorder()
		New(repoDir, projDir, "proj").ServeHTTP(rec, localRequest(http.MethodGet, "/api/costs"+q, nil))
		if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), `"error"`) {
			t.Errorf("%s = %d %s, want 400 with a body", q, rec.Code, rec.Body.String())
		}
	}
}

// Crit. 5: the detail is the stamped report (as cost --json reads it) and the
// rounds with their outcomes; an invalid, unknown or unstamped id is a 404
// with a body that says which.
func TestCostDetail(t *testing.T) {
	repoDir, projDir := newBackend(t)
	seedCostsFixture(t, repoDir)
	rec := httptest.NewRecorder()
	New(repoDir, projDir, "proj").ServeHTTP(rec, localRequest(http.MethodGet, "/api/costs/F-0001", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d: %s", rec.Code, rec.Body.String())
	}
	var d app.CostDetail
	if err := json.Unmarshal(rec.Body.Bytes(), &d); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if d.ID != "F-0001" || d.Report.Source != "stamp" || d.Report.Messages != 3 || d.Report.ByRole["judge"].Output != 4 ||
		!slices.Equal(d.Efforts, []string{"high"}) || d.Weighted != 100 {
		t.Errorf("detail = %+v", d)
	}
	if len(d.RoundList) != 2 || d.RoundList[0].Outcome != "loss" || d.RoundList[1].Outcome != "win" {
		t.Errorf("rounds = %+v, want loss then win", d.RoundList)
	}
	for id, want := range map[string]string{"bogus": "not a feature id", "F-9999": "not found", "F-0004": "cerne cost F-0004 --stamp"} {
		rec := httptest.NewRecorder()
		New(repoDir, projDir, "proj").ServeHTTP(rec, localRequest(http.MethodGet, "/api/costs/"+id, nil))
		if rec.Code != http.StatusNotFound || !strings.Contains(rec.Body.String(), want) {
			t.Errorf("%s = %d %s, want 404 naming %q", id, rec.Code, rec.Body.String(), want)
		}
	}
}

func mapsEqual(a, b map[string]float64) bool {
	if len(a) != len(b) {
		return false
	}
	for k, v := range b {
		if got, ok := a[k]; !ok || got != v {
			return false
		}
	}
	return true
}

// The vendor is the cost's: who drafted a document (F-0375) spent none of
// these tokens. F-0002's cost is all sonnet; its openai doc write shows in the
// detail as the writes' provider, never as a vendor (critic, PR #68).
func TestCostsVendorIsTheCostsModel(t *testing.T) {
	repoDir, projDir := newBackend(t)
	seedCostsFixture(t, repoDir)
	if r := getCosts(t, repoDir, projDir, costsPeriod+"&vendor=openai"); len(r.Features) != 0 || r.Coverage.Vendor != 3 {
		t.Errorf("vendor=openai = %v (vendor coverage %d), want none: no feature spent on OpenAI", costIDs(r), r.Coverage.Vendor)
	}
	rec := httptest.NewRecorder()
	New(repoDir, projDir, "proj").ServeHTTP(rec, localRequest(http.MethodGet, "/api/costs/F-0002", nil))
	var d app.CostDetail
	if err := json.Unmarshal(rec.Body.Bytes(), &d); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if !slices.Equal(d.Vendors, []string{"anthropic"}) || !slices.Equal(d.WriteProviders, []string{"openai"}) {
		t.Errorf("F-0002 vendors = %v, write providers = %v; want anthropic, openai", d.Vendors, d.WriteProviders)
	}
}

// An anchor with no model breakdown is all of it "unknown" by model, as by
// role — never a 0 weighted row (critic, PR #68).
func TestCostsUnknownModel(t *testing.T) {
	repoDir, projDir := newBackend(t)
	seedCosts(t, repoDir, []costSeed{{id: "F-0001", completed: costDay(10, 1),
		report: &cost.Report{ID: "F-0001", Counters: cost.Counters{Input: 10}, Messages: 1, Sessions: 1, ByModel: map[string]cost.Counters{}}}})
	rec := httptest.NewRecorder()
	New(repoDir, projDir, "proj").ServeHTTP(rec, localRequest(http.MethodGet, "/api/costs/F-0001", nil))
	var d app.CostDetail
	if err := json.Unmarshal(rec.Body.Bytes(), &d); err != nil {
		t.Fatalf("decode: %v (%s)", err, rec.Body.String())
	}
	if !mapsEqual(d.WeightedByModel, map[string]float64{"unknown": 10}) || !mapsEqual(d.WeightedByRole, map[string]float64{"unknown": 10}) {
		t.Errorf("weighted by model %v, by role %v; want all of it unknown", d.WeightedByModel, d.WeightedByRole)
	}
}

// Crit. 5: the detail's report is, byte for byte, the stamped report `cerne
// cost <id> --json` prints from the anchor (cost.StampedReport) of the same
// result.md (critic, PR #68).
func TestCostDetailReportIsTheStamp(t *testing.T) {
	repoDir, projDir := newBackend(t)
	seedCostsFixture(t, repoDir)
	for _, id := range []string{"F-0001", "F-0003", "F-0006"} {
		stamped, ok := cost.StampedReport(repoDir, id)
		if !ok {
			t.Fatalf("%s: no anchor in the seeded result", id)
		}
		want, err := json.Marshal(stamped)
		if err != nil {
			t.Fatalf("Marshal: %v", err)
		}
		rec := httptest.NewRecorder()
		New(repoDir, projDir, "proj").ServeHTTP(rec, localRequest(http.MethodGet, "/api/costs/"+id, nil))
		var got struct {
			Report json.RawMessage `json:"report"`
		}
		if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
			t.Fatalf("decode: %v", err)
		}
		var compact bytes.Buffer
		if err := json.Compact(&compact, got.Report); err != nil {
			t.Fatalf("Compact: %v", err)
		}
		if compact.String() != string(want) {
			t.Errorf("%s: report =\n%s\nwant the stamp\n%s", id, compact.String(), want)
		}
	}
}

// A stamped feature with no feature.completed (a hand-stamped or migrated
// result) has no completion date to show: the field is omitted, never
// 0001-01-01 (critic, PR #68).
func TestCostDetailWithoutCompletion(t *testing.T) {
	repoDir, projDir := newBackend(t)
	seedCosts(t, repoDir, []costSeed{{id: "F-0001",
		report: &cost.Report{ID: "F-0001", Counters: cost.Counters{Input: 10}, Messages: 1, Sessions: 1, ByModel: map[string]cost.Counters{}}}})
	rec := httptest.NewRecorder()
	New(repoDir, projDir, "proj").ServeHTTP(rec, localRequest(http.MethodGet, "/api/costs/F-0001", nil))
	if rec.Code != http.StatusOK || strings.Contains(rec.Body.String(), "completed_at") {
		t.Errorf("status %d, body %s; want 200 without completed_at", rec.Code, rec.Body.String())
	}
}

// F-0448 crit. 7: an anchor carried by an erratum (the backfill's path for a
// done feature) is the one the screen reads — list and detail — over the
// older one in the result.
func TestCostsReadTheErratumAnchor(t *testing.T) {
	repoDir, projDir := newBackend(t)
	opus, sonnet := "claude-opus-5-5", "claude-sonnet-5-5"
	tl, dev := cost.Counters{Input: 30}, cost.Counters{Input: 10}
	seedCosts(t, repoDir, []costSeed{{id: "F-0001", completed: costDay(10, 1),
		report: &cost.Report{ID: "F-0001", Counters: cost.Counters{Input: 40}, Messages: 2, Sessions: 1,
			ByModel: map[string]cost.Counters{opus: tl, sonnet: dev}}}})
	text, asResult, err := cost.EffortEdit(repoDir, "F-0001", true,
		cost.FeatureEffort{ByEffort: map[string]cost.Counters{"xhigh": tl, "medium": dev}, ModelEfforts: map[string][]string{opus: {"xhigh"}, sonnet: {"medium"}}})
	if err != nil || asResult {
		t.Fatalf("EffortEdit: %v, asResult %v", err, asResult)
	}
	if err := store.AppendErrata(repoDir, "F-0001", text, "agent", costDay(10, 2)); err != nil {
		t.Fatalf("AppendErrata: %v", err)
	}

	rec := httptest.NewRecorder()
	New(repoDir, projDir, "proj").ServeHTTP(rec, localRequest(http.MethodGet, "/api/costs/F-0001", nil))
	var d app.CostDetail
	if err := json.Unmarshal(rec.Body.Bytes(), &d); err != nil {
		t.Fatalf("decode %d: %v", rec.Code, err)
	}
	if d.EffortSource != "measured" || !slices.Equal(d.Efforts, []string{"xhigh", "medium"}) || len(d.ModelEfforts) != 2 || d.Report.ByEffort["xhigh"] != tl {
		t.Errorf("detail effort = %v %v %v, report %+v; want the erratum's measured effort", d.EffortSource, d.Efforts, d.ModelEfforts, d.Report.ByEffort)
	}
	r := getCosts(t, repoDir, projDir, "?since=2026-09-28&until=2026-10-18")
	if len(r.Features) != 1 || r.Features[0].EffortSource != "measured" {
		t.Errorf("list = %+v, want F-0001 with the measured effort", r.Features)
	}
}

// F-0614 crit. 5: the works route reads the closed works of the period, and
// /costs/work is not taken for a feature id.
func TestCostsWorkRouteListsClosedWorks(t *testing.T) {
	repoDir, projDir := newBackend(t)
	secs := int64(60)
	for i, w := range []store.Work{
		{ID: "W-0001", Title: "Investigar falha do push", State: domain.WorkDone, Actor: "agent:x", CreatedAt: costDay(10, 1), UpdatedAt: costDay(10, 2),
			Cost: &store.WorkCost{Input: 3, Output: 7, Weighted: 40, ActiveSeconds: &secs, MeasuredAt: costDay(10, 2)}},
		{ID: "W-0002", Title: "Fora do período", State: domain.WorkDone, CreatedAt: costDay(11, 1), UpdatedAt: costDay(11, 2), Cost: &store.WorkCost{Weighted: 1, MeasuredAt: costDay(11, 2)}},
	} {
		if err := store.SaveWork(repoDir, w); err != nil {
			t.Fatal(i, err)
		}
	}
	rec := httptest.NewRecorder()
	New(repoDir, projDir, "proj").ServeHTTP(rec, localRequest(http.MethodGet, "/api/costs/work"+costsPeriod, nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /api/costs/work = %d: %s", rec.Code, rec.Body.String())
	}
	var r app.WorkCostsReport
	if err := json.Unmarshal(rec.Body.Bytes(), &r); err != nil {
		t.Fatal(err)
	}
	if len(r.Works) != 1 || r.Works[0].ID != "W-0001" || r.Weighted != 40 || r.Tokens != 10 || r.Closed != 1 || r.Measured != 1 {
		t.Fatalf("report = %+v", r)
	}
	for _, q := range []string{"?since=2026-13-01", "?until=ontem", "?since=2026-10-02&until=2026-10-01"} {
		rec := httptest.NewRecorder()
		New(repoDir, projDir, "proj").ServeHTTP(rec, localRequest(http.MethodGet, "/api/costs/work"+q, nil))
		if rec.Code != http.StatusBadRequest {
			t.Errorf("%s = %d, want 400", q, rec.Code)
		}
	}
}
