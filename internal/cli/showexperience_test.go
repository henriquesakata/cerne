package cli

import (
	"errors"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/henriquesakata/cerne/internal/app"
	"github.com/henriquesakata/cerne/internal/domain"
	"github.com/henriquesakata/cerne/internal/store"
)

// F-0720 crit. 11: show --doc experience prints the whole experience of a
// delivered card, the text the index holds; without one it says so.
func TestShowDocExperience(t *testing.T) {
	projDir, _, repoDir := setupProject(t)
	id := deliveredWithCriticPass(t, projDir, repoDir, "atribuicaoerrada")
	result := filepath.Join(repoDir, "content", "features", id, "result.md")
	body, err := os.ReadFile(result)
	if err != nil {
		t.Fatal(err)
	}
	writeDoc(t, repoDir, id, "result.md", string(body)+"\n## Aprendizados e desvios\n\n- licaounica\n")
	commitBackend(t, repoDir)

	d, err := app.ExperienceOf(repoDir, id)
	if err != nil {
		t.Fatal(err)
	}
	out, err := execCerne(t, "show", id, "--doc", "experience", "--dir", projDir)
	if err != nil || out != d.Text || !strings.Contains(out, "atribuicaoerrada") || !strings.Contains(out, "licaounica") {
		t.Fatalf("show --doc experience = %q, %v; want %q", out, err, d.Text)
	}
	if out, err := execCerne(t, "show", id, "--doc", "nope", "--dir", projDir); !errors.Is(err, ErrNoSuchDoc) || !strings.Contains(err.Error(), "valid: spec, plan, result, experience") {
		t.Errorf("bad doc name: %v\n%s", err, out)
	}

	refused := func(card string) {
		t.Helper()
		_, err := execCerne(t, "show", card, "--doc", "experience", "--dir", projDir)
		if !errors.Is(err, ErrNoSuchDoc) || !strings.Contains(err.Error(), card+" has no measured experience") {
			t.Errorf("show %s --doc experience: %v", card, err)
		}
	}
	setState := func(st domain.FeatureState) {
		f, err := store.LoadFeature(repoDir, id)
		if err != nil {
			t.Fatal(err)
		}
		f.State = st
		if err := store.SaveFeature(repoDir, f); err != nil {
			t.Fatal(err)
		}
	}
	setState(domain.StateInDevelopment)
	refused(id)
	setState(domain.StateImplemented)
	created := func(args ...string) {
		t.Helper()
		out, err := execCerne(t, append(args, "--context", "ctx", "--dir", projDir)...)
		if err != nil {
			t.Fatalf("%v: %v\n%s", args, err, out)
		}
		card := regexp.MustCompile(`\b[EF]-\d{4}\b`).FindString(out)
		refused(card)
	}
	created("epic", "new", "Epico")
	created("feature", "new", "Sem medida nenhuma", "--component", "test")
}
