package cli

import (
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/henriquesakata/cerne/internal/app"
	"github.com/henriquesakata/cerne/internal/domain"
	"github.com/henriquesakata/cerne/internal/store"
)

// notes publishes one active note per title, N-0001 upwards.
func (p linkedProj) notes(t *testing.T, titles ...string) {
	t.Helper()
	var writes []func() error
	for i, title := range titles {
		id := "N-000" + string(rune('1'+i))
		writes = append(writes,
			func() error {
				return store.SaveNote(p.repo, store.Note{ID: id, Title: title, State: domain.NoteActive, CreatedAt: time.Now()})
			},
			writeIn(p.repo, "content/notes/"+id+".md", "# "+title+"\n\nThe body of "+title+".\n"))
	}
	p.save(t, writes...)
}

// searchFixture is a reader and a linked base plat, each with its notes.
func searchFixture(t *testing.T, own []string, theirs ...string) (reader, plat linkedProj) {
	t.Helper()
	t.Setenv("CERNE_ACTOR", "")
	t.Setenv("CERNE_CONFIG_DIR", t.TempDir())
	reader, plat = linkedFixture(t)
	reader.notes(t, own...)
	plat.notes(t, theirs...)
	reader.ok(t, "backend", "link", "plat", plat.origin)
	reader.ok(t, "pull")
	return reader, plat
}

// inOrder fails unless every want is in out, in that order.
func inOrder(t *testing.T, out string, want ...string) {
	t.Helper()
	rest := out
	for _, w := range want {
		i := strings.Index(rest, w)
		if i < 0 {
			t.Errorf("missing, or out of order, %q:\n%s", w, out)
			return
		}
		rest = rest[i+len(w):]
	}
}

// F-0764 crit. 1, 3, 4: the base's group follows the project's when both
// cover the question, and opens the answer when only the base covers it.
func TestLinkedSearchFourCases(t *testing.T) {
	reader, _ := searchFixture(t,
		[]string{"invoice number format", "queue retry backoff"},
		"cpf field mask rule", "queue retry backoff at the platform", "deploy window freeze")
	for _, args := range [][]string{{"search", "queue retry backoff"}, {"search", "queue retry backoff", "--details"}} {
		out := reader.ok(t, args...)
		inOrder(t, out, "In force now:", "N-0002 [active] queue retry backoff", "In force in plat:", "plat:N-0002 [active] queue retry backoff at the platform")
	}
	for _, args := range [][]string{{"search", "cpf field mask"}, {"search", "cpf field mask", "--details"}} {
		out := reader.ok(t, args...)
		if !strings.HasPrefix(out, "In force in plat:\nplat:N-0001 [active] cpf field mask rule\n") {
			t.Errorf("%v: the base that covers does not come first:\n%s", args, out)
		}
		if strings.Contains(out, "Nothing found") {
			t.Errorf("%v: says nothing was found:\n%s", args, out)
		}
	}
	// Only the project covers: no group for a base with no answer.
	if out := reader.ok(t, "search", "invoice number format"); strings.Contains(out, "plat") {
		t.Errorf("a base with no answer is named:\n%s", out)
	}
	// F-0790 crit. 1: the closing line names plat as asked; still no group of it.
	if out := reader.ok(t, "search", "kubernetes"); strings.Contains(out, "plat:") || strings.Contains(out, "In plat") || !strings.Contains(out, `Nothing found for "kubernetes".`) {
		t.Errorf("none:\n%s", out)
	}
	// A base that only touches the question comes after the project.
	out := reader.ok(t, "search", "cpf field invoice")
	inOrder(t, out, "N-0001 [", "In plat, loosely related:", "plat:N-0001 [active] cpf field mask rule")
}

