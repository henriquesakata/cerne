package cli

import (
	"encoding/json"
	"fmt"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/henriquesakata/cerne/internal/cost"
	"github.com/henriquesakata/cerne/internal/domain"
	"github.com/henriquesakata/cerne/internal/store"
)

// knowledgeFixture: F-0001..F-0015 delivered with a record (eight on 0.21.1,
// seven on 0.22.0), F-0016 delivered without one, E-0001 an epic. F-0001 has
// every outcome measured; F-0002 none, and was delivered yesterday.
func knowledgeFixture(t *testing.T) (projDir string) {
	t.Helper()
	noSession(t)
	projDir, _, repoDir := setupProject(t)
	old := time.Now().UTC().AddDate(0, 0, -60)
	event := func(id, typ string, at time.Time, payload map[string]string) {
		ev := domain.NewEvent(id, typ, payload, "tester")
		ev.At = at
		if err := store.AppendEvent(repoDir, ev); err != nil {
			t.Fatal(err)
		}
	}
	card := func(id string, at time.Time) {
		if err := store.SaveFeature(repoDir, store.Feature{ID: id, Title: id, State: domain.StateDone, CreatedAt: old, UpdatedAt: at}); err != nil {
			t.Fatal(err)
		}
		event(id, "feature.completed", at, nil)
	}
	for i := 1; i <= 16; i++ {
		id, at := fmt.Sprintf("F-%04d", i), old
		if i == 2 {
			at = time.Now().UTC().AddDate(0, 0, -1)
		}
		card(id, at)
		if i == 16 {
			continue
		}
		version := "0.21.1"
		if i > 8 {
			version = "0.22.0"
		}
		record := func(times int) map[string]string {
			cut := "2"
			if i == 3 { // its sessions ran on a cerne without the cut log
				cut = "null"
			}
			return map[string]string{"record": fmt.Sprintf(`{"v":1,"cerne":%q,"suggest_max":3,`+
				`"shown":[{"id":"N-0001","contexts":["link"],"times":%d,"opened":true},{"id":"N-0002","contexts":["link"],"times":1}],`+
				`"cut":%s,"cut_opened":[{"id":"N-0004","position":4}],`+
				`"searches":{"total":1,"no_result":0,"unread":0,"reads_by_position":{"2":1}},"opened":["N-0001","N-0004"]}`, version, times, cut)}
		}
		if i == 1 { // an older record, replaced by the newer
			event(id, "feature.usage", at.Add(-time.Hour), map[string]string{"record": `{"v":1,"cerne":"0.1.0","suggest_max":9,"cut":0,"searches":{}}`})
		}
		event(id, "feature.usage", at, record(i))
	}
	if err := store.SaveFeature(repoDir, store.Feature{ID: "E-0001", Title: "epic", State: domain.StateDone, CreatedAt: old, UpdatedAt: old}); err != nil {
		t.Fatal(err)
	}
	event("E-0001", "feature.completed", old, nil)

	event("F-0001", "feature.created", old, nil)
	event("F-0001", "feature.approved", old, nil)
	event("F-0001", "feature.approved", old, nil)
	event("F-0001", "feature.doc_edited", old, map[string]string{"doc": "spec", "rev": "1", "reason": "o escopo mudou"})
	event("F-0001", "feature.reverted", old, map[string]string{"reason": "r"})
	event("F-0001", "gauntlet.critic_pass", old, map[string]string{"pass": "1", "majors": "2", "fixed": `["a","b"]`, "refuted": "[]", "limits": "[]"})
	event("F-0001", "feature.note_feedback", old, map[string]string{"helped": "N-0009", "noise": "", "contexts": "{}"})
	event("F-0001", "feature.note_feedback", old.Add(time.Hour), map[string]string{"helped": "N-0001", "noise": "N-0002", "contexts": "{}"})
	writeDoc(t, repoDir, "F-0001", "result.md", "---\ncerne_id: F-0001\n---\n\n# T\n\n## Gauntlet\n\nBarra: x\nRodada 1 — derrota: \"a\"\nRodada 2 — vitória: \"b\"\n\n## Custo\n\n"+
		`<!-- cerne:cost v1 {"id":"F-0001","counters":{"input":100,"cache_creation":0,"cache_read":0,"output":50},"by_model":{}} -->`+"\n")
	if err := store.SaveFeature(repoDir, store.Feature{ID: "B-0001", Title: "fix", State: domain.StateApproved, Fixes: "F-0001", CreatedAt: old.AddDate(0, 0, 3), UpdatedAt: old}); err != nil {
		t.Fatal(err)
	}
	// F-0003 has a fix and no cost anchor.
	if err := store.SaveFeature(repoDir, store.Feature{ID: "B-0002", Title: "fix", State: domain.StateApproved, Fixes: "F-0003", CreatedAt: old.AddDate(0, 0, 3), UpdatedAt: old}); err != nil {
		t.Fatal(err)
	}
	commitBackend(t, repoDir)
	return projDir
}

