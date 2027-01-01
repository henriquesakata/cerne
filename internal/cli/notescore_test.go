package cli

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/henriquesakata/cerne/internal/domain"
	"github.com/henriquesakata/cerne/internal/store"
)

// scoreFixture: F-0001..F-0003 delivered, F-0001 and F-0002 with a record of
// rows and held notes, F-0003 with one from an older cerne. N-0001 is a rule
// two cards called noise, N-0002 a rule one did, N-0003 no rule that two did,
// N-0004 a rule two did that also helped, N-0005 a rule nobody cites.
func scoreFixture(t *testing.T) (projDir, repoDir string) {
	t.Helper()
	noSession(t)
	projDir, _, repoDir = setupProject(t)
	at := time.Now().UTC().Add(-time.Hour)
	rule := []string{domain.ConventionComponent}
	for _, n := range []store.Note{
		{ID: "N-0001", Title: "Noisy rule", Components: rule, When: []string{"bash:git push"}},
		{ID: "N-0002", Title: "Rule called noise once", Components: rule},
		{ID: "N-0003", Title: "Noisy fact"},
		{ID: "N-0004", Title: "Rule that helped", Components: rule},
		{ID: "N-0005", Title: "Rule nobody cites", Components: rule},
	} {
		n.State, n.CreatedAt, n.UpdatedAt = domain.NoteActive, at, at
		if err := store.SaveNote(repoDir, n); err != nil {
			t.Fatal(err)
		}
		writeNoteBody(t, repoDir, n.ID, "Body.")
	}
	event := func(card, typ string, payload map[string]string) {
		ev := domain.NewEvent(card, typ, payload, "agent")
		ev.At = at
		if err := store.AppendEvent(repoDir, ev); err != nil {
			t.Fatal(err)
		}
	}
	records := map[string]string{
		"F-0001": `{"v":1,"cerne":"x","shown":[{"id":"N-0001","contexts":["link"],"times":1,"line":9,"score":3.5},` +
			`{"id":"N-0002","contexts":["link"],"times":1,"line":9,"score":4},` +
			`{"id":"N-0003","contexts":["link"],"times":1,"line":9,"score":4.5},` +
			`{"id":"N-0004","contexts":["link"],"times":1,"line":9,"score":4.51},` +
			`{"id":"N-0005","contexts":["link"],"times":1,"line":2}],` +
			`"held":[{"id":"N-0006","score":3.5,"opened":true},{"id":"N-0007","score":3}],"searches":{}}`,
		"F-0002": `{"v":1,"cerne":"x","shown":[{"id":"N-0001","contexts":["link"],"times":1,"line":9,"score":4}],"searches":{}}`,
		"F-0003": `{"v":1,"cerne":"0.30.0","shown":[{"id":"N-0001","contexts":["link"],"times":1}],"searches":{}}`,
	}
	answers := map[string][2]string{ // helped, noise
		"F-0001": {"N-0004,N-0006", "N-0001,N-0002,N-0003"},
		"F-0002": {"", "N-0001,N-0003,N-0004"},
		"F-0003": {"", "N-0004"},
	}
	for _, card := range []string{"F-0001", "F-0002", "F-0003", "F-0004", "F-0005", "F-0006"} {
		if err := store.SaveFeature(repoDir, store.Feature{ID: card, Title: card, State: domain.StateDone, CreatedAt: at, UpdatedAt: at}); err != nil {
			t.Fatal(err)
		}
	}
	for card, record := range records {
		event(card, "feature.completed", nil)
		event(card, "feature.usage", map[string]string{"record": record})
		event(card, "feature.note_feedback", map[string]string{"helped": answers[card][0], "noise": answers[card][1]})
	}
	// Three cards got N-0005 and answered without citing it.
	for _, card := range []string{"F-0004", "F-0005", "F-0006"} {
		event(card, "feature.usage", map[string]string{"record": `{"v":1,"shown":[{"id":"N-0005","contexts":["link"],"times":1}],"searches":{}}`})
		event(card, "feature.note_feedback", map[string]string{"helped": "N-0009", "noise": ""})
	}
	commitBackend(t, repoDir)
	return projDir, repoDir
}

type scoreStats struct {
	ScoreBands *struct {
		Cards int `json:"cards_measured"`
		Bands []struct {
			Band       string `json:"band"`
			Notes      int    `json:"notes"`
			Helped     int    `json:"helped"`
			Noise      int    `json:"noise"`
			HeldOpened int    `json:"held_opened"`
		} `json:"bands"`
	} `json:"score_bands"`
	NoisyRules []struct {
		ID     string   `json:"id"`
		When   []string `json:"when"`
		Noise  []string `json:"noise"`
		Change string   `json:"change"`
	} `json:"noisy_rules"`
}

