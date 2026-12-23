package lint

import (
	"slices"
	"strings"
	"testing"

	"github.com/henriquesakata/cerne/internal/domain"
	"github.com/henriquesakata/cerne/internal/store"
)

var deadFiles = []string{"internal/lint/lint.go", "skills/cerne-authoring/SKILL.md"}

func note(id string, when ...string) store.Note {
	return store.Note{ID: id, State: domain.NoteActive, When: when}
}

// F-0727 crit. 1: a folder and an exact file that no longer exist are named,
// with the note, the trigger and the command that fixes it.
func TestDeadTriggerNamesNoteTriggerAndFix(t *testing.T) {
	got := DeadTriggerFindings([]store.Note{
		note("N-0001", "edit:internal/skills/cerne-authoring/**"),
		note("N-0002", "edit:internal/lint/gone.go"),
		note("N-0003", "edit:internal/lint/**"),
		note("N-0004", "edit:internal/lint/lint.go"),
	}, nil, deadFiles)
	if len(got) != 2 || got[0].Entity != "N-0001" || got[1].Entity != "N-0002" {
		t.Fatalf("findings = %+v, want N-0001 and N-0002", got)
	}
	f := got[0]
	if f.Rule != RuleDeadTrigger || f.Fix != "cerne note when N-0001 'edit:<path>'" {
		t.Errorf("rule %q fix %q", f.Rule, f.Fix)
	}
	for _, want := range []string{"N-0001", "edit:internal/skills/cerne-authoring/**", "matches no file in this repository; it may belong to another repository or an unmerged branch of the project", "the real path in place of <path>", f.Fix} {
		if !strings.Contains(f.Detail, want) {
			t.Errorf("detail %q misses %q", f.Detail, want)
		}
	}
}

// F-0727 crit. 2: only the dead trigger is named; the fix keeps the live ones,
// quoted for the shell.
func TestDeadTriggerKeepsTheLiveOnes(t *testing.T) {
	got := DeadTriggerFindings([]store.Note{
		note("N-0001", "edit:old/**", "edit:internal/lint/**", "bash:git tag"),
	}, nil, deadFiles)
	if len(got) != 1 || !strings.Contains(got[0].Detail, "edit:old/**") {
		t.Fatalf("findings = %+v, want one for edit:old/**", got)
	}
	want := "cerne note when N-0001 'edit:internal/lint/**' 'bash:git tag' 'edit:<path>'"
	if got[0].Fix != want {
		t.Errorf("fix = %q, want %q", got[0].Fix, want)
	}
}

// F-0727: matching is the edit hook's (domain.PathTriggerScore), case included —
// a trigger the hook would not fire is dead.
func TestDeadTriggerMatchesAsTheHook(t *testing.T) {
	got := DeadTriggerFindings([]store.Note{note("N-0001", "edit:Internal/Lint/Lint.go")}, nil, deadFiles)
	if len(got) != 1 {
		t.Fatalf("findings = %+v, want the wrong-case trigger named", got)
	}
}

// F-0727 crit. 6: a caveat's finding words it the same way, and no finding says
// the trigger never shows: another repository of the project may show it.
func TestDeadTriggerWording(t *testing.T) {
	got := DeadTriggerFindings([]store.Note{note("N-0001", "edit:gone.go")},
		[]store.Caveat{{ID: "CV-0001", State: domain.CaveatActive, When: []string{"edit:gone.go"}}}, deadFiles)
	for _, f := range got {
		if !strings.Contains(f.Detail, "matches no file in this repository; it may belong to another repository or an unmerged branch of the project") || strings.Contains(f.Detail, "never shows") {
			t.Errorf("detail = %q", f.Detail)
		}
	}
}

// F-0727 crit. 1: an entry ending in "/" is a folder git does not list into (a
// submodule, an ignored or new folder): a trigger on it or inside it is alive.
func TestDeadTriggerOpaqueFolders(t *testing.T) {
	got := DeadTriggerFindings([]store.Note{note("N-0001",
		"edit:vendor/lib/**", "edit:vendor/lib/l.go", "edit:gen/**", "edit:gen/a/b.go", "edit:ge/**", "edit:generated.go")},
		nil, []string{"vendor/lib/", "gen/"})
	if len(got) != 2 || !strings.Contains(got[0].Detail, "'edit:ge/**'") || !strings.Contains(got[1].Detail, "'edit:generated.go'") {
		t.Fatalf("findings = %+v, want only edit:ge/** and edit:generated.go", got)
	}
}

// F-0727 crit. 3: the finding is a warning.
func TestDeadTriggerIsAdvisory(t *testing.T) {
	if !Advisory(RuleDeadTrigger) || !slices.Contains(RuleOrder, RuleDeadTrigger) || RuleOrder[ruleRank[RuleDeadTrigger]] != RuleDeadTrigger {
		t.Fatal("dead-trigger must be advisory and ranked where RuleOrder has it")
	}
}

// F-0727 crit. 4: with no file list (no git, git failed) nothing is accused.
func TestDeadTriggerWithoutFilesIsSilent(t *testing.T) {
	if got := DeadTriggerFindings([]store.Note{note("N-0001", "edit:gone.go")}, nil, nil); len(got) != 0 {
		t.Fatalf("findings = %+v, want none", got)
	}
}

// F-0727 crit. 5: notes that are not active and bash: triggers are left alone.
func TestDeadTriggerSkipsInactiveAndBash(t *testing.T) {
	old := note("N-0001", "edit:gone.go")
	old.State = domain.NoteSuperseded
	got := DeadTriggerFindings([]store.Note{old, note("N-0002", "bash:gone.go")}, nil, deadFiles)
	if len(got) != 0 {
		t.Fatalf("findings = %+v, want none", got)
	}
}

// F-0727 crit. 6: an active caveat too; a closed one not. No command changes a
// caveat's trigger, so the fix discards it and the detail says to register it
// again.
func TestDeadTriggerCaveats(t *testing.T) {
	got := DeadTriggerFindings(nil, []store.Caveat{
		{ID: "CV-0001", State: domain.CaveatActive, When: []string{"edit:gone/**", "bash:sync"}},
		{ID: "CV-0002", State: domain.CaveatResolved, When: []string{"edit:gone/**"}},
	}, deadFiles)
	if len(got) != 1 || got[0].Entity != "CV-0001" || got[0].Rule != RuleDeadTrigger {
		t.Fatalf("findings = %+v, want one for CV-0001", got)
	}
	want := `cerne caveat drop CV-0001 --reason "dead edit: trigger, registered again"`
	if got[0].Fix != want || !strings.Contains(got[0].Detail, "cerne caveat new") || !strings.Contains(got[0].Detail, "edit:gone/**") {
		t.Errorf("finding = %+v", got[0])
	}
}