// F-0764 crit. 2, 5: at most 3 lines per base, the rest counted with the
// command that lists it, which runs as printed.
func TestLinkedSearchLeftOutCommandRuns(t *testing.T) {
	reader, _ := searchFixture(t, []string{"invoice number format"},
		"cpf field mask rule", "cpf field mask on forms", "cpf field mask in reports", "cpf field mask for exports",
		"deploy window", "retry queue", "night batch", "backup policy", "release notes")
	query := `cpf field's "mask" $HOME`
	out := reader.ok(t, "search", query)
	// F-0790 crit. 3 changes crit. 2 of F-0764: this question is only loosely
	// related to the group, so the text counts what is left and the command to
	// run comes from the --json, which keeps it.
	m := regexp.MustCompile(`"command": (".*")`).FindStringSubmatch(reader.ok(t, "search", query, "--json"))
	if m == nil || !strings.Contains(out, "\n1 more in plat\n") || strings.Count(out, "plat:N-") != 3 {
		t.Fatalf("summary:\n%s", out)
	}
	if err := json.Unmarshal([]byte(m[1]), &m[1]); err != nil {
		t.Fatal(err)
	}
	raw, err := exec.Command("sh", "-c", `printf '%s\0' `+strings.TrimPrefix(m[1], "cerne ")).Output()
	if err != nil {
		t.Fatalf("sh %q: %v", m[1], err)
	}
	words := strings.Split(strings.TrimSuffix(string(raw), "\x00"), "\x00")
	if len(words) != 4 || words[3] != query {
		t.Fatalf("%q runs as %q", m[1], words)
	}
	listed := reader.ok(t, words...)
	if strings.Count(listed, "plat:N-") != 4 || strings.Contains(listed, "N-0001 [active] invoice") || strings.Contains(listed, " more in plat") {
		t.Errorf("%s:\n%s", m[1], listed)
	}
	// An explicit --limit under --base still counts what it leaves out.
	if out := reader.ok(t, "search", "cpf field mask", "--base", "plat", "--limit", "2"); !strings.Contains(out, "2 more in plat: ") {
		t.Errorf("--limit under --base:\n%s", out)
	}
}

// F-0764 crit. 5: --base answers from that base alone; a name it does not have
// and the flags about the project's own documents are refused.
func TestLinkedSearchBaseFlag(t *testing.T) {
	reader, _ := searchFixture(t, []string{"cpf field mask here"}, "cpf field mask rule")
	out := reader.ok(t, "search", "cpf field mask", "--base", "plat")
	if strings.Contains(out, "here") || !strings.Contains(out, "plat:N-0001 [active] cpf field mask rule") {
		t.Errorf("--base plat:\n%s", out)
	}
	if out := reader.ok(t, "search", "kubernetes", "--base", "plat"); !strings.Contains(out, `Nothing in force in plat matches "kubernetes".`) {
		t.Errorf("--base with no answer:\n%s", out)
	}
	if _, _, err := reader.run(t, "search", "cpf", "--base", "nope"); !errors.Is(err, app.ErrNoSuchBase) || !strings.Contains(err.Error(), "linked: plat") {
		t.Errorf("unknown base: %v", err)
	}
	for _, flag := range []string{"--works", "--per-doc", "--history"} {
		for _, args := range [][]string{{"search", "cpf", "--base", "plat", flag}, {"search", "plat:N-0001", flag}} {
			if _, _, err := reader.run(t, args...); !errors.Is(err, errBaseFlag) || !strings.Contains(err.Error(), flag) {
				t.Errorf("%v: %v", args, err)
			}
		}
		if out := reader.ok(t, "search", "cpf field mask", flag); strings.Contains(out, "plat") {
			t.Errorf("%s shows a base:\n%s", flag, out)
		}
	}
	// The id of a base finds that base's document, not the project's; a bare
	// id under --base is a search like any other.
	for _, args := range [][]string{{"search", "plat:N-0001"}, {"search", "plat:N-0001", "--base", "plat"}} {
		out := reader.ok(t, args...)
		if !strings.Contains(out, "In plat:\nplat:N-0001 [active] cpf field mask rule") || strings.Contains(out, "here") {
			t.Errorf("%v:\n%s", args, out)
		}
	}
	if out := reader.ok(t, "search", "N-0001", "--base", "plat"); strings.Contains(out, "In plat:") {
		t.Errorf("a bare id became a lookup:\n%s", out)
	}
	bare := newLinkedProj(t, "bare", "rule")
	if _, _, err := bare.run(t, "search", "rule", "--base", "plat"); !errors.Is(err, app.ErrNoSuchBase) {
		t.Errorf("no base linked: %v", err)
	}
}

// F-0764 crit. 6: a base with no readable copy is said not consulted, and the
// project's own results stay.
func TestLinkedSearchNotConsulted(t *testing.T) {
	reader, _ := searchFixture(t, []string{"cpf field mask here"}, "cpf field mask rule")
	bases, _ := app.OpenBases(reader.dir)
	if err := os.WriteFile(bases[0].IndexPath, []byte("not a database, at all"), 0o644); err != nil {
		t.Fatal(err)
	}
	for _, args := range [][]string{{"search", "cpf field mask"}, {"search", "cpf field mask", "--details"}, {"search", "cpf field mask", "--json"}} {
		out := reader.ok(t, args...)
		if !strings.Contains(out, "base plat was not consulted") || !strings.Contains(out, "cpf field mask here") || strings.Contains(out, "plat:N-") {
			t.Errorf("%v:\n%s", args, out)
		}
	}
	if _, _, err := reader.run(t, "search", "cpf", "--base", "plat"); err == nil || !strings.Contains(err.Error(), "not consulted") {
		t.Errorf("--base on a broken copy: %v", err)
	}
}

