package cli

import (
	"errors"
	"fmt"
	"path/filepath"
	"testing"

	"github.com/henriquesakata/cerne/internal/app"
	"github.com/henriquesakata/cerne/internal/gitback"
	"github.com/henriquesakata/cerne/internal/store"
)

// F-0665 crit. 1, 2: a failed call is classed by the sentinel the command
// returned, never by its text.
func TestClassifyCallReasons(t *testing.T) {
	cases := []struct {
		name string
		err  error
		want string
	}{
		{"findings", fmt.Errorf("lint: %w", app.ErrFindings), app.CallFindings},
		{"duplicate title", fmt.Errorf("%w: F-0001 (backlog)", app.ErrDuplicateTitle), app.CallDuplicate},
		{"similar", fmt.Errorf("feature new: %w", app.ErrSimilarExists), app.CallDuplicate},
		{"conflict", &app.ConflictError{}, app.CallConflict},
		{"content conflict", &app.ContentConflictError{}, app.CallConflict},
		{"idea stale", fmt.Errorf("%w: I-0001", app.ErrIdeaStale), app.CallConflict},
		{"show not found", fmt.Errorf("feature F-9999: %w", fmt.Errorf("%w: F-9999", store.ErrNotFound)), app.CallNotFound},
		{"cli prefix", fmt.Errorf("%q: %w", "X-1", ErrUnknownIDPrefix), app.CallNotFound},
		{"store prefix", store.ErrUnknownIDPrefix, app.CallNotFound},
		{"parent", app.ErrParentNotFound, app.CallNotFound},
		{"fixes", app.ErrFixesNotFound, app.CallNotFound},
		{"log work", app.ErrLogWorkNotFound, app.CallNotFound},
		{"stale approval", fmt.Errorf("%w: F-0001 — a human re-approves it", app.ErrApprovalStale), app.CallStaleApproval},
		{"text only: problems", errors.New("3 problem(s) found"), app.CallOther},
		{"text only: conflict", errors.New("1 document(s) in conflict"), app.CallOther},
		{"text only: not found", errors.New("feature F-9999 not found in backend"), app.CallOther},
		{"text only: duplicate", errors.New("a live feature with this title already exists"), app.CallOther},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got, word, sug := classifyCall(nil, c.err)
			if got != c.want || word != "" || sug != "" {
				t.Fatalf("classifyCall = %q %q %q, want %q", got, word, sug, c.want)
			}
		})
	}
}

