package cli

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/henriquesakata/cerne/internal/app"
	"github.com/henriquesakata/cerne/internal/domain"
	"github.com/henriquesakata/cerne/internal/gitback"
)

// localDoc is the .docs/ copy matched by glob, "" when there is none.
func localDoc(t *testing.T, projDir, glob string) string {
	t.Helper()
	m, err := filepath.Glob(filepath.Join(projDir, ".docs", "current", filepath.FromSlash(glob)))
	if err != nil {
		t.Fatal(err)
	}
	if len(m) == 0 {
		return ""
	}
	body, err := os.ReadFile(m[0])
	if err != nil {
		t.Fatal(err)
	}
	return string(body)
}

func noteFile(t *testing.T) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), "note.md")
	if err := os.WriteFile(p, []byte("Texto da nota.\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	return p
}

// F-0805 crit. 10: what a command writes is in .docs/ when it ends, and no
// output sends the reader to 'cerne pull' for it.
func TestAWriteRenewsItsLocalCopy(t *testing.T) {
	projDir, _, _ := measuredProject(t)

	out := mustCerne(t, "note", "new", "Uma nota", "--file", noteFile(t))
	if strings.Contains(out, "cerne pull") {
		t.Errorf("note new still sends to pull: %s", out)
	}
	if got := localDoc(t, projDir, "notes/N-0001-*.md"); !strings.Contains(got, "Texto da nota.") {
		t.Errorf("note copy = %q", got)
	}
	out = mustCerne(t, "note", "errata", "N-0001", "Acrescento um fato.")
	if got := localDoc(t, projDir, "notes/N-0001-*.md"); !strings.Contains(got, "Acrescento um fato.") {
		t.Errorf("note copy lacks the erratum: %q\n%s", got, out)
	}
	// The manifest holds the renewed copy: nothing to send.
	if out := mustCerne(t, "push"); !strings.Contains(out, "Nothing to send") {
		t.Errorf("push after the renewals = %s", out)
	}
	mustCerne(t, "note", "retire", "N-0001", "--reason", "não vale mais")
	if got := localDoc(t, projDir, "notes/N-0001-*.md"); got != "" {
		t.Errorf("a retired note keeps its copy: %q", got)
	}
}

// F-0805 crit. 10: an edit not sent is left as it is, and stays unsent.
func TestAWriteLeavesAnUnsentEdit(t *testing.T) {
	projDir, _, _ := measuredProject(t)
	mustCerne(t, "note", "new", "Uma nota", "--file", noteFile(t))
	m, _ := filepath.Glob(filepath.Join(projDir, ".docs", "current", "notes", "N-0001-*.md"))
	if len(m) != 1 {
		t.Fatalf("no local copy: %v", m)
	}
	if err := os.WriteFile(m[0], []byte("---\ncerne_id: N-0001\n---\n\nMinha edição.\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if out := mustCerne(t, "note", "retag", "N-0001", "--facet", "data"); strings.Contains(out, "was left as it was") {
		t.Errorf("a write of no text says one was left out: %s", out)
	}
	if out := mustCerne(t, "note", "errata", "N-0001", "Acrescento um fato."); !strings.Contains(out, "was left as it was") {
		t.Errorf("the copy lacks the erratum without a word: %s", out)
	}
	if got := localDoc(t, projDir, "notes/N-0001-*.md"); !strings.Contains(got, "Minha edição.") || strings.Contains(got, "Acrescento") {
		t.Errorf("the unsent edit was touched: %q", got)
	}
	if out := mustCerne(t, "push"); strings.Contains(out, "Nothing to send") {
		t.Errorf("the edit stopped being unsent: %s", out)
	}
}

// F-0805 crit. 10: a feature document follows the card, gone when the card no
// longer projects it.
func TestAFeatureWriteRenewsItsDocuments(t *testing.T) {
	projDir, repoDir, _ := measuredProject(t)
	id := newFeature(t, projDir, "Feature A", 1)
	if got := localDoc(t, projDir, "features/"+id+"-*/spec.md"); got == "" {
		t.Fatal("feature new left no local spec")
	}
	spec := filepath.Join(t.TempDir(), "spec.md")
	if err := os.WriteFile(spec, []byte(realDoc(id, "Outro problema.")), 0o644); err != nil {
		t.Fatal(err)
	}
	if out := mustCerne(t, "feature", "spec", id, "--file", spec); strings.Contains(out, "cerne pull") {
		t.Errorf("feature spec still sends to pull: %s", out)
	}
	if got := localDoc(t, projDir, "features/"+id+"-*/spec.md"); !strings.Contains(got, "Outro problema.") {
		t.Errorf("spec copy = %q", got)
	}
	writeDoc(t, repoDir, id, "result.md", realDoc(id, "Entregue."))
	commitBackend(t, repoDir)
	mustCerne(t, "pull")
	mustCerne(t, "feature", "reject", id, "--reason", "não vamos fazer")
	if got := localDoc(t, projDir, "features/"+id+"-*/spec.md"); got != "" {
		t.Errorf("a rejected card keeps its spec copy: %q", got)
	}
}

// F-0805 crit. 10: only what the command itself wrote is renewed: a copy
// renewed with another machine's write would be written over unseen.
func TestAWriteLeavesWhatOthersPushedToThePull(t *testing.T) {
	projDir, repoDir, _ := measuredProject(t)
	mustCerne(t, "note", "new", "Uma nota", "--file", noteFile(t))
	origin, err := gitback.RemoteURL(repoDir)
	if err != nil {
		t.Fatal(err)
	}
	other := filepath.Join(t.TempDir(), "other")
	if err := gitback.Clone(origin, other); err != nil {
		t.Fatal(err)
	}
	mustWrite(t, filepath.Join(other, "content", "notes", "N-0001.md"), "---\ncerne_id: N-0001\n---\n\nTexto de outra máquina.\n")
	if _, err := gitback.CommitAndPush(other, "their note"); err != nil {
		t.Fatal(err)
	}
	mustCerne(t, "note", "new", "Outra nota", "--file", noteFile(t))
	if got := localDoc(t, projDir, "notes/N-0001-*.md"); strings.Contains(got, "outra máquina") {
		t.Errorf("the other machine's text was brought in: %q", got)
	}
}

// F-0805 crit. 10: a copy sent with --file is no longer an unsent edit.
func TestAWriteFromTheLocalCopyLeavesNothingToSend(t *testing.T) {
	projDir, _, _ := measuredProject(t)
	id := newFeature(t, projDir, "Feature A", 1)
	m, _ := filepath.Glob(filepath.Join(projDir, ".docs", "current", "features", id+"-*", "spec.md"))
	if len(m) != 1 {
		t.Fatalf("local spec: %v", m)
	}
	mustWrite(t, m[0], realDoc(id, "Escrito na cópia."))
	mustCerne(t, "feature", "spec", id, "--file", m[0])
	if out := mustCerne(t, "push"); !strings.Contains(out, "Nothing to send") {
		t.Errorf("the copy still reads as unsent: %s", out)
	}
}

// F-0805 crit. 10: a write that puts or removes nothing under .docs/ takes the
// clone's lock no second time and makes no temporary folder.
func TestAWriteOfNoDocumentTakesNoSecondLock(t *testing.T) {
	measuredProject(t)
	mustCerne(t, "work", "start", "Revisar o envio")
	taken, lock := 0, renewLock
	t.Cleanup(func() { renewLock = lock })
	renewLock = func(path string, fn func() error) error { taken++; return lock(path, fn) }

	mustCerne(t, "note", "new", "Uma nota", "--file", noteFile(t))
	if taken != 1 {
		t.Fatalf("note new renewed under %d locks, want 1", taken)
	}
	taken = 0
	mustCerne(t, "work", "log", "W-0001", "nota")
	mustCerne(t, "work", "start", "Outro trabalho")
	if taken != 0 {
		t.Errorf("writes of no document took the lock %d times", taken)
	}
	// A temporary folder it could not make would be warned about.
	t.Setenv("TMPDIR", filepath.Join(t.TempDir(), "none"))
	if out := mustCerne(t, "work", "log", "W-0001", "outra"); strings.Contains(out, "not renewed") {
		t.Errorf("a temporary folder was asked for: %s", out)
	}
}

// F-0805 crit. 10: no output names a .docs/ file that is not there without
// saying how to get it, and none sends to 'cerne pull' for one that is.
func TestATextSendsToPullOnlyForAMissingCopy(t *testing.T) {
	projDir, repoDir, _ := measuredProject(t)
	id := startFeature(t, projDir, repoDir)
	writeDoc(t, repoDir, id, "result.md", "---\ncerne_id: "+id+"\n---\n\n# Título\n\nSem evidência.\n")
	commitBackend(t, repoDir)
	mustCerne(t, "pull")
	refusal := func() string {
		t.Helper()
		_, err := execCerne(t, "feature", "complete", id)
		if err == nil {
			t.Fatal("complete of a result with no evidence passed")
		}
		return err.Error()
	}
	seeded := func(title string) string {
		t.Helper()
		return mustCerne(t, "feature", "new", title, "--context", "o time pede")
	}
	if got := refusal(); strings.Contains(got, "cerne pull") {
		t.Errorf("the copy is there, and it sends to pull:\n%s", got)
	}
	if got := seeded("Exportar o kanban"); strings.Contains(got, "cerne pull") {
		t.Errorf("the new spec is there, and it sends to pull:\n%s", got)
	}
	// A subagent's fresh worktree: never pulled.
	if err := os.RemoveAll(filepath.Join(projDir, ".docs")); err != nil {
		t.Fatal(err)
	}
	if got := refusal(); !strings.Contains(got, "run 'cerne pull', edit .docs/current/features/"+id) {
		t.Errorf("no copy, and no way to get it:\n%s", got)
	}
	if got := seeded("Importar o quadro em JSON"); !strings.Contains(got, "write the real spec: cerne pull, fill ") {
		t.Errorf("no copy, and no way to get it:\n%s", got)
	}
}

// otherMachine rewrites the backend document at rel and pushes it.
func otherMachine(t *testing.T, repoDir, rel, body string) {
	t.Helper()
	origin, err := gitback.RemoteURL(repoDir)
	if err != nil {
		t.Fatal(err)
	}
	other := filepath.Join(t.TempDir(), "other")
	if err := gitback.Clone(origin, other); err != nil {
		t.Fatal(err)
	}
	mustWrite(t, filepath.Join(other, filepath.FromSlash(rel)), body)
	if _, err := gitback.CommitAndPush(other, "theirs"); err != nil {
		t.Fatal(err)
	}
}

// F-0805 crit. 10: a write of the card alone does not bring the text another
// machine gave its document: the copy would be written over by a reader who
// never saw it, with no conflict.
func TestAWriteOfTheCardLeavesTheTextOthersWrote(t *testing.T) {
	projDir, repoDir, _ := measuredProject(t)
	id := newFeature(t, projDir, "Feature A", 1)
	m, _ := filepath.Glob(filepath.Join(projDir, ".docs", "current", "features", id+"-*", "spec.md"))
	if len(m) != 1 {
		t.Fatalf("local spec: %v", m)
	}
	otherMachine(t, repoDir, "content/features/"+id+"/spec.md", realDoc(id, "Texto de outra máquina."))
	mustCerne(t, "feature", "retag", id, "--facet", "code")
	if got := readText(t, m[0]); strings.Contains(got, "outra máquina") {
		t.Fatalf("the other machine's text was brought in: %q", got)
	}
	mustWrite(t, m[0], realDoc(id, "Escrito sobre a versão antiga."))
	if out, err := execCerne(t, "push"); err == nil {
		t.Errorf("the push ran over the other machine's text: %s", out)
	}
	// A document of the card this checkout lacks waits for the pull too.
	otherMachine(t, repoDir, "content/features/"+id+"/plan.md", realDoc(id, "Plano de outra máquina."))
	mustCerne(t, "feature", "retag", id, "--facet", "data")
	if got := localDoc(t, projDir, "features/"+id+"-*/plan.md"); got != "" {
		t.Errorf("the other machine's plan was brought in: %q", got)
	}
	mustCerne(t, "note", "new", "Uma nota", "--file", noteFile(t))
	otherMachine(t, repoDir, "content/notes/N-0001.md", "---\ncerne_id: N-0001\n---\n\nNota de outra máquina.\n")
	if out := mustCerne(t, "note", "errata", "N-0001", "Acrescento um fato."); !strings.Contains(out, "was left as it was") {
		t.Errorf("the copy lacks the erratum without a word: %s", out)
	}
	if got := localDoc(t, projDir, "notes/N-0001-*.md"); strings.Contains(got, "outra máquina") {
		t.Errorf("the other machine's note was brought in: %q", got)
	}
}

// F-0805 crit. 10: a copy sent with --file is renewed also when what is stored
// is not its exact text, and is no unsent edit after it.
func TestACopySentIsRenewedWithWhatWasStored(t *testing.T) {
	projDir, repoDir, _ := measuredProject(t)
	id := newFeature(t, projDir, "Feature A", 1)
	m, _ := filepath.Glob(filepath.Join(projDir, ".docs", "current", "features", id+"-*", "spec.md"))
	if len(m) != 1 {
		t.Fatalf("local spec: %v", m)
	}
	stored := func(when, want string) {
		t.Helper()
		if got := readText(t, m[0]); got != readText(t, filepath.Join(repoDir, "content", "features", id, "spec.md")) || !strings.Contains(got, want) {
			t.Errorf("%s: the copy is not what was stored: %q", when, got)
		}
		if out := mustCerne(t, "push"); !strings.Contains(out, "Nothing to send") {
			t.Errorf("%s: the copy still reads as unsent: %s", when, out)
		}
	}
	mustWrite(t, m[0], strings.Replace(showDocOut(t, projDir, id, "spec"), "\n---\n", "\n---\n\nCom a linha de base.\n", 1))
	mustCerne(t, "feature", "spec", id, "--file", m[0])
	stored("cerne_base", "Com a linha de base.")
	mustWrite(t, m[0], strings.Replace(showDocOut(t, projDir, id, "spec"), "Com a linha de base.", "Pela entrada padrão, com a linha de base.", 1))
	if out, err := execCerneStdin(t, readText(t, m[0]), "feature", "spec", id); err != nil {
		t.Fatalf("spec by stdin: %v\n%s", err, out)
	}
	stored("stdin", "Pela entrada padrão")

	draft := showDocOut(t, projDir, id, "spec")
	theirs := readText(t, m[0]) + "\nFim de outra máquina.\n"
	otherMachine(t, repoDir, "content/features/"+id+"/spec.md", theirs)
	mustCerne(t, "context", id)
	mustWrite(t, m[0], strings.Replace(draft, "Pela entrada padrão, com a linha de base.", "Minha mudança.", 1))
	mustCerne(t, "feature", "spec", id, "--file", m[0], "--merge", app.ContentHash([]byte(theirs))[:12])
	stored("--merge", "Minha mudança.")
	stored("--merge", "Fim de outra máquina.")
}

// F-0805 crit. 10: a copy left for its unsent edit is said to lack the text
// the command wrote; else its reader takes it for the new one.
func TestAWriteNamesTheCopyItLeft(t *testing.T) {
	projDir, _, _ := measuredProject(t)
	id := newFeature(t, projDir, "Feature A", 1)
	m, _ := filepath.Glob(filepath.Join(projDir, ".docs", "current", "features", id+"-*", "spec.md"))
	if len(m) != 1 {
		t.Fatalf("local spec: %v", m)
	}
	mustWrite(t, m[0], realDoc(id, "Minha edição."))
	spec := filepath.Join(t.TempDir(), "spec.md")
	mustWrite(t, spec, realDoc(id, "Outro texto."))
	out := mustCerne(t, "feature", "spec", id, "--file", spec, "--base", currentBase(t, projDir, id, "spec"))
	if !strings.Contains(out, "spec.md was left as it was") {
		t.Errorf("the copy was left without a word: %s", out)
	}
	if got := readText(t, m[0]); !strings.Contains(got, "Minha edição.") {
		t.Errorf("the unsent edit was touched: %q", got)
	}
}

// F-0805 crit. 10: with the OKF projection, a card's generated index.md
// follows a write too: it has no text of its own for another machine to change.
func TestAWriteRenewsTheGeneratedIndex(t *testing.T) {
	projDir, repoDir, _ := measuredProject(t)
	seedDocFeature(t, repoDir, "F-0001", domain.StateApproved, realDoc("F-0001", "Spec."), realDoc("F-0001", "Plan."))
	commitBackend(t, repoDir)
	mustCerne(t, "pull", "--okf")
	const index = "features/F-0001-*/index.md"
	if got := localDoc(t, projDir, index); got == "" || strings.Contains(got, "result") {
		t.Fatalf("index before the start = %q", got)
	}
	mustCerne(t, "feature", "start", "F-0001")
	if got := localDoc(t, projDir, index); !strings.Contains(got, "result") {
		t.Errorf("the index does not list the result: %q", got)
	}
}

// F-0805 crit. 10: a command that edits the document where it is (an answer, a
// stamp) renews the copy it started from, and leaves one that lacks what
// another machine wrote, saying so.
func TestAnEditInPlaceMovesOnlyTheCopyItStartedFrom(t *testing.T) {
	projDir, repoDir, _ := measuredProject(t)
	id := newFeature(t, projDir, "Feature A", 1)
	asks := func(text string) string {
		return realDoc(id, text+"\n\n[ESCLARECER: qual prazo?]\n\n[ESCLARECER: qual cor?]")
	}
	mustCerne(t, "feature", "spec", id, "--file", writeBody(t, asks("Um problema.")))
	spec := "features/" + id + "-*/spec.md"
	if out := mustCerne(t, "clarify", "answer", id, "1", "--answer", "sexta"); strings.Contains(out, "was left as it was") {
		t.Errorf("a copy at the text it started from was left: %s", out)
	}
	got := localDoc(t, projDir, spec)
	if !strings.Contains(got, "sexta") {
		t.Fatalf("the answer is not in the copy: %q", got)
	}
	theirs := readText(t, filepath.Join(repoDir, "content", "features", id, "spec.md"))
	otherMachine(t, repoDir, "content/features/"+id+"/spec.md", strings.Replace(theirs, "Um problema.", "Texto de outra máquina.", 1))
	mustCerne(t, "feature", "retag", id, "--facet", "code") // brings the clone up
	if out := mustCerne(t, "clarify", "answer", id, "1", "--answer", "azul"); !strings.Contains(out, "was left as it was") {
		t.Errorf("the copy lacks the answer without a word: %s", out)
	}
	if now := localDoc(t, projDir, spec); now != got {
		t.Errorf("the copy moved over another machine's text: %q", now)
	}
}

func writeBody(t *testing.T, text string) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), "body.md")
	mustWrite(t, p, text)
	return p
}