// F-0764 crit. 7: --json carries the same lines, each saying its base.
func TestLinkedSearchJSON(t *testing.T) {
	reader, _ := searchFixture(t, []string{"invoice number format"}, "cpf field mask rule")
	type payload struct {
		Bases []struct {
			Base      string `json:"base"`
			Consulted bool   `json:"consulted"`
			Covers    bool   `json:"covers"`
			Results   []struct {
				Base     string `json:"base"`
				EntityID string `json:"entity_id"`
				Title    string `json:"title"`
			} `json:"results"`
		} `json:"bases"`
	}
	for _, args := range [][]string{{"search", "cpf field mask", "--json"}, {"search", "cpf field mask", "--json", "--details"}, {"search", "cpf field mask", "--base", "plat", "--json"}} {
		out := reader.ok(t, args...)
		var j payload
		if err := json.Unmarshal([]byte(out), &j); err != nil {
			t.Fatalf("%v: %v\n%s", args, err, out)
		}
		if len(j.Bases) != 1 || j.Bases[0].Base != "plat" || !j.Bases[0].Consulted || !j.Bases[0].Covers || len(j.Bases[0].Results) != 1 ||
			j.Bases[0].Results[0].Base != "plat" || j.Bases[0].Results[0].EntityID != "plat:N-0001" {
			t.Errorf("%v: %+v\n%s", args, j, out)
		}
		// crit. 4: the group that covers is the first thing read.
		if !strings.HasPrefix(out, "{\n  \"bases\"") {
			t.Errorf("%v: bases is not first:\n%s", args, out)
		}
	}
	if out := reader.ok(t, "search", "kubernetes", "--json"); strings.Contains(out, `"bases"`) {
		t.Errorf("no base answers, and bases is there:\n%s", out)
	}
}

// F-0764 crit. 1: a search only a base answers is not a question the project
// could not answer, and the log holds the base's full id.
func TestLinkedSearchIsNotAGap(t *testing.T) {
	reader, _ := searchFixture(t, []string{"invoice number format"}, "cpf field mask rule")
	reader.ok(t, "search", "cpf field mask")
	reader.ok(t, "search", "cpf field", "--base", "plat")
	reader.ok(t, "search", "cpf mask", "--json")
	reader.ok(t, "search", "kubernetes")
	out := reader.ok(t, "gaps")
	if strings.Contains(out, "cpf") || !strings.Contains(out, "kubernetes") {
		t.Errorf("gaps:\n%s", out)
	}
	log, err := os.ReadFile(strings.TrimSuffix(reader.repo, "repo") + "querylog.ndjson")
	if err != nil {
		t.Fatal(err)
	}
	if strings.Count(string(log), "plat:N-0001") < 3 {
		t.Errorf("log:\n%s", log)
	}
}

// F-0764 crit. 4: a project that only touches the question (weak) lets the
// base that covers it go first; its own group stays after the list.
func TestLinkedSearchWeakProject(t *testing.T) {
	reader, _ := searchFixture(t, []string{"cpf field of the old importer"}, "cpf field mask rule")
	out := reader.ok(t, "search", "cpf field mask")
	inOrder(t, out, "In force in plat:", "plat:N-0001 [", "Nothing in force in this project covers most of this search.", "N-0001 [active] cpf field of the old importer")
}

// F-0764 crit. 6: the search reads the copies: the backend being gone changes
// nothing.
func TestLinkedSearchUsesNoNetwork(t *testing.T) {
	reader, plat := searchFixture(t, []string{"invoice number format"}, "cpf field mask rule")
	if err := os.RemoveAll(plat.origin); err != nil {
		t.Fatal(err)
	}
	if out := reader.ok(t, "search", "cpf field mask"); !strings.Contains(out, "plat:N-0001 [active]") || strings.Contains(out, "not consulted") {
		t.Errorf("without the backend:\n%s", out)
	}
}

// F-0764 crit. 9: the guide explains the groups and --base.
func TestLinkedSearchGuide(t *testing.T) {
	out, err := execCerne(t, "guide", "how do I search only one linked base")
	if err != nil {
		t.Fatal(err)
	}
	first, _, _ := strings.Cut(strings.TrimPrefix(out, "## "), "\n## ")
	for _, want := range []string{"In force in plat:", "loosely related", "--base plat", "not consulted"} {
		if !strings.Contains(first, want) {
			t.Errorf("the first section misses %q:\n%s", want, first)
		}
	}
}

