package cli

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/henriquesakata/cerne/internal/app"
	"github.com/henriquesakata/cerne/internal/domain"
	"github.com/henriquesakata/cerne/internal/gitback"
	"github.com/henriquesakata/cerne/internal/project"
	"github.com/henriquesakata/cerne/internal/store"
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

// F-0555 crit. 3: a result amended elsewhere after this .docs/ was pulled is not
// silently replaced: push refuses as a conflict and the remote amend stays.
func TestPushAmendRefusesWhenRemoteMovedPastCopy(t *testing.T) {
	projDir, origin, repoDir, id, resultPath := implementedResultProject(t)
	// Another machine amends the result; this .docs/ still holds the old copy
	// (the amend here renews it, F-0805, so it goes back to what was pulled).
	pulled := readText(t, resultPath)
	before, err := project.LoadManifest(projDir)
	if err != nil {
		t.Fatal(err)
	}
	other := filepath.Join(t.TempDir(), "other.md")
	if err := os.WriteFile(other, []byte(implementedResultBody(id, "critério 2 provado por outra sessão.")), 0o644); err != nil {
		t.Fatal(err)
	}
	if out, err := execCerne(t, "feature", "amend", id, "--file", other, "--reason", "outra sessão", "--base", currentBase(t, projDir, id, "result"), "--dir", projDir); err != nil {
		t.Fatalf("amend: %v\n%s", err, out)
	}
	mustWrite(t, resultPath, pulled)
	if err := project.SaveManifest(projDir, before); err != nil {
		t.Fatal(err)
	}
	theirs := backendResult(t, repoDir, id)
	head0, _ := gitback.HeadSHA(origin)
	if err := os.WriteFile(resultPath, []byte(implementedResultBody(id, "critério 2 provado pela cópia velha.")), 0o644); err != nil {
		t.Fatal(err)
	}
	_, err = execCerne(t, "push", "--reason", "cópia velha", "--dir", projDir)
	if !errors.Is(err, app.ErrAmendBaseMoved) || !strings.Contains(err.Error(), "'cerne pull'") {
		t.Fatalf("err = %v, want ErrAmendBaseMoved telling to run 'cerne pull'", err)
	}
	if backendResult(t, repoDir, id) != theirs {
		t.Fatal("the remote amend was replaced")
	}
	if h, _ := gitback.HeadSHA(origin); h != head0 {
		t.Fatalf("origin moved: %s -> %s", head0, h)
	}
	// The remedy the refusal prescribes works: the pull stashes the remote copy
	// (a same-document conflict), and once it is reconciled the push goes through.
	if _, err := execCerne(t, "pull", "--dir", projDir); err == nil {
		t.Fatal("pull of a same-document change should report the conflict")
	}
	rel, _ := filepath.Rel(filepath.Join(projDir, ".docs"), resultPath)
	if err := os.Remove(filepath.Join(projDir, ".docs", ".conflicts", rel)); err != nil {
		t.Fatalf("the pull did not stash the remote copy: %v", err)
	}
	if out, err := execCerne(t, "push", "--reason", "cópia velha", "--dir", projDir); err != nil {
		t.Fatalf("push after pull: %v\n%s", err, out)
	}
}

