package cli

import (
	"slices"
	"strings"
	"testing"

	"github.com/henriquesakata/cerne/internal/domain"
	"github.com/henriquesakata/cerne/internal/store"
)

// F-0571 crit. 2, 4, 7: title and body are optional, the other flags apply and
// --informs adds to the idea; the idea shows resolved.
func TestNoteNewFromIdea(t *testing.T) {
	projDir, _, repoDir := setupProject(t)
	if out, err := execCerne(t, "idea", "new", "Pegadinha do cache", "--facet", "infra", "--component", "gitea", "--dir", projDir); err != nil {
		t.Fatalf("idea new: %v\n%s", err, out)
	}
	out, err := execCerne(t, "note", "new", "--from-idea", "I-0001", "--gist", "Cache expira em 5 min.", "--component", "kpack", "--dir", projDir)
	if err != nil {
		t.Fatalf("note new --from-idea: %v\n%s", err, out)
	}
	if !strings.Contains(out, "N-0001") || !strings.Contains(out, "I-0001") {
		t.Fatalf("output = %q, want both ids", out)
	}
	n, err := store.LoadNote(repoDir, "N-0001")
	if err != nil {
		t.Fatal(err)
	}
	if n.Title != "Pegadinha do cache" || n.Gist != "Cache expira em 5 min." ||
		!slices.Equal(n.Facets, []string{"infra"}) || !slices.Equal(n.Components, []string{"kpack"}) ||
		!slices.Contains(n.Informs, "I-0001") {
		t.Fatalf("note = %+v", n)
	}
	if i, _ := store.LoadIdea(repoDir, "I-0001"); i.State != domain.IdeaResolved {
		t.Fatalf("idea = %s", i.State)
	}
	shown, err := execCerne(t, "show", "I-0001", "--dir", projDir)
	if err != nil || !strings.Contains(shown, "resolved") || !strings.Contains(shown, "N-0001") {
		t.Fatalf("show = %q, %v; want resolved + N-0001", shown, err)
	}
	// F-0571 crit. 4: the idea names the note on its own line.
	if !strings.Contains(shown, "became note: N-0001\n") {
		t.Fatalf("show I-0001 = %q, want a 'became note: N-0001' line", shown)
	}
	// F-0571 crit. 3: the note names where it came from, in show and in JSON.
	noteShown, err := execCerne(t, "show", "N-0001", "--dir", projDir)
	if err != nil || !strings.Contains(noteShown, "from idea: I-0001\n") {
		t.Fatalf("show N-0001 = %q, %v; want 'from idea: I-0001'", noteShown, err)
	}
	for _, args := range [][]string{{"show", "N-0001", "--json"}, {"note", "show", "N-0001", "--json"}} {
		js, err := execCerne(t, append(args, "--dir", projDir)...)
		if err != nil || !strings.Contains(js, `"from_idea": "I-0001"`) {
			t.Fatalf("%v = %q, %v; want from_idea", args, js, err)
		}
	}
	if js, err := execCerne(t, "show", "I-0001", "--json", "--dir", projDir); err != nil || !strings.Contains(js, `"became_note": "N-0001"`) {
		t.Fatalf("show I-0001 --json = %q, %v", js, err)
	}
}

// F-0571 crit. 6: a refusal says why and leaves the idea active.
func TestNoteNewFromIdeaRefused(t *testing.T) {
	projDir, _, repoDir := setupProject(t)
	if _, err := execCerne(t, "note", "new", "--from-idea", "I-0009", "--dir", projDir); err == nil {
		t.Fatal("missing idea: want an error")
	}
	if _, err := execCerne(t, "idea", "new", "Uma ideia", "--dir", projDir); err != nil {
		t.Fatal(err)
	}
	if _, err := execCerne(t, "note", "new", "--from-idea", "I-0001", "--facet", "nope", "--dir", projDir); err == nil {
		t.Fatal("bad facet: want an error")
	}
	if i, _ := store.LoadIdea(repoDir, "I-0001"); i.State != domain.IdeaActive {
		t.Fatalf("idea = %s", i.State)
	}
	if notes, _ := store.LoadAllNotes(repoDir); len(notes) != 0 {
		t.Fatalf("notes = %d", len(notes))
	}
}
