package cli

import (
	"strings"
	"testing"

	"github.com/henriquesakata/cerne/internal/domain"
	"github.com/henriquesakata/cerne/internal/store"
)

// F-0574 crit. 1, 4: `cerne note merge` replaces the notes by one the caller
// wrote, and show lists what the new note replaced.
func TestNoteMerge(t *testing.T) {
	projDir, origin, repoDir := setupProject(t)
	for _, a := range [][]string{
		{"Gate remoto exige procuração", "--facet", "process", "--component", "gates"},
		{"Cache de índice reconstruído", "--facet", "code", "--component", "index"},
	} {
		if out, err := execCerne(t, append(append([]string{"note", "new"}, a...), "--dir", projDir)...); err != nil {
			t.Fatalf("note new: %v\n%s", err, out)
		}
	}
	before := gitHead(t, origin)
	out, err := execCerneStdin(t, "# Gate e índice\n\nCorpo fundido.\n", "note", "merge", "N-0001", "N-0002", "--reason", "mesmo assunto", "--dir", projDir)
	if err != nil {
		t.Fatalf("note merge: %v\n%s", err, out)
	}
	if !strings.Contains(out, "N-0003 created") || !strings.Contains(out, "N-0001, N-0002") {
		t.Fatalf("output = %q", out)
	}
	for _, id := range []string{"N-0001", "N-0002"} {
		if n, _ := store.LoadNote(repoDir, id); n.State != domain.NoteSuperseded || n.SupersededBy != "N-0003" {
			t.Fatalf("%s = %+v", id, n)
		}
	}
	shown, err := execCerne(t, "show", "N-0003", "--dir", projDir)
	if err != nil || !strings.Contains(shown, "\nsupersedes: N-0001, N-0002") {
		t.Fatalf("show = %q (%v)", shown, err)
	}
	if gitHead(t, origin) == before {
		t.Fatal("origin did not move")
	}
}

// F-0574 crit. 5: refusals write nothing.
func TestNoteMergeRefusals(t *testing.T) {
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
		{"", []string{"N-0001", "N-0002", "--reason", "r"}, "body"},
		{"corpo\n", []string{"N-0001", "N-0002"}, "--reason"},
		{"corpo\n", []string{"N-0001", "--reason", "r"}, "arg"},
		{"corpo\n", []string{"N-0001", "N-0009", "--reason", "r"}, "not found"},
	} {
		args := append(append([]string{"note", "merge"}, c.args...), "--dir", projDir)
		out, err := execCerneStdin(t, c.stdin, args...)
		if err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%v: err = %v, want %q\n%s", c.args, err, c.want, out)
		}
	}
	if gitHead(t, origin) != before {
		t.Fatal("a refusal moved the origin")
	}
}
