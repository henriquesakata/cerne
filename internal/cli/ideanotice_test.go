package cli

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/henriquesakata/cerne/internal/app"
	"github.com/henriquesakata/cerne/internal/project"
)

// F-0809 crit. 8, 9: search and ask say that an idea alike exists, with its id
// and the command that opens it, and never among the results or the sources.
// Without an idea alike, or outside a knowledge project, nothing changes.
func TestSearchAndAskNoticeIdeas(t *testing.T) {
	projDir, _, repoDir := setupProject(t)
	idea, err := app.CreateIdea(repoDir, projDir, "Pesquisar outbox pattern", "", []string{"code"}, []string{"kanban"}, "", true)
	if err != nil {
		t.Fatal(err)
	}
	run := func(args ...string) string {
		t.Helper()
		out, err := execCerne(t, append(args, "--dir", projDir)...)
		if err != nil {
			t.Fatalf("%v: %v\n%s", args, err, out)
		}
		return out
	}
	forms := [][]string{
		{"search", "outbox pattern"},
		{"search", "outbox pattern", "--details"},
		{"search", "outbox pattern", "--per-doc"},
		{"search", "outbox pattern", "--json"},
		{"ask", "o que eu guardei sobre outbox pattern?"},
		{"ask", "o que eu guardei sobre outbox pattern?", "--json"},
	}
	run("search", "warm the index")
	before := make([]string, len(forms))
	for i, f := range forms {
		if before[i] = run(f...); strings.Contains(before[i], idea.ID) {
			t.Errorf("%v in a code project names the idea:\n%s", f, before[i])
		}
	}
	unlike := run("search", "pesquisar kubernetes")
	markKnowledge(t, projDir)
	for i, f := range forms {
		got := run(f...)
		if !strings.Contains(got, idea.ID) || !strings.Contains(got, "cerne show "+idea.ID) {
			t.Errorf("%v: no notice of %s:\n%s", f, idea.ID, got)
		}
		if f[len(f)-1] != "--json" {
			if !strings.HasPrefix(got, before[i]) {
				t.Errorf("%v: the notice changed the answer:\n%s\nwant it to start with:\n%s", f, got, before[i])
			}
			continue
		}
		var doc map[string]json.RawMessage
		if err := json.Unmarshal([]byte(got), &doc); err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(string(doc["ideas"]), idea.ID) {
			t.Errorf("%v: ideas = %s", f, doc["ideas"])
		}
		for _, k := range []string{"results", "current", "sources"} {
			if strings.Contains(string(doc[k]), idea.ID) {
				t.Errorf("%v: %s lists the idea: %s", f, k, doc[k])
			}
		}
	}
	if got := run("search", "pesquisar kubernetes"); got != unlike {
		t.Errorf("no idea alike:\n%s\nwant:\n%s", got, unlike)
	}
	if err := project.SetSetting(projDir, "project.knowledge", project.ScopeProject, "false"); err != nil {
		t.Fatal(err)
	}
	if err := project.SetSetting(projDir, "features.enabled", project.ScopeProject, "false"); err != nil {
		t.Fatal(err)
	}
	for i, f := range forms {
		if got := run(f...); got != before[i] {
			t.Errorf("%v in a code project with the flow off:\n%s\nwant:\n%s", f, got, before[i])
		}
	}
}