// F-0665 crit. 1, 2: the four exits that found problems keep their message and
// exit code, and the call log reads them as findings, not as an agent error.
func TestFindingsExitsKeepMessageAndCode(t *testing.T) {
	lastCall := func(t *testing.T, repoDir, cmd string) app.CallRecord {
		t.Helper()
		got := callLog(t, filepath.Dir(repoDir))
		if len(got) == 0 {
			t.Fatal("no call logged")
		}
		c := got[len(got)-1]
		if c.Command != cmd || c.OK || c.Class != app.CallFindings {
			t.Fatalf("last call = %+v, want a failed %q of class findings", c, cmd)
		}
		return c
	}
	check := func(t *testing.T, err error, msg string) {
		t.Helper()
		if err == nil || err.Error() != msg {
			t.Fatalf("err = %v, want message %q", err, msg)
		}
		if ExitCode(err) != 1 || !errors.Is(err, app.ErrFindings) {
			t.Fatalf("exit %d, Is(ErrFindings) %v", ExitCode(err), errors.Is(err, app.ErrFindings))
		}
	}

	t.Run("lint", func(t *testing.T) {
		projDir, _, repoDir := setupProject(t)
		seedLintFixture(t, repoDir)
		t.Setenv("CERNE_ACTOR", "agent")
		_, _, err := execRecorded(t, "lint", "--dir", projDir)
		check(t, err, "11 problem(s) found")
		lastCall(t, repoDir, "lint")
	})
	t.Run("push --dry-run", func(t *testing.T) {
		projDir, _, repoDir, specPath := pulledProject(t)
		mustWrite(t, specPath, realDoc("F-0001", "Dividir compras. [antigo](../missing.md)"))
		t.Setenv("CERNE_ACTOR", "agent")
		_, _, err := execRecorded(t, "push", "--dry-run", "--dir", projDir)
		check(t, err, "2 problem(s) found")
		lastCall(t, repoDir, "push")
	})
	t.Run("approve --check", func(t *testing.T) {
		projDir, _, repoDir := setupProject(t)
		id := newFeature(t, projDir, "Feature a conferir", 1)
		writeDoc(t, repoDir, id, "spec.md", "---\ncerne_id: "+id+"\n---\n\n# Título\n\n## Problema\n\nProblema real. [ESCLARECER: qual o limite?]\n")
		commitBackend(t, repoDir)
		t.Setenv("CERNE_ACTOR", "agent")
		_, _, err := execRecorded(t, "feature", "approve", id, "--check", "--dir", projDir)
		check(t, err, "approve check found impediments: F-0001 has 2 (1 hard)")
		if !errors.Is(err, errCheckImpediments) {
			t.Fatalf("err = %v, want errCheckImpediments", err)
		}
		lastCall(t, repoDir, "feature approve")
	})
	t.Run("spec check", func(t *testing.T) {
		projDir, _, repoDir := setupProject(t)
		p := filepath.Join(t.TempDir(), "spec.md")
		mustWrite(t, p, "# Sem seções\n")
		t.Setenv("CERNE_ACTOR", "agent")
		_, _, err := execRecorded(t, "spec", "check", "--file", p, "--dir", projDir)
		check(t, err, "the spec has errors")
		if !errors.Is(err, errSpecCheckFailed) {
			t.Fatalf("err = %v, want errSpecCheckFailed", err)
		}
		lastCall(t, repoDir, "spec check")
	})
}

// F-0665 crit. 2, 4: the failures a Gauntlet script plans (a duplicate title,
// ids that do not exist, a document conflict on push and on pull, a push over
// an unreconciled copy) each land in their class, none in other, with each
// message byte for byte what main printed before F-0665.
func TestGauntletFailuresHaveTheirClass(t *testing.T) {
	projDir, origin, repoDir, specPath := pulledProject(t)
	t.Setenv("CERNE_ACTOR", "agent")
	step := func(want, msg string, args ...string) {
		t.Helper()
		_, _, err := execRecorded(t, append(args, "--dir", projDir)...)
		if err == nil || err.Error() != msg {
			t.Fatalf("%v: err = %v, want message %q", args, err, msg)
		}
		if ExitCode(err) != 1 { // what main returned before the sentinel
			t.Fatalf("%v: exit code %d, want 1", args, ExitCode(err))
		}
		got := callLog(t, filepath.Dir(repoDir))
		if c := got[len(got)-1]; c.OK || c.Class != want {
			t.Fatalf("%v: logged %+v (err %v), want class %q", args, c, err, want)
		}
	}
	step(app.CallDuplicate, "a live feature with this title already exists: F-0001 (candidate) — if this is a retry of a failed creation, the feature is already in the backend; advance the existing one or use a different title", "feature", "new", "Parcelamento", "--context", "x", "--component", "test", "--origin", "agent")
	step(app.CallNotFound, "feature F-9999: entity not found: F-9999", "show", "F-9999")
	step(app.CallNotFound, "note N-9999: entity not found: N-9999", "show", "N-9999")
	step(app.CallNotFound, "\"X-0001\": unknown cerne_id prefix", "show", "X-0001")

	clone2 := filepath.Join(t.TempDir(), "clone2")
	if err := gitback.Clone(origin, clone2); err != nil {
		t.Fatal(err)
	}
	mustWrite(t, filepath.Join(clone2, "content", "features", "F-0001", "spec.md"), realDoc("F-0001", "Versão do outro agente."))
	if _, err := gitback.CommitAndPush(clone2, "their spec edit"); err != nil {
		t.Fatal(err)
	}
	mustWrite(t, specPath, realDoc("F-0001", "Minha versão divergente."))
	step(app.CallConflict, "1 document(s) in conflict", "push")
	step(app.CallConflict, "1 document(s) in conflict on pull", "pull")
	step(app.CallConflict, "unreconciled conflict in 1 document(s), nothing sent:\n  current/features/F-0001-parcelamento/spec.md — the remote version is in .docs/.conflicts/current/features/F-0001-parcelamento/spec.md\nFold the remote changes you want to keep into your file, delete its copy under .docs/.conflicts/, and run 'cerne push' again; 'cerne push --force' sends your version over the remote one", "push")
}

