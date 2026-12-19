package cli

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/henriquesakata/cerne/internal/app"
	"github.com/henriquesakata/cerne/internal/domain"
	"github.com/henriquesakata/cerne/internal/gitback"
	"github.com/henriquesakata/cerne/internal/store"
)

const (
	leftOutHeader = "Left out on purpose by earlier features (closest by words; read before scoping):"
	leftOutStep   = "  - if this card reopens one of the exclusions above, cite that feature in the spec's Problem ([[F-NNNN]]) and say what changed since"
	leftOutPT     = "# T\n\n## Problema\n\nx\n\n## Fora de escopo\n\n- Pesquisa do autor das sessões porque a pesquisa já guarda o ator\n- Exportar o quadro em PDF\n"
	leftOutEN     = "# T\n\n## Problem\n\nx\n\n## Out of scope\n\n- Researcher authorship, because the research already keeps the actor\n"
	leftOutCtx    = "Gravar o autor da pesquisa e das sessões na pesquisa."
)

// seedLeftOut writes a feature in the backend clone with the given spec and pushes it.
func seedLeftOut(t *testing.T, repoDir, id, title string, st domain.FeatureState, spec string) {
	t.Helper()
	f := store.Feature{ID: id, Title: title, State: st, CreatedAt: time.Now(), UpdatedAt: time.Now()}
	if err := store.SaveFeature(repoDir, f); err != nil {
		t.Fatal(err)
	}
	p := app.FeatureDocPath(repoDir, id, "spec.md")
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(spec), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := gitback.CommitAndPush(repoDir, "seed "+id); err != nil {
		t.Fatal(err)
	}
}

func leftOutProject(t *testing.T) (projDir, repoDir string) {
	t.Helper()
	projDir, _, repoDir = setupProject(t)
	seedLeftOut(t, repoDir, "F-0900", "Pesquisa com modelo e esforço", domain.StateDone, leftOutPT)
	seedLeftOut(t, repoDir, "F-0901", "Outro assunto", domain.StateDone, "## Fora de escopo\n\n- Tradução para espanhol\n- Atalhos de teclado\n")
	return projDir, repoDir
}

// F-0671 crit. 1, 8: the block follows the creation line with the feature's id and
// title, the item as written, the show command; the Next step carries the
// instruction (crit. 5) before the approve --check line.
func TestNewPrintsLeftOutBlock(t *testing.T) {
	projDir, _ := leftOutProject(t)
	out, err := execCerne(t, "feature", "new", "Gravar o autor da pesquisa", "--context", leftOutCtx, "--dir", projDir)
	if err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	h := nth(t, out, leftOutHeader)
	if h < nth(t, out, " created (") {
		t.Fatalf("block before the creation line:\n%s", out)
	}
	nth(t, out, "  F-0900  Pesquisa com modelo e esforço: Pesquisa do autor das sessões porque a pesquisa já guarda o ator  → cerne show F-0900 --doc spec")
	if strings.Contains(out, "Exportar o quadro") || strings.Contains(out, "F-0901") {
		t.Fatalf("unrelated item listed:\n%s", out)
	}
	if nth(t, out, leftOutStep) > nth(t, out, "run 'cerne feature approve F-0902 --check'") {
		t.Fatalf("instruction after the approve --check line:\n%s", out)
	}
}

// F-0671 crit. 1, 8: the item is cut at 160 characters, the English heading is read.
func TestLeftOutCutAndEnglishSpec(t *testing.T) {
	projDir, repoDir := leftOutProject(t)
	seedLeftOut(t, repoDir, "F-0902", "Authorship", domain.StateImplemented, leftOutEN)
	long := "- Pesquisa do autor " + strings.Repeat("palavra ", 30) + "\n"
	seedLeftOut(t, repoDir, "F-0903", "Longo", domain.StateDone, "## Fora de escopo\n\n"+long)
	out, err := execCerne(t, "feature", "new", "Gravar o autor da pesquisa", "--context", "Researcher authorship e autor da pesquisa palavra", "--dir", projDir)
	if err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	nth(t, out, "  F-0902  Authorship: Researcher authorship, because the research already keeps the actor")
	for _, line := range strings.Split(out, "\n") {
		if strings.Contains(line, "F-0903  Longo: ") {
			item := strings.TrimSuffix(strings.SplitN(strings.SplitN(line, "Longo: ", 2)[1], "  → ", 2)[0], "")
			if r := []rune(item); len(r) != 161 || r[160] != '…' {
				t.Fatalf("item not cut at 160 (%d runes): %q", len(r), item)
			}
			return
		}
	}
	t.Fatalf("no line for F-0903:\n%s", out)
}