// F-0555 crit. 3: an amend already recorded stays recorded in the manifest when
// the ordinary documents of the same push then conflict, so the next push does
// not ask for the reason again.
func TestPushMixedConflictKeepsAmendInManifest(t *testing.T) {
	projDir, origin, repoDir, id, resultPath := implementedResultProject(t)
	now := time.Now().UTC()
	if err := store.SaveFeature(repoDir, store.Feature{ID: "F-0002", Title: "Feature F-0002", State: domain.StateInDevelopment, CreatedAt: now, UpdatedAt: now}); err != nil {
		t.Fatal(err)
	}
	writeDoc(t, repoDir, "F-0002", "spec.md", realDoc("F-0002", "Spec original."))
	commitBackend(t, repoDir)
	if out, err := execCerne(t, "pull", "--dir", projDir); err != nil {
		t.Fatalf("pull: %v\n%s", err, out)
	}
	specPath := filepath.Join(projDir, ".docs", "current", "features", "F-0002-feature-f-0002", "spec.md")

	clone2 := filepath.Join(t.TempDir(), "clone2")
	if err := gitback.Clone(origin, clone2); err != nil {
		t.Fatal(err)
	}
	mustWrite(t, filepath.Join(clone2, "content", "features", "F-0002", "spec.md"), completeSpec(realDoc("F-0002", "Spec do outro agente.")))
	if _, err := gitback.CommitAndPush(clone2, "their spec edit"); err != nil {
		t.Fatal(err)
	}

	body := implementedResultBody(id, "critério 2 provado e reforçado.")
	if err := os.WriteFile(resultPath, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	mustWrite(t, specPath, realDoc("F-0002", "Minha spec divergente."))
	out, pushErr := execCerne(t, "push", "--reason", "reforçar", "--dir", projDir)
	if pushErr == nil {
		t.Fatalf("push should conflict on the ordinary document: %s", out)
	}
	verify := filepath.Join(t.TempDir(), "verify")
	if err := gitback.Clone(origin, verify); err != nil {
		t.Fatal(err)
	}
	if got, _ := os.ReadFile(filepath.Join(verify, "content", "features", id, "result.md")); !strings.Contains(string(got), "reforçado") {
		t.Fatalf("the amend was not recorded (push err: %v)", pushErr)
	}
	manifest, err := project.LoadManifest(projDir)
	if err != nil {
		t.Fatal(err)
	}
	rel, _ := filepath.Rel(filepath.Join(projDir, ".docs"), resultPath)
	if got, want := manifest[filepath.ToSlash(rel)], app.ContentHash([]byte(body)); got != want {
		t.Fatalf("manifest hash of the amended result = %s, want %s\nlocal=%q\nsent=%q\nout=%s", got, want, readText(t, resultPath), body, out)
	}
}

// F-0555 crit. 3: an untracked result.md (a sibling of the folder is tracked) has
// no base to compare, yet it must not overwrite a result the backend already holds.
func TestPushAmendOfUntrackedResultDoesNotOverwriteRemote(t *testing.T) {
	projDir, origin, repoDir, _, _ := implementedResultProject(t)
	now := time.Now().UTC()
	if err := store.SaveFeature(repoDir, store.Feature{ID: "F-0002", Title: "Feature F-0002", State: domain.StateInDevelopment, CreatedAt: now, UpdatedAt: now}); err != nil {
		t.Fatal(err)
	}
	writeDoc(t, repoDir, "F-0002", "spec.md", realDoc("F-0002", "Spec."))
	commitBackend(t, repoDir)
	if out, err := execCerne(t, "pull", "--dir", projDir); err != nil {
		t.Fatalf("pull: %v\n%s", err, out)
	}
	dir := filepath.Join(projDir, ".docs", "current", "features", "F-0002-feature-f-0002")
	mustWrite(t, filepath.Join(dir, "result.md"), implementedResultBody("F-0002", "critério 2 da cópia à mão."))
	// Another session completes the feature and amends its result.
	if err := store.SaveFeature(repoDir, store.Feature{ID: "F-0002", Title: "Feature F-0002", State: domain.StateImplemented, CreatedAt: now, UpdatedAt: now}); err != nil {
		t.Fatal(err)
	}
	writeDocRaw(t, repoDir, "F-0002", "result.md", implementedResultBody("F-0002", "critério 2 do outro."))
	commitBackend(t, repoDir)
	theirs := backendResult(t, repoDir, "F-0002")
	head0, _ := gitback.HeadSHA(origin)
	_, err := execCerne(t, "push", "--reason", "à mão", "--dir", projDir)
	if !errors.Is(err, app.ErrAmendBaseMoved) {
		t.Fatalf("err = %v, want ErrAmendBaseMoved", err)
	}
	if backendResult(t, repoDir, "F-0002") != theirs {
		t.Fatal("the remote result was overwritten")
	}
	if h, _ := gitback.HeadSHA(origin); h != head0 {
		t.Fatalf("origin moved: %s -> %s", head0, h)
	}
}

// F-0555 crit. 3: two amends in a row, no pull between, with a body the backend
// normalizes (CRLF): the second one is not a false "moved elsewhere" refusal.
func TestPushAmendTwiceWithoutPull(t *testing.T) {
	projDir, _, repoDir, id, resultPath := implementedResultProject(t)
	for i, extra := range []string{"primeira edição.", "segunda edição."} {
		body := strings.ReplaceAll(implementedResultBody(id, "critério 2 provado; "+extra), "\n", "\r\n")
		if err := os.WriteFile(resultPath, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
		if out, err := execCerne(t, "push", "--reason", "rodada", "--dir", projDir); err != nil {
			t.Fatalf("amend %d: %v\n%s", i+1, err, out)
		}
		if !strings.Contains(backendResult(t, repoDir, id), extra) {
			t.Fatalf("amend %d not recorded", i+1)
		}
	}
	if out, err := execCerne(t, "push", "--dir", projDir); err != nil || !strings.Contains(out, "Nothing to send") {
		t.Fatalf("push after the amends: %v\n%s", err, out)
	}
}
