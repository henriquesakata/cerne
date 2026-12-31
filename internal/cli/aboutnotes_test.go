package cli

import (
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/henriquesakata/cerne/internal/app"
	"github.com/henriquesakata/cerne/internal/domain"
	"github.com/henriquesakata/cerne/internal/store"
)

// boundCard saves a card in development and binds session sess to it.
func boundCard(t *testing.T, repoDir, sess, id, title string) {
	t.Helper()
	now := time.Now().UTC()
	if err := store.SaveFeature(repoDir, store.Feature{ID: id, Title: title, State: domain.StateInDevelopment, CreatedAt: now, UpdatedAt: now}); err != nil {
		t.Fatal(err)
	}
	commitBackend(t, repoDir)
	if err := app.BindSession(filepath.Dir(repoDir), sess, id); err != nil {
		t.Fatal(err)
	}
}

// Four candidates for three places, the one about another subject held: the
// next takes its place, and the count of the rest leaves it out.
// F-0816 crit. 3, 4, 5
func TestAboutNoteOnEditAndCommand(t *testing.T) {
	noSession(t)
	projDir, repoDir := toolNotesProject(t,
		[]string{"First", "bash:git tag", "edit:src/**"},
		[]string{"Second", "bash:git tag", "edit:src/**"},
		[]string{"Third", "bash:git tag", "edit:src/**"},
		[]string{"Fourth", "bash:git tag", "edit:src/**"},
		[]string{"Fifth", "bash:git tag", "edit:src/**"},
	)
	cache := filepath.Dir(repoDir)
	_, all := pathNotesBlock(cache, repoDir, projDir, "s0", "src/a.go", "")
	mustCerne(t, "note", "when", all[0], "bash:git tag", "edit:src/**", "about:jira", "--dir", projDir)
	boundCard(t, repoDir, "kanban", "F-0901", "Kanban columns")
	boundCard(t, repoDir, "jira", "F-0902", "Jira sync")

	block, ids := pathNotesBlock(cache, repoDir, projDir, "kanban", "src/a.go", "")
	if len(ids) != 3 || strings.Contains(block, all[0]) || !strings.Contains(block, "(+1: cerne note list --path") {
		t.Errorf("edit off subject %v:\n%s", ids, block)
	}
	for sess, path := range map[string]string{"jira": "src/a.go", "nocard": "src/a.go"} {
		if block, _ := pathNotesBlock(cache, repoDir, projDir, sess, path, ""); !strings.Contains(block, "(+2: ") {
			t.Errorf("edit, session %s:\n%s", sess, block)
		}
	}
	command := func(sess, cmd string) string {
		out, _ := execCerneStdin(t, bashJSON(t, sess, projDir, cmd), "hook", "tool-notes")
		return contextEnvelope(t, out).HookSpecificOutput.AdditionalContext
	}
	boundCard(t, repoDir, "kanban2", "F-0903", "Kanban rows")
	if ctx := command("kanban2", "git tag v1"); !strings.Contains(ctx, "(+1: ") {
		t.Errorf("command off subject:\n%s", ctx)
	}
	boundCard(t, repoDir, "kanban3", "F-0904", "Kanban swimlanes")
	if ctx := command("kanban3", "git tag jira-1"); !strings.Contains(ctx, "(+2: ") {
		t.Errorf("the command names the subject:\n%s", ctx)
	}
	// A work that cites several cards: one about the subject is enough.
	mustCerne(t, "work", "start", "review two cards", "--ref", "F-0901", "--ref", "F-0902", "--dir", projDir)
	works, err := store.LoadAllWorks(repoDir)
	if err != nil || len(works) != 1 {
		t.Fatalf("works: %v %v", works, err)
	}
	if err := app.BindSession(cache, "both", works[0].ID); err != nil {
		t.Fatal(err)
	}
	if block, _ := pathNotesBlock(cache, repoDir, projDir, "both", "src/a.go", ""); !strings.Contains(block, "(+2: ") {
		t.Errorf("a work of two cards:\n%s", block)
	}
	if out := stdoutOf(t, "note", "list", "--when", "about", "--dir", projDir); !strings.Contains(out, all[0]) || strings.Count(out, "\n") != 1 {
		t.Errorf("note list --when about:\n%s", out) // F-0816 crit. 6
	}
}

