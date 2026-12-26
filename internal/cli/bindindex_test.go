package cli

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/henriquesakata/cerne/internal/app"
	"github.com/henriquesakata/cerne/internal/domain"
	"github.com/henriquesakata/cerne/internal/store"
)

// seedInformingNotes saves n active notes informing id straight into the
// clone — each with a gist and a body carrying a marker — and pushes them.
func seedInformingNotes(t *testing.T, repoDir, id string, n int) {
	t.Helper()
	now := time.Now().UTC()
	for i := 1; i <= n; i++ {
		nid := fmt.Sprintf("N-%04d", i)
		if err := store.SaveNote(repoDir, store.Note{ID: nid, Title: fmt.Sprintf("Rule %d", i), State: domain.NoteActive,
			Informs: []string{id}, Gist: fmt.Sprintf("gist %d", i), CreatedAt: now, UpdatedAt: now}); err != nil {
			t.Fatal(err)
		}
		p := filepath.Join(repoDir, "content", "notes", nid+".md")
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte("# Rule\n\nBODY-MARKER of the rule.\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	commitBackend(t, repoDir)
}

// approvedWithPlan is F-0001, approved, its plan written: ready to start.
func approvedWithPlan(t *testing.T, projDir, repoDir string) string {
	t.Helper()
	id := newFeature(t, projDir, "Feature A", 1)
	writeDoc(t, repoDir, id, "spec.md", realDoc(id, "Problema real descrito aqui."))
	commitBackend(t, repoDir)
	mustCerne(t, "feature", "approve", id, "--dir", projDir)
	writeDoc(t, repoDir, id, "plan.md", realDoc(id, "Passo 1: implementar."))
	commitBackend(t, repoDir)
	return id
}

func outLines(out string) []string { return strings.Split(strings.TrimRight(out, "\n"), "\n") }

// stdoutOf runs cerne and returns its stdout alone: what `| tail -1` reads.
func stdoutOf(t *testing.T, args ...string) string {
	t.Helper()
	out, errOut, err := execCerneSplit(t, args...)
	if err != nil {
		t.Fatalf("cerne %s: %v\n%s%s", strings.Join(args, " "), err, out, errOut)
	}
	return out
}

// bindsTo runs the bind hook on one Bash call — command, and the stdout the
// agent saw — and asserts the session is then bound to want (T-0017 critic
// M2/L7: the index lengthens the output the hook reads).
func bindsTo(t *testing.T, projDir, repoDir, sess, command, stdout, want string) {
	t.Helper()
	stdin := hookJSON(t, sess, projDir, "Bash", map[string]any{"command": command}, map[string]any{"stdout": stdout})
	if o, err := execCerneStdin(t, stdin, "hook", "bind-work"); err != nil {
		t.Fatalf("bind-work: %v\n%s", err, o)
	}
	if id, ok, err := app.CurrentBinding(filepath.Dir(repoDir), repoDir, sess, ""); err != nil || !ok || id != want {
		t.Fatalf("%s: binding = (%q, %v, %v), want %s", command, id, ok, err, want)
	}
}

var indexLineRe = regexp.MustCompile(`(?m)^  \[a\] N-\d{4}  Rule \d+ — gist \d+ \(linked to F-0001\)$`)

// E-0005 criterion 9 (T-0017): feature start ends with the index of the notes
// of rings (a) to (c) — the top three, then the count of the rest — and the package
// command; no body is printed. F-0566 crit. 8: the bind hook binds a real
// start, from its whole output and from its last line alone.
func TestBindIndexOnFeatureStart(t *testing.T) {
	projDir, _, repoDir := setupProject(t)
	id := approvedWithPlan(t, projDir, repoDir)
	seedInformingNotes(t, repoDir, id, 12)
	out := stdoutOf(t, "feature", "start", id, "--dir", projDir)
	if n := len(indexLineRe.FindAllString(out, -1)); n != 3 { // F-0700: the default of notes.suggest_max replaces E-0005's ten
		t.Fatalf("%d index lines, want 3:\n%s", n, out)
	}
	if !strings.Contains(out, "  and 9 more: cerne context F-0001\n") {
		t.Fatalf("no count of the rest:\n%s", out)
	}
	if last := outLines(out)[len(outLines(out))-1]; last != "Task package: cerne context F-0001" {
		t.Fatalf("last line %q, want the package command:\n%s", last, out)
	}
	if strings.Contains(out, "BODY-MARKER") {
		t.Fatalf("a note body was printed:\n%s", out)
	}
	// T-0018: the package of the same task carries those linked bodies; the
	// index stays without them.
	if pkg := mustCerne(t, "context", id, "--dir", projDir); !strings.Contains(pkg, "  BODY-MARKER of the rule.\n") {
		t.Fatalf("the package lacks the linked bodies the index leaves out:\n%s", pkg)
	}
	// The bind hook still binds the started feature, from the whole output and
	// from its last line alone (the B-0002 path through the clone).
	bindsTo(t, projDir, repoDir, "sess-start-all", "cerne feature start "+id, out, id)
	bindsTo(t, projDir, repoDir, "sess-start-tail", "cerne feature start "+id+" | tail -1", outLines(out)[len(outLines(out))-1], id)
}

// F-0748 crit. 10, and erratum 1 (criterion 15): the rules of every card come on top of the cap of the
// index, and never take the place of a linked note.
func TestBindIndexRulesDoNotDisplaceALinkedNote(t *testing.T) {
	projDir, _, repoDir := setupProject(t)
	id := approvedWithPlan(t, projDir, repoDir)
	seedInformingNotes(t, repoDir, id, 4)
	for i := 5; i <= 8; i++ {
		if err := store.SaveNote(repoDir, store.Note{ID: fmt.Sprintf("N-%04d", i), Title: "Everywhere", State: domain.NoteActive, When: []string{"always"}}); err != nil {
			t.Fatal(err)
		}
	}
	commitBackend(t, repoDir)
	out := stdoutOf(t, "feature", "start", id, "--dir", projDir)
	if f, a := strings.Count(out, "  [f] "), strings.Count(out, "  [a] "); f != 4 || a != 3 || !strings.Contains(out, "  and 1 more: ") {
		t.Fatalf("%d rules and %d linked, want 4 and 3:\n%s", f, a, out)
	}
}

// B-0070: a wrapper in front of cerne (rtk proxy, time, nice, command, env)
// still runs cerne, so a truncated start still binds through the clone, and
// a wrapper never turns a mention into a run.
func TestBindThroughWrapper(t *testing.T) {
	projDir, _, repoDir := setupProject(t)
	id := approvedWithPlan(t, projDir, repoDir)
	out := stdoutOf(t, "feature", "start", id, "--dir", projDir)
	last := outLines(out)[len(outLines(out))-1]
	for i, wrap := range []string{"rtk proxy ", "rtk ", "time ", "nice ", "command ", "env FOO=1 ", "rtk proxy /opt/homebrew/bin/"} {
		bindsTo(t, projDir, repoDir, fmt.Sprintf("sess-wrap-%d", i), wrap+"cerne feature start "+id+" 2>&1 | tail -1", last, id)
	}
	for _, c := range []string{"rtk proxy cerne work start x", "time cerne handoff take HO-0001", "env A=1 cerne bug new x", "nice cerne feature start F-0001"} {
		var re *regexp.Regexp
		switch {
		case strings.Contains(c, "work start"):
			re = cerneStartRe
		case strings.Contains(c, "handoff take"):
			re = cerneTakeRe
		case strings.Contains(c, "bug new"):
			re = cerneCardNewRe
		default:
			re = cerneFeatureStartRe
		}
		if !runsCerne(c, re) {
			t.Errorf("%q: not seen as a cerne run", c)
		}
	}
	// Mentions the widened prefix could misread: a wrapper must be followed by
	// cerne itself, never by another command or a lookalike binary.
	for _, c := range []string{"echo rtk proxy cerne feature start F-0001", "rtk grep cerne feature start", "command -v cerne feature start", "env cerne-x feature start F-0001", "time rtk proxy echo cerne feature start", `rtk proxy git commit -m "cerne feature start F-0001"`} {
		if runsCerne(c, cerneFeatureStartRe) {
			t.Errorf("%q: a mention read as a run", c)
		}
	}
}

func TestBindIndexWithNoNote(t *testing.T) {
	projDir, _, repoDir := setupProject(t)
	id := approvedWithPlan(t, projDir, repoDir)
	out := stdoutOf(t, "feature", "start", id, "--dir", projDir)
	lines := outLines(out)
	if lines[len(lines)-2] != "No note informs F-0001 by a link, a cited path or a shared component." || lines[len(lines)-1] != "Task package: cerne context F-0001" {
		t.Fatalf("no-note index:\n%s", out)
	}
}

// Criterion 9 on work start --ref: the same index, and the last line still
// names the created work, so `cerne work start … | tail -1` keeps binding.
func TestBindIndexOnWorkStartKeepsTheTailBinding(t *testing.T) {
	projDir, _, repoDir := setupProject(t)
	newFeature(t, projDir, "Feature A", 1)
	seedInformingNotes(t, repoDir, "F-0001", 3)
	out := stdoutOf(t, "work", "start", "Investigar erro X", "--ref", "F-0001", "--dir", projDir)
	if n := len(indexLineRe.FindAllString(out, -1)); n != 3 {
		t.Fatalf("%d index lines, want 3:\n%s", n, out)
	}
	last := outLines(out)[len(outLines(out))-1]
	if last != "W-0001 created (active) — task package: cerne context F-0001" {
		t.Fatalf("last line %q:\n%s", last, out)
	}
	bindsTo(t, projDir, repoDir, "sess-tail", `cerne work start "Investigar erro X" --ref F-0001 | tail -1`, last, "W-0001")
	bindsTo(t, projDir, repoDir, "sess-all", `cerne work start "Investigar erro X" --ref F-0001`, out, "W-0001")
	// Without a feature ref there is no index and nothing changes.
	plain := mustCerne(t, "work", "start", "Revisar o MR", "--dir", projDir)
	if strings.Contains(plain, "cerne context") {
		t.Fatalf("an index without a feature ref:\n%s", plain)
	}
}

// Criterion 9 on handoff take: the new work inherits the origin's refs; the
// take ends with the index and a last line that binds.
func TestBindIndexOnHandoffTake(t *testing.T) {
	projDir, repoDir := handoffProject(t)
	seedInformingNotes(t, repoDir, "F-0001", 2)
	out := stdoutOf(t, "handoff", "take", "HO-0001", "--note", "li", "--dir", projDir)
	if n := len(indexLineRe.FindAllString(out, -1)); n != 2 {
		t.Fatalf("%d index lines, want 2:\n%s", n, out)
	}
	last := outLines(out)[len(outLines(out))-1]
	if !workCreatedRe.MatchString(last) || !strings.Contains(last, "cerne context F-0001") {
		t.Fatalf("last line %q does not name the work and the package:\n%s", last, out)
	}
	bindsTo(t, projDir, repoDir, "sess-take-all", "cerne handoff take HO-0001 --note li", out, "W-0002")
	bindsTo(t, projDir, repoDir, "sess-take-tail", "cerne handoff take HO-0001 --note li | tail -1", last, "W-0002")
}
