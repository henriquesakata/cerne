package app

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/henriquesakata/cerne/internal/domain"
	"github.com/henriquesakata/cerne/internal/lint"
	"github.com/henriquesakata/cerne/internal/store"
)

func ideaForNote(t *testing.T) (repoDir, projDir string, i store.Idea) {
	t.Helper()
	repoDir, projDir, _ = newFeatureBackend(t)
	i, err := CreateIdea(repoDir, projDir, "Pegadinha do cache", "O cache expira em 5 min.", []string{"infra"}, []string{"gitea"}, "", false)
	if err != nil {
		t.Fatal(err)
	}
	return repoDir, projDir, i
}

func commits(t *testing.T, dir string) int {
	t.Helper()
	out, err := exec.Command("git", "-C", dir, "rev-list", "--count", "HEAD").Output()
	if err != nil {
		t.Fatal(err)
	}
	n, _ := strconv.Atoi(strings.TrimSpace(string(out)))
	return n
}

// F-0571 crit. 1, 3, 4, 5, 7, 9: the note inherits, the idea resolves, sources follow, one commit.
func TestNoteFromIdeaInherits(t *testing.T) {
	repoDir, projDir, i := ideaForNote(t)
	ref, _ := CreateExternalReference(repoDir, projDir, "Fonte", "http://a", "c", []string{i.ID}, nil, nil, false, false)
	dec, err := CreateDecision(repoDir, projDir, "Uma decisao", "corpo", []string{i.ID}, nil, nil, false)
	if err != nil {
		t.Fatal(err)
	}
	before := commits(t, repoDir)
	gotI, n, err := NoteFromIdea(repoDir, projDir, i.ID, NoteFromIdeaOptions{Informs: []string{dec.ID}})
	if err != nil {
		t.Fatalf("NoteFromIdea: %v", err)
	}
	if got := commits(t, repoDir) - before; got != 1 {
		t.Fatalf("commits = %d, want 1", got)
	}
	if n.State != domain.NoteActive || n.Title != i.Title || !slices.Equal(n.Facets, []string{"infra"}) || !slices.Equal(n.Components, []string{"gitea"}) {
		t.Fatalf("note = %+v", n)
	}
	if !slices.Contains(n.Informs, i.ID) || !slices.Contains(n.Informs, dec.ID) {
		t.Fatalf("informs = %v, want idea + decision", n.Informs)
	}
	// F-0571 crit. 3: a named back-link, apart from informs.
	if loaded, _ := store.LoadNote(repoDir, n.ID); n.FromIdea != i.ID || loaded.FromIdea != i.ID {
		t.Fatalf("from_idea = %q / %q, want %s", n.FromIdea, loaded.FromIdea, i.ID)
	}
	body, _ := store.LoadNoteContent(repoDir, n.ID)
	want := "**Origem:** ideia [[" + i.ID + "]] (capturada em " + i.CreatedAt.Format("2006-01-02") + ")"
	if !strings.Contains(body, want) || !strings.Contains(body, "O cache expira em 5 min.") {
		t.Fatalf("body = %q", body)
	}
	if gotI.State != domain.IdeaResolved {
		t.Fatalf("idea state = %s", gotI.State)
	}
	_, payloads := ideaEvents(t, repoDir, i.ID)
	last := payloads[len(payloads)-1]
	if last["note"] != n.ID || last["reason"] != "virou nota "+n.ID {
		t.Fatalf("resolve payload = %v", last)
	}
	r, _ := store.LoadReference(repoDir, ref.ID)
	d, _ := store.LoadDecision(repoDir, dec.ID)
	if !slices.Contains(r.Informs, n.ID) || !slices.Contains(r.Informs, i.ID) || !slices.Contains(d.Informs, n.ID) || !slices.Contains(d.Informs, i.ID) {
		t.Fatalf("ref %v dec %v", r.Informs, d.Informs)
	}
	fs, err := lint.Run(repoDir)
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range fs {
		if f.Rule == lint.RuleStaleNote || f.Rule == lint.RuleBrokenLink {
			t.Fatalf("lint finding %+v", f)
		}
	}
}

// F-0571 crit. 2: an override replaces only its axis.
func TestNoteFromIdeaOverridesPerAxis(t *testing.T) {
	repoDir, projDir, i := ideaForNote(t)
	_, n, err := NoteFromIdea(repoDir, projDir, i.ID, NoteFromIdeaOptions{Title: "Outro titulo", Body: "reescrito", Facets: []string{"code"}, SetFacets: true})
	if err != nil {
		t.Fatal(err)
	}
	body, _ := store.LoadNoteContent(repoDir, n.ID)
	if n.Title != "Outro titulo" || !slices.Equal(n.Facets, []string{"code"}) || !slices.Equal(n.Components, []string{"gitea"}) ||
		!strings.Contains(body, "reescrito") || strings.Contains(body, "expira") {
		t.Fatalf("note %+v body %q", n, body)
	}
}