// F-0764 crit. 3, 7: no id of a base comes out without its name, the snippets
// included, where the highlight splits the id: text, --json and MCP.
func TestLinkedSearchSnippetIDs(t *testing.T) {
	reader, _ := searchFixture(t, []string{"invoice number format"}, "read 0002 before the deploy", "see N-0001 before anything")
	bare := regexp.MustCompile(`(^|[^:A-Za-z])«?N»?-«?0`)
	outs := map[string]string{
		"--details": reader.ok(t, "search", "0001", "--base", "plat", "--details"),
		"--json":    reader.ok(t, "search", "0001", "--json"),
	}
	cs, _, stop := startMCP(t, reader.dir)
	outs["mcp"] = callTool(t, cs, "search", map[string]any{"query": "0001", "details": true})
	if err := stop(); err != nil {
		t.Fatal(err)
	}
	for how, out := range outs {
		_, base, ok := strings.Cut(out, "plat:N-0002")
		if !ok || !strings.Contains(out, "«plat:N-0001»") {
			t.Errorf("%s: the snippet does not name the base:\n%s%s", how, out, base)
		}
		if how != "--json" && how != "mcp" && bare.MatchString(out) {
			t.Errorf("%s: an id without its base:\n%s", how, out)
		}
	}
}

// F-0764 crit. 2: every command quoted for what was left out lists exactly
// what was counted, a bare id and quotes in the question included.
func TestLinkedSearchCountsMatchTheirCommands(t *testing.T) {
	filler := []string{"deploy window", "retry queue", "night batch", "backup policy", "release notes"}
	matching := []string{"F-0042 cpf field mask one", "F-0042 cpf field mask two", "F-0042 cpf field mask three", "F-0042 cpf field mask four"}
	reader, _ := searchFixture(t, []string{"invoice number format"}, slices.Concat(matching, filler)...)
	for _, name := range []string{"web", "ops"} {
		other := newLinkedProj(t, name, "seed")
		other.notes(t, slices.Concat(matching, filler)...)
		reader.ok(t, "backend", "link", name, other.origin)
	}
	// F-0790 crit. 3 changes crit. 2 of F-0764: a loosely related group counts
	// without printing the command; the one to run is then the --json's.
	left := regexp.MustCompile(`(?m)^(\d+) (?:more|in force|loosely related) in ([a-z]+)(?:: cerne (search .*))?$`)
	for _, query := range []string{"F-0042", "cpf field mask", `cpf field's "mask" $HOME`, "-cpf field mask"} {
		// --dir goes before the "--" a question starting with "-" needs.
		search := func(args ...string) string {
			t.Helper()
			out, err := execCerne(t, append([]string{"search", "--dir", reader.dir}, args...)...)
			if err != nil {
				t.Fatalf("%v: %v\n%s", args, err, out)
			}
			return out
		}
		out := search("--", query)
		found := left.FindAllStringSubmatch(out, -1)
		if len(found) != 3 {
			t.Errorf("%q: %d left-out lines, want one per base:\n%s", query, len(found), out)
		}
		for _, m := range found {
			if m[3] == "" {
				m[3] = strings.TrimPrefix(baseCommand(m[2], query), "cerne ")
			}
			raw, err := exec.Command("sh", "-c", `printf '%s\0' `+m[3]).Output()
			if err != nil {
				t.Fatalf("sh %q: %v", m[3], err)
			}
			listed := search(strings.Split(strings.TrimSuffix(string(raw), "\x00"), "\x00")[1:]...)
			line := regexp.MustCompile(`(?m)^` + m[2] + `:N-\d+ \[`)
			n, err := strconv.Atoi(m[1])
			if err != nil {
				t.Fatal(err)
			}
			if got, want := len(line.FindAllString(listed, -1)), n+len(line.FindAllString(out, -1)); got != want {
				t.Errorf("%q: %q lists %d, counted %d:\n%s", query, m[3], got, want, listed)
			}
		}
	}
}

// F-0764 crit. 1, 4: with a project that covers the question the groups follow
// the configuration; only when it does not do the bases that cover go first.
func TestLinkedSearchOrder(t *testing.T) {
	reader, _ := searchFixture(t, []string{"queue retry backoff"}, "queue retry only here")
	web := newLinkedProj(t, "web", "seed")
	web.notes(t, "queue retry backoff at the web", "cpf field mask rule")
	reader.ok(t, "backend", "link", "web", web.origin)
	for _, args := range [][]string{{"search", "queue retry backoff"}, {"search", "queue retry backoff", "--details"}} {
		inOrder(t, reader.ok(t, args...), "In force now:", "In plat, loosely related:", "In force in web:")
	}
	out := reader.ok(t, "search", "queue retry backoff", "--json")
	inOrder(t, out, `"bases"`, `"base": "plat"`, `"base": "web"`)
	reader.notes(t, "invoice number format")
	reader.ok(t, "pull")
	inOrder(t, reader.ok(t, "search", "queue retry backoff"), "In force in web:", "In plat, loosely related:")
}

