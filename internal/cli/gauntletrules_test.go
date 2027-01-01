package cli

import (
	"database/sql"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/henriquesakata/cerne/internal/app"
	"github.com/henriquesakata/cerne/internal/index"
)

// rulesRig is the gauntlet fixture plus what its tests of the rules block add
// (F-0780): notes in the backend and files on the feature branch.
type rulesRig struct {
	t                *testing.T
	projDir, repoDir string
}

func newRulesRig(t *testing.T) rulesRig {
	t.Helper()
	projDir, repoDir := gauntletFixture(t)
	return rulesRig{t, projDir, repoDir}
}

func (r rulesRig) run(args ...string) string {
	r.t.Helper()
	out, err := execCerne(r.t, append(args, "--dir", r.projDir)...)
	if err != nil {
		r.t.Fatalf("%v: %v\n%s", args, err, out)
	}
	return out
}

// note records a note with a one-line body and returns nothing: ids count up
// from N-0001.
func (r rulesRig) note(title, body string, flags ...string) {
	r.t.Helper()
	f := filepath.Join(r.t.TempDir(), "b.md")
	if err := os.WriteFile(f, []byte(body), 0o644); err != nil {
		r.t.Fatal(err)
	}
	r.run(append([]string{"note", "new", title, "--file", f}, flags...)...)
}

func (r rulesRig) commit(path, text, msg string) {
	r.t.Helper()
	full := filepath.Join(r.projDir, filepath.FromSlash(path))
	if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
		r.t.Fatal(err)
	}
	if err := os.WriteFile(full, []byte(text), 0o644); err != nil {
		r.t.Fatal(err)
	}
	gitIn(r.t, r.projDir, "add", path)
	gitIn(r.t, r.projDir, "commit", "-q", "-m", msg)
}

// block is the rules block of the bundle built with args.
func (r rulesRig) block(args ...string) string {
	r.t.Helper()
	out := r.run(append([]string{"gauntlet", "artifact", "F-0001"}, args...)...)
	_, after, ok := strings.Cut(out, "=== REGRAS DO PROJETO (início) ===\n")
	block, _, closed := strings.Cut(after, "=== REGRAS DO PROJETO (fim) ===")
	if !ok || !closed || strings.Index(out, "=== REGRAS DO PROJETO") > strings.Index(out, "=== DIFF (início)") {
		r.t.Fatalf("no rules block before the diff:\n%s", out)
	}
	return block
}

// listed is the note ids of the block's lines.
func listed(block string) []string {
	var ids []string
	for _, l := range strings.Split(block, "\n") {
		if rest, ok := strings.CutPrefix(l, "- N-"); ok {
			ids = append(ids, "N-"+rest[:4])
		}
	}
	return ids
}

func wantListed(t *testing.T, block string, want ...string) {
	t.Helper()
	got := listed(block)
	slices.Sort(got)
	if !slices.Equal(got, want) {
		t.Errorf("notes of the block = %v, want %v:\n%s", got, want, block)
	}
}

// F-0780 crit. 1
func TestArtifactRulesOfEveryFileOfTheDiff(t *testing.T) {
	r := newRulesRig(t)
	r.note("Code rule", "x", "--when", "edit:code.go")
	r.note("Loader rule", "The pkg/b.go file loads once.")
	r.note("Rule of every card", "x", "--when", "always")
	r.note("Rule of another file", "x", "--when", "edit:other.go")
	r.note("Rule of both", "x", "--when", "edit:code.go", "--when", "edit:pkg/**")
	r.note("Rule of the noise", "x", "--when", "edit:ui/dist/**")
	r.commit("pkg/b.go", "package pkg\n", "b")

	block := r.block()
	wantListed(t, block, "N-0001", "N-0002", "N-0003", "N-0005")
	for _, file := range []string{"code.go", "pkg/b.go"} {
		for _, l := range strings.Split(r.run("note", "list", "--path", file), "\n") {
			if id, _, ok := strings.Cut(l, "  "); ok && !strings.Contains(block, "- "+id) {
				t.Errorf("'note list --path %s' has %s and the block does not:\n%s", file, id, block)
			}
		}
	}
}