// F-0571 crit. 6: a refusal writes nothing, not even the idea move.
func TestNoteFromIdeaRefusesWritingNothing(t *testing.T) {
	repoDir, projDir, i := ideaForNote(t)
	before := commits(t, repoDir)
	for name, o := range map[string]NoteFromIdeaOptions{
		"bad facet": {Facets: []string{"nope"}, SetFacets: true},
		"bad when":  {When: []string{"bogus"}},
		"bad gist":  {Gist: strings.Repeat("x", 400)},
	} {
		if _, _, err := NoteFromIdea(repoDir, projDir, i.ID, o); err == nil || err.Error() == "not implemented" {
			t.Fatalf("%s: err = %v, want a validation error", name, err)
		}
	}
	if _, _, err := NoteFromIdea(repoDir, projDir, "I-9999", NoteFromIdeaOptions{}); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("missing idea err = %v", err)
	}
	if commits(t, repoDir) != before {
		t.Fatal("a refusal committed")
	}
	if got, _ := store.LoadIdea(repoDir, i.ID); got.State != domain.IdeaActive {
		t.Fatalf("idea = %s", got.State)
	}
	if notes, _ := store.LoadAllNotes(repoDir); len(notes) != 0 {
		t.Fatalf("notes = %d", len(notes))
	}
	if _, _, err := NoteFromIdea(repoDir, projDir, i.ID, NoteFromIdeaOptions{}); err != nil {
		t.Fatal(err)
	}
	if _, _, err := NoteFromIdea(repoDir, projDir, i.ID, NoteFromIdeaOptions{}); !errors.Is(err, ErrIdeaNotActive) {
		t.Fatalf("resolved idea err = %v, want ErrIdeaNotActive", err)
	}
	d, _ := CreateIdea(repoDir, projDir, "Descartada", "", nil, nil, "", false)
	if _, err := DropIdea(repoDir, projDir, d.ID, ""); err != nil {
		t.Fatal(err)
	}
	if _, _, err := NoteFromIdea(repoDir, projDir, d.ID, NoteFromIdeaOptions{}); !errors.Is(err, ErrIdeaNotActive) {
		t.Fatalf("dropped idea err = %v", err)
	}
	p, _ := CreateIdea(repoDir, projDir, "Promovida", "", nil, nil, "", false)
	if _, _, err := PromoteIdea(repoDir, projDir, p.ID, PromoteOptions{}); err != nil {
		t.Fatal(err)
	}
	if _, _, err := NoteFromIdea(repoDir, projDir, p.ID, NoteFromIdeaOptions{}); !errors.Is(err, ErrIdeaNotActive) {
		t.Fatalf("promoted idea err = %v", err)
	}
}

// F-0571 crit. 6: the duplicate guard refuses with the idea untouched.
func TestNoteFromIdeaDuplicateGuard(t *testing.T) {
	repoDir, projDir, i := ideaForNote(t)
	if _, err := CreateNote(repoDir, projDir, i.Title, "x", nil, nil, nil, nil, "", nil, false, false); err != nil {
		t.Fatal(err)
	}
	if _, _, err := NoteFromIdea(repoDir, projDir, i.ID, NoteFromIdeaOptions{}); err == nil || err.Error() == "not implemented" {
		t.Fatalf("err = %v, want duplicate refusal", err)
	}
	if got, _ := store.LoadIdea(repoDir, i.ID); got.State != domain.IdeaActive {
		t.Fatalf("idea = %s", got.State)
	}
}

// F-0571 crit. 6: a failure AFTER the note id is minted (carrying a linked
// reference whose directory cannot be written) leaves nothing behind.
func TestNoteFromIdeaFailureAfterMintWritesNothing(t *testing.T) {
	repoDir, projDir, i := ideaForNote(t)
	if _, err := CreateExternalReference(repoDir, projDir, "Fonte", "http://a", "c", []string{i.ID}, nil, nil, false, false); err != nil {
		t.Fatal(err)
	}
	before := commits(t, repoDir)
	dir := filepath.Join(repoDir, "entities", "references")
	if err := os.Chmod(dir, 0o555); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(dir, 0o755) })
	if _, _, err := NoteFromIdea(repoDir, projDir, i.ID, NoteFromIdeaOptions{}); err == nil {
		t.Skip("directory permissions are not enforced here")
	}
	if got := commits(t, repoDir); got != before {
		t.Fatalf("commits = %d, want %d", got, before)
	}
	if notes, _ := store.LoadAllNotes(repoDir); len(notes) != 0 {
		t.Fatalf("notes = %d, want 0", len(notes))
	}
	if got, _ := store.LoadIdea(repoDir, i.ID); got.State != domain.IdeaActive || got.BecameNote != "" {
		t.Fatalf("idea = %+v, want untouched", got)
	}
}

// F-0571 crit. 2: an axis passed empty clears it, as idea promote does.
func TestNoteFromIdeaEmptyFacetClearsTheAxis(t *testing.T) {
	repoDir, projDir, i := ideaForNote(t)
	_, n, err := NoteFromIdea(repoDir, projDir, i.ID, NoteFromIdeaOptions{SetFacets: true})
	if err != nil {
		t.Fatal(err)
	}
	if len(n.Facets) != 0 || !slices.Equal(n.Components, []string{"gitea"}) {
		t.Fatalf("note facets %v components %v, want none and [gitea]", n.Facets, n.Components)
	}
}