// F-0805 crit. 10: a note replaced by its own edited copy leaves no copy.
func TestASupersededNoteSentFromItsCopyLeaves(t *testing.T) {
	projDir, _, _ := measuredProject(t)
	mustCerne(t, "note", "new", "Uma nota", "--file", noteFile(t))
	m, _ := filepath.Glob(filepath.Join(projDir, ".docs", "current", "notes", "N-0001-*.md"))
	if len(m) != 1 {
		t.Fatalf("no local copy: %v", m)
	}
	mustWrite(t, m[0], "Texto novo da nota.\n")
	mustCerne(t, "note", "supersede", "N-0001", "--reason", "mudou", "--title", "Outra nota", "--file", m[0])
	if got := localDoc(t, projDir, "notes/N-0001-*.md"); got != "" {
		t.Errorf("the replaced note keeps its copy: %q", got)
	}
	if out := mustCerne(t, "push"); !strings.Contains(out, "Nothing to send") {
		t.Errorf("push after it = %s", out)
	}
}

// F-0805 crit. 10: with the OKF projection the copy says what the note informs,
// so a write of the note's data alone renews it.
func TestAWriteOfTheHeadingRenewsTheCopy(t *testing.T) {
	projDir, _, _ := measuredProject(t)
	id := newFeature(t, projDir, "Feature A", 1)
	mustCerne(t, "note", "new", "Uma nota", "--file", noteFile(t))
	mustCerne(t, "pull", "--okf")
	mustCerne(t, "note", "link", "N-0001", "--informs", id)
	if got := localDoc(t, projDir, "notes/N-0001-*.md"); !strings.Contains(got, id) || !strings.Contains(got, "Texto da nota.") {
		t.Errorf("the copy did not follow the link: %q", got)
	}
}