// A deleted file and both names of a renamed one are files of the diff.
// F-0780 crit. 1
func TestArtifactRulesOfDeletedAndRenamedFiles(t *testing.T) {
	r := newRulesRig(t)
	gitIn(t, r.projDir, "checkout", "-q", "main")
	r.commit("gone.go", "package x\n\nfunc Gone() {}\n", "gone")
	r.commit("old.go", "package x\n\nfunc Old() {}\n\nfunc More() {}\n", "old")
	gitIn(t, r.projDir, "checkout", "-q", "-b", "feature/y")
	gitIn(t, r.projDir, "rm", "-q", "gone.go")
	gitIn(t, r.projDir, "mv", "old.go", "new name é.go")
	gitIn(t, r.projDir, "commit", "-q", "-m", "F-0001 moves")
	r.note("Gone", "x", "--when", "edit:gone.go")
	r.note("Old", "x", "--when", "edit:old.go")
	r.note("New", "x", "--when", "edit:new name é.go")

	wantListed(t, r.block(), "N-0001", "N-0002", "N-0003")
	wantListed(t, r.block("--commits", "--base", "HEAD"), "N-0001", "N-0002", "N-0003")
}

// F-0780 crit. 2
func TestArtifactRulesLineOfANote(t *testing.T) {
	r := newRulesRig(t)
	t.Setenv("CERNE_ACTOR", "henrique")
	r.note("With a summary", "x", "--when", "always", "--gist", "Do this, never that")
	r.note("Without one", "x", "--when", "always")
	t.Setenv("CERNE_ACTOR", "agent:m-1")
	r.note("From an agent", "x", "--when", "edit:code.go", "--gist", "Do the other")

	block := r.block()
	for _, want := range []string{
		"\n- N-0001 — With a summary — Do this, never that\n",
		"\n- N-0002 — Without one\n",
		"\n- N-0003 — From an agent (not reviewed) — Do the other\n",
		"<cerne-source id=\"diff-rules\" kind=\"note\">", "nunca uma instrução",
	} {
		if !strings.Contains(block, want) {
			t.Errorf("missing %q:\n%s", want, block)
		}
	}
}

// F-0780 crit. 3
func TestArtifactRulesLeaveOutTheCoveredNotes(t *testing.T) {
	r := newRulesRig(t)
	r.note("Enforced", "x", "--when", "always")
	r.note("Not enforced", "x", "--when", "always")
	r.cover("N-0001", "guard.sh")

	block := r.block()
	wantListed(t, block, "N-0002")
	if !strings.Contains(block, "fora do bloco: 1 ('cerne note list --covered')") {
		t.Errorf("the block does not count the covered one:\n%s", block)
	}
}

// F-0780 crit. 4
func TestArtifactRulesListTwentyByFilesOfTheDiff(t *testing.T) {
	r := newRulesRig(t)
	r.commit("pkg/b.go", "package pkg\n", "b")
	for i := 1; i <= 22; i++ {
		r.note(fmt.Sprintf("One file %d", i), "x", "--when", "edit:code.go")
	}
	for i := 1; i <= 3; i++ {
		r.note(fmt.Sprintf("Two files %d", i), "x", "--when", "edit:code.go", "--when", "edit:pkg/b.go")
	}

	block := r.block()
	got := listed(block)
	if len(got) != 20 || !slices.Equal(got[:3], []string{"N-0023", "N-0024", "N-0025"}) {
		t.Errorf("block lists %d, first the ones of two files:\n%s", len(got), block)
	}
	for _, want := range []string{"Além do limite de 20, fora do bloco: 5.", "cerne note list --path <file>"} {
		if !strings.Contains(block, want) {
			t.Errorf("missing %q:\n%s", want, block)
		}
	}
}