// F-0764 crit. 1: for the bases only a covering group answers a question, so
// linking a base does not empty the gaps.
func TestLinkedSearchLooseBaseIsAGap(t *testing.T) {
	reader, _ := searchFixture(t, []string{"invoice number format"}, "cpf field mask rule")
	for _, args := range [][]string{{"search", "cpf field zebra"}, {"search", "cpf field quokka", "--base", "plat"}, {"search", "cpf field yak", "--json"}} {
		if out := reader.ok(t, args...); !strings.Contains(out, "plat:N-0001") {
			t.Fatalf("%v: the base does not even touch it:\n%s", args, out)
		}
	}
	reader.ok(t, "search", "cpf field mask")
	out := reader.ok(t, "gaps")
	for _, want := range []string{"zebra", "quokka", "yak"} {
		if !strings.Contains(out, want) {
			t.Errorf("gaps misses %q:\n%s", want, out)
		}
	}
	if strings.Contains(out, "cpf field mask") {
		t.Errorf("a question a base covers is a gap:\n%s", out)
	}
}

// F-0764 crit. 1, 4: the log holds the ids in the order they were shown, so a
// read is counted at its position.
func TestLinkedSearchLogOrder(t *testing.T) {
	reader, _ := searchFixture(t, []string{"cpf field of the old importer"}, "cpf field mask rule")
	shown := func(args ...string) []string {
		t.Helper()
		reader.ok(t, args...)
		data, err := os.ReadFile(strings.TrimSuffix(reader.repo, "repo") + "querylog.ndjson")
		if err != nil {
			t.Fatal(err)
		}
		lines := strings.Split(strings.TrimSpace(string(data)), "\n")
		var q struct {
			Shown []string `json:"shown"`
		}
		if err := json.Unmarshal([]byte(lines[len(lines)-1]), &q); err != nil {
			t.Fatal(err)
		}
		return q.Shown
	}
	// The base covers what the project only touches: it is shown first.
	for _, args := range [][]string{{"search", "cpf field mask"}, {"search", "cpf field mask", "--details"}, {"search", "cpf field mask", "--json"}} {
		if got := shown(args...); !slices.Equal(got, []string{"plat:N-0001", "N-0001"}) {
			t.Errorf("%v: shown = %v", args, got)
		}
	}
	// The project covers: its group, then the base's.
	reader.notes(t, "cpf field mask here")
	reader.ok(t, "pull")
	for _, args := range [][]string{{"search", "cpf field mask"}, {"search", "cpf field mask", "--details"}} {
		if got := shown(args...); !slices.Equal(got, []string{"N-0001", "plat:N-0001"}) {
			t.Errorf("%v: shown = %v", args, got)
		}
	}
}

// F-0764 crit. 1: with --details the project's results are titled, so they do
// not read as the last base's.
func TestLinkedSearchDetailsTitlesTheResults(t *testing.T) {
	reader, _ := searchFixture(t, []string{"queue retry backoff"}, "queue retry backoff at the platform")
	out := reader.ok(t, "search", "queue retry backoff", "--details")
	inOrder(t, out, "In force now:", "In force in plat:", "\nOther results:\nN-0001 [active] queue retry backoff")
}

// F-0764 crit. 6: 'cerne pull' repairs what the search says it repairs, inside
// the window in which a fresh copy is not updated too. A read-only MCP server
// writes nothing, the mark included, and promises nothing.
func TestLinkedSearchPullRepairsTheIndex(t *testing.T) {
	reader, _ := searchFixture(t, []string{"invoice number format"}, "cpf field mask rule")
	bases, _ := app.OpenBases(reader.dir)
	if err := os.WriteFile(bases[0].IndexPath, []byte("not a database, at all"), 0o644); err != nil {
		t.Fatal(err)
	}
	out, err := jsonExec(reader.dir, true)([]string{"search", "cpf field mask"}, "")
	if err != nil || !strings.Contains(string(out), "not consulted") || strings.Contains(string(out), "rebuilds") || bases[0].IndexFailed() {
		t.Fatalf("read only: %v\n%s", err, out)
	}
	if out := reader.ok(t, "search", "cpf field mask"); !strings.Contains(out, "'cerne pull' rebuilds it") || !bases[0].IndexFailed() {
		t.Fatalf("broken:\n%s", out)
	}
	reader.ok(t, "pull")
	if out := reader.ok(t, "search", "cpf field mask"); !strings.Contains(out, "plat:N-0001 [active]") {
		t.Errorf("after pull:\n%s", out)
	}
}