// F-0816 crit. 3, 4, 5
func TestAboutNoteOnThePromptReminder(t *testing.T) {
	noSession(t)
	projDir, _, repoDir := setupProject(t)
	notes := map[string][2]string{}
	for _, id := range []string{"N-0001", "N-0002", "N-0003", "N-0004"} {
		notes[id] = [2]string{"Webhook cliente timeout " + id, "b"}
	}
	seedEditNotes(t, repoDir, notes)
	commitBackend(t, repoDir)
	mustCerne(t, "note", "when", "N-0001", "about:jira", "--dir", projDir)
	boundCard(t, repoDir, "kanban", "F-0901", "Kanban columns")
	out, _ := execCerneStdin(t, promptJSON(t, "kanban", projDir, promptSymptom), "hook", "prompt-notes")
	if strings.Contains(out, "timeout N-0001") || strings.Count(out, "— Webhook") != 3 {
		t.Errorf("off subject: %s", out)
	}
	boundCard(t, repoDir, "kanban2", "F-0902", "Kanban rows")
	out, _ = execCerneStdin(t, promptJSON(t, "kanban2", projDir, promptSymptom+" no Jira"), "hook", "prompt-notes")
	if !strings.Contains(out, "timeout N-0001") {
		t.Errorf("the prompt names the subject: %s", out)
	}
	out, _ = execCerneStdin(t, promptJSON(t, "nocard", projDir, promptSymptom), "hook", "prompt-notes")
	if !strings.Contains(out, "timeout N-0001") {
		t.Errorf("no card: %s", out)
	}
}

// The binding index holds the note off its subject back, before its cap; a note
// the card links stays, and --all and who looks for it see everything.
// F-0816 crit. 4, 5
func TestAboutNoteOnTheBindingIndex(t *testing.T) {
	noSession(t)
	projDir, _, repoDir := setupProject(t)
	id := approvedWithPlan(t, projDir, repoDir)
	seedInformingNotes(t, repoDir, id, 1)
	f, err := store.LoadFeature(repoDir, id)
	if err != nil {
		t.Fatal(err)
	}
	f.Components = []string{"comp"}
	if err := store.SaveFeature(repoDir, f); err != nil {
		t.Fatal(err)
	}
	commitBackend(t, repoDir)
	mustCerne(t, "note", "new", "Shared component", "--component", "comp", "--force", "--dir", projDir)
	mustCerne(t, "note", "when", "N-0001", "about:jira", "--dir", projDir)
	mustCerne(t, "note", "when", "N-0002", "about:jira", "--dir", projDir)
	out := stdoutOf(t, "feature", "start", id, "--dir", projDir)
	if strings.Contains(out, "] N-0002") || !strings.Contains(out, "] N-0001") {
		t.Fatalf("index:\n%s", out)
	}
	out = stdoutOf(t, "context", id, "--dir", projDir)
	if strings.Contains(out, "] N-0002") || !strings.Contains(out, "1 more by file or component wait") {
		t.Fatalf("context:\n%s", out)
	}
	for _, args := range [][]string{
		{"context", id, "--all"}, {"note", "list"}, {"search", "Shared component"}, {"show", "N-0002"},
		{"context", "--about", "Shared component"}, {"ask", "Shared component"},
	} {
		if out := stdoutOf(t, append(args, "--dir", projDir)...); !strings.Contains(out, "N-0002") {
			t.Errorf("%v misses it:\n%s", args, out)
		}
	}
}