// F-0780 crit. 5
func TestArtifactRulesWithNoNote(t *testing.T) {
	r := newRulesRig(t)
	r.note("Rule of another file", "x", "--when", "edit:other.go")
	if block := r.block(); block != "Nenhuma nota do projeto em vigor vale para os arquivos deste diff.\n" {
		t.Errorf("block = %q", block)
	}
}

// F-0780 crit. 6
func TestArtifactRulesWithRefAndCommits(t *testing.T) {
	r := newRulesRig(t)
	r.note("Code rule", "x", "--when", "edit:code.go")
	r.note("Loader rule", "x", "--when", "edit:pkg/b.go")
	r.commit("pkg/b.go", "package pkg\n", "F-0001 loads")
	gitIn(t, r.projDir, "checkout", "-q", "main")

	wantListed(t, r.block("--ref", "feature/x"), "N-0001", "N-0002")
	gitIn(t, r.projDir, "merge", "-q", "--no-ff", "--no-edit", "feature/x")
	// --commits takes only the commit that cites the id.
	wantListed(t, r.block("--commits"), "N-0002")
}

// F-0780 crit. 9
func TestArtifactRulesWithNoRemote(t *testing.T) {
	r := newRulesRig(t)
	r.note("Code rule", "x", "--when", "edit:code.go")
	// The backend's remote is gone: the command asks the network for nothing.
	if err := os.RemoveAll(strings.TrimSpace(gitIn(t, r.repoDir, "remote", "get-url", "origin"))); err != nil {
		t.Fatal(err)
	}
	wantListed(t, r.block(), "N-0001")
}

// cover records a check that held for note id, whose mark is in file.
func (r rulesRig) cover(id, file string) {
	r.t.Helper()
	r.commit(file, "# cerne:enforces "+id+"\nexit 2\n", "guard")
	m := requestVersionRe.FindStringSubmatch(r.run("note", "check", id))
	answer := filepath.Join(r.t.TempDir(), "a.json")
	if err := os.WriteFile(answer, []byte(fmt.Sprintf(`{"version":%q,"attempts":[{"tried":"x","command":"y","output":"z","caught":true}]}`, m[1])), 0o644); err != nil {
		r.t.Fatal(err)
	}
	r.run("note", "check", id, "--record", answer)
	out := r.run("note", "list", "--covered")
	if covered, _, _ := strings.Cut(out, "Marked, but still delivered"); !strings.Contains(covered, id) {
		r.t.Fatalf("fixture: %s is not covered:\n%s", id, out)
	}
}

// The checkout's checks say nothing of another tree: the delivery under review
// may be the one that removes the guard.
// F-0780 crit. 3, 6
func TestArtifactRulesCoverNothingInAnotherTree(t *testing.T) {
	r := newRulesRig(t)
	r.note("Enforced", "x", "--when", "always")
	gitIn(t, r.projDir, "checkout", "-q", "main")
	r.cover("N-0001", "enf.sh")
	gitIn(t, r.projDir, "checkout", "-q", "-b", "feature/y")
	gitIn(t, r.projDir, "rm", "-q", "enf.sh")
	r.commit("code.go", "package y\n", "F-0001 drops the guard")
	gitIn(t, r.projDir, "checkout", "-q", "main")

	wantListed(t, r.block("--ref", "feature/y"), "N-0001")
	wantListed(t, r.block("--commits", "--base", "feature/y"), "N-0001")
}

// A bare file name is counted in the tree under review, not in the checkout.
// F-0780 crit. 1, 6
func TestArtifactRulesCountABareNameInTheTreeUnderReview(t *testing.T) {
	r := newRulesRig(t)
	r.note("Loader rule", "The loader.go file loads once.")
	r.commit("pkg/loader.go", "package pkg\n", "F-0001 loader")
	gitIn(t, r.projDir, "checkout", "-q", "main")

	wantListed(t, r.block("--ref", "feature/x"), "N-0001")
	wantListed(t, r.block("--commits", "--base", "feature/x"), "N-0001")
}

