package cli

import (
	"errors"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/henriquesakata/cerne/internal/gitback"
	"github.com/henriquesakata/cerne/internal/llm"
	"github.com/henriquesakata/cerne/internal/store"
)

const (
	relIdea    = "Cache persistente de índices em disco, refeito a cada execução do cerne e que ninguém mediu até hoje"
	relPending = "Invalidar o cache persistente de índices quando o backend muda"
	relCtx     = "Hoje o cache persistente de índices em disco é refeito a cada execução."
)

// fillIdeas adds ideas about other subjects: a word in every title weighs
// nothing (idf zero), so a fixture needs a backend with other topics in it.
func fillIdeas(t *testing.T, projDir string) {
	t.Helper()
	for _, title := range []string{"Tradução da interface para espanhol", "Exportar o quadro em PDF", "Atalhos de teclado no editor", "Modo escuro para a tela"} {
		if out, err := execCerne(t, "idea", "new", title, "--dir", projDir); err != nil {
			t.Fatalf("idea new: %v\n%s", err, out)
		}
	}
}

// relatedProject is a project with the origin F-0001, the active idea I-0001
// and the open pending P-0001, both about the same subject.
func relatedProject(t *testing.T) (projDir, repoDir string) {
	t.Helper()
	projDir, _, repoDir = setupProject(t)
	newOriginFeature(t, projDir, "Feature de origem")
	if out, err := execCerne(t, "idea", "new", relIdea, "--dir", projDir); err != nil {
		t.Fatalf("idea new: %v\n%s", err, out)
	}
	pendingNew(t, projDir, relPending, "--from", "F-0001")
	fillIdeas(t, projDir)
	return projDir, repoDir
}

// nth returns the index of sub in out, failing the test when absent.
func nth(t *testing.T, out, sub string) int {
	t.Helper()
	i := strings.Index(out, sub)
	if i < 0 {
		t.Fatalf("output has no %q:\n%s", sub, out)
	}
	return i
}

// F-0647 crit. 1: feature, epic, task and bug creation print the block between
// the creation line and Approve readiness / Next step.
func TestNewPrintsRelatedBlock(t *testing.T) {
	for _, kind := range []string{"feature", "epic", "task", "bug"} {
		t.Run(kind, func(t *testing.T) {
			projDir, repoDir := relatedProject(t)
			args := []string{kind, "new", "Persistir o cache de índices", "--context", relCtx, "--dir", projDir}
			switch kind {
			case "task":
				f, _ := store.LoadFeature(repoDir, "F-0001")
				seedApprovedState(t, repoDir, f)
				args = append(args, "--parent", "F-0001")
			case "bug":
				t.Setenv("CERNE_ACTOR", "agent")
				args = append(args, "--origin", "agent", "--level", "leve")
			}
			out, err := execCerne(t, args...)
			if err != nil {
				t.Fatalf("%s new: %v\n%s", kind, err, out)
			}
			created := nth(t, out, " created (")
			block := nth(t, out, "Candidate ideas and pendings")
			if block < created {
				t.Fatalf("block before the creation line:\n%s", out)
			}
			for _, marker := range []string{"Approve readiness", "Next step"} {
				if i := strings.Index(out, marker); i >= 0 && i < block {
					t.Fatalf("%s before the block:\n%s", marker, out)
				}
			}
			card := regexp.MustCompile(`[FETB]-\d{4} created`).FindString(out)[:6]
			nth(t, out, "I-0001  idea")
			nth(t, out, "P-0001  pending")
			nth(t, out, "(from F-0001)")
			nth(t, out, "cerne idea link I-0001 "+card)
			nth(t, out, "cerne pending link P-0001 "+card)
			// the 100-character idea title is cut at 80
			if strings.Contains(out, relIdea) || !strings.Contains(out, string([]rune(relIdea)[:80])) {
				t.Fatalf("title not cut at 80:\n%s", out)
			}
		})
	}
}

// F-0647 crit. 5: past five items only the five closest show, with no line counting the rest.
func TestNewPrintsAndMore(t *testing.T) {
	projDir, _, _ := setupProject(t)
	for _, n := range []string{"um", "dois", "tres", "quatro", "cinco", "seis", "sete", "oito"} {
		if out, err := execCerne(t, "idea", "new", "Cache persistente de índices variante "+n, "--dir", projDir); err != nil {
			t.Fatalf("idea new: %v\n%s", err, out)
		}
	}
	fillIdeas(t, projDir)
	out, err := execCerne(t, "feature", "new", "Persistir o cache de índices", "--context", relCtx, "--dir", projDir)
	if err != nil {
		t.Fatal(err)
	}
	if n := strings.Count(out, "cerne idea link I-"); n != 5 || strings.Contains(out, " more") {
		t.Fatalf("want 5 lines and no count of the rest:\n%s", out)
	}
}

