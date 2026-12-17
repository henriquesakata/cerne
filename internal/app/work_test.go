package app

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/henriquesakata/cerne/internal/domain"
	"github.com/henriquesakata/cerne/internal/gitback"
	"github.com/henriquesakata/cerne/internal/store"
)

func TestStartWorkDefaultActor(t *testing.T) {
	repoDir, projDir, _ := newFeatureBackend(t)
	// CI containers have no USER/USERNAME env — pin it so the expected actor
	// is deterministic instead of re-deriving the fallback here.
	t.Setenv("USER", "tester")
	t.Setenv("CERNE_ACTOR", "")
	t.Setenv("CURSOR_AGENT", "")
	w, err := StartWork(repoDir, projDir, "Investigar erro X", nil, "", false, nil, "")
	if err != nil {
		t.Fatalf("StartWork: %v", err)
	}
	if w.ID != "W-0001" || w.Title != "Investigar erro X" || w.State != domain.WorkActive {
		t.Fatalf("work = %+v, want W-0001 active 'Investigar erro X'", w)
	}
	host, _ := os.Hostname()
	wantActor := domain.MachinePseudonym("tester@" + host) // F-0442: no login or host recorded
	if w.Actor != wantActor {
		t.Fatalf("actor = %q, want %q", w.Actor, wantActor)
	}
	got, err := store.LoadWork(repoDir, w.ID)
	if err != nil {
		t.Fatalf("LoadWork: %v", err)
	}
	if got.Actor != wantActor {
		t.Fatalf("persisted actor = %q, want %q", got.Actor, wantActor)
	}
}

func TestStartWorkExplicitAgent(t *testing.T) {
	repoDir, projDir, _ := newFeatureBackend(t)
	w, err := StartWork(repoDir, projDir, "Revisar MR Y", nil, "claude-cli", false, nil, "")
	if err != nil {
		t.Fatalf("StartWork: %v", err)
	}
	if w.Actor != "claude-cli" {
		t.Fatalf("actor = %q, want claude-cli", w.Actor)
	}
}

func TestStartWorkValidatesRefs(t *testing.T) {
	repoDir, projDir, _ := newFeatureBackend(t)
	f, err := CreateFeature(repoDir, projDir, "Feature base", "", "", nil, nil)
	if err != nil {
		t.Fatalf("CreateFeature: %v", err)
	}

	w, err := StartWork(repoDir, projDir, "Trabalhar em cima", []string{f.ID}, "", false, nil, "")
	if err != nil {
		t.Fatalf("StartWork: %v", err)
	}
	if len(w.Refs) != 1 || w.Refs[0] != f.ID {
		t.Fatalf("refs = %v, want [%s]", w.Refs, f.ID)
	}
}

func TestStartWorkUnknownRefAborts(t *testing.T) {
	repoDir, projDir, _ := newFeatureBackend(t)
	_, err := StartWork(repoDir, projDir, "Trabalhar em cima", []string{"F-9999"}, "", false, nil, "")
	if err == nil {
		t.Fatal("StartWork with unknown ref: want error, got nil")
	}
	works, lerr := store.LoadAllWorks(repoDir)
	if lerr != nil {
		t.Fatalf("LoadAllWorks: %v", lerr)
	}
	if len(works) != 0 {
		t.Fatalf("invalid StartWork persisted %d work(s), want 0", len(works))
	}
}

func TestFinishWorkDone(t *testing.T) {
	repoDir, projDir, _ := newFeatureBackend(t)
	w, err := StartWork(repoDir, projDir, "Investigar erro X", nil, "", false, nil, "")
	if err != nil {
		t.Fatalf("StartWork: %v", err)
	}
	out, err := FinishWork(repoDir, projDir, w.ID, "resolvido: race condition", false, "")
	if err != nil {
		t.Fatalf("FinishWork: %v", err)
	}
	if out.From != domain.WorkActive || out.To != domain.WorkDone {
		t.Fatalf("outcome = %+v, want active->done", out)
	}
	got, err := store.LoadWork(repoDir, w.ID)
	if err != nil {
		t.Fatalf("LoadWork: %v", err)
	}
	if got.State != domain.WorkDone || got.Note != "resolvido: race condition" {
		t.Fatalf("got %+v, want done with note", got)
	}
}

