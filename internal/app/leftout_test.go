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

func seedSpec(t *testing.T, dir, id string, st domain.FeatureState, spec string) {
	t.Helper()
	f := store.Feature{ID: id, Title: "Feature " + id, State: st, CreatedAt: time.Now(), UpdatedAt: time.Now()}
	if err := store.SaveFeature(dir, f); err != nil {
		t.Fatal(err)
	}
	p := FeatureDocPath(dir, id, "spec.md")
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(spec), 0o644); err != nil {
		t.Fatal(err)
	}
}

func leftIDs(items []LeftOutItem) string {
	var out []string
	for _, it := range items {
		out = append(out, it.FeatureID)
	}
	return strings.Join(out, ",")
}

// F-0671 crit. 2: a first-level list line of the section is an item, in both
// languages; continuation lines belong to it; a paragraph is one item.
func TestLeftOutItems(t *testing.T) {
	dir := t.TempDir()
	seedSpec(t, dir, "F-0001", domain.StateDone, "# T\n\n## Problema\n\nx\n\n## Fora de escopo\n\n<!-- nada -->\n- Pesquisa do autor porque guarda o ator\n  continua aqui\n  - subitem ignorado\n* Exportar para PDF\n")
	seedSpec(t, dir, "F-0002", domain.StateImplemented, "## Out of scope\n\nKubernetes operator deployment, never needed.\n")
	got, err := LeftOutNear(dir, "pesquisa autor ator kubernetes pdf", nil)
	if err != nil {
		t.Fatal(err)
	}
	var texts []string
	for _, it := range got {
		texts = append(texts, it.FeatureID+"|"+it.Text)
	}
	joined := strings.Join(texts, "\n")
	for _, want := range []string{
		"F-0001|Pesquisa do autor porque guarda o ator continua aqui",
		"F-0001|Exportar para PDF",
		"F-0002|Kubernetes operator deployment, never needed.",
	} {
		if !strings.Contains(joined, want) {
			t.Fatalf("missing %q in:\n%s", want, joined)
		}
	}
	if strings.Contains(joined, "subitem") || strings.Contains(joined, "nada") {
		t.Fatalf("nested item or comment leaked:\n%s", joined)
	}
	if got[0].FeatureTitle != "Feature "+got[0].FeatureID {
		t.Fatalf("title: %+v", got[0])
	}
}

// F-0671 crit. 3, 4: ranked by TF-IDF cosine, score above zero only, at most
// 3, best first, ties by id; nothing close is an empty list.
func TestLeftOutRankAndCap(t *testing.T) {
	dir := t.TempDir()
	for i := 1; i <= 5; i++ {
		seedSpec(t, dir, fmt.Sprintf("F-%04d", i), domain.StateDone, "## Fora de escopo\n\n- cache persistente\n")
	}
	seedSpec(t, dir, "F-0006", domain.StateDone, "## Fora de escopo\n\n- kubernetes\n")
	seedSpec(t, dir, "F-0007", domain.StateDone, "## Fora de escopo\n\n- cache persistente de indices em disco\n")
	got, err := LeftOutNear(dir, "cache persistente indices disco", nil)
	if err != nil || len(got) != 3 || leftIDs(got) != "F-0007,F-0001,F-0002" || got[0].Score <= got[1].Score || got[2].Score <= 0 {
		t.Fatalf("rank: %+v err=%v", got, err)
	}
	none, err := LeftOutNear(dir, "balão dirigível", nil)
	if err != nil || len(none) != 0 {
		t.Fatalf("no match must be empty: %+v err=%v", none, err)
	}
}