// F-0647 crit. 6: nothing related, nothing printed.
func TestNewSilentWithoutRelated(t *testing.T) {
	check := func(projDir string) {
		t.Helper()
		out, err := execCerne(t, "feature", "new", "Persistir o cache de índices", "--context", relCtx, "--dir", projDir)
		if err != nil {
			t.Fatal(err)
		}
		for _, bad := range []string{"Candidate ideas and pendings", " I-0", " P-0", "read the candidate ideas"} {
			if strings.Contains(out, bad) {
				t.Fatalf("output has %q:\n%s", bad, out)
			}
		}
	}
	projDir, _, _ := setupProject(t)
	check(projDir)
	projDir, _, _ = setupProject(t)
	if out, err := execCerne(t, "idea", "new", "Tradução da interface para espanhol", "--dir", projDir); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	check(projDir)
}

// F-0647 crit. 7: the pending line says what linking implies, only with a pending.
func TestRelatedPendingLine(t *testing.T) {
	projDir, _ := relatedProject(t)
	out, err := execCerne(t, "feature", "new", "Persistir o cache de índices", "--context", relCtx, "--dir", projDir)
	if err != nil {
		t.Fatal(err)
	}
	nth(t, out, "A linked pending is paid by F-0002: its complete refuses a result that does not cite it, and its accept resolves it.")
	projDir, _, _ = setupProject(t)
	if out, err := execCerne(t, "idea", "new", relIdea, "--dir", projDir); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	fillIdeas(t, projDir)
	out, err = execCerne(t, "feature", "new", "Persistir o cache de índices", "--context", relCtx, "--dir", projDir)
	if err != nil {
		t.Fatal(err)
	}
	nth(t, out, "I-0001  idea")
	if strings.Contains(out, "A linked pending") {
		t.Fatalf("pending line with only ideas:\n%s", out)
	}
}

const nextStepRelated = "read the candidate ideas and pendings above: show the human only the ones about this same problem, and link only the ones they confirm"

// F-0647 crit. 8: the Next step line, before the approve --check line, only on a candidate with a block.
func TestNextStepRelatedLine(t *testing.T) {
	projDir, repoDir := relatedProject(t)
	out, err := execCerne(t, "feature", "new", "Persistir o cache de índices", "--context", relCtx, "--dir", projDir)
	if err != nil {
		t.Fatal(err)
	}
	if nth(t, out, nextStepRelated) > nth(t, out, "run 'cerne feature approve F-0002 --check'") {
		t.Fatalf("related line after the approve --check line:\n%s", out)
	}
	// a task is born approved: no Next step, so no line
	f, _ := store.LoadFeature(repoDir, "F-0001")
	seedApprovedState(t, repoDir, f)
	out, err = execCerne(t, "task", "new", "Passo do cache", "--parent", "F-0001", "--context", relCtx, "--dir", projDir)
	if err != nil {
		t.Fatal(err)
	}
	nth(t, out, "Candidate ideas and pendings")
	if strings.Contains(out, nextStepRelated) {
		t.Fatalf("line on a task:\n%s", out)
	}
	// a bug born approved by a human report
	t.Setenv("CERNE_ACTOR", "")
	out, err = execCerne(t, "bug", "new", "Defeito do cache", "--context", relCtx, "--level", "leve", "--dir", projDir)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out, "created (approved)") || strings.Contains(out, nextStepRelated) {
		t.Fatalf("born-approved bug:\n%s", out)
	}
	// no block, no line
	projDir, _, _ = setupProject(t)
	out, err = execCerne(t, "feature", "new", "Persistir o cache de índices", "--context", relCtx, "--dir", projDir)
	if err != nil || strings.Contains(out, nextStepRelated) {
		t.Fatalf("line without a block (err %v):\n%s", err, out)
	}
}

// F-0647 crit. 11: both promotes print the block of the card they created,
// without the item they promoted.
func TestPromotePrintsRelated(t *testing.T) {
	projDir, _ := relatedProject(t)
	if out, err := execCerne(t, "idea", "new", "Tradução do cache persistente de índices em disco, refeito a cada execução do cerne", "--dir", projDir); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	out, err := execCerne(t, "idea", "promote", "I-0006", "--facet", "code", "--component", "cli", "--dir", projDir)
	if err != nil {
		t.Fatalf("idea promote: %v\n%s", err, out)
	}
	nth(t, out, "Candidate ideas and pendings")
	nth(t, out, "I-0001  idea")
	nth(t, out, "P-0001  pending")
	if strings.Contains(out, "cerne idea link I-0006") {
		t.Fatalf("the promoted idea is listed:\n%s", out)
	}
	pendingNew(t, projDir, "Medir o cache persistente de índices em disco", "--from", "F-0001")
	out, err = execCerne(t, "pending", "promote", "P-0002", "--as", "feature", "--dir", projDir)
	if err != nil {
		t.Fatalf("pending promote: %v\n%s", err, out)
	}
	nth(t, out, "Candidate ideas and pendings")
	nth(t, out, "P-0001  pending")
	if strings.Contains(out, "cerne pending link P-0002") {
		t.Fatalf("the promoted pending is listed:\n%s", out)
	}
}

