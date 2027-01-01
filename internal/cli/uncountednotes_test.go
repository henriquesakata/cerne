package cli

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

// F-0818 crit. 9: 'note list --covered' says why a mark does not count yet,
// and says nothing new when there is no such mark or the output is JSON.
func TestNoteListCoveredSaysWhatDoesNotCount(t *testing.T) {
	projDir, _, repoDir := setupProject(t)
	r := checkRig{projDir, repoDir}
	run := func(args ...string) string {
		t.Helper()
		out, err := execCerne(t, append(args, "--dir", projDir)...)
		if err != nil {
			t.Fatalf("%v: %v\n%s", args, err, out)
		}
		return out
	}
	body := filepath.Join(t.TempDir(), "b.md")
	if err := os.WriteFile(body, []byte("Text."), 0o644); err != nil {
		t.Fatal(err)
	}
	for _, c := range []string{"ci", "unchecked", "passed", "changed", "covered", "both", "retired"} {
		run("note", "new", "The rule "+c, "--file", body, "--component", c)
	}
	r.git(t, "init", "-q", "-b", "main")
	write := func(file, text string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(projDir, file), []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
		r.git(t, "add", file)
	}
	commit := func() { r.git(t, "commit", "-q", "--allow-empty", "-m", "c") }

	commit()
	const none = "No note is covered: a check carries 'cerne:enforces N-NNNN' and another agent tried to break it ('cerne note check N-NNNN').\n"
	if out := run("note", "list", "--covered"); out != none {
		t.Errorf("without a mark the output changed:\n%q", out)
	}

	const mark = "# cerne:" + "enforces "
	write("ci.sh", mark+"N-0001 (ci)\n")
	write("unchecked.sh", mark+"N-0002\n")
	write("passed.sh", mark+"N-0003\n")
	write("changed.sh", mark+"N-0004\n")
	write("covered.sh", mark+"N-0005\n")
	write("both.sh", mark+"N-0006\n")
	write("both.yml", mark+"N-0006 (ci)\n")
	write("retired.sh", mark+"N-0007\n")
	commit()
	check := func(id string, caught bool) {
		t.Helper()
		m := requestVersionRe.FindStringSubmatch(run("note", "check", id))
		f := filepath.Join(t.TempDir(), "a.json")
		if err := os.WriteFile(f, []byte(fmt.Sprintf(`{"version":%q,"attempts":[{"tried":"x","command":"y","output":"z","caught":%v}]}`, m[1], caught)), 0o644); err != nil {
			t.Fatal(err)
		}
		run("note", "check", id, "--record", f)
	}
	check("N-0003", false)
	check("N-0004", true)
	check("N-0005", true)
	write("changed.sh", mark+"N-0004\nexit 1\n")
	commit()
	run("note", "retire", "N-0007", "--reason", "x")

	out := run("note", "list", "--covered")
	covered, rest, ok := strings.Cut(out, "\nMarked, but still delivered as text:\n")
	if !ok {
		t.Fatalf("no second part:\n%s", out)
	}
	if !strings.HasPrefix(covered, "N-0005 ") || strings.Count(covered, "\n") != 1 {
		t.Errorf("the covered part:\n%q", covered)
	}
	lines := strings.Split(strings.TrimSpace(rest), "\n")
	want := [][]string{
		{"N-0001  ci.sh:1 (CI only), not checked by another agent yet"},
		{"N-0002  unchecked.sh:1 (before the push), not checked by another agent yet"},
		{"N-0003  passed.sh:1 (before the push), an attempt went through on "},
		{"N-0004  changed.sh:1 (before the push), changed since the check of "},
		{"N-0006  both.sh:1 (before the push), not checked"},
	}
	if len(lines) != len(want) {
		t.Fatalf("%d lines, want %d:\n%s", len(lines), len(want), rest)
	}
	for i, w := range want {
		if !strings.HasPrefix(lines[i], w[0]) {
			t.Errorf("line %d = %q, want %q", i, lines[i], w[0])
		}
	}
	if strings.Contains(rest, "both.yml") {
		t.Errorf("a CI mark beside one that fails before the push:\n%s", rest)
	}

	for _, filter := range [][]string{{"--component", "unchecked"}, {"--path", "nothing.go"}, {"--when", "always"}, {"--facet", "none"}} {
		got := run(append([]string{"note", "list", "--covered"}, filter...)...)
		if strings.Contains(got, "N-0001") || strings.Contains(got, "N-0005") || (filter[0] == "--component") != strings.Contains(got, "N-0002") {
			t.Errorf("%v does not filter both parts:\n%s", filter, got)
		}
	}
	if got := run("note", "list", "--covered", "--json"); strings.Contains(got, "N-0001") || !strings.Contains(got, "N-0005") || strings.Contains(got, "Marked") {
		t.Errorf("--json changed:\n%s", got)
	}
}

