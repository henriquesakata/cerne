package cli

import (
	"slices"
	"strings"
	"testing"

	"github.com/henriquesakata/cerne/internal/domain"
	"github.com/henriquesakata/cerne/internal/store"
)

// F-0530 crit. 5: `cerne note supersede <id> --reason` with a piped body
// corrects the note in one call: the successor keeps the title and the tags,
// the old note ends superseded by it, and the output names both ids.
func TestNoteSupersedeWithBody(t *testing.T) {
	projDir, origin, repoDir := setupProject(t)
	if out, err := execCerne(t, "note", "new", "Gate remoto exige procuração", "--facet", "process", "--component", "gates", "--dir", projDir); err != nil {
		t.Fatalf("note new: %v\n%s", err, out)
	}
	before := gitHead(t, origin)
	out, err := execCerneStdin(t, "Corpo corrigido.\n", "note", "supersede", "N-0001", "--reason", "corrigida", "--dir", projDir)
	if err != nil {
		t.Fatalf("note supersede: %v\n%s", err, out)
	}
	if !strings.Contains(out, "N-0002 created") || !strings.Contains(out, "N-0001: active → superseded") {
		t.Fatalf("output = %q, want the successor id and the transition", out)
	}
	old, _ := store.LoadNote(repoDir, "N-0001")
	succ, _ := store.LoadNote(repoDir, "N-0002")
	if old.State != domain.NoteSuperseded || old.SupersededBy != "N-0002" {
		t.Fatalf("old note = %+v, want superseded by N-0002", old)
	}
	if succ.Title != "Gate remoto exige procuração" || !slices.Equal(succ.Facets, []string{"process"}) || !slices.Equal(succ.Components, []string{"gates"}) {
		t.Fatalf("successor = %+v, want the old title and tags", succ)
	}
	if gitHead(t, origin) == before {
		t.Fatal("origin did not move")
	}
	// --title names the successor.
	if out, err := execCerneStdin(t, "Mais um ajuste.\n", "note", "supersede", "N-0002", "--reason", "r", "--title", "Gate remoto pede procuração assinada", "--dir", projDir); err != nil || !strings.Contains(out, "N-0003 created") {
		t.Fatalf("note supersede --title: %v\n%s", err, out)
	}
	if n, _ := store.LoadNote(repoDir, "N-0003"); n.Title != "Gate remoto pede procuração assinada" {
		t.Fatalf("successor title = %q", n.Title)
	}
}

// F-0530 crit. 5: a body with --by, and --title without a body, are refused
// before anything is written.
func TestNoteSupersedeBodyRefusals(t *testing.T) {
	projDir, origin, _ := setupProject(t)
	for _, title := range []string{"Primeira nota do teste", "Segunda nota sem relação"} {
		if out, err := execCerne(t, "note", "new", title, "--dir", projDir); err != nil {
			t.Fatalf("note new: %v\n%s", err, out)
		}
	}
	before := gitHead(t, origin)
	for _, c := range []struct {
		stdin string
		args  []string
		want  string
	}{
		{"Corpo novo.\n", []string{"--by", "N-0002"}, "--by"},
		{"", []string{"--title", "Outro título"}, "--title"},
	} {
		args := append([]string{"note", "supersede", "N-0001", "--reason", "r", "--dir", projDir}, c.args...)
		out, err := execCerneStdin(t, c.stdin, args...)
		if err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%v: err = %v, want a refusal naming %s\n%s", c.args, err, c.want, out)
		}
	}
	if gitHead(t, origin) != before {
		t.Fatal("a refusal moved the origin")
	}
}