// F-0647 crit. 13: a failing search keeps the card, exits 0 and says so.
func TestRelatedFailOpen(t *testing.T) {
	projDir, repoDir := relatedProject(t)
	if err := os.WriteFile(filepath.Join(repoDir, "entities", "ideas", "I-0001.json"), []byte("{not json"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := gitback.CommitAndPush(repoDir, "corrupt an idea"); err != nil {
		t.Fatal(err)
	}
	out, err := execCerne(t, "feature", "new", "Persistir o cache de índices", "--context", relCtx, "--dir", projDir)
	if err != nil {
		t.Fatalf("a failed search failed the creation: %v\n%s", err, out)
	}
	nth(t, out, "F-0002 created (candidate)")
	nth(t, out, "Candidate ideas and pendings: unavailable (")
	if _, err := store.LoadFeature(repoDir, "F-0002"); err != nil {
		t.Fatalf("card lost: %v", err)
	}
}

// F-0647 crit. 9, 10: --link at the CLI links in the creation and refuses a bad id before spending one.
func TestNewLinkFlag(t *testing.T) {
	projDir, repoDir := relatedProject(t)
	out, err := execCerne(t, "bug", "new", "Defeito do cache", "--context", relCtx, "--level", "leve", "--link", "I-0001,P-0001", "--dir", projDir)
	if err != nil {
		t.Fatalf("bug new --link: %v\n%s", err, out)
	}
	nth(t, out, "Linked at birth: I-0001, P-0001")
	if strings.Contains(out, "Candidate ideas and pendings") {
		t.Fatalf("linked items still listed:\n%s", out)
	}
	if i, _ := store.LoadIdea(repoDir, "I-0001"); i.PromotedTo != "B-0001" {
		t.Fatalf("idea = %+v", i)
	}
	out, err = execCerne(t, "feature", "new", "Outro cartão", "--context", "ctx", "--link", "I-0001", "--dir", projDir)
	if err == nil || !strings.Contains(err.Error(), "I-0001 is promoted") {
		t.Fatalf("err = %v, want the id and state\n%s", err, out)
	}
	if _, lerr := store.LoadFeature(repoDir, "F-0002"); lerr == nil {
		t.Fatal("a refused --link spent an id")
	}
}

// F-0647 crit. 12: in the Backlog chat the block stays out and --link is refused.
func TestRelatedInChat(t *testing.T) {
	for name, env := range map[string][2]string{
		"origin chat":    {"CERNE_ORIGIN", "chat"},
		"deny lifecycle": {llm.DenyLifecycleEnv, "1"},
	} {
		t.Run(name, func(t *testing.T) {
			projDir, repoDir := relatedProject(t)
			t.Setenv(env[0], env[1])
			out, err := execCerne(t, "feature", "new", "Persistir o cache de índices", "--context", relCtx, "--dir", projDir)
			if err != nil {
				t.Fatalf("feature new: %v\n%s", err, out)
			}
			if strings.Contains(out, "Candidate ideas and pendings") || strings.Contains(out, nextStepRelated) {
				t.Fatalf("block in the chat:\n%s", out)
			}
			for _, args := range [][]string{
				{"feature", "new", "Outro"}, {"epic", "new", "Outro"}, {"task", "new", "Outro", "--parent", "F-0001"}, {"bug", "new", "Outro", "--level", "leve"},
			} {
				_, err := execCerne(t, append(args, "--context", "ctx", "--link", "I-0001", "--dir", projDir)...)
				if !errors.Is(err, errChatLink) {
					t.Fatalf("%v: err = %v, want errChatLink", args, err)
				}
			}
			if i, _ := store.LoadIdea(repoDir, "I-0001"); i.State != "active" {
				t.Fatalf("idea moved: %+v", i)
			}
		})
	}
}

// F-0673 crit. 3: the birth block lists a research by its question, with
// 'cerne show' in place of a link command.
func TestNewPrintsResearchCandidate(t *testing.T) {
	projDir, _ := relatedProject(t)
	recordResearch(t, projDir, "Como o cache persistente de índices em disco se comporta")
	out, err := execCerne(t, "feature", "new", "Persistir o cache de índices", "--context", relCtx, "--dir", projDir)
	if err != nil {
		t.Fatalf("feature new: %v\n%s", err, out)
	}
	nth(t, out, "Q-0001  research")
	nth(t, out, "→ cerne show Q-0001")
	if strings.Contains(out, "link Q-0001") {
		t.Fatalf("a research has no link command:\n%s", out)
	}
}

// F-0673 crit. 3: the birth lines of ideas and pendings keep their bytes: the
// kind is padded to 7 columns, two spaces before and after.
func TestNewRelatedLineSpacing(t *testing.T) {
	projDir, _ := relatedProject(t)
	out, err := execCerne(t, "feature", "new", "Persistir o cache de índices", "--context", relCtx, "--dir", projDir)
	if err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	nth(t, out, "\n  I-0001  idea     Cache persistente")
	nth(t, out, "\n  P-0001  pending  Invalidar")
}