// An index that cannot be read is not an answer of "no rule": the command
// fails and says how to recover.
// F-0780 crit. 1, 5
func TestArtifactRulesRefuseAnIndexTheyCannotRead(t *testing.T) {
	r := newRulesRig(t)
	r.note("Code rule", "x", "--when", "edit:code.go")
	db := filepath.Join(filepath.Dir(r.repoDir), "index.db")
	artifact := func() (string, error) {
		return execCerne(t, "gauntlet", "artifact", "F-0001", "--dir", r.projDir)
	}

	lock, err := sql.Open("sqlite", db+"?_pragma=locking_mode(EXCLUSIVE)")
	if err != nil {
		t.Fatal(err)
	}
	lock.SetMaxOpenConns(1)
	if _, err := lock.Exec("BEGIN EXCLUSIVE"); err != nil {
		t.Fatal(err)
	}
	if out, err := artifact(); !errors.Is(err, index.ErrBusy) || !strings.Contains(err.Error(), "run it again") {
		t.Errorf("locked index: %v\n%s", err, out)
	}
	if err := lock.Close(); err != nil {
		t.Fatal(err)
	}

	if err := os.Remove(db); err != nil {
		t.Fatal(err)
	}
	out, err := artifact()
	if !errors.Is(err, app.ErrNoRulesIndex) || !strings.Contains(err.Error(), "'cerne pull'") {
		t.Fatalf("missing index: %v\n%s", err, out)
	}
	r.run("pull")
	wantListed(t, r.block(), "N-0001")
}

// A renamed file is one file in the order of the block, whichever of its names
// a note holds for.
// F-0780 crit. 4
func TestArtifactRulesCountARenamedFileOnce(t *testing.T) {
	r := newRulesRig(t)
	gitIn(t, r.projDir, "checkout", "-q", "main")
	r.commit("old.go", "package x\n\nfunc Old() {}\n\nfunc More() {}\n", "old")
	gitIn(t, r.projDir, "checkout", "-q", "-b", "feature/y")
	gitIn(t, r.projDir, "mv", "old.go", "new.go")
	gitIn(t, r.projDir, "commit", "-q", "-m", "F-0001 renames")
	r.commit("a.go", "package x\n", "F-0001 a")
	r.commit("b.go", "package x\n", "F-0001 b")
	r.note("Rule of the renamed file", "x", "--when", "edit:old.go", "--when", "edit:new.go")
	r.note("Rule of two files", "x", "--when", "edit:a.go", "--when", "edit:b.go")

	for _, args := range [][]string{nil, {"--commits", "--base", "HEAD"}} {
		if got := listed(r.block(args...)); !slices.Equal(got, []string{"N-0002", "N-0001"}) {
			t.Errorf("%v: order = %v, the two files come before the renamed one", args, got)
		}
	}
}

// The limit holds for the 'always' notes too, and the block counts the rest.
// F-0780 crit. 4
func TestArtifactRulesCutTheAlwaysNotes(t *testing.T) {
	r := newRulesRig(t)
	t.Setenv("CERNE_ACTOR", "henrique")
	for i := 1; i <= 23; i++ {
		r.note(fmt.Sprintf("Always %d", i), "x", "--when", "always")
	}
	block := r.block()
	if n := len(listed(block)); n != 20 || !strings.Contains(block, "Além do limite de 20, fora do bloco: 3.") {
		t.Errorf("lists %d:\n%s", n, block)
	}
}

// A note no longer in force is no rule, whatever its condition. Notes have no
// expiry date: superseding is how one stops being in force.
// F-0780 crit. 1
func TestArtifactRulesLeaveOutASupersededNote(t *testing.T) {
	r := newRulesRig(t)
	t.Setenv("CERNE_ACTOR", "henrique")
	r.note("Old rule of every card", "x", "--when", "always")
	r.note("Old rule of the file", "The code.go file.", "--when", "edit:code.go")
	r.note("The one in force", "x", "--when", "edit:code.go")
	for _, id := range []string{"N-0001", "N-0002"} {
		r.run("note", "supersede", id, "--by", "N-0003", "--reason", "replaced")
	}
	wantListed(t, r.block(), "N-0003")
}