func TestFinishWorkAbandon(t *testing.T) {
	repoDir, projDir, _ := newFeatureBackend(t)
	w, err := StartWork(repoDir, projDir, "Investigar erro X", nil, "", false, nil, "")
	if err != nil {
		t.Fatalf("StartWork: %v", err)
	}
	out, err := FinishWork(repoDir, projDir, w.ID, "", true, "duplicado de outro agente")
	if err != nil {
		t.Fatalf("FinishWork: %v", err)
	}
	if out.From != domain.WorkActive || out.To != domain.WorkAbandoned {
		t.Fatalf("outcome = %+v, want active->abandoned", out)
	}
	got, err := store.LoadWork(repoDir, w.ID)
	if err != nil {
		t.Fatalf("LoadWork: %v", err)
	}
	if got.State != domain.WorkAbandoned || got.Note != "duplicado de outro agente" {
		t.Fatalf("got %+v, want abandoned with reason", got)
	}
}

func TestFinishWorkAbandonRequiresReason(t *testing.T) {
	repoDir, projDir, _ := newFeatureBackend(t)
	w, err := StartWork(repoDir, projDir, "Investigar erro X", nil, "", false, nil, "")
	if err != nil {
		t.Fatalf("StartWork: %v", err)
	}
	_, err = FinishWork(repoDir, projDir, w.ID, "", true, "")
	if err == nil {
		t.Fatal("FinishWork abandon without reason: want error, got nil")
	}
	got, lerr := store.LoadWork(repoDir, w.ID)
	if lerr != nil {
		t.Fatalf("LoadWork: %v", lerr)
	}
	if got.State != domain.WorkActive {
		t.Fatalf("work state = %s, want still active (refused)", got.State)
	}
}

func TestFinishWorkTerminalRefused(t *testing.T) {
	repoDir, projDir, _ := newFeatureBackend(t)
	w, err := StartWork(repoDir, projDir, "Investigar erro X", nil, "", false, nil, "")
	if err != nil {
		t.Fatalf("StartWork: %v", err)
	}
	if _, err := FinishWork(repoDir, projDir, w.ID, "ok", false, ""); err != nil {
		t.Fatalf("FinishWork: %v", err)
	}
	_, err = FinishWork(repoDir, projDir, w.ID, "", true, "tarde demais")
	if !errors.Is(err, domain.ErrInvalidTransition) {
		t.Fatalf("err = %v, want errors.Is ErrInvalidTransition", err)
	}
}

func TestFinishWorkNotFound(t *testing.T) {
	repoDir, projDir, _ := newFeatureBackend(t)
	_, err := FinishWork(repoDir, projDir, "W-9999", "ok", false, "")
	if err == nil {
		t.Fatal("FinishWork on unknown id: want error, got nil")
	}
	if !strings.Contains(err.Error(), "W-9999") {
		t.Fatalf("err = %v, want to mention W-9999", err)
	}
}

func TestFinishWorkDoneTwiceIsIdempotent(t *testing.T) {
	repoDir, projDir, _ := newFeatureBackend(t)
	w, err := StartWork(repoDir, projDir, "Investigar erro X", nil, "", false, nil, "")
	if err != nil {
		t.Fatalf("StartWork: %v", err)
	}
	if _, err := FinishWork(repoDir, projDir, w.ID, "ok", false, ""); err != nil {
		t.Fatalf("FinishWork: %v", err)
	}
	before, _ := gitback.HeadSHA(repoDir)
	out, err := FinishWork(repoDir, projDir, w.ID, "de novo", false, "")
	if err != nil {
		t.Fatalf("second FinishWork: %v, want nil", err)
	}
	if !out.AlreadyDone || out.To != domain.WorkDone {
		t.Fatalf("outcome = %+v, want AlreadyDone and To=done", out)
	}
	if after, _ := gitback.HeadSHA(repoDir); after != before {
		t.Fatalf("backend HEAD moved %s -> %s, want no commit", before, after)
	}
}