type knowledgeJSON struct {
	With    int `json:"cards_with_record"`
	Without int `json:"cards_without_record"`
	Totals  struct {
		Shown     int            `json:"notes_shown"`
		Opened    int            `json:"notes_opened"`
		Cut       int            `json:"notes_cut"`
		CutCards  int            `json:"cards_with_cut_measured"`
		CutOpened map[string]int `json:"cut_opened_by_position"`
		Reads     map[string]int `json:"reads_by_search_position"`
	} `json:"totals"`
	ByVersion []struct {
		Value  string `json:"value"`
		Cards  int    `json:"cards"`
		TooFew bool   `json:"too_few"`
	} `json:"by_version"`
	BySuggestMax []struct {
		Value  string `json:"value"`
		Cards  int    `json:"cards"`
		TooFew bool   `json:"too_few"`
	} `json:"by_suggest_max"`
	Cards []struct {
		ID      string          `json:"id"`
		Record  json.RawMessage `json:"record"`
		Outcome map[string]any  `json:"outcome"`
	} `json:"cards"`
}

func knowledge(t *testing.T, args ...string) (out knowledgeJSON) {
	t.Helper()
	raw := stdoutOf(t, append([]string{"stats", "--knowledge", "--json"}, args...)...)
	if err := json.Unmarshal([]byte(raw), &out); err != nil {
		t.Fatalf("%v\n%s", err, raw)
	}
	return out
}

// F-0721 crit. 8: the summary, its groups and --since.
func TestStatsKnowledgeSummary(t *testing.T) {
	projDir := knowledgeFixture(t)
	got := knowledge(t, "--dir", projDir)
	if got.With != 15 || got.Without != 1 {
		t.Fatalf("with %d without %d", got.With, got.Without)
	}
	tot := got.Totals
	if tot.Shown != 30 || tot.Opened != 15 || tot.Cut != 28 || tot.CutCards != 14 || !reflect.DeepEqual(tot.CutOpened, map[string]int{"4": 15}) || !reflect.DeepEqual(tot.Reads, map[string]int{"2": 15}) {
		t.Fatalf("totals = %+v", tot)
	}
	if len(got.ByVersion) != 2 || got.ByVersion[0].Value != "0.21.1" || got.ByVersion[0].Cards != 8 || got.ByVersion[1].Cards != 7 {
		t.Fatalf("by version = %+v", got.ByVersion)
	}
	if len(got.BySuggestMax) != 1 || got.BySuggestMax[0].Value != "3" || got.BySuggestMax[0].Cards != 15 {
		t.Fatalf("by suggest_max = %+v", got.BySuggestMax)
	}
	since := knowledge(t, "--dir", projDir, "--since", "7d")
	if since.With != 1 || since.Without != 0 || len(since.Cards) != 1 || since.Cards[0].ID != "F-0002" {
		t.Fatalf("since 7d = %+v", since)
	}
	text := mustCerne(t, "stats", "--knowledge", "--dir", projDir)
	for _, want := range []string{"15 delivered cards with a record, 1 without", "30 notes shown, 15 opened", "position 4: 15", "position 2: 15", "0.22.0", "notes.suggest_max"} {
		if !strings.Contains(text, want) {
			t.Errorf("text lacks %q:\n%s", want, text)
		}
	}
	if _, err := execCerne(t, "stats", "--knowledge", "--process", "--dir", projDir); err == nil {
		t.Error("--knowledge and --process went together")
	}
}