// F-0805 crit. 10: a delivered card shows its result alone; sent back to
// development, its spec and plan are in .docs/ again.
func TestACardSentBackHasItsDocumentsAgain(t *testing.T) {
	projDir, repoDir, _ := measuredProject(t)
	seedDocFeature(t, repoDir, "F-0001", domain.StateImplemented, realDoc("F-0001", "Spec."), realDoc("F-0001", "Plan."))
	writeDoc(t, repoDir, "F-0001", "result.md", realDoc("F-0001", "Entregue."))
	commitBackend(t, repoDir)
	mustCerne(t, "pull")
	if got := localDoc(t, projDir, "features/F-0001-*/plan.md"); got != "" {
		t.Fatalf("a delivered card shows its plan: %q", got)
	}
	mustCerne(t, "feature", "revert", "F-0001", "--reason", "falta um caso")
	for _, name := range []string{"spec.md", "plan.md", "result.md"} {
		if localDoc(t, projDir, "features/F-0001-*/"+name) == "" {
			t.Errorf("no copy of %s after the card came back", name)
		}
	}
}

// F-0805 crit. 10: a card renamed over an edit not sent names the copy that
// stays under the old title.
func TestARenameNamesTheEditedCopyItLeaves(t *testing.T) {
	projDir, _, _ := measuredProject(t)
	id := newFeature(t, projDir, "Feature A", 1)
	m, _ := filepath.Glob(filepath.Join(projDir, ".docs", "current", "features", id+"-*", "spec.md"))
	if len(m) != 1 {
		t.Fatalf("local spec: %v", m)
	}
	mustWrite(t, m[0], realDoc(id, "Minha edição."))
	if out := mustCerne(t, "feature", "rename", id, "Outro título"); !strings.Contains(out, "feature-a/spec.md was left as it was") {
		t.Errorf("the edited copy stays without a word: %s", out)
	}
	if got := readText(t, m[0]); !strings.Contains(got, "Minha edição.") {
		t.Errorf("the unsent edit was touched: %q", got)
	}
}
