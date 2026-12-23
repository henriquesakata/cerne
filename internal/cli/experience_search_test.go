package cli

import (
	"encoding/json"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/henriquesakata/cerne/internal/domain"
	"github.com/henriquesakata/cerne/internal/project"
	"github.com/henriquesakata/cerne/internal/store"
)

// deliveredWithCriticPass delivers a card through the lifecycle and records a
// critic pass whose disposition holds a term found nowhere else.
func deliveredWithCriticPass(t *testing.T, projDir, repoDir, term string) string {
	t.Helper()
	id := newFeature(t, projDir, "Parcelamento", 1)
	writeDoc(t, repoDir, id, "spec.md", realDoc(id, "Dividir compras em parcelas mensais."))
	commitBackend(t, repoDir)
	for _, step := range []string{"approve", "start"} {
		if step == "start" {
			writeDoc(t, repoDir, id, "plan.md", realDoc(id, "Passo 1: implementar parcelas."))
			commitBackend(t, repoDir)
		}
		if _, err := execCerne(t, "feature", step, id, "--dir", projDir); err != nil {
			t.Fatalf("%s: %v", step, err)
		}
	}
	writeDoc(t, repoDir, id, "result.md", realDoc(id, "Parcelas entregues conforme o plano."))
	commitBackend(t, repoDir)
	if _, err := execCerne(t, "feature", "complete", id, "--dir", projDir); err != nil {
		t.Fatalf("complete: %v", err)
	}
	ev := domain.Event{ID: "ev-critic-1", EntityID: id, Type: "gauntlet.critic_pass", At: time.Now().UTC(),
		Payload: map[string]string{"pass": "1", "majors": "1", "fixed": `["` + term + `"]`, "refuted": "[]", "limits": "[]"}}
	if err := store.AppendEvent(repoDir, ev); err != nil {
		t.Fatal(err)
	}
	commitBackend(t, repoDir)
	return id
}

// F-0697 crit. 2: a term found only in a critic disposition is answered with
// the card's experience document, by search and by ask.
func TestSearchAndAskFindExperience(t *testing.T) {
	projDir, _, repoDir := setupProject(t)
	id := deliveredWithCriticPass(t, projDir, repoDir, "atribuicaoerrada")

	os.Remove(project.IndexPathForRepo(repoDir)) // built whole, after the events: the refresh of an event is F-0697 crit. 3
	out, err := execCerne(t, "search", "atribuicaoerrada", "--details", "--dir", projDir)
	if err != nil || !strings.Contains(out, id+" [implemented] Parcelamento — experience") {
		t.Fatalf("search lacks the experience of %s (%v):\n%s", id, err, out)
	}
	if out, err = execCerne(t, "search", "atribuicaoerrada", "--per-doc", "--dir", projDir); err != nil || !strings.Contains(out, id+" [feature/experience]") {
		t.Fatalf("--per-doc lacks %s [feature/experience] (%v):\n%s", id, err, out)
	}
	out, err = execCerne(t, "ask", "atribuicaoerrada", "--json", "--dir", projDir)
	if err != nil {
		t.Fatalf("ask: %v\n%s", err, out)
	}
	var data struct {
		Sources []struct {
			Source string `json:"source"`
			Doc    string `json:"doc"`
		} `json:"sources"`
	}
	if err := json.Unmarshal([]byte(out), &data); err != nil {
		t.Fatal(err)
	}
	for _, s := range data.Sources {
		if s.Source == id && s.Doc == "experience" {
			return
		}
	}
	t.Fatalf("ask does not cite %s/experience: %+v", id, data.Sources)
}