// F-0818 crit. 9: the second part leaves the first as it was: '--component'
// ranks the covered notes among themselves, in text and in JSON, 'matched'
// included.
func TestNoteListCoveredRanksEachPartOnItsOwn(t *testing.T) {
	projDir, _, repoDir := setupProject(t)
	r := checkRig{projDir, repoDir}
	run := func(args ...string) string {
		t.Helper()
		out, err := execCerne(t, append(args, "--dir", projDir)...)
		if err != nil {
			t.Fatalf("%v: %v\n%s", args, err, out)
		}
		return out
	}
	body := filepath.Join(t.TempDir(), "b.md")
	if err := os.WriteFile(body, []byte("Text."), 0o644); err != nil {
		t.Fatal(err)
	}
	for i, c := range []string{"alpha", "beta", "alpha", "alpha"} {
		run("note", "new", fmt.Sprintf("Rule %d about %s", i, c), "--file", body, "--component", c)
	}
	r.git(t, "init", "-q", "-b", "main")
	for i, mark := range []string{"N-0001", "N-0002", "N-0003 (ci)", "N-0004 (ci)"} {
		file := fmt.Sprintf("g%d.sh", i+1)
		if err := os.WriteFile(filepath.Join(projDir, file), []byte("# cerne:"+"enforces "+mark+"\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		r.git(t, "add", file)
	}
	r.git(t, "commit", "-q", "-m", "c")
	for _, id := range []string{"N-0001", "N-0002"} {
		m := requestVersionRe.FindStringSubmatch(run("note", "check", id))
		f := filepath.Join(t.TempDir(), "a.json")
		if err := os.WriteFile(f, []byte(fmt.Sprintf(`{"version":%q,"attempts":[{"tried":"x","command":"y","output":"z","caught":true}]}`, m[1])), 0o644); err != nil {
			t.Fatal(err)
		}
		run("note", "check", id, "--record", f)
	}

	var ids []string
	for _, line := range strings.Split(run("note", "list", "--covered", "--component", "alpha,beta"), "\n") {
		if strings.HasPrefix(line, "N-") {
			ids = append(ids, line[:6])
		}
	}
	if want := "N-0001 N-0002 N-0003 N-0004"; strings.Join(ids, " ") != want {
		t.Errorf("text order = %v, want %s", ids, want)
	}

	var got struct {
		Notes []struct {
			ID string `json:"id"`
		} `json:"notes"`
		Matched map[string][]string `json:"matched"`
	}
	dec := json.NewDecoder(strings.NewReader(run("note", "list", "--covered", "--component", "alpha,beta", "--json")))
	if err := dec.Decode(&got); err != nil {
		t.Fatalf("--json has another shape: %v", err)
	}
	ids = nil
	for _, n := range got.Notes {
		ids = append(ids, n.ID)
	}
	want := map[string][]string{"N-0001": {"alpha"}, "N-0002": {"beta"}}
	if strings.Join(ids, " ") != "N-0001 N-0002" || !reflect.DeepEqual(got.Matched, want) {
		t.Errorf("--json notes %v matched %v", ids, got.Matched)
	}
}
