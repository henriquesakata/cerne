package lint

import (
	"strings"
	"testing"
	"time"

	"github.com/henriquesakata/cerne/internal/domain"
	"github.com/henriquesakata/cerne/internal/store"
)

// F-0548 crit. 10, 14: [[Q-NNNN]] resolves when the research exists and is
// broken when it does not; and a research, however old, citing a URL and
// informing a closed feature, never becomes the subject of a finding.
func TestResearchLinksResolveAndFeedNoRule(t *testing.T) {
	dir := t.TempDir()
	long := time.Now().UTC().AddDate(-2, 0, 0)
	if err := store.SaveFeature(dir, store.Feature{ID: "F-0001", Title: "Entregue", State: domain.StateDone, Facets: []string{"code"}, CreatedAt: long, UpdatedAt: long}); err != nil {
		t.Fatal(err)
	}
	if err := store.SaveResearch(dir, store.Research{
		ID: "Q-0001", Title: "Pergunta antiga", Informs: []string{"F-0001"}, CreatedAt: long,
		Follows: []store.ResearchLink{{ID: "Q-0000", Relation: "confirms"}},
	}); err != nil {
		t.Fatal(err)
	}
	writeDoc(t, dir, "content/research/Q-0001.md",
		"---\ncerne_id: Q-0001\n---\n\n## Método\n\nLi https://example.com/artigo e [[Q-0777]].\n\n## Achados\n\nx\n\n## Lacunas\n\nnenhuma\n")
	// Finding 9: a reference informing a research is not a finding.
	if err := store.SaveReference(dir, store.Reference{ID: "R-0001", Title: "Fonte", State: domain.ReferenceCurrent, Informs: []string{"Q-0001"}, Facets: []string{"code"}, CreatedAt: long, UpdatedAt: long}); err != nil {
		t.Fatal(err)
	}
	if err := store.SaveNote(dir, store.Note{ID: "N-0001", Title: "Cita a pesquisa", State: domain.NoteActive, Durable: true, Facets: []string{"code"}, CreatedAt: long, UpdatedAt: long}); err != nil {
		t.Fatal(err)
	}
	writeDoc(t, dir, "content/notes/N-0001.md", "---\ncerne_id: N-0001\n---\n\n# Nota\n\nVeja [[Q-0001]] e também [[Q-9999]].\n")

	got, err := RunConfig(dir, 14, 8, 0)
	if err != nil {
		t.Fatalf("RunConfig: %v", err)
	}
	broken9999, broken0777 := false, false
	for _, fnd := range got {
		if fnd.Rule == RuleBrokenLink && strings.Contains(fnd.Detail, "[[Q-0001]]") {
			t.Errorf("[[Q-0001]] must resolve: %+v", fnd)
		}
		if fnd.Rule == RuleBrokenLink && strings.Contains(fnd.Detail, "Q-9999") {
			broken9999 = true
		}
		if fnd.Rule == RuleBrokenLink && strings.Contains(fnd.Detail, "Q-0777") && fnd.Entity == "Q-0001" {
			broken0777 = true
			continue
		}
		if strings.HasPrefix(fnd.Entity, "Q-") || strings.Contains(fnd.File, "research/") {
			t.Errorf("a research is the subject of a finding other than broken-link: %+v", fnd)
		}
	}
	// Finding 5: a link inside a research body goes through broken-link too.
	if !broken0777 {
		t.Errorf("[[Q-0777]] inside the research body must be a broken-link: %+v", got)
	}
	if !broken9999 {
		t.Errorf("[[Q-9999]] (no such research) must be a broken-link: %+v", got)
	}
}
