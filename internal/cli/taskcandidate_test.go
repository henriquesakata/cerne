package cli

import (
	"strings"
	"testing"

	"github.com/henriquesakata/cerne/internal/domain"
	"github.com/henriquesakata/cerne/internal/store"
)

// F-0804: what the CLI says about a task born with its parent's gate.

func newTaskOut(t *testing.T, projDir, title, parent string) string {
	t.Helper()
	out, err := execCerne(t, "task", "new", title, "--parent", parent, "--context", "ctx", "--component", "test", "--dir", projDir)
	if err != nil {
		t.Fatalf("task new: %v\n%s", err, out)
	}
	return out
}

func wantParentApprove(t *testing.T, out, parent, task string) {
	t.Helper()
	if !strings.Contains(out, "cerne feature approve "+parent+"'") && !strings.Contains(out, "cerne feature approve "+parent+"\n") {
		t.Errorf("output does not ask for the parent's approve:\n%s", out)
	}
	if strings.Contains(out, "cerne feature approve "+task+"'") || strings.Contains(out, "cerne feature approve "+task+"\n") {
		t.Errorf("output asks for the task's own approve:\n%s", out)
	}
}

// F-0804 crit. 5
func TestTaskNewSaysWhoApproves(t *testing.T) {
	projDir, _, repoDir := setupProject(t)
	seedCard(t, repoDir, taggedCard("E-0001", domain.StateCandidate), realDoc("E-0001", "Épico."))
	seedCard(t, repoDir, taggedCard("E-0002", domain.StateApproved), realDoc("E-0002", "Outro épico."))

	out := newTaskOut(t, projDir, "Primeiro passo", "E-0001")
	if !strings.Contains(out, "T-0001 waits for the approval of its parent E-0001") {
		t.Errorf("birth line missing:\n%s", out)
	}
	wantParentApprove(t, out, "E-0001", "T-0001")
	if strings.Contains(out, "Hint: ") {
		t.Errorf("a task gets no task-new hint:\n%s", out)
	}
	out = newTaskOut(t, projDir, "Outro passo qualquer", "E-0002")
	if !strings.Contains(out, "T-0002 is born approved: its parent E-0002 is past approval") {
		t.Errorf("birth line missing:\n%s", out)
	}

	// The spec filled in: what is left to say is who approves.
	writeDoc(t, repoDir, "T-0001", "spec.md", strings.ReplaceAll(exemptTaskSpec, "%s", "T-0001"))
	commitBackend(t, repoDir)
	for _, args := range [][]string{{"next", "T-0001"}, {"next"}, {"feature", "approve", "T-0001", "--check"}} {
		out, _ := execCerne(t, append(args, "--dir", projDir)...)
		if args[0] == "next" && len(args) == 1 { // the queue: the task's own line
			if !strings.Contains(out, "cerne feature approve E-0001'") {
				t.Errorf("cerne next does not ask for the parent's approve:\n%s", out)
			}
			continue
		}
		t.Run(strings.Join(args, " "), func(t *testing.T) { wantParentApprove(t, out, "E-0001", "T-0001") })
	}
}

// F-0804 crit. 6
func TestCandidateParentHintsTask(t *testing.T) {
	projDir, _, repoDir := setupProject(t)
	seedCard(t, repoDir, taggedCard("E-0001", domain.StateCandidate), realDoc("E-0001", "Épico."))
	seedCard(t, repoDir, taggedCard("B-0001", domain.StateCandidate), realDoc("B-0001", "Falha."))
	const hint = "E-0001 is a candidate: 'cerne task new \"<title>\" --parent E-0001' creates a task that is approved and accepted along with it"
	out, err := execCerne(t, "feature", "new", "Filha do candidato", "--parent", "E-0001", "--context", "ctx", "--component", "test", "--dir", projDir)
	if err != nil || !strings.Contains(out, hint) {
		t.Errorf("feature new lacks the hint: %v\n%s", err, out)
	}
	if out, err = execCerne(t, "spec", "check", "--file", specFile(t, "# Passo\n"), "--parent", "E-0001", "--dir", projDir); !strings.Contains(out, hint) {
		t.Errorf("spec check lacks the hint: %v\n%s", err, out)
	}
	if out, _ = execCerne(t, "spec", "check", "--file", specFile(t, "# Passo\n"), "--parent", "B-0001", "--dir", projDir); strings.Contains(out, "cerne task new") {
		t.Errorf("a candidate bug parent gets no hint:\n%s", out)
	}
}

func taggedCard(id string, state domain.FeatureState) store.Feature {
	f := store.Feature{ID: id, State: state, Components: []string{"test"}}
	return f
}

// F-0804 crit. 11: each creation command's help says when to use its type.
func TestCreationHelpSaysWhenToUse(t *testing.T) {
	for cmd, want := range map[string]string{
		"feature": "Use it for a result a person approves beforehand and accepts afterwards",
		"task":    "Use it for a step of an epic or feature that already explains why",
		"epic":    "Use it when the work needs more than one delivery",
		"bug":     "Use it when something that exists fails",
	} {
		out, err := execCerne(t, cmd, "new", "--help")
		if err != nil || !strings.Contains(out, want) {
			t.Errorf("cerne %s new --help lacks %q: %v\n%s", cmd, want, err, out)
		}
	}
}
