package cli

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/henriquesakata/cerne/internal/domain"
	"github.com/henriquesakata/cerne/internal/store"
)

// newNote writes a note of the project by the command, with its body.
func (p linkedProj) newNote(t *testing.T, title, body string, args ...string) {
	t.Helper()
	f := filepath.Join(t.TempDir(), "body.md")
	if err := os.WriteFile(f, []byte("# "+title+"\n\n"+body+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	p.ok(t, append([]string{"note", "new", title, "--file", f}, args...)...)
}

// baseNote publishes one more note of the base.
func (p linkedProj) baseNote(t *testing.T, n store.Note) {
	t.Helper()
	n.CreatedAt = time.Now()
	if n.State == "" {
		n.State = domain.NoteActive
	}
	p.save(t, func() error { return store.SaveNote(p.repo, n) },
		writeIn(p.repo, "content/notes/"+n.ID+".md", "# "+n.Title+"\n\nbody\n"))
}

// snapshot is what a write to a base must leave alone in the project.
func (p linkedProj) snapshot(t *testing.T) string {
	t.Helper()
	var b strings.Builder
	for _, root := range []string{filepath.Join(p.dir, "docs.lock"), filepath.Join(p.dir, ".docs"), filepath.Join(p.dir, ".cernerc")} {
		_ = filepath.WalkDir(root, func(path string, d os.DirEntry, err error) error {
			if err == nil && !d.IsDir() {
				data, _ := os.ReadFile(path)
				b.WriteString(path + "\n" + string(data))
			}
			return nil
		})
	}
	b.WriteString(runGit(t, p.dir, "status", "--porcelain", "--branch"))
	b.WriteString(runGit(t, p.repo, "rev-parse", "HEAD"))
	return b.String()
}

// F-0767 crit. 4, 7: the table says, for each note, what would happen, the
// closest note of the base, what stays behind, what only this project can open
// and every refusal at once; --dry-run writes nothing and an agent may run it.
func TestPromoteTableSaysEverything(t *testing.T) {
	reader, plat := promoteFixture(t)
	plat.baseNote(t, store.Note{ID: "N-0002", Title: "every command line has a timeout", Components: []string{"gitea"}})
	for _, f := range []string{"scripts/run.sh", "shot.png"} {
		if err := writeIn(reader.dir, f, "x")(); err != nil {
			t.Fatal(err)
		}
	}
	reader.newNote(t, "a rule that serves all",
		"See F-0009, plat:N-0001, scripts/run.sh and ![screen](assets/shot.png). Not https://example.com/a.md.",
		"--when", "bash:git push", "--component", "giteas")
	reader.newNote(t, "every command line has a timeout", "Always.")

	t.Setenv("CERNE_ACTOR", "agent:test")
	before, head := reader.snapshot(t), plat.head(t)
	out := reader.ok(t, "note", "promote", "N-0002", "N-0003", "N-0099", "--to", "plat", "--dry-run")
	for _, want := range []string{
		"N-0002  a rule that serves all",
		"in plat: create a new note",
		"closest there: none the duplicate guard finds",
		"here: stays in force as one line pointing there (it has triggers)",
		"does not go: trigger bash:git push",
		"only in this project: F-0009 · plat:N-0001 · assets/shot.png · scripts/run.sh",
		`refused: component "giteas" is close to "gitea" of plat: --force creates the note with it anyway (--force passes it)`,
		"closest there: plat:N-0002  every command line has a timeout",
		"here: retired, with the address of the base's note",
		"refused: similar to plat:N-0002 (every command line has a timeout): point at it with --as plat:N-0002, or create this one anyway with --force (--force passes it)",
		"refused: no such note in this project",
		"Nothing was written (--dry-run).",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("table lacks %q:\n%s", want, out)
		}
	}
	if reader.snapshot(t) != before || plat.head(t) != head {
		t.Error("--dry-run wrote")
	}
}

// F-0767 crit. 8: a note with an erratum is not promoted, and the table says
// how to fix it, together with the other reasons.
func TestPromoteRefusesAnErratum(t *testing.T) {
	reader, _ := promoteFixture(t)
	reader.ok(t, "note", "errata", "N-0001", "the opposite is true")
	reader.ok(t, "note", "candidate", "N-0001", "--for", "plat")
	out := reader.ok(t, "note", "promote", "N-0001", "--to", "plat", "--dry-run")
	if !strings.Contains(out, "refused: it has an erratum") || !strings.Contains(out, "cerne note supersede N-0001 with --file and --reason") {
		t.Fatalf("table:\n%s", out)
	}
}

// F-0767 crit. 4: a glossary term the base already has is refused and --force
// does not pass it.
func TestPromoteRefusesARepeatedGlossaryTerm(t *testing.T) {
	reader, plat := promoteFixture(t)
	plat.baseNote(t, store.Note{ID: "N-0002", Title: "shipment", Components: []string{"glossary"}})
	reader.newNote(t, "shipment", "A thing sent.", "--component", "glossary", "--force")
	out := reader.ok(t, "note", "promote", "N-0002", "--to", "plat", "--dry-run", "--force")
	if !strings.Contains(out, `refused: the glossary of plat already has the term "shipment" (plat:N-0002)`) || strings.Contains(out, "plat:N-0002 (--force passes it)") {
		t.Fatalf("table:\n%s", out)
	}
}