// F-0721 crit. 9: each outcome measured, not measured (null) and pending.
func TestStatsKnowledgeOutcomes(t *testing.T) {
	projDir := knowledgeFixture(t)
	got := knowledge(t, "--dir", projDir)
	cards := map[string]map[string]any{}
	for _, c := range got.Cards {
		cards[c.ID] = c.Outcome
		if c.ID == "F-0016" && string(c.Record) != "null" {
			t.Errorf("record of F-0016 = %s", c.Record)
		}
		if c.ID == "F-0001" && !strings.Contains(string(c.Record), "0.21.1") {
			t.Errorf("record of F-0001 = %s, want the newest", c.Record)
		}
	}
	want := map[string]any{
		"returns": 1.0, "amendments": 1.0, "critic_passes": 1.0, "critic_majors": 2.0,
		"gauntlet_rounds": 2.0, "gauntlet_defeats": 1.0, "fixes": 1.0,
		"weighted_tokens": cost.OldWeighted(cost.Counters{Input: 100, Output: 50}),
		"note_feedback":   map[string]any{"helped": []any{"N-0001"}, "noise": []any{"N-0002"}},
	}
	if !reflect.DeepEqual(cards["F-0001"], want) {
		t.Errorf("F-0001 = %+v\nwant %+v", cards["F-0001"], want)
	}
	none := map[string]any{
		"returns": nil, "amendments": nil, "critic_passes": nil, "critic_majors": nil,
		"gauntlet_rounds": nil, "gauntlet_defeats": nil, "fixes": "pending",
		"weighted_tokens": nil, "note_feedback": nil,
	}
	if !reflect.DeepEqual(cards["F-0002"], none) {
		t.Errorf("F-0002 = %+v\nwant %+v", cards["F-0002"], none)
	}
	if c := cards["F-0003"]; c["fixes"] != 1.0 || c["weighted_tokens"] != nil {
		t.Errorf("a fix of a delivery with no cost anchor = %v (tokens %v), want 1 and null", c["fixes"], c["weighted_tokens"])
	}
	if cards["F-0004"]["fixes"] != 0.0 {
		t.Errorf("a delivery past 28 days with no fix = %v, want 0", cards["F-0004"]["fixes"])
	}
}

// F-0721 crit. 10: under eight cards a group is too small to compare; no line
// says a note caused anything.
func TestStatsKnowledgeSmallSample(t *testing.T) {
	projDir := knowledgeFixture(t)
	got := knowledge(t, "--dir", projDir)
	if got.ByVersion[0].TooFew || !got.ByVersion[1].TooFew {
		t.Fatalf("too_few = %+v", got.ByVersion)
	}
	text := mustCerne(t, "stats", "--knowledge", "--dir", projDir)
	if !strings.Contains(text, "too few cards to compare (7 of 8)") || strings.Contains(text, "(8 of 8)") {
		t.Errorf("text:\n%s", text)
	}
	if strings.Contains(strings.ToLower(text), "caused") || strings.Contains(strings.ToLower(text), "because") {
		t.Errorf("a causal claim:\n%s", text)
	}
}

// F-0721 crit. 9: with no card that measured the cut, the totals say null and
// the text says not measured, never zero.
func TestStatsKnowledgeCutNotMeasured(t *testing.T) {
	noSession(t)
	projDir, _, repoDir := setupProject(t)
	at := time.Now().UTC().Add(-time.Hour)
	if err := store.SaveFeature(repoDir, store.Feature{ID: "F-0001", Title: "a", State: domain.StateDone, CreatedAt: at, UpdatedAt: at}); err != nil {
		t.Fatal(err)
	}
	for typ, payload := range map[string]map[string]string{"feature.completed": nil, "feature.usage": {"record": `{"v":1,"cerne":"0.22.0","suggest_max":3,"cut":null,"searches":{"total":1,"no_result":0,"unread":0}}`}} {
		ev := domain.NewEvent("F-0001", typ, payload, "tester")
		ev.At = at
		if err := store.AppendEvent(repoDir, ev); err != nil {
			t.Fatal(err)
		}
	}
	commitBackend(t, repoDir)
	if raw := stdoutOf(t, "stats", "--knowledge", "--json", "--dir", projDir); strings.Contains(raw, `"notes_cut": 0`) || !strings.Contains(raw, `"notes_cut": null`) {
		t.Errorf("json:\n%s", raw)
	}
	if text := mustCerne(t, "stats", "--knowledge", "--dir", projDir); !strings.Contains(text, "cut by the limit: not measured") {
		t.Errorf("text:\n%s", text)
	}
}
