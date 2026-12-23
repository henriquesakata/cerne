package cli

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// citeProject is a project under git with n notes, and write adds a versioned
// file to it.
func citeProject(t *testing.T, notes int) (projDir, repoDir string, write func(rel, body string)) {
	t.Helper()
	projDir, _, repoDir = setupProject(t)
	for i := 1; i <= notes; i++ {
		out, err := execCerne(t, "note", "new", fmt.Sprintf("assunto %c distinto %c", 'a'+i, 'k'+i), "--force", "--dir", projDir)
		if err != nil {
			t.Fatalf("note new: %v\n%s", err, out)
		}
	}
	git := func(args ...string) {
		if out, err := exec.Command("git", append([]string{"-C", projDir}, args...)...).CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
	git("init", "-q")
	return projDir, repoDir, func(rel, body string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(projDir, rel), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
		git("add", "-f", rel)
	}
}

func wants(t *testing.T, out string, parts ...string) {
	t.Helper()
	for _, p := range parts {
		if !strings.Contains(out, p) {
			t.Fatalf("output misses %q:\n%s", p, out)
		}
	}
}

// F-0725 crit. 1, 2, 3: retire, supersede and merge list the files (path and
// line) and the live documents that cite each note that leaves, and what takes
// its place.
func TestNoteLeavingListsWhoCites(t *testing.T) {
	projDir, _, write := citeProject(t, 6)
	write("a.go", "package a\n// N-0001, N-0002, N-0004 and N-0005\n")
	mustCerne(t, "decision", "new", "regra que segue N-0001 N-0002 N-0004 N-0005", "--dir", projDir)

	out := mustCerne(t, "note", "retire", "N-0001", "--reason", "obsoleta", "--dir", projDir)
	wants(t, out, "N-0001 retired: active → superseded", "no successor: each citation goes away or gets another explanation",
		"a.go:2  N-0001", "D-0001  N-0001")

	out = mustCerne(t, "note", "supersede", "N-0002", "--by", "N-0003", "--reason", "trocada", "--dir", projDir)
	wants(t, out, "N-0002: active → superseded", "N-0003 takes the place", "a.go:2  N-0002", "D-0001  N-0002")

	body := filepath.Join(t.TempDir(), "b.md")
	if err := os.WriteFile(body, []byte("# junta das duas\n\nJunta a N-0004.\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	out = mustCerne(t, "note", "merge", "N-0004", "N-0005", "--reason", "uma só", "--file", body, "--dir", projDir)
	wants(t, out, "N-0007 takes the place", "a.go:2  N-0004, N-0005", "D-0001  N-0004, N-0005", "N-0007  N-0004\n")

	// The successor written in the act cites too, also when nothing else does.
	for _, dry := range []bool{true, false} {
		args := []string{"note", "supersede", "N-0006", "--reason", "errada", "--file", body, "--title", "no lugar da N-0006", "--dir", projDir}
		who := "N-0008  N-0006\n"
		if dry {
			args, who = append(args, "--dry-run"), "the new note  N-0006\n"
		}
		wants(t, mustCerne(t, args...), who)
	}
}

// F-0725 crit. 5: up to 10 lines of each kind, the count of the rest and the
// command that shows them all.
func TestNoteCitationsAreCutAtTen(t *testing.T) {
	for _, n := range []int{10, 12} {
		projDir, _, write := citeProject(t, 1)
		write("a.go", strings.Repeat("// N-0001\n", n))
		for i := 0; i < n; i++ {
			mustCerne(t, "decision", "new", fmt.Sprintf("decisao %c%c sobre N-0001", 'a'+i, 'm'+i), "--force", "--dir", projDir)
		}
		out := mustCerne(t, "note", "retire", "N-0001", "--reason", "x", "--dir", projDir)
		if got := strings.Count(out, "a.go:"); got != 10 {
			t.Fatalf("%d code lines of %d:\n%s", got, n, out)
		}
		if got := strings.Count(out, "D-00"); got != 10 {
			t.Fatalf("%d document lines of %d:\n%s", got, n, out)
		}
		rest := []string{"2 more: git -C '", "' grep -n -i -E -e '(^|[^A-Za-z0-9_-])_*(N-0001)_*($|[^A-Za-z0-9_])' -- content entities"}
		for _, r := range rest {
			if strings.Contains(out, r) != (n == 12) {
				t.Fatalf("with %d, %q:\n%s", n, r, out)
			}
		}
	}
}

// F-0725 crit. 6, 7: a project git cannot read is told as unread, and a note
// nothing cites is told in one line.
func TestNoteCitationsUnreadAndNone(t *testing.T) {
	projDir, _, write := citeProject(t, 1)
	write("a.go", "package a\n")
	out := mustCerne(t, "note", "retire", "N-0001", "--reason", "x", "--dir", projDir)
	wants(t, out, "Nothing cites N-0001 in the versioned files, in live cards, decisions, notes, runbooks, references, research or caveats (HTML comments, ideas and pendings aside), or in any errata.\n")
	var said []string
	for _, l := range strings.Split(strings.TrimSpace(out), "\n") {
		if !strings.HasPrefix(l, "cerne: wrote to") {
			said = append(said, l)
		}
	}
	if len(said) != 2 {
		t.Fatalf("want the state line and one more:\n%s", out)
	}

	other, _, _ := setupProject(t) // no git
	mustCerne(t, "note", "new", "sem repositorio", "--dir", other)
	out = mustCerne(t, "note", "retire", "N-0001", "--reason", "x", "--dir", other)
	wants(t, out, "N-0001 retired", "In the versioned files: not read", "No live card, decision, note, runbook, reference, research or caveat (HTML comments, ideas and pendings aside), and no errata, cites N-0001.")
	if strings.Contains(out, "Nothing cites") {
		t.Fatalf("unread told as nothing:\n%s", out)
	}
}

// F-0725 crit. 8: note_supersede of the MCP answers with the same list.
func TestMCP_NoteSupersedeListsWhoCites(t *testing.T) {
	projDir, _, write := citeProject(t, 1)
	write("a.go", "// N-0001\n")
	mustCerne(t, "decision", "new", "regra que segue N-0001", "--dir", projDir)
	cs, _, stop := startMCP(t, projDir)
	text := callTool(t, cs, "note_supersede", map[string]any{"id": "N-0001", "reason": "obsoleta"})
	if err := stop(); err != nil {
		t.Fatalf("cerne mcp: %v", err)
	}
	wants(t, text, "N-0001: active → superseded", "a.go:1  N-0001", "D-0001  N-0001")
}

// printed is the "N more:" command of out that holds has.
func printed(t *testing.T, out, has string) string {
	t.Helper()
	for _, l := range strings.Split(out, "\n") {
		if _, cmd, ok := strings.Cut(l, " more: "); ok && strings.Contains(cmd, has) {
			return cmd
		}
	}
	t.Fatalf("no command with %q:\n%s", has, out)
	return ""
}

// F-0725 crit. 5: the printed commands show every citation from any folder,
// whatever its case, and leave the installed skills out.
func TestPrintedCitationCommandsRun(t *testing.T) {
	projDir, _, write := citeProject(t, 1)
	write("a.go", strings.Repeat("// n-0001\n", 12)+"// N-0001a N-0001_v2\n")
	for _, name := range []string{"cerne-authoring", "cerne-x"} { // one installed, one the project's own
		if err := os.MkdirAll(filepath.Join(projDir, ".claude", "skills", name), 0o755); err != nil {
			t.Fatal(err)
		}
		write(".claude/skills/"+name+"/SKILL.md", "N-0001\n")
	}
	for i := 0; i < 11; i++ {
		mustCerne(t, "decision", "new", fmt.Sprintf("decisao %c%c sobre n-0001", 'a'+i, 'm'+i), "--force", "--dir", projDir)
	}
	out := mustCerne(t, "note", "retire", "N-0001", "--reason", "x", "--dry-run", "--dir", projDir)
	run := func(command string) string {
		c := exec.Command("sh", "-c", command)
		c.Dir = t.TempDir()
		got, err := c.CombinedOutput()
		if err != nil {
			t.Fatalf("%s: %v\n%s", command, err, got)
		}
		return string(got)
	}
	code := run(printed(t, out, "':(exclude)"))
	if strings.Count(code, "a.go:") != 12 || strings.Contains(code, "cerne-authoring/") || !strings.Contains(code, "cerne-x/SKILL.md") {
		t.Fatalf("the code command finds:\n%s", code)
	}
	docs := run(printed(t, out, "content entities"))
	if !strings.Contains(docs, "D-0011") {
		t.Fatalf("the documents command finds:\n%s", docs)
	}
}

// F-0725 crit. 1: a project that is a folder of its repository, or one found
// through CERNE_ROOT, has the folder that was read named.
func TestNoteCitationsNameTheFolderRead(t *testing.T) {
	projDir, _, _ := citeProject(t, 2)
	out := mustCerne(t, "note", "retire", "N-0001", "--reason", "x", "--dry-run", "--dir", projDir)
	if strings.Contains(out, " under ") {
		t.Fatalf("the repository's own folder needs no name:\n%s", out)
	}
	t.Setenv("CERNE_ROOT", projDir)
	t.Chdir(t.TempDir())
	out = mustCerne(t, "note", "retire", "N-0001", "--reason", "x", "--dry-run")
	wants(t, out, "versioned files under "+projDir)

	t.Setenv("CERNE_ROOT", "")
	other, _, _ := setupProject(t)
	if o, err := exec.Command("git", "init", "-q", filepath.Dir(other)).CombinedOutput(); err != nil {
		t.Fatalf("git init: %v\n%s", err, o)
	}
	mustCerne(t, "note", "new", "em subpasta", "--dir", other)
	out = mustCerne(t, "note", "retire", "N-0001", "--reason", "x", "--dir", other)
	wants(t, out, "versioned files under "+other)
}