// F-0764 crit. 2: 6 lines in all at the command, the rest counted per base.
func TestLinkedSearchSixInAll(t *testing.T) {
	matching := []string{"cpf field mask one", "cpf field mask two", "cpf field mask three", "cpf field mask four",
		"deploy window", "retry queue", "night batch", "backup policy", "release notes"}
	reader, _ := searchFixture(t, []string{"invoice number format"}, matching...)
	for _, name := range []string{"web", "ops"} {
		other := newLinkedProj(t, name, "seed")
		other.notes(t, matching...)
		reader.ok(t, "backend", "link", name, other.origin)
	}
	out := reader.ok(t, "search", "cpf field mask")
	if got := len(regexp.MustCompile(`(?m)^(plat|web|ops):N-`).FindAllString(out, -1)); got != 6 {
		t.Errorf("%d lines of the bases, want 6:\n%s", got, out)
	}
	inOrder(t, out, "1 more in plat: ", "1 more in web: ", "4 in force in ops: ")
}

// F-0764 crit. 7: the MCP search tool answers with the bases' lines, through
// the real command, summary, details and base.
func TestMCP_LinkedSearch(t *testing.T) {
	reader, _ := searchFixture(t, []string{"invoice number format"}, "cpf field mask rule")
	cs, _, stop := startMCP(t, reader.dir)
	for _, args := range []map[string]any{
		{"query": "cpf field mask"},
		{"query": "cpf field mask", "base": "plat"},
	} {
		if got := callTool(t, cs, "search", args); !strings.Contains(got, "In force in plat:\nplat:N-0001 [active] cpf field mask rule") {
			t.Errorf("%v:\n%s", args, got)
		}
	}
	got := callTool(t, cs, "search", map[string]any{"query": "cpf field mask", "details": true})
	var j struct {
		Bases []struct {
			Base    string `json:"base"`
			Results []struct {
				Base     string `json:"base"`
				EntityID string `json:"entity_id"`
			} `json:"results"`
		} `json:"bases"`
	}
	if err := json.Unmarshal([]byte(got), &j); err != nil {
		t.Fatalf("%v\n%s", err, got)
	}
	if len(j.Bases) != 1 || len(j.Bases[0].Results) != 1 || j.Bases[0].Results[0].Base != "plat" || j.Bases[0].Results[0].EntityID != "plat:N-0001" {
		t.Errorf("details: %+v", j)
	}
	if err := stop(); err != nil {
		t.Fatal(err)
	}
}

// F-0764 crit. 6: a search starts no update of a base, though one is due.
func TestLinkedSearchStartsNoRefresh(t *testing.T) {
	reader, _ := searchFixture(t, []string{"invoice number format"}, "cpf field mask rule")
	ageCopy(t, reader.dir, "plat")
	startBaseRefresh = func(string, string, app.Base) (<-chan struct{}, error) {
		t.Error("search started an update of a base")
		done := make(chan struct{})
		close(done)
		return done, nil
	}
	for _, args := range [][]string{{"search", "cpf field mask"}, {"search", "cpf field mask", "--details"}, {"search", "cpf field mask", "--base", "plat"}, {"search", "plat:N-0001", "--json"}} {
		reader.ok(t, args...)
	}
}

// F-0764 crit. 3: an id that carries another base's name keeps it in front of
// its own, however the highlight falls.
func TestLinkedSearchSnippetChain(t *testing.T) {
	reader, _ := searchFixture(t, []string{"invoice number format"}, "follow ops:N-0002 first zebra")
	for _, query := range []string{"zebra 0002", "zebra ops"} {
		out := reader.ok(t, "search", query, "--base", "plat", "--details")
		_, snippet, _ := strings.Cut(out, "\n  # ")
		if !strings.Contains(snippet, "plat:ops:N-0002") {
			t.Errorf("%q:\n%s", query, out)
		}
	}
}

// askedLine closes a search that neither the project nor a base covers.
func askedLine(names string) string {
	return "Nothing in force covers this question, and this search already asked this project and its linked bases (" + names +
		"): --base would only list more of the loosely related. To try other words, put them all in one search without --base, " +
		"which asks them all; if nothing covers it either, answer that no rule was found.\n"
}

// twoBases is searchFixture with plat and then web linked.
func twoBases(t *testing.T) (reader, web linkedProj) {
	t.Helper()
	reader, _ = searchFixture(t, []string{"invoice number format"}, "cpf field mask rule")
	web = newLinkedProj(t, "web", "seed")
	web.notes(t, "deploy window freeze")
	reader.ok(t, "backend", "link", "web", web.origin)
	reader.ok(t, "pull")
	return reader, web
}

