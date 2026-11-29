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
	// --title names the successor and --gist sets its one line, normalized.
	out2, err := execCerneStdin(t, "Mais um ajuste.\n", "note", "supersede", "N-0002", "--reason", "r", "--title", "Gate remoto pede procuração assinada",
		"--gist", " Peça a procuração  antes ", "--dir", projDir)
	if err != nil || !strings.Contains(out2, "N-0003 created") {
		t.Fatalf("note supersede --title --gist: %v\n%s", err, out2)
	}
	if n, _ := store.LoadNote(repoDir, "N-0003"); n.Title != "Gate remoto pede procuração assinada" || n.Gist != "Peça a procuração antes" {
		t.Fatalf("successor = %+v, want the given title and the normalized gist", n)
	}
	// A correction without --gist of a note that had one.
	out3, err := execCerneStdin(t, "Terceira versão.\n", "note", "supersede", "N-0003", "--reason", "r", "--dir", projDir)
	if err != nil {
		t.Fatalf("note supersede: %v\n%s", err, out3)
	}
	// F-0530 crit. 5: each output says what the successor carries, so the
	// client needs no show to check it (Gauntlet round 1).
	for _, c := range []struct{ out, line string }{
		{out, "  N-0002 inherits from N-0001: facets process · components gates · informs — · when —; gist: none\n"},
		{out2, "  N-0003 inherits from N-0002: facets process · components gates · informs — · when —; gist: Peça a procuração antes\n"},
		{out3, "  N-0004 inherits from N-0003: facets process · components gates · informs — · when —; gist: none (N-0003 had one; set it with --gist, or gist through MCP)\n"},
	} {
		if !strings.Contains(c.out, c.line) {
			t.Errorf("output lacks %q:\n%s", c.line, c.out)
		}
	}
}

// F-0530 crit. 5: a body with --by, --title or --gist without a body, and a
// blank --gist are refused before anything is written.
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
		{"", []string{"--gist", "Faça assim"}, "--gist"},
		{"Corpo novo.\n", []string{"--gist", "  "}, "empty gist"},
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