// F-0671 crit. 1: bug new and idea promote print it too.
func TestLeftOutOnBugAndIdeaPromote(t *testing.T) {
	projDir, _ := leftOutProject(t)
	t.Setenv("CERNE_ACTOR", "agent")
	out, err := execCerne(t, "bug", "new", "Autor da pesquisa", "--context", leftOutCtx, "--origin", "agent", "--level", "leve", "--dir", projDir)
	if err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	nth(t, out, leftOutHeader)
	if out, err = execCerne(t, "idea", "new", "Registrar quem escreveu a pesquisa e as sessões", "--dir", projDir); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	out, err = execCerne(t, "idea", "promote", "I-0001", "--allow-incomplete", "--dir", projDir)
	if err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	nth(t, out, leftOutHeader)
}

// F-0671 crit. 4: with no item close, no header and no instruction.
func TestLeftOutSilentWithoutMatch(t *testing.T) {
	projDir, _ := leftOutProject(t)
	out, err := execCerne(t, "feature", "new", "Balão dirigível", "--context", "Voar de balão dirigível.", "--dir", projDir)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(out, "Left out on purpose") || strings.Contains(out, "reopens one of the exclusions") {
		t.Fatalf("block without a match:\n%s", out)
	}
}

// F-0671 crit. 4: a failing read warns in one line, prints no block and returns false
// (the callers go on, so the card is created anyway).
func TestLeftOutReadFailureWarns(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "entities"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	var b strings.Builder
	if printExclusions(&b, projCtx{repoDir: dir}, store.Feature{ID: "F-0001"}, "cache") {
		t.Fatal("reported a block")
	}
	if out := b.String(); !strings.HasPrefix(out, "Left out on purpose by earlier features: unavailable (") || strings.Count(out, "\n") != 1 {
		t.Fatalf("want one warning line:\n%s", out)
	}
}

// F-0671 crit. 6: the Backlog chat never carries the block in.
func TestLeftOutOmittedInChat(t *testing.T) {
	projDir, _ := leftOutProject(t)
	t.Setenv("CERNE_ORIGIN", "chat")
	out, err := execCerne(t, "feature", "new", "Gravar o autor da pesquisa", "--context", leftOutCtx, "--dir", projDir)
	if err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	if strings.Contains(out, "Left out on purpose") {
		t.Fatalf("block in the chat:\n%s", out)
	}
}

// F-0671 crit. 7: the card being born never shows itself, and a rejected feature's exclusion is not listed.
func TestLeftOutNeverSelfOrRejected(t *testing.T) {
	projDir, repoDir := leftOutProject(t)
	seedLeftOut(t, repoDir, "F-0904", "Rejeitada", domain.StateRejected, leftOutPT)
	out, err := execCerne(t, "feature", "new", "Gravar o autor da pesquisa", "--context", leftOutCtx, "--dir", projDir)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(out, "  F-0904  ") {
		t.Fatalf("rejected or self listed:\n%s", out)
	}
}

// F-0671 crit. 5: a task is born approved, prints no Next step, so the block stands alone.
func TestLeftOutOnTaskHasNoInstruction(t *testing.T) {
	projDir, repoDir := leftOutProject(t)
	f, _ := store.LoadFeature(repoDir, "F-0901")
	seedApprovedState(t, repoDir, f)
	out, err := execCerne(t, "task", "new", "Gravar o autor", "--parent", "F-0901", "--context", leftOutCtx, "--dir", projDir)
	if err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	nth(t, out, leftOutHeader)
	if strings.Contains(out, leftOutStep) {
		t.Fatalf("instruction on a task:\n%s", out)
	}
}

// F-0671 crit. 1: epic new and pending promote print the block too.
func TestLeftOutOnEpicAndPendingPromote(t *testing.T) {
	projDir, _ := leftOutProject(t)
	out, err := execCerne(t, "epic", "new", "Gravar o autor da pesquisa", "--context", leftOutCtx, "--dir", projDir)
	if err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	nth(t, out, leftOutHeader)
	nth(t, out, "  F-0900  ")
	pendingNew(t, projDir, "Registrar quem escreveu a pesquisa e as sessões", "--from", "F-0900")
	out, err = execCerne(t, "pending", "promote", "P-0001", "--as", "feature", "--dir", projDir)
	if err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	nth(t, out, leftOutHeader)
}

// F-0671 crit. 7: a born-approved card whose own spec excludes its own subject
// never lists itself.
func TestLeftOutNeverListsTheBornCard(t *testing.T) {
	projDir, repoDir := leftOutProject(t)
	f, _ := store.LoadFeature(repoDir, "F-0901")
	seedApprovedState(t, repoDir, f)
	var b strings.Builder
	card := store.Feature{ID: "F-0900", Title: "x"} // F-0900 is a done feature that scores
	printExclusions(&b, projCtx{repoDir: repoDir}, card, leftOutCtx)
	if strings.Contains(b.String(), "F-0900") {
		t.Fatalf("the card listed itself:\n%s", b.String())
	}
	out, err := execCerne(t, "task", "new", "Gravar o autor", "--parent", "F-0901", "--context", leftOutCtx, "--dir", projDir)
	if err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	id := strings.Fields(out)[0]
	if strings.Contains(out, "  "+id+"  ") {
		t.Fatalf("the born task listed itself:\n%s", out)
	}
}
