package cli

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/henriquesakata/cerne/internal/app"
	"github.com/henriquesakata/cerne/internal/domain"
	"github.com/henriquesakata/cerne/internal/gitback"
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
	// refused: why, and what helps to choose
	for _, want := range []string{
		"N-0002  a rule that serves all\n  refused: component \"giteas\" is close to \"gitea\" of plat: give the note here the word of plat (cerne note retag N-0002 --component gitea --force), or create it with this one with --force (--force passes it)",
		"closest there: plat:N-0001  platform rule (by its words)",
		"ids that are not the base's, written as: origin:F-0009\n",
		"only in this project: assets/shot.png · scripts/run.sh",
		"refused: similar to plat:N-0002 (every command line has a timeout): point at it with --as plat:N-0002, or create this one anyway with --force (--force passes it)",
		"closest there: plat:N-0002  every command line has a timeout",
		"refused: no such note in this project",
		"Nothing was written (--dry-run).",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("table lacks %q:\n%s", want, out)
		}
	}
	// taken: what would happen
	forced := reader.ok(t, "note", "promote", "N-0002", "N-0003", "--to", "plat", "--dry-run", "--force")
	for _, want := range []string{
		"in plat: create a new note",
		"here: stays in force as one line pointing there (it has triggers)",
		"does not go: trigger bash:git push",
		"here: retired, with the address of the base's note",
		"passed by --force: similar to plat:N-0002",
	} {
		if !strings.Contains(forced, want) {
			t.Errorf("table lacks %q:\n%s", want, forced)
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

// baseNotes is what the base's server holds, read from a fresh clone.
func (p linkedProj) baseNotes(t *testing.T) (string, []store.Note) {
	t.Helper()
	dir := filepath.Join(t.TempDir(), "see")
	if err := gitback.Clone(p.origin, dir); err != nil {
		t.Fatal(err)
	}
	notes, err := store.LoadAllNotes(dir)
	if err != nil {
		t.Fatal(err)
	}
	return dir, notes
}

// F-0767 crit. 6, 10: the base's note takes what says the rule and where it came
// from, is in force, and the project's note is retired with its address, shown
// under today's name of the base. Repeating does nothing.
func TestPromoteCreatesAndRetires(t *testing.T) {
	reader, plat := promoteFixture(t)
	reader.newNote(t, "a rule that serves all", "Do it always.", "--component", "ops", "--facet", "process",
		"--gist", "do it", "--question", "how do I do it?", "--informs", "N-0001", "--candidate-for", "plat")
	out := reader.ok(t, "note", "promote", "N-0002", "--to", "plat", "--yes")
	if !strings.Contains(out, "N-0002 → plat:N-0002: created in plat; retired here") {
		t.Fatalf("promote:\n%s", out)
	}
	dir, notes := plat.baseNotes(t)
	if len(notes) != 2 {
		t.Fatalf("base holds %d notes", len(notes))
	}
	b := notes[1]
	body, _ := store.LoadNoteContent(dir, b.ID)
	if b.Title != "a rule that serves all" || b.State != domain.NoteActive || b.Gist != "do it" || len(b.Questions) != 1 ||
		len(b.Facets) != 1 || len(b.Components) != 1 || len(b.Informs)+len(b.When)+len(b.Forbid) != 0 || b.ByAgent ||
		!strings.Contains(body, "Do it always.") || strings.Count(body, "cerne_id") != 1 {
		t.Fatalf("base note %+v\n%s", b, body)
	}
	if b.Origin == nil || b.Origin.ID != "N-0002" || filepath.Base(b.Origin.Backend) != filepath.Base(reader.origin) {
		t.Fatalf("origin %+v", b.Origin)
	}
	n := reader.note(t, "N-0002")
	if n.State != domain.NoteSuperseded || n.PromotedTo == nil || n.PromotedTo.ID != "N-0002" || n.CandidateFor != nil {
		t.Fatalf("project note %+v", n)
	}
	for _, args := range [][]string{{"show", "N-0002"}, {"note", "show", "N-0002"}} {
		if out := reader.ok(t, args...); !strings.Contains(out, "promoted to: plat:N-0002\n") {
			t.Fatalf("%v:\n%s", args, out)
		}
	}
	head := plat.head(t)
	out = reader.ok(t, "note", "promote", "N-0002", "--to", "plat", "--yes")
	if !strings.Contains(out, "N-0002: already promoted as plat:N-0002: nothing to do") || plat.head(t) != head {
		t.Fatalf("repeat:\n%s", out)
	}
}

// F-0767 crit. 10: show finds today's name of the base by the address: renamed,
// unlinked, and two names for one address on two branches.
func TestPromoteShowFindsTodaysName(t *testing.T) {
	reader, plat := promoteFixture(t)
	reader.ok(t, "note", "promote", "N-0001", "--to", "plat", "--yes")
	path := filepath.Join(reader.dir, ".cernerc")
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	head, _, _ := strings.Cut(string(data), "\n[knowledge]")
	row := func(name, branch string) string {
		return "{name = \"" + name + "\", backend = \"" + filepath.ToSlash(plat.origin) + "\", branch = \"" + branch + "\"}"
	}
	link := func(rows ...string) {
		text := head
		if len(rows) > 0 {
			text += "\n[knowledge]\nbases = [" + strings.Join(rows, ", ") + "]\n"
		}
		if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	for want, rows := range map[string][]string{
		"promoted to: core:N-0002\n": {row("other", "next"), row("core", "main")},
		"promoted to: N-0002 of ":    nil,
	} {
		link(rows...)
		if out := reader.ok(t, "show", "N-0001"); !strings.Contains(out, want) {
			t.Errorf("want %q:\n%s", want, out)
		}
	}
}

// withoutHeader drops the frontmatter of a note's document.
func withoutHeader(doc string) string {
	_, body, _ := strings.Cut(strings.TrimPrefix(doc, "---\n"), "\n---\n")
	return body
}

// F-0767 crit. 9: a note with a trigger or a forbidden word stays in force with
// them, its text one line pointing at the base's rule, and both still fire.
func TestPromoteKeepsWhatWarns(t *testing.T) {
	reader, plat := promoteFixture(t)
	reader.newNote(t, "shipment", "A thing sent.", "--component", "glossary", "--forbid", "parcel", "--when", "bash:git push")
	out := reader.ok(t, "note", "promote", "N-0002", "--to", "plat", "--yes")
	if !strings.Contains(out, "N-0002 → plat:N-0002: created in plat; kept here as one line pointing there") {
		t.Fatalf("promote:\n%s", out)
	}
	n := reader.note(t, "N-0002")
	body, _ := store.LoadNoteContent(reader.repo, "N-0002")
	if n.State != domain.NoteActive || n.PromotedTo == nil || len(n.When) != 1 || len(n.Forbid) != 1 ||
		strings.TrimSpace(withoutHeader(body)) != "This rule now lives in plat:N-0002: shipment." {
		t.Fatalf("%+v\n%q", n, body)
	}
	hook, err := execCerneStdin(t, bashJSON(t, "sess-p", reader.dir, "git push origin x"), "hook", "tool-notes", "--format", "claude")
	if err != nil || !strings.Contains(hook, "N-0002 — shipment") {
		t.Fatalf("the trigger no longer fires (%v): %s", err, hook)
	}
	reader.newNote(t, "a note that says the word", "Send the parcel.")
	if out, _, _ := reader.run(t, "lint"); !strings.Contains(out, `uses "parcel"`) {
		t.Fatalf("the forbidden word no longer warns:\n%s", out)
	}
	if out := reader.ok(t, "note", "promote", "N-0002", "--to", "plat", "--yes"); !strings.Contains(out, "nothing to do") {
		t.Fatalf("repeat:\n%s", out)
	}
	if _, notes := plat.baseNotes(t); len(notes) != 2 || len(notes[1].Forbid) != 0 {
		t.Fatalf("base %+v", notes)
	}
}

// F-0767 crit. 5, 13: --as points at a note of the base and writes nothing
// there; a base id is still refused as anything else.
func TestPromoteAsPointsAndWritesNothingInTheBase(t *testing.T) {
	reader, plat := promoteFixture(t)
	head := plat.head(t)
	for _, args := range [][]string{
		{"note", "promote", "plat:N-0001", "--to", "plat", "--yes"},
		{"note", "promote", "N-0001", "--to", "plat", "--as", "plat:N-0099", "--yes"},
		{"note", "promote", "N-0001", "--to", "plat", "--as", "N-0001", "--yes"},
		{"note", "promote", "N-0001", "N-0002", "--to", "plat", "--as", "plat:N-0001", "--yes"},
	} {
		if out, _, err := reader.run(t, args...); err == nil {
			t.Errorf("%v passed:\n%s", args, out)
		}
	}
	out := reader.ok(t, "note", "promote", "N-0001", "--to", "plat", "--as", "plat:N-0001", "--yes")
	if !strings.Contains(out, "N-0001 → plat:N-0001: points at the note of plat; retired here") || plat.head(t) != head {
		t.Fatalf("--as:\n%s", out)
	}
	if n := reader.note(t, "N-0001"); n.PromotedTo == nil || n.PromotedTo.ID != "N-0001" {
		t.Fatalf("%+v", n)
	}
}

// F-0767 crit. 4: an agent may not promote, and is told what it can do; without
// a terminal and without --yes nothing is written; "n" cancels.
func TestPromoteIsAPersonsAct(t *testing.T) {
	reader, plat := promoteFixture(t)
	before, head := reader.snapshot(t), plat.head(t)
	same := func(what string) {
		t.Helper()
		if reader.snapshot(t) != before || plat.head(t) != head {
			t.Fatalf("%s wrote", what)
		}
	}
	t.Setenv("CERNE_ACTOR", "agent:test")
	_, _, err := reader.run(t, "note", "promote", "N-0001", "--to", "plat", "--yes")
	if !errors.Is(err, app.ErrHumanGate) || !strings.Contains(err.Error(), "cerne note candidate N-0001 --for plat") ||
		!strings.Contains(err.Error(), "cerne note promote N-0001 --to plat --dry-run") {
		t.Fatalf("agent: %v", err)
	}
	same("an agent")
	t.Setenv("CERNE_ACTOR", "")
	out, _, err := reader.run(t, "note", "promote", "N-0001", "--to", "plat")
	if err == nil || !strings.Contains(out, "in plat: create a new note") || !strings.Contains(err.Error(), "--yes") {
		t.Fatalf("no terminal: %v\n%s", err, out)
	}
	same("no terminal")
	prev := promoteInteractive
	defer func() { promoteInteractive = prev }()
	promoteInteractive = func(io.Reader) bool { return true }
	out, err = execCerneStdin(t, "n\n", "note", "promote", "N-0001", "--to", "plat", "--dir", reader.dir)
	if err != nil || !strings.Contains(out, "Cancelled. Nothing was written.") {
		t.Fatalf("n: %v\n%s", err, out)
	}
	same("a no")
	out, err = execCerneStdin(t, "y\n", "note", "promote", "N-0001", "--to", "plat", "--dir", reader.dir)
	if err != nil || !strings.Contains(out, "created in plat") {
		t.Fatalf("y: %v\n%s", err, out)
	}
}

// F-0767 crit. 12: a base that refuses the write changes nothing in the project,
// and the message says so. crit. 13: nothing of the project moved.
func TestPromoteWithoutWriteAccessChangesNothing(t *testing.T) {
	reader, plat := promoteFixture(t)
	reject(t, plat.origin)
	before, head := reader.snapshot(t), plat.head(t)
	_, errOut, err := reader.run(t, "note", "promote", "N-0001", "--to", "plat", "--yes")
	if !errors.Is(err, app.ErrBaseWrite) || !strings.Contains(err.Error(), "nothing changed in this project") {
		t.Fatalf("%v\n%s", err, errOut)
	}
	if reader.snapshot(t) != before || plat.head(t) != head {
		t.Fatal("something changed")
	}
}

func reject(t *testing.T, origin string) (allow func()) {
	t.Helper()
	hook := filepath.Join(origin, "hooks", "pre-receive")
	if err := os.MkdirAll(filepath.Dir(hook), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(hook, []byte("#!/bin/sh\nexit 1\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	return func() {
		if err := os.Remove(hook); err != nil {
			t.Fatal(err)
		}
	}
}

// F-0767 crit. 11: the base's note is published and the end in the project
// fails: repeating, on another machine with another clone of the project,
// finishes it without a second note.
func TestPromoteRepeatFinishesOnAnotherMachine(t *testing.T) {
	reader, plat := promoteFixture(t)
	allow := reject(t, reader.origin)
	if out, _, err := reader.run(t, "note", "promote", "N-0001", "--to", "plat", "--yes"); err == nil {
		t.Fatalf("the end in the project passed:\n%s", out)
	}
	if _, notes := plat.baseNotes(t); len(notes) != 2 {
		t.Fatalf("base %+v", notes)
	}
	allow()

	cernerc, err := os.ReadFile(filepath.Join(reader.dir, ".cernerc"))
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("CERNE_CACHE_DIR", t.TempDir())
	other := linkedProj{name: "reader", dir: t.TempDir(), origin: reader.origin, repo: filepath.Join(os.Getenv("CERNE_CACHE_DIR"), "reader", "repo")}
	if err := os.WriteFile(filepath.Join(other.dir, ".cernerc"), cernerc, 0o644); err != nil {
		t.Fatal(err)
	}
	other.ok(t, "pull")
	out := other.ok(t, "note", "promote", "N-0001", "--to", "plat", "--yes")
	if !strings.Contains(out, "already created as plat:N-0002") || !strings.Contains(out, "N-0001 → plat:N-0002") {
		t.Fatalf("repeat:\n%s", out)
	}
	if _, notes := plat.baseNotes(t); len(notes) != 2 {
		t.Fatalf("a second note: %+v", notes)
	}
	if other.note(t, "N-0001").State != domain.NoteSuperseded {
		t.Fatal("not finished")
	}
}

// F-0767 crit. 4, 11: what the person saw is what is written. A similar note
// that reached the base, or a note that changed, after the table is refused and
// the others go on; the check runs again on the tip the write sees.
func TestPromoteRefusesWhatTheTableDidNotShow(t *testing.T) {
	reader, plat := promoteFixture(t)
	reader.newNote(t, "every command line has a timeout", "Always.")
	reader.newNote(t, "a rule that serves all", "Do it.")
	seen, err := app.PromoteRows(reader.repo, reader.dir, []app.PromoteNote{{ID: "N-0001", Force: true}, {ID: "N-0002", Force: true}, {ID: "N-0003", Force: true}}, "plat")
	if err != nil {
		t.Fatal(err)
	}
	plat.baseNote(t, store.Note{ID: "N-0002", Title: "every command line has a timeout"})
	body := "# reader rule\n\nchanged\n"
	reader.save(t, writeIn(reader.repo, "content/notes/N-0001.md", body))
	got, err := app.Promote(reader.repo, reader.dir, seen)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 3 || got[0].Err == nil || got[1].Err == nil || got[2].Err != nil || got[2].Target != "plat:N-0003" {
		t.Fatalf("%+v", got)
	}
	if !errors.Is(got[1].Err, app.ErrPromoteChanged) || !strings.Contains(got[1].Err.Error(), "plat:N-0002") {
		t.Fatalf("similar: %v", got[1].Err)
	}
	if _, notes := plat.baseNotes(t); len(notes) != 3 {
		t.Fatalf("base %+v", notes)
	}
}

// F-0767 crit. 4: what will happen to the note here is part of what was seen:
// one that gained a trigger would stay instead of being retired.
func TestPromoteRefusesANoteThatNowWarns(t *testing.T) {
	reader, plat := promoteFixture(t)
	reader.newNote(t, "a rule that serves all", "Do it.")
	seen, err := app.PromoteRows(reader.repo, reader.dir, []app.PromoteNote{{ID: "N-0002"}}, "plat")
	if err != nil {
		t.Fatal(err)
	}
	n := reader.note(t, "N-0002")
	n.When = []string{"bash:git push"}
	reader.save(t, func() error { return store.SaveNote(reader.repo, n) })
	got, err := app.Promote(reader.repo, reader.dir, seen)
	if err != nil || len(got) != 1 || !errors.Is(got[0].Err, app.ErrPromoteChanged) {
		t.Fatalf("%v %+v", err, got)
	}
	if _, notes := plat.baseNotes(t); len(notes) != 1 {
		t.Fatalf("base %+v", notes)
	}
}

// F-0767 crit. 11: the end fails after the base took the note and the project's
// note is then edited: finishing would retire a text that is in force nowhere.
func TestPromoteFinishRefusesAnEditedNote(t *testing.T) {
	reader, _ := promoteFixture(t)
	reader.newNote(t, "a rule that serves all", "Do it.")
	allow := reject(t, reader.origin)
	if out, _, err := reader.run(t, "note", "promote", "N-0002", "--to", "plat", "--yes"); err == nil {
		t.Fatalf("the end in the project passed:\n%s", out)
	}
	allow()
	reader.save(t, writeIn(reader.repo, "content/notes/N-0002.md", "# a rule that serves all\n\nDo it twice.\n"))

	out, _, err := reader.run(t, "note", "promote", "N-0002", "--to", "plat", "--yes")
	if err == nil || !strings.Contains(out, "plat:N-0002 was already created from this note and the two differ (text)") ||
		!strings.Contains(out, "--as plat:N-0002") {
		t.Fatalf("finish over an edit: %v\n%s", err, out)
	}
	if reader.note(t, "N-0002").State != domain.NoteActive {
		t.Fatal("the edited note was retired")
	}
	reader.ok(t, "note", "promote", "N-0002", "--to", "plat", "--as", "plat:N-0002", "--yes")
	if reader.note(t, "N-0002").State != domain.NoteSuperseded {
		t.Fatal("--as did not finish")
	}
}

// F-0767 crit. 4: the same rule under another title is shown as the closest by
// its words; it informs and refuses nothing.
func TestPromoteTableShowsTheClosestByItsWords(t *testing.T) {
	reader, plat := promoteFixture(t)
	plat.save(t, func() error {
		return store.SaveNote(plat.repo, store.Note{ID: "N-0002", Title: "network calls carry a deadline", State: domain.NoteActive, CreatedAt: time.Now()})
	}, writeIn(plat.repo, "content/notes/N-0002.md", "# network calls carry a deadline\n\nEvery curl and git command in a script gets a timeout.\n"))
	reader.newNote(t, "every command line has a timeout", "A curl or git command without one hangs the script.")
	out := reader.ok(t, "note", "promote", "N-0002", "--to", "plat", "--dry-run")
	if !strings.Contains(out, "closest there: plat:N-0002  network calls carry a deadline (by its words)") || strings.Contains(out, "refused") {
		t.Fatalf("table:\n%s", out)
	}
}

// F-0767 crit. 4: accepting one note despite what is like it in the base does
// not accept the others.
func TestPromoteForceIsPerNote(t *testing.T) {
	reader, plat := promoteFixture(t)
	for i, title := range []string{"every command line has a timeout", "money is stored in cents"} {
		plat.baseNote(t, store.Note{ID: fmt.Sprintf("N-%04d", i+2), Title: title})
		reader.newNote(t, title, "Always.", "--force")
	}
	seen, err := app.PromoteRows(reader.repo, reader.dir, []app.PromoteNote{{ID: "N-0002", Force: true}, {ID: "N-0003"}}, "plat")
	if err != nil {
		t.Fatal(err)
	}
	got, err := app.Promote(reader.repo, reader.dir, seen)
	if err != nil || len(got) != 2 || got[0].Err != nil || !errors.Is(got[1].Err, app.ErrPromoteRefused) {
		t.Fatalf("%v %+v", err, got)
	}
}

// F-0767 crit. 4: a refused row says why first, and nothing of what would
// happen to it.
func TestPromoteRefusedRowSaysOnlyWhy(t *testing.T) {
	reader, plat := promoteFixture(t)
	plat.baseNote(t, store.Note{ID: "N-0002", Title: "every command line has a timeout"})
	reader.newNote(t, "every command line has a timeout", "See F-0009.", "--when", "bash:git push", "--force")
	out := reader.ok(t, "note", "promote", "N-0002", "--to", "plat", "--dry-run")
	if !strings.Contains(out, "N-0002  every command line has a timeout\n  refused: similar to plat:N-0002") ||
		!strings.Contains(out, "closest there: plat:N-0002") || !strings.Contains(out, "written as: origin:F-0009") {
		t.Fatalf("table:\n%s", out)
	}
	for _, no := range []string{"in plat:", "  here:", "does not go:"} {
		if strings.Contains(out, no) {
			t.Errorf("a refused row says %q:\n%s", no, out)
		}
	}
}

// F-0767 crit. 10: an agent reads where the rule went before the old text.
func TestPromoteShowSaysWhereBeforeTheText(t *testing.T) {
	reader, _ := promoteFixture(t)
	reader.ok(t, "note", "promote", "N-0001", "--to", "plat", "--yes")
	for _, cmd := range [][]string{{"show", "N-0001"}, {"note", "show", "N-0001"}} {
		out := reader.ok(t, cmd...)
		reason, where, text := strings.Index(out, "reason: promoted"), strings.Index(out, "promoted to: plat:"), strings.Index(out, "# reader rule")
		if reason < 0 || where < reason || text < where || strings.Count(out, "promoted to: plat:") != 1 {
			t.Errorf("%v: reason %d, promoted to %d, text %d:\n%s", cmd, reason, where, text, out)
		}
	}
}

// F-0767 crit. 9: a check another agent tried and that held stays so: the rule
// did not change, only the text that says where it is.
func TestPromoteKeepsACoveredCheck(t *testing.T) {
	reader, _ := promoteFixture(t)
	reader.newNote(t, "a rule with a check", "Do it.", "--when", "bash:git push")
	before, err := store.ReviewContentHash(reader.repo, "note", "N-0002")
	if err != nil {
		t.Fatal(err)
	}
	reader.save(t, func() error {
		return store.SaveRuleCheck(reader.repo, "N-0002", store.RuleCheck{File: "a_test.go", TextHash: before, Caught: true})
	})
	reader.save(t, func() error {
		return store.SaveRuleCheck(reader.repo, "N-0002", store.RuleCheck{File: "old_test.go", TextHash: "stale", Caught: true})
	})
	reader.ok(t, "note", "promote", "N-0002", "--to", "plat", "--yes")
	after, err := store.ReviewContentHash(reader.repo, "note", "N-0002")
	if err != nil || after == before {
		t.Fatalf("%q %v", after, err)
	}
	checks, err := store.LoadRuleChecks(reader.repo, "N-0002")
	if err != nil || checks.Of("a_test.go").TextHash != after || checks.Of("old_test.go").TextHash != "stale" {
		t.Fatalf("%+v %v", checks, err)
	}
}

// F-0767 crit. 5: a note of the base that is no longer in force is not pointed
// at.
func TestPromoteAsRefusesARetiredNote(t *testing.T) {
	reader, plat := promoteFixture(t)
	plat.baseNote(t, store.Note{ID: "N-0002", Title: "an old rule", State: domain.NoteSuperseded})
	out := reader.ok(t, "note", "promote", "N-0001", "--to", "plat", "--as", "plat:N-0002", "--dry-run")
	if !strings.Contains(out, "refused: plat:N-0002 is no longer in force in plat") {
		t.Fatalf("table:\n%s", out)
	}
}

// F-0767 crit. 4: the command a near component names does solve it, and keeps
// the note's other components.
func TestPromoteNearComponentAdviceWorks(t *testing.T) {
	reader, plat := promoteFixture(t)
	plat.baseNote(t, store.Note{ID: "N-0002", Title: "every command line has a timeout", Components: []string{"gitea"}})
	reader.newNote(t, "a rule that serves all", "Always.", "--component", "dates,giteas")
	out := reader.ok(t, "note", "promote", "N-0002", "--to", "plat", "--dry-run")
	advice := regexp.MustCompile(`\(cerne (note retag [^)]*)\)`).FindStringSubmatch(out)
	if advice == nil {
		t.Fatalf("no command to use the base's word:\n%s", out)
	}
	reader.ok(t, strings.Fields(advice[1])...)
	if out = reader.ok(t, "note", "promote", "N-0002", "--to", "plat", "--dry-run"); strings.Contains(out, "refused:") {
		t.Errorf("still refused after the advice:\n%s", out)
	}
	if list := reader.ok(t, "note", "list"); !strings.Contains(list, "dates") {
		t.Errorf("the other component was lost:\n%s", list)
	}
}