func TestFinishWorkAbandonedThenDoneRefused(t *testing.T) {
	repoDir, projDir, _ := newFeatureBackend(t)
	w, err := StartWork(repoDir, projDir, "Investigar erro X", nil, "", false, nil, "")
	if err != nil {
		t.Fatalf("StartWork: %v", err)
	}
	if _, err := FinishWork(repoDir, projDir, w.ID, "", true, "motivo"); err != nil {
		t.Fatalf("abandon: %v", err)
	}
	_, err = FinishWork(repoDir, projDir, w.ID, "", false, "")
	if !errors.Is(err, domain.ErrInvalidTransition) {
		t.Fatalf("err = %v, want ErrInvalidTransition", err)
	}
}

// F-0635 crit. 4: a work closed with no note, no log entry and no research
// informing it closes, with a one-line warning; any of the three silences it,
// and an abandon never warns.
func TestFinishWorkWarnsWhenItLeavesNoTrail(t *testing.T) {
	repoDir, projDir, _ := newFeatureBackend(t)
	start := func(title string) string {
		t.Helper()
		w, err := StartWork(repoDir, projDir, title, nil, "", false, nil, "")
		if err != nil {
			t.Fatalf("StartWork: %v", err)
		}
		return w.ID
	}
	bare := start("Investigar falta de memória")
	out, err := FinishWork(repoDir, projDir, bare, "  ", false, "")
	if err != nil || out.To != domain.WorkDone {
		t.Fatalf("FinishWork = %+v, %v; want done", out, err)
	}
	for _, want := range []string{bare, "--note", "--informs " + bare} {
		if !strings.Contains(out.Warning, want) {
			t.Errorf("warning lacks %q: %q", want, out.Warning)
		}
	}
	if strings.Contains(out.Warning, "\n") {
		t.Errorf("warning is not one line: %q", out.Warning)
	}

	noted := start("Investigar a fila parada")
	logged := start("Investigar o push recusado")
	if _, err := AppendWorkLog(repoDir, projDir, logged, "", "o hook pre-receive recusa o tamanho", 0, time.Now()); err != nil {
		t.Fatal(err)
	}
	researched := start("Investigar o cache frio")
	in := researchIn("Por que o cache esfria?", researchBodyPT)
	in.Informs = []string{researched}
	if _, _, err := CreateResearch(repoDir, projDir, in); err != nil {
		t.Fatal(err)
	}
	abandoned := start("Investigar algo que perdeu o sentido")
	for id, note := range map[string]string{noted: "a fila esperava um lock", logged: "", researched: ""} {
		if out, err := FinishWork(repoDir, projDir, id, note, false, ""); err != nil || out.Warning != "" {
			t.Errorf("%s: warning = %q, %v; want none", id, out.Warning, err)
		}
	}
	if out, err := FinishWork(repoDir, projDir, abandoned, "", true, "duplicado"); err != nil || out.Warning != "" {
		t.Errorf("abandon: warning = %q, %v; want none", out.Warning, err)
	}
}

// F-0635 crit. 4: the warning is advice; a backend it cannot read (a corrupt
// research file) never stops the close, it only stays silent.
func TestFinishWorkClosesWhenTheTrailCannotBeRead(t *testing.T) {
	repoDir, projDir, _ := newFeatureBackend(t)
	w, err := StartWork(repoDir, projDir, "Investigar falta de memória", nil, "", false, nil, "")
	if err != nil {
		t.Fatal(err)
	}
	bad := filepath.Join(repoDir, "entities", "research", "Q-0099.json")
	if err := os.MkdirAll(filepath.Dir(bad), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(bad, []byte("{not json"), 0o644); err != nil {
		t.Fatal(err)
	}
	gitOut(t, repoDir, "add", "-A")
	gitOut(t, repoDir, "-c", "user.name=t", "-c", "user.email=t@t", "commit", "-qm", "corrupt research")
	gitOut(t, repoDir, "push", "-q", "origin", "HEAD")
	if _, err := ResearchInforming(repoDir, w.ID); err == nil {
		t.Fatal("the corrupt research file does not make the read fail; the test proves nothing")
	}
	out, err := FinishWork(repoDir, projDir, w.ID, "", false, "")
	if err != nil || out.To != domain.WorkDone || out.Warning != "" {
		t.Fatalf("FinishWork = %+v, %v; want done with no warning", out, err)
	}
}