// F-0665 crit. 1, 2: the sentinels the unit test only classes by value reach
// the call log through the real command path: a start over a stale approval,
// and a new feature whose --parent or --fixes id does not exist.
func TestStaleApprovalAndMissingRefsHaveTheirClass(t *testing.T) {
	projDir, _, repoDir := setupProject(t)
	newFeature(t, projDir, "Feature aprovada", 1)
	writeDoc(t, repoDir, "F-0001", "spec.md", realDoc("F-0001", "Problema real, versão aprovada."))
	commitBackend(t, repoDir)
	if out, err := execCerne(t, "feature", "approve", "F-0001", "--dir", projDir); err != nil {
		t.Fatalf("approve: %v\n%s", err, out)
	}
	writeDoc(t, repoDir, "F-0001", "spec.md", realDoc("F-0001", "Problema real, com um critério novo."))
	commitBackend(t, repoDir)
	t.Setenv("CERNE_ACTOR", "agent")
	step := func(want string, args ...string) {
		t.Helper()
		_, _, err := execRecorded(t, append(args, "--dir", projDir)...)
		if err == nil {
			t.Fatalf("%v: no error", args)
		}
		got := callLog(t, filepath.Dir(repoDir))
		if c := got[len(got)-1]; c.OK || c.Class != want {
			t.Fatalf("%v: logged %+v (err %v), want class %q", args, c, err, want)
		}
	}
	step(app.CallStaleApproval, "feature", "start", "F-0001")
	step(app.CallNotFound, "feature", "new", "Filha órfã", "--context", "x", "--component", "test", "--origin", "agent", "--parent", "F-9999")
	step(app.CallNotFound, "feature", "new", "Corrige nada", "--context", "x", "--component", "test", "--origin", "agent", "--fixes", "F-9999")
}

// F-0665 crit. 2: a title close to a live card's, refused by the similarity
// guard, is a duplicate and not other.
func TestSimilarTitleHasItsClass(t *testing.T) {
	projDir, _, repoDir := setupProject(t)
	newFeature(t, projDir, "Parcelamento de compras no cartão", 1)
	t.Setenv("CERNE_ACTOR", "agent")
	_, _, err := execRecorded(t, "feature", "new", "Parcelamento de compras no cartão de crédito", "--context", "x", "--component", "test", "--origin", "agent", "--dir", projDir)
	if !errors.Is(err, app.ErrSimilarExists) {
		t.Fatalf("err = %v, want ErrSimilarExists", err)
	}
	got := callLog(t, filepath.Dir(repoDir))
	if c := got[len(got)-1]; c.OK || c.Class != app.CallDuplicate {
		t.Fatalf("logged %+v, want a failed call of class duplicate", c)
	}
}

// F-0665 crit. 2: a log entry on a work that does not exist is not-found.
func TestLogOnMissingWorkHasItsClass(t *testing.T) {
	projDir, _, repoDir := setupProject(t)
	t.Setenv("CERNE_ACTOR", "agent")
	_, _, err := execRecorded(t, "work", "log", "W-9999", "uma decisão", "--dir", projDir)
	if !errors.Is(err, app.ErrLogWorkNotFound) {
		t.Fatalf("err = %v, want ErrLogWorkNotFound", err)
	}
	got := callLog(t, filepath.Dir(repoDir))
	if c := got[len(got)-1]; c.OK || c.Class != app.CallNotFound {
		t.Fatalf("logged %+v, want a failed call of class not-found", c)
	}
}