// F-0671 crit. 7: only approved, in_development, implemented and done features
// count, and the card being born never shows itself.
func TestLeftOutStatesAndExcept(t *testing.T) {
	dir := t.TempDir()
	for i, st := range []domain.FeatureState{domain.StateApproved, domain.StateInDevelopment, domain.StateImplemented, domain.StateDone, domain.StateRejected, domain.StateSuperseded, domain.StateCandidate} {
		seedSpec(t, dir, fmt.Sprintf("F-%04d", i+1), st, "## Fora de escopo\n\n- cache persistente\n")
	}
	seedSpec(t, dir, "F-0008", domain.StateDone, "## Fora de escopo\n\n- kubernetes\n")
	got, err := LeftOutNear(dir, "cache persistente", []string{"F-0001", "f-0002"})
	if err != nil || leftIDs(got) != "F-0003,F-0004" {
		t.Fatalf("got %s err=%v", leftIDs(got), err)
	}
}

// F-0671 crit. 4: an unreadable spec skips its feature; the rest still rank.
func TestLeftOutSkipsMissingSpec(t *testing.T) {
	dir := t.TempDir()
	seedSpec(t, dir, "F-0001", domain.StateDone, "## Fora de escopo\n\n- cache persistente\n")
	seedSpec(t, dir, "F-0002", domain.StateDone, "")
	if err := os.Remove(FeatureDocPath(dir, "F-0002", "spec.md")); err != nil {
		t.Fatal(err)
	}
	seedSpec(t, dir, "F-0003", domain.StateDone, "## Fora de escopo\n\n- kubernetes\n")
	got, err := LeftOutNear(dir, "cache", nil)
	if err != nil || leftIDs(got) != "F-0001" {
		t.Fatalf("got %s err=%v", leftIDs(got), err)
	}
}

// F-0671 crit. 4: a spec that exists but cannot be read is an error for the
// caller (the birth warns and still creates the card), not a quiet skip.
func TestLeftOutUnreadableSpecErrors(t *testing.T) {
	dir := t.TempDir()
	seedSpec(t, dir, "F-0001", domain.StateDone, "## Fora de escopo\n\n- cache persistente\n")
	p := FeatureDocPath(dir, "F-0001", "spec.md")
	if err := os.Chmod(p, 0); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.Chmod(p, 0o644) })
	if f, err := os.Open(p); err == nil {
		f.Close()
		t.Skip("file stays readable (root)")
	}
	if _, err := LeftOutNear(dir, "cache", nil); err == nil {
		t.Fatal("an unreadable spec was swallowed")
	}
}

// F-0671 crit. 2: a fenced code block never starts an item, and a tab-indented
// line continues the current item.
func TestLeftOutItemsFencesAndTabs(t *testing.T) {
	spec := "## Fora de escopo\n\n- primeiro item\n\tcontinua com tab\n```\n- dentro da cerca\n```\n~~~\n- outra cerca\n~~~\n- segundo item\n"
	got := leftOutItems([]byte(spec))
	if len(got) != 2 || got[0] != "primeiro item continua com tab" || got[1] != "segundo item" {
		t.Fatalf("got %q", got)
	}
}

// F-0660 crit. 2: SpecOutOfScope hands a resume at most three items, each cut.
func TestSpecOutOfScopeCapsItems(t *testing.T) {
	dir := t.TempDir()
	seedSpec(t, dir, "F-0001", domain.StateInDevelopment, "## Out of scope\n\n- a\n- b\n- c\n- d "+strings.Repeat("x", 200)+"\n")
	got := SpecOutOfScope(dir, "F-0001")
	if len(got) != 3 || got[0] != "a" {
		t.Fatalf("got %q", got)
	}
	seedSpec(t, dir, "F-0002", domain.StateInDevelopment, "## Out of scope\n\n- "+strings.Repeat("y", 300)+"\n")
	if got := SpecOutOfScope(dir, "F-0002"); len([]rune(got[0])) != 120 {
		t.Fatalf("not cut: %d", len([]rune(got[0])))
	}
	if SpecOutOfScope(dir, "F-0009") != nil {
		t.Fatal("missing spec must give nil")
	}
}