// F-0790 crit. 1: a question nothing covers ends by naming every base it
// asked, one with nothing to show included.
func TestLinkedSearchSaysWhoWasAsked(t *testing.T) {
	reader, _ := twoBases(t)
	for _, args := range [][]string{
		{"search", "cpf field zebra"}, {"search", "cpf field zebra", "--details"}, // plat only touches it, web holds nothing
		{"search", "quokka"}, {"search", "quokka", "--details"}, // nothing anywhere
		{"search", "invoice number zebra"}, // the project only touches it
	} {
		if out := reader.ok(t, args...); !strings.HasSuffix(out, "\n"+askedLine("plat, web")) || strings.Count(out, "already asked") != 1 {
			t.Errorf("%v:\n%s", args, out)
		}
	}
	// The line comes after what --details closes with.
	reader.notes(t, "invoice number format", "cpf field zebra of old")
	reader.ok(t, "note", "retire", "N-0002", "--reason", "gone")
	out := reader.ok(t, "search", "cpf field zebra", "--details")
	inOrder(t, out, "abandoned result left out", askedLine("plat, web"))
}

// F-0790 crit. 2: a base that was not consulted is not named as consulted,
// and keeps its own notice.
func TestLinkedSearchAskedLineLeavesOutTheUnread(t *testing.T) {
	reader, _ := twoBases(t)
	bases, _ := app.OpenBases(reader.dir)
	if err := os.Remove(bases[1].IndexPath); err != nil {
		t.Fatal(err)
	}
	out := reader.ok(t, "search", "quokka")
	if !strings.HasSuffix(out, askedLine("plat")) || !strings.Contains(out, "base web was not consulted") {
		t.Errorf("web has no copy:\n%s", out)
	}
	if err := os.Remove(bases[0].IndexPath); err != nil {
		t.Fatal(err)
	}
	out = reader.ok(t, "search", "quokka")
	if strings.Contains(out, "already asked") || strings.Count(out, "was not consulted") != 2 {
		t.Errorf("no base has a copy:\n%s", out)
	}
}

// F-0790 crit. 5: no line when somebody covers the question, on a search by
// id, or with a flag that does not ask the bases.
func TestLinkedSearchNoAskedLine(t *testing.T) {
	reader, _ := twoBases(t)
	for _, args := range [][]string{
		{"search", "invoice number format"}, {"search", "invoice number format", "--details"},
		{"search", "cpf field mask"}, {"search", "cpf field mask", "--details"},
		{"search", "F-0764"}, {"search", "f-0764", "--details"}, {"search", "outra:N-0001"}, {"search", "plat:N-0009"},
		{"search", "quokka", "--per-doc"}, {"search", "quokka", "--history"}, {"search", "quokka", "--works"},
	} {
		if out := reader.ok(t, args...); strings.Contains(out, "already asked") {
			t.Errorf("%v:\n%s", args, out)
		}
	}
}

// F-0790 crit. 7: the --json does not change.
func TestLinkedSearchAskedLineNotInJSON(t *testing.T) {
	reader, _ := twoBases(t)
	for _, args := range [][]string{{"search", "quokka", "--json"}, {"search", "cpf field zebra", "--json"}} {
		out := reader.ok(t, args...)
		if !json.Valid([]byte(out)) || strings.Contains(out, "already asked") || strings.Contains(out, `"base": "web"`) {
			t.Errorf("%v:\n%s", args, out)
		}
	}
}

// F-0790 crit. 3: in a search of the project, a group that does not cover the
// question counts what it left out without the command that lists it; one
// that covers keeps the command.
func TestLinkedSearchLooseGroupHasNoCommand(t *testing.T) {
	matching := []string{"cpf field mask one", "cpf field mask two", "cpf field mask three", "cpf field mask four",
		"deploy window", "retry queue", "night batch", "backup policy", "release notes"}
	reader, _ := searchFixture(t, []string{"invoice number format"}, matching...)
	for _, args := range [][]string{{"search", "cpf field zebra"}, {"search", "cpf field zebra", "--details"}} {
		out := reader.ok(t, args...)
		if !strings.Contains(out, "In plat, loosely related:") || !strings.Contains(out, "\n1 more in plat\n") || strings.Contains(out, "--base plat") {
			t.Errorf("%v:\n%s", args, out)
		}
	}
	if out := reader.ok(t, "search", "cpf field mask"); !strings.Contains(out, "\n1 more in plat: cerne search --base plat 'cpf field mask'\n") {
		t.Errorf("the group that covers lost its command:\n%s", out)
	}
	if out := reader.ok(t, "search", "cpf field zebra", "--base", "plat", "--limit", "2"); !strings.Contains(out, "2 more in plat: cerne search --base plat ") {
		t.Errorf("--base with --limit:\n%s", out)
	}
	// With no place left in the answer, the group is only its count.
	for _, name := range []string{"web", "ops"} {
		other := newLinkedProj(t, name, "seed")
		other.notes(t, matching...)
		reader.ok(t, "backend", "link", name, other.origin)
	}
	if out := reader.ok(t, "search", "cpf field zebra"); !strings.HasSuffix(strings.SplitAfter(out, "loosely related in ops")[0], "\n4 loosely related in ops") || strings.Contains(out, "--base ops") {
		t.Errorf("no place left:\n%s", out)
	}
	// crit. 7: the --json keeps the command.
	if out := reader.ok(t, "search", "cpf field zebra", "--json"); !strings.Contains(out, `"command": "cerne search --base plat 'cpf field zebra'"`) {
		t.Errorf("--json lost the command:\n%s", out)
	}
}