// F-0819 crit. 10: the bands of rows 8 and 9, the row and not the rounded
// number saying which side of 3.5; a record with no row enters none.
func TestStatsKnowledgeScoreBands(t *testing.T) {
	projDir, _ := scoreFixture(t)
	var got scoreStats
	if err := json.Unmarshal([]byte(stdoutOf(t, "stats", "--knowledge", "--json", "--dir", projDir)), &got); err != nil {
		t.Fatal(err)
	}
	if got.ScoreBands == nil || got.ScoreBands.Cards != 2 {
		t.Fatalf("score bands = %+v", got.ScoreBands)
	}
	var bands [][5]any
	for _, b := range got.ScoreBands.Bands {
		bands = append(bands, [5]any{b.Band, b.Notes, b.Helped, b.Noise, b.HeldOpened})
	}
	want := [][5]any{
		{"up to 3.5", 2, 1, 0, 1}, // the held ones
		{"up to 4.0", 3, 0, 3, 0}, // N-0001 rounds to 3.50 and arrived: above 3.5
		{"up to 4.5", 1, 0, 1, 0},
		{"above 4.5", 1, 1, 0, 0},
	}
	if !reflect.DeepEqual(bands, want) {
		t.Errorf("bands = %v\nwant %v", bands, want)
	}
	text := mustCerne(t, "stats", "--knowledge", "--dir", projDir)
	for _, line := range []string{"table rows 8 and 9; measured on 2 of 3 cards",
		"up to 3.5: 2 notes, 1 helped, 0 noise; 1 held ones opened by their card",
		"up to 4.0: 3 notes, 0 helped, 3 noise\n", "above 4.5: 1 notes, 1 helped, 0 noise\n"} {
		if !strings.Contains(text, line) {
			t.Errorf("text lacks %q:\n%s", line, text)
		}
	}
}

// F-0819 crit. 10: with no record that has a row, the bands are not measured,
// never zero.
func TestStatsKnowledgeScoreBandsNotMeasured(t *testing.T) {
	projDir := knowledgeFixture(t)
	if raw := stdoutOf(t, "stats", "--knowledge", "--json", "--dir", projDir); !strings.Contains(raw, `"score_bands": null`) {
		t.Errorf("json:\n%s", raw)
	}
	if text := mustCerne(t, "stats", "--knowledge", "--dir", projDir); !strings.Contains(text, "By score: not measured") || strings.Contains(text, "up to 3.5") {
		t.Errorf("text:\n%s", text)
	}
}

// F-0819 crit. 12: the rules two cards called noise and none was helped by,
// with their conditions of today and the command that changes them.
func TestStatsKnowledgeNoisyRules(t *testing.T) {
	projDir, _ := scoreFixture(t)
	var got scoreStats
	if err := json.Unmarshal([]byte(stdoutOf(t, "stats", "--knowledge", "--json", "--dir", projDir)), &got); err != nil {
		t.Fatal(err)
	}
	if len(got.NoisyRules) != 1 || got.NoisyRules[0].ID != "N-0001" || !reflect.DeepEqual(got.NoisyRules[0].When, []string{"bash:git push"}) ||
		!reflect.DeepEqual(got.NoisyRules[0].Noise, []string{"F-0001", "F-0002"}) || got.NoisyRules[0].Change != "cerne note when N-0001 <trigger>..." {
		t.Errorf("noisy rules = %+v", got.NoisyRules)
	}
	text := mustCerne(t, "stats", "--knowledge", "--dir", projDir)
	want := "  N-0001  Noisy rule — noise on F-0001, F-0002; today: bash:git push\n    change: cerne note when N-0001 <trigger>...\n"
	if !strings.Contains(text, want) || strings.Contains(text, "N-0004  ") {
		t.Errorf("text lacks %q:\n%s", want, text)
	}
}

// F-0819 crit. 12: note show says the average, the ratings that formed it and
// the adjustments no card changes.
func TestNoteShowSaysTheScore(t *testing.T) {
	projDir, _ := scoreFixture(t)
	for id, want := range map[string]string{
		// one noise alone takes no note out
		"N-0002": "score: average 3.50 from 0 rating(s), the starting 3.5 weighing as 2; for every card: +0.5 a rule\n",
		"N-0003": "score: average 2.25 from 2 rating(s), the starting 3.5 weighing as 2; for every card: no adjustment\n",
		"N-0004": "score: average 2.80 from 3 rating(s), the starting 3.5 weighing as 2; for every card: +0.5 a rule\n",
		"N-0005": "score: average 3.50 from 0 rating(s), the starting 3.5 weighing as 2; for every card: +0.5 a rule, -0.5 nobody cites it\n",
	} {
		if out := mustCerne(t, "note", "show", id, "--dir", projDir); !strings.Contains(out, want) {
			t.Errorf("%s lacks %q:\n%s", id, want, out)
		}
	}
	var j struct {
		Score map[string]any `json:"score"`
	}
	if err := json.Unmarshal([]byte(stdoutOf(t, "note", "show", "N-0005", "--json", "--dir", projDir)), &j); err != nil {
		t.Fatal(err)
	}
	if want := map[string]any{"average": 3.5, "ratings": 0.0, "rule": true, "uncited": true}; !reflect.DeepEqual(j.Score, want) {
		t.Errorf("json score = %v, want %v", j.Score, want)
	}
}
