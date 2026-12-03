package cli

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/henriquesakata/cerne/internal/app"
	"github.com/henriquesakata/cerne/internal/domain"
	"github.com/henriquesakata/cerne/internal/gitback"
)

// implementedResultProject seeds one implemented feature whose spec has two
// criteria and whose result proves both, pulls, and returns the local result path.
func implementedResultProject(t *testing.T) (projDir, origin, repoDir, id, resultPath string) {
	t.Helper()
	projDir, origin, repoDir = setupProject(t)
	id = seedResultFeatures(t, repoDir, domain.StateImplemented)[domain.StateImplemented]
	writeDoc(t, repoDir, id, "spec.md", "---\ncerne_id: "+id+"\n---\n\n# Título\n\n## Objetivo e critérios de aceitação\n\n1. um\n2. dois\n\n## Verificação\n\nBarra: fixture de teste — referência nomeada\nPergunta ao juiz: qual é mais claro?\n")
	writeDoc(t, repoDir, id, "plan.md", realDoc(id, "Plano."))
	writeDocRaw(t, repoDir, id, "result.md", implementedResultBody(id, "critério 2 provado."))
	commitBackend(t, repoDir)
	if out, err := execCerne(t, "pull", "--dir", projDir); err != nil {
		t.Fatalf("pull: %v\n%s", err, out)
	}
	resultPath = filepath.Join(projDir, ".docs", "current", "features", id+"-feature-"+strings.ToLower(id), "result.md")
	if _, err := os.Stat(resultPath); err != nil {
		matches, _ := filepath.Glob(filepath.Join(projDir, ".docs", "current", "features", id+"-*", "result.md"))
		if len(matches) != 1 {
			t.Fatalf("pull did not materialize the implemented result: %v", err)
		}
		resultPath = matches[0]
	}
	return
}

func implementedResultBody(id, second string) string {
	return "---\ncerne_id: " + id + "\n---\n\n# Título\n\nEntregue; critério 1 provado; " + second + "\n\n## Gauntlet\n\nBarra: fixture de teste — referência nomeada\nRodada 1 — vitória: \"fixture\"\n"
}

func backendResult(t *testing.T, repoDir, id string) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(repoDir, "content", "features", id, "result.md"))
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// F-0555 crit. 3: an edited result of an implemented feature is recorded by
// push through the amend path: new body in the backend and the doc_edited event
// carrying the reason.
func TestPushAmendsImplementedResult(t *testing.T) {
	projDir, _, repoDir, id, resultPath := implementedResultProject(t)
	if err := os.WriteFile(resultPath, []byte(implementedResultBody(id, "critério 2 provado com mais detalhe.")), 0o644); err != nil {
		t.Fatal(err)
	}
	out, err := execCerne(t, "push", "--reason", "detalhar o critério 2", "--dir", projDir)
	if err != nil {
		t.Fatalf("push: %v\n%s", err, out)
	}
	if got := backendResult(t, repoDir, id); !strings.Contains(got, "com mais detalhe") {
		t.Fatalf("backend result not amended:\n%s", got)
	}
	events, _ := filepath.Glob(filepath.Join(repoDir, "events", "*"))
	var all strings.Builder
	for _, e := range events {
		b, _ := os.ReadFile(e)
		all.Write(b)
	}
	for _, want := range []string{"feature.doc_edited", "detalhar o critério 2"} {
		if !strings.Contains(all.String(), want) {
			t.Errorf("event log lacks %q", want)
		}
	}
	// The manifest is realigned: a second push has nothing to send.
	if out, err := execCerne(t, "push", "--dir", projDir); err != nil || !strings.Contains(out, "Nothing to send") {
		t.Fatalf("second push: %v\n%s", err, out)
	}
}

// F-0555 crit. 4: with an amend pending, push needs --reason and refuses before
// touching the backend.
func TestPushAmendNeedsReason(t *testing.T) {
	projDir, origin, repoDir, id, resultPath := implementedResultProject(t)
	before := backendResult(t, repoDir, id)
	head0, _ := gitback.HeadSHA(origin)
	if err := os.WriteFile(resultPath, []byte(implementedResultBody(id, "critério 2 reescrito.")), 0o644); err != nil {
		t.Fatal(err)
	}
	_, err := execCerne(t, "push", "--dir", projDir)
	if err == nil || errors.Is(err, app.ErrFeatureFrozen) || !strings.Contains(err.Error(), "--reason") {
		t.Fatalf("err = %v, want a refusal naming --reason", err)
	}
	if backendResult(t, repoDir, id) != before {
		t.Fatal("backend result changed")
	}
	if h, _ := gitback.HeadSHA(origin); h != head0 {
		t.Fatalf("origin moved: %s -> %s", head0, h)
	}
}

// F-0555 crit. 5: a result that fails the amend checks refuses the push with
// the failing check, and nothing else is sent.
func TestPushAmendRefusedByResultChecks(t *testing.T) {
	projDir, origin, repoDir, id, resultPath := implementedResultProject(t)
	before := backendResult(t, repoDir, id)
	head0, _ := gitback.HeadSHA(origin)
	// Drops the evidence of criterion 2.
	if err := os.WriteFile(resultPath, []byte(implementedResultBody(id, "sem prova.")), 0o644); err != nil {
		t.Fatal(err)
	}
	_, err := execCerne(t, "push", "--reason", "encurtar", "--dir", projDir)
	if !errors.Is(err, app.ErrResultIncomplete) {
		t.Fatalf("err = %v, want ErrResultIncomplete", err)
	}
	if backendResult(t, repoDir, id) != before {
		t.Fatal("backend result changed")
	}
	if h, _ := gitback.HeadSHA(origin); h != head0 {
		t.Fatalf("origin moved: %s -> %s", head0, h)
	}
}

// F-0555: the spec of an implemented feature stays frozen, and --dry-run lists
// the amend without sending it.
func TestPushImplementedSpecStaysFrozenAndDryRunListsAmend(t *testing.T) {
	projDir, _, repoDir, id, resultPath := implementedResultProject(t)
	before := backendResult(t, repoDir, id)
	if err := os.WriteFile(resultPath, []byte(implementedResultBody(id, "critério 2 reescrito.")), 0o644); err != nil {
		t.Fatal(err)
	}
	out, err := execCerne(t, "push", "--dry-run", "--dir", projDir)
	if err != nil || !strings.Contains(out, "result.md") || !strings.Contains(out, "amend") {
		t.Fatalf("dry-run: %v\n%s", err, out)
	}
	if backendResult(t, repoDir, id) != before {
		t.Fatal("dry-run changed the backend")
	}
	specPath := filepath.Join(filepath.Dir(resultPath), "spec.md")
	if err := os.WriteFile(specPath, []byte(realDoc(id, "Spec reescrita.")), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := execCerne(t, "push", "--reason", "x", "--dir", projDir); !errors.Is(err, app.ErrFeatureFrozen) {
		t.Fatalf("spec edit: err = %v, want ErrFeatureFrozen", err)
	}
}
