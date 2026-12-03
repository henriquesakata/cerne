package app

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/henriquesakata/cerne/internal/store"
)

const researchBodyPT = "## Método\n\nBusquei \"spec-driven development\" em cinco fontes.\n\n## Achados\n\nA deriva da spec é a dor principal.\n\n## Lacunas\n\nNenhuma.\n"
const researchBodyEN = "## Method\n\nSearched five sources.\n\n## Findings\n\nSpec drift hurts most.\n\n## Gaps\n\nNone.\n"

func researchIn(title, body string) ResearchInput {
	return ResearchInput{Title: title, Body: body}
}

// F-0548 crit. 1: one commit holds the entity, the document and the event.
func TestCreateResearchWritesEntityDocAndEvent(t *testing.T) {
	repoDir, projDir, origin := newFeatureBackend(t)
	before := originCommits(t, origin)
	r, _, err := CreateResearch(repoDir, projDir, researchIn("  O que dói no SDD?  ", researchBodyPT))
	if err != nil {
		t.Fatal(err)
	}
	if r.ID != "Q-0001" || r.Title != "O que dói no SDD?" || r.CreatedAt.IsZero() || r.CreatedBy == "" {
		t.Fatalf("research = %+v", r)
	}
	got, err := store.LoadResearch(repoDir, r.ID)
	if err != nil || got.Title != r.Title {
		t.Fatalf("LoadResearch = %+v, %v", got, err)
	}
	doc, err := os.ReadFile(filepath.Join(repoDir, "content", "research", "Q-0001.md"))
	if err != nil || !strings.Contains(string(doc), "cerne_id: Q-0001") || !strings.Contains(string(doc), "## Lacunas") {
		t.Fatalf("doc = %q, %v", doc, err)
	}
	if p := createdPayload(t, repoDir, r.ID, "research.created"); p["title"] != r.Title {
		t.Fatalf("research.created payload = %v", p)
	}
	if n := originCommits(t, origin) - before; n != 1 {
		t.Fatalf("commits pushed = %d, want 1", n)
	}
}

// F-0548 crit. 2: an empty, template-only or incomplete body is refused with
// nothing written and no id spent; the error shows the three sections.
func TestCreateResearchRefusesBadBody(t *testing.T) {
	for name, tc := range map[string]struct {
		lang, body string
		want       []string
	}{
		"empty-pt":      {"", "", []string{"## Método", "## Achados", "## Lacunas"}},
		"template-pt":   {"", "## Método\n\n## Achados\n\n## Lacunas\n", []string{"## Método"}},
		"missing-pt":    {"", "## Método\n\nx\n\n## Achados\n\ny\n", []string{"## Lacunas"}},
		"empty-en":      {"en", "  \n", []string{"## Method", "## Findings", "## Gaps"}},
		"missing-en":    {"en", "## Method\n\nx\n\n## Gaps\n\ny\n", []string{"## Findings"}},
		"template-en":   {"en", "<!-- fill -->\n## Method\n## Findings\n## Gaps\n", []string{"## Gaps"}},
		"wrong-lang-ok": {"en", researchBodyPT, nil}, // any language's heading counts
	} {
		t.Run(name, func(t *testing.T) {
			repoDir, projDir, origin := newFeatureBackend(t)
			if tc.lang != "" {
				if err := store.SaveProject(repoDir, store.Project{Name: "Demo", DocsLanguage: tc.lang}); err != nil {
					t.Fatal(err)
				}
			}
			before := originCommits(t, origin)
			_, _, err := CreateResearch(repoDir, projDir, researchIn("Why?", tc.body))
			if tc.want == nil {
				if err != nil {
					t.Fatalf("err = %v, want nil", err)
				}
				return
			}
			if !errors.Is(err, ErrResearchBody) {
				t.Fatalf("err = %v, want ErrResearchBody", err)
			}
			for _, w := range tc.want {
				if !strings.Contains(err.Error(), w) {
					t.Errorf("error lacks %q: %v", w, err)
				}
			}
			if originCommits(t, origin) != before {
				t.Error("a refused research committed")
			}
			if id, _ := store.NextID(repoDir, "Q"); id != "Q-0001" {
				t.Errorf("NextID = %s, a refusal spent an id", id)
			}
		})
	}
}

func TestCreateResearchRefusesEmptyTitle(t *testing.T) {
	repoDir, projDir, _ := newFeatureBackend(t)
	if _, _, err := CreateResearch(repoDir, projDir, researchIn("  ", researchBodyPT)); err == nil {
		t.Fatal("empty question accepted")
	}
}
