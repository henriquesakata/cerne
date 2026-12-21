package app

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/henriquesakata/cerne/internal/domain"
	"github.com/henriquesakata/cerne/internal/store"
)

func seedDreamCard(t *testing.T, repoDir, id string, st domain.FeatureState, parent, result string, comps []string, evType string, age time.Duration) {
	t.Helper()
	if err := store.SaveFeature(repoDir, store.Feature{ID: id, Title: "Title " + id, State: st, Parent: parent, Components: comps, CreatedAt: t0, UpdatedAt: t0}); err != nil {
		t.Fatal(err)
	}
	if result != "" {
		p := FeatureDocPath(repoDir, id, "result.md")
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(result), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if evType != "" {
		dreamFeatureEvent(t, repoDir, id, evType, age)
	}
}

func cardResult(items ...string) string {
	return "## Resultado\nok\n\n## Aprendizados e desvios\n" + strings.Join(items, "\n") + "\n\n## Gauntlet\nBarra: x\nRodada 1 — derrota: \"o juiz achou a regra torta\"\n"
}

// F-0698 crit. 1, 6: delivered cards of the window become card:<id> sources
// (items, the card's experience); epics, rejected, superseded and the ones
// outside the window stay out; a card with nothing to say counts as read.
func TestAddDreamCards_WindowAndWho(t *testing.T) {
	repoDir, _, _ := newFeatureBackend(t)
	day := 24 * time.Hour
	seedDreamCard(t, repoDir, "F-0001", domain.StateDone, "", cardResult("- wrap errors with %w"), []string{"app", "cli"}, "feature.completed", 2*day)
	seedDreamCard(t, repoDir, "F-0002", domain.StateImplemented, "", "## Resultado\nok\n", nil, "feature.accepted", 2*day)
	seedDreamCard(t, repoDir, "E-0003", domain.StateDone, "", cardResult("- epic lesson"), nil, "feature.completed", 2*day)
	seedDreamCard(t, repoDir, "F-0004", domain.StateDone, "E-0003", cardResult("- child lesson"), nil, "feature.completed", 2*day)
	seedDreamCard(t, repoDir, "F-0005", domain.StateRejected, "", cardResult("- rejected lesson"), nil, "feature.completed", 2*day)
	seedDreamCard(t, repoDir, "F-0006", domain.StateSuperseded, "", cardResult("- superseded lesson"), nil, "feature.completed", 2*day)
	seedDreamCard(t, repoDir, "F-0007", domain.StateDone, "", cardResult("- old lesson"), nil, "feature.completed", 30*day)
	seedDreamCard(t, repoDir, "F-0008", domain.StateDone, "", cardResult("- started only"), nil, "feature.started", 2*day)

	pass := dreamPRPass()
	AddDreamCards(&pass, repoDir, pass.Since)
	var ids []string
	for _, s := range pass.Sessions {
		ids = append(ids, s.ID)
	}
	if want := []string{"card:F-0001", "card:F-0004"}; !equalStrings(ids, want) {
		t.Fatalf("sources %v, want %v", ids, want)
	}
	if pass.Cards != 3 || pass.CardsWithText != 2 {
		t.Fatalf("cards read %d with text %d; want 3 (F-0001, F-0002, F-0004) and 2", pass.Cards, pass.CardsWithText)
	}
	s := pass.Sessions[0]
	for _, w := range []string{"F-0001", "Title F-0001", "app, cli", "wrap errors with %w", "o juiz achou a regra torta"} {
		if !strings.Contains(s.Text, w) {
			t.Errorf("card text lacks %q:\n%s", w, s.Text)
		}
	}
}

// F-0698 crit. 3: a line is cut at 500 characters, a card at 30 lines, and a
// secret never reaches the text.
func TestAddDreamCards_CutsAndRedacts(t *testing.T) {
	repoDir, _, _ := newFeatureBackend(t)
	var items []string
	for i := 0; i < 40; i++ {
		items = append(items, fmt.Sprintf("- item %d", i))
	}
	items[0] = "- " + strings.Repeat("y", 800)
	items[1] = "- token " + fakeToken
	seedDreamCard(t, repoDir, "F-0001", domain.StateDone, "", cardResult(items...), nil, "feature.completed", 24*time.Hour)
	pass := dreamPRPass()
	AddDreamCards(&pass, repoDir, pass.Since)
	if len(pass.Sessions) != 1 {
		t.Fatalf("sources = %d, want 1", len(pass.Sessions))
	}
	text := pass.Sessions[0].Text
	if strings.Contains(text, fakeToken) || !strings.Contains(text, "[redacted]") {
		t.Errorf("secret not redacted:\n%s", text)
	}
	for _, l := range strings.Split(text, "\n") {
		if n := len([]rune(l)); n > dreamPRMaxLine+3 { // "- " and the cut mark
			t.Errorf("a line of %d characters, want it cut at %d", n, dreamPRMaxLine)
		}
	}
	if !strings.Contains(text, "…") {
		t.Errorf("long line not marked as cut")
	}
	if n := strings.Count(strings.TrimRight(text, "\n"), "\n") + 1; n > dreamPRMaxLines+2 { // the head and the "left out" note
		t.Errorf("%d lines, want at most %d besides the head and the note", n, dreamPRMaxLines)
	}
	if strings.Contains(text, "item 39") || !strings.Contains(text, "left out") {
		t.Errorf("lines past the cap must be left out and said so:\n%s", text)
	}
}

// F-0698 crit. 6: a card is never written to dream/digests/.
func TestShareDreamDigestsSkipsCards(t *testing.T) {
	repoDir, projDir, _ := newFeatureBackend(t)
	pass := DreamPass{Sessions: []DreamSession{{ID: "card:F-0001", Text: "x"}}}
	n, skipped, err := ShareDreamDigests(repoDir, projDir, t.TempDir(), pass)
	if err != nil || n != 0 || len(skipped) != 0 {
		t.Fatalf("shared %d, skipped %v, err %v; want nothing", n, skipped, err)
	}
}