// F-0790 crit. 4: a search of one base that finds nothing covering it points
// at the search that asks everyone; a search by id does not.
func TestLinkedSearchBaseAloneHint(t *testing.T) {
	reader, _ := searchFixture(t, []string{"invoice number format"}, "cpf field mask rule")
	const hint = "The same search without --base asks this project and every linked base at once: cerne search "
	for query, quoted := range map[string]string{
		"quokka":          `'quokka'`,          // nothing
		"cpf field zebra": `'cpf field zebra'`, // only touched
		"-quokka":         `-- '-quokka'`,
	} {
		out, err := execCerne(t, "search", "--dir", reader.dir, "--base", "plat", "--", query)
		if err != nil || !strings.HasSuffix(out, "\n"+hint+quoted+"\n") || strings.Contains(out, "already asked") {
			t.Errorf("%q: %v\n%s", query, err, out)
		}
	}
	for _, args := range [][]string{
		{"search", "cpf field mask", "--base", "plat"}, {"search", "plat:N-0009"}, {"search", "plat:N-0001"},
		{"search", "N-0009", "--base", "plat"}, {"search", "quokka", "--base", "plat", "--json"},
	} {
		if out := reader.ok(t, args...); strings.Contains(out, "without --base") {
			t.Errorf("%v:\n%s", args, out)
		}
	}
}

// F-0790 crit. 9: the guide explains the closing line and when to use --base.
func TestLinkedSearchAskedLineGuide(t *testing.T) {
	out, err := execCerne(t, "guide", "cerne search says this search already asked this project and its linked bases, should I use --base")
	if err != nil {
		t.Fatal(err)
	}
	first, _, _ := strings.Cut(strings.TrimPrefix(out, "## "), "\n## ")
	for _, want := range []string{"already asked this project and its linked bases", "without `--base`", "asks them all", "put them all in one search"} {
		if !strings.Contains(first, want) {
			t.Errorf("the first section misses %q:\n%s", want, first)
		}
	}
}

// F-0790 crit. 7, 8: the MCP search tool says it with the command's text, and
// the question is still a gap.
func TestMCP_LinkedSearchAskedLine(t *testing.T) {
	reader, _ := searchFixture(t, []string{"invoice number format"}, "cpf field mask rule")
	cs, _, stop := startMCP(t, reader.dir)
	if got := callTool(t, cs, "search", map[string]any{"query": "quokka"}); !strings.HasSuffix(got, askedLine("plat")) {
		t.Errorf("search:\n%s", got)
	}
	if got := callTool(t, cs, "search", map[string]any{"query": "yak", "base": "plat"}); !strings.Contains(got, "without --base") {
		t.Errorf("search of a base:\n%s", got)
	}
	if err := stop(); err != nil {
		t.Fatal(err)
	}
	if out := reader.ok(t, "gaps"); !strings.Contains(out, "quokka") || !strings.Contains(out, "yak") {
		t.Errorf("gaps:\n%s", out)
	}
}

// F-0790 crit. 6: with no linked base a question nothing answers prints what
// it printed before, byte for byte.
func TestLinkedSearchNoBasesNoAskedLine(t *testing.T) {
	t.Setenv("CERNE_ACTOR", "")
	t.Setenv("CERNE_CONFIG_DIR", t.TempDir())
	t.Setenv("CERNE_CACHE_DIR", t.TempDir())
	bare := newLinkedProj(t, "bare", "rule")
	bare.ok(t, "search", "rule") // builds the index, which says so once
	for _, args := range [][]string{{"search", "quokka"}, {"search", "quokka", "--details"}} {
		if out := bare.ok(t, args...); out != "Nothing found for \"quokka\".\n" {
			t.Errorf("%v: %q", args, out)
		}
	}
}
