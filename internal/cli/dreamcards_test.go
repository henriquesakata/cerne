package cli

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/henriquesakata/cerne/internal/domain"
	"github.com/henriquesakata/cerne/internal/project"
	"github.com/henriquesakata/cerne/internal/store"
)

// dreamCardProject is a dream project whose backend holds one done card with a
// learning, completed 40 days ago.
func dreamCardProject(t *testing.T, keyOn bool) (projDir string) {
	t.Helper()
	projDir, repoDir := dreamPassProject(t, "delegation")
	at := time.Now().AddDate(0, 0, -40)
	if err := store.SaveFeature(repoDir, store.Feature{ID: "F-9001", Title: "An old delivery", State: domain.StateDone, CreatedAt: at, UpdatedAt: at}); err != nil {
		t.Fatal(err)
	}
	p := filepath.Join(repoDir, "content", "features", "F-9001")
	if err := os.MkdirAll(p, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(p, "result.md"), []byte("## Resultado\nok\n\n## Aprendizados e desvios\n- run go test, never make test\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	ev := domain.NewEvent("F-9001", "feature.completed", nil, "t")
	ev.At = at
	if err := store.AppendEvent(repoDir, ev); err != nil {
		t.Fatal(err)
	}
	if keyOn {
		if err := project.SetSetting(projDir, "dream.delivered_cards", project.ScopeProject, "true"); err != nil {
			t.Fatal(err)
		}
	}
	return projDir
}

// F-0698 crit. 2: with the key off --cards-since is refused, naming the key,
// before anything is read or written.
func TestDreamCardsSinceRefusedWithTheKeyOff(t *testing.T) {
	projDir := dreamCardProject(t, false)
	out, err := execCerne(t, "dream", "--cards-since", "2020-01-01", "--dir", projDir)
	if err == nil || !strings.Contains(err.Error(), "dream.delivered_cards") {
		t.Fatalf("err = %v\n%s; want a refusal naming dream.delivered_cards", err, out)
	}
	if _, statErr := os.Stat(filepath.Join(projDir, filepath.FromSlash(dreamPromptRel))); statErr == nil {
		t.Error("a prompt was written despite the refusal")
	}
}

// F-0698 crit. 2: with the key on, --cards-since reads cards older than --days,
// and the output counts them before the token estimate or the prompt line.
func TestDreamCardsSinceIsIndependentOfDays(t *testing.T) {
	projDir := dreamCardProject(t, true)
	out, err := execCerne(t, "dream", "--days", "7", "--dir", projDir)
	if err != nil || !strings.Contains(out, "Delivered cards: 0 read, 0 with text.") {
		t.Fatalf("without --cards-since the 40-day-old card is outside the 7 days: %v\n%s", err, out)
	}
	out, err = execCerne(t, "dream", "--days", "7", "--cards-since", "2020-01-01", "--dir", projDir)
	if err != nil || !strings.Contains(out, "Delivered cards: 1 read, 1 with text.") || strings.Index(out, "Delivered cards") > strings.Index(out, "session(s) read") {
		t.Fatalf("with --cards-since: %v\n%s", err, out)
	}
	prompt, _ := os.ReadFile(filepath.Join(projDir, filepath.FromSlash(dreamPromptRel)))
	if !strings.Contains(string(prompt), "card:F-9001") || !strings.Contains(string(prompt), "run go test, never make test") {
		t.Fatalf("the prompt lacks the card:\n%s", prompt)
	}
	if _, err := execCerne(t, "dream", "--cards-since", "last week", "--dir", projDir); err == nil {
		t.Error("an unreadable date was accepted")
	}
}
