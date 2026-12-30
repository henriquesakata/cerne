package app

import (
	"fmt"
	"slices"
	"testing"

	"github.com/henriquesakata/cerne/internal/domain"
	"github.com/henriquesakata/cerne/internal/project"
	"github.com/henriquesakata/cerne/internal/store"
)

// F-0809 crit. 9: an idea is alike with two words of the query in its title or
// body, or the only one the query has; empty words count for nothing, only
// active ideas count, and only a knowledge project answers.
func TestRelatedIdeas(t *testing.T) {
	repoDir, projDir := t.TempDir(), t.TempDir()
	if err := project.SaveConfig(projDir, project.Config{ProjectID: "p", Backend: repoDir}); err != nil {
		t.Fatal(err)
	}
	save := func(i store.Idea) {
		t.Helper()
		if err := store.SaveIdea(repoDir, i); err != nil {
			t.Fatal(err)
		}
	}
	save(store.Idea{ID: "I-0001", Title: "Pesquisar outbox pattern", State: domain.IdeaActive})
	save(store.Idea{ID: "I-0002", Title: "Ver a palestra", Body: "Fala do padrão saga, com filas.", State: domain.IdeaActive})
	save(store.Idea{ID: "I-0003", Title: "Outbox pattern antigo", State: domain.IdeaDropped})

	if got := RelatedIdeas(projDir, repoDir, "outbox pattern"); got != nil {
		t.Errorf("project without the mark: %+v, want none", got)
	}
	if err := project.SetSetting(projDir, "features.enabled", project.ScopeProject, "false"); err != nil {
		t.Fatal(err)
	}
	if got := RelatedIdeas(projDir, repoDir, "outbox pattern"); got != nil {
		t.Errorf("code project with the flow off: %+v, want none", got)
	}
	if err := project.SetSetting(projDir, "project.knowledge", project.ScopeProject, "true"); err != nil {
		t.Fatal(err)
	}
	for query, want := range map[string][]string{
		"outbox pattern":                         {"I-0001"},
		"o que eu guardei sobre outbox pattern?": {"I-0001"},
		"Outbox":                                 {"I-0001"},
		"sobre a saga":                           {"I-0002"},
		"filas na saga":                          {"I-0002"},
		"o que eu guardei sobre outbox?":         {"I-0001"},
		"what have I saved about outbox":         {"I-0001"},
		"o que eu guardei":                       nil,
		"pesquisar kubernetes":                   nil,
		"o que eu tenho sobre isso":              nil,
		"??":                                     nil,
	} {
		var got []string
		if n := RelatedIdeas(projDir, repoDir, query); n != nil {
			got = n.IDs
		}
		if !slices.Equal(got, want) {
			t.Errorf("%q: %v, want %v", query, got, want)
		}
	}

	for i := 4; i <= 10; i++ {
		save(store.Idea{ID: fmt.Sprintf("I-%04d", i), Title: "Outbox pattern", State: domain.IdeaActive})
	}
	if n := RelatedIdeas(projDir, repoDir, "outbox pattern"); n == nil || len(n.IDs) != 5 || n.Total != 8 {
		t.Errorf("many ideas: %+v, want five ids of 8", n)
	}
}
