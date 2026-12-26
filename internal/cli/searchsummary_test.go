package cli

import (
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/henriquesakata/cerne/internal/app"
	"github.com/henriquesakata/cerne/internal/domain"
	"github.com/henriquesakata/cerne/internal/index"
	"github.com/henriquesakata/cerne/internal/store"
)

// seedNote writes a note straight into the cached clone: search is offline and
// reads it as-is.
func seedNote(t *testing.T, repoDir, id string, state domain.NoteState, title, body string) {
	t.Helper()
	now := time.Now().UTC()
	if err := store.SaveNote(repoDir, store.Note{ID: id, Title: title, State: state, CreatedAt: now, UpdatedAt: now}); err != nil {
		t.Fatalf("SaveNote: %v", err)
	}
	p := filepath.Join(repoDir, "content", "notes", id+".md")
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
}

// summaryFixture: cards F-0001..F-<cards> with "parcelas" in the spec, one
// active note about it, and one active and one closed work.
func summaryFixture(t *testing.T, cards int) (projDir, repoDir string) {
	t.Helper()
	projDir, _, repoDir = setupProject(t)
	var ids []string
	for i := 1; i <= cards; i++ { // all first: feature new resets uncommitted docs
		ids = append(ids, newFeature(t, projDir, fmt.Sprintf("Cartao %d", i), i))
	}
	for _, id := range ids {
		writeDoc(t, repoDir, id, "spec.md", realDoc(id, "As parcelas do cartao no extrato."))
	}
	seedNote(t, repoDir, "N-0001", domain.NoteActive, "Parcelas sem juros", "Nunca cobrar juros nas parcelas.")
	commitBackend(t, repoDir)
	for _, title := range []string{"Conciliar parcelas", "Fechar parcelas antigas"} {
		if _, err := execCerne(t, "work", "start", title, "--agent", "ana", "--dir", projDir); err != nil {
			t.Fatalf("work start: %v", err)
		}
	}
	if out, err := execCerne(t, "work", "done", "W-0002", "--dir", projDir); err != nil {
		t.Fatalf("work done: %v\n%s", err, out)
	}
	_ = os.Remove(indexPathFor(repoDir))
	if _, err := execCerne(t, "search", "nada", "--dir", projDir); err != nil { // builds the index
		t.Fatal(err)
	}
	return projDir, repoDir
}

const (
	groupTitle = "In force now:\n"
	group      = groupTitle + "N-0001 [active] Parcelas sem juros\n"
)

func cardLines(n int) string {
	var b strings.Builder
	for i := 1; i <= n; i++ {
		fmt.Fprintf(&b, "F-%04d [candidate] Cartao %d\n", i, i)
	}
	return b.String()
}

func search(t *testing.T, projDir string, args ...string) string {
	t.Helper()
	out, err := execCerne(t, append(append([]string{"search"}, args...), "--dir", projDir)...)
	if err != nil {
		t.Fatalf("search %v: %v\n%s", args, err, out)
	}
	return out
}

// F-0720 crit. 1, 2, 3, 4, 5: the default answer is the group in force, then
// five of the rest without it, the active works, and what was left out.
func TestSearchSummary(t *testing.T) {
	projDir, _ := summaryFixture(t, 7)
	want := group + "\nOther results:\n" + cardLines(5) +
		"\nWorks:\nW-0001 [active] ana — Conciliar parcelas\n" +
		"2 more results and 1 closed work: cerne search 'parcelas' --details; read one with cerne show <id>\n"
	if got := search(t, projDir, "parcelas"); got != want {
		t.Fatalf("summary =\n%s\nwant:\n%s", got, want)
	}
	// --limit sizes the list, not the group.
	want = group + "\nOther results:\n" + cardLines(2) +
		"\nWorks:\nW-0001 [active] ana — Conciliar parcelas\n" +
		"5 more results and 1 closed work: cerne search 'parcelas' --details; read one with cerne show <id>\n"
	if got := search(t, projDir, "parcelas", "--limit", "2"); got != want {
		t.Fatalf("--limit 2 =\n%s\nwant:\n%s", got, want)
	}
}

// F-0756 crit. 1, 2, 3, 5: with five entries in force, three open the summary
// and the MCP tool's answer, five cards follow, and the other two close it;
// --json and --details keep the whole group. The long notes rank below the cards.
func TestSearchSummaryThreeInForceThenTheBest(t *testing.T) {
	projDir, repoDir := summaryFixture(t, 7)
	for i := 2; i <= 5; i++ {
		seedNote(t, repoDir, fmt.Sprintf("N-%04d", i), domain.NoteActive, "Juros", "Nas parcelas. "+strings.Repeat("Um texto comprido desce na lista. ", 60))
	}
	for i := 6; i <= 40; i++ { // the word has to be rare to count
		seedNote(t, repoDir, fmt.Sprintf("N-%04d", i), domain.NoteActive, "Outro assunto", "Sem relação.")
	}
	commitBackend(t, repoDir)
	_ = os.Remove(indexPathFor(repoDir))
	search(t, projDir, "nada") // builds the index

	got := search(t, projDir, "parcelas")
	opening, tail, _ := strings.Cut(strings.TrimPrefix(got, groupTitle), "\nOther results:\n")
	list, rest, ok := strings.Cut(tail, "\nAlso in force:\n")
	rest, _, _ = strings.Cut(rest, "\n\n")
	if !ok || strings.Count(opening, "N-") != 3 || strings.Count(list, "F-") != 5 {
		t.Fatalf("summary =\n%s", got)
	}
	for i := 1; i <= 5; i++ {
		if id := fmt.Sprintf("N-%04d ", i); strings.Count(got, id) != 1 {
			t.Errorf("%s shows %d times:\n%s", id, strings.Count(got, id), got)
		}
	}
	if d := search(t, projDir, "parcelas", "--details"); strings.Count(strings.SplitN(d, "\n\n", 2)[0], "N-") != 5 {
		t.Errorf("--details does not open with the whole group:\n%s", d)
	}
	var j struct {
		Current []json.RawMessage `json:"current"`
	}
	if err := json.Unmarshal([]byte(search(t, projDir, "parcelas", "--json")), &j); err != nil || len(j.Current) != 5 {
		t.Errorf("--json current = %d, %v", len(j.Current), err)
	}
}

// F-0720 crit. 3, 5: with no knowledge above the floor there is no group title;
// with nothing left out there is no closing line. F-0742 crit. 4: the answer
// says nothing in force covers the search, and titles the rest.
func TestSearchSummaryWithoutGroupOrLeftovers(t *testing.T) {
	projDir, _, repoDir := setupProject(t)
	id := newFeature(t, projDir, "Cartao 1", 1)
	writeDoc(t, repoDir, id, "spec.md", realDoc(id, "As parcelas do cartao no extrato."))
	want := "Building index...\n" + nothingLine + "\nOther results:\n" + cardLines(1)
	if got := search(t, projDir, "parcelas"); got != want {
		t.Fatalf("summary = %q, want %q", got, want)
	}
}

// F-0720 crit. 1: a superseded entity says by which, on its one line; F-0742
// crit. 4: none is in force.
func TestSearchSummarySuperseded(t *testing.T) {
	projDir, _, repoDir := setupProject(t)
	now := time.Now().UTC()
	for _, f := range []store.Feature{
		{ID: "F-0001", Title: "Boletos", State: domain.StateSuperseded, SupersededBy: "F-0002", CreatedAt: now, UpdatedAt: now},
		{ID: "F-0002", Title: "Pagamentos", State: domain.StateCandidate, CreatedAt: now, UpdatedAt: now},
	} {
		if err := store.SaveFeature(repoDir, f); err != nil {
			t.Fatal(err)
		}
	}
	writeDoc(t, repoDir, "F-0001", "spec.md", realDoc("F-0001", "Emitir boleto."))
	want := "Building index...\n" + nothingLine + "\nOther results:\nF-0001 [superseded → F-0002] Boletos\n"
	if got := search(t, projDir, "boleto", "--history"); got != want {
		t.Fatalf("summary = %q, want %q", got, want)
	}
}

// F-0720 crit. 5: the printed next step runs as written, whatever the term has.
func TestSearchSummaryCommandRuns(t *testing.T) {
	projDir, _, repoDir := setupProject(t)
	term := `parcelas "$HOME" it's`
	var ids []string
	for i := 1; i <= 7; i++ {
		ids = append(ids, newFeature(t, projDir, fmt.Sprintf("Cartao %d", i), i))
	}
	for _, id := range ids {
		writeDoc(t, repoDir, id, "spec.md", realDoc(id, term))
	}
	out := search(t, projDir, term)
	_, line, ok := strings.Cut(out, ": cerne ")
	line, _, ok2 := strings.Cut(line, "; read one with")
	if !ok || !ok2 {
		t.Fatalf("no closing line:\n%s", out)
	}
	raw, err := exec.Command("sh", "-c", `printf '%s\0' `+line).Output()
	if err != nil {
		t.Fatalf("sh %q: %v", line, err)
	}
	args := strings.Split(strings.TrimSuffix(string(raw), "\x00"), "\x00")
	if len(args) != 3 || args[0] != "search" || args[1] != term || args[2] != "--details" {
		t.Fatalf("printed %q runs as %q", line, args)
	}
}

// F-0720 crit. 6: --details is the group and then the answer of before this
// feature, byte for byte (the golden was captured with it).
func TestSearchDetails(t *testing.T) {
	projDir, _ := summaryFixture(t, 7)
	today, err := os.ReadFile(filepath.Join("testdata", "search_details.golden"))
	if err != nil {
		t.Fatal(err)
	}
	want := group + "\n" + string(today)
	if got := search(t, projDir, "parcelas", "--details"); got != want {
		t.Fatalf("--details =\n%s\nwant:\n%s", got, want)
	}
	for _, flag := range []string{"--per-doc", "--works"} {
		if out, err := execCerne(t, "search", "parcelas", "--details", flag, "--dir", projDir); err == nil {
			t.Errorf("--details %s accepted:\n%s", flag, out)
		}
	}
	if a, b := search(t, projDir, "parcelas", "--json"), search(t, projDir, "parcelas", "--json", "--details"); a != b {
		t.Errorf("--details changed --json:\n%s\nvs\n%s", a, b)
	}
}

// F-0720 crit. 8: --json carries the group in current, always present, with the
// fields of a results item; results is the one of before this feature.
func TestSearchJSONCurrent(t *testing.T) {
	projDir, _ := summaryFixture(t, 7)
	golden, err := os.ReadFile(filepath.Join("testdata", "search_results.golden"))
	if err != nil {
		t.Fatal(err)
	}
	var m map[string]json.RawMessage
	out := search(t, projDir, "parcelas", "--json")
	if err := json.Unmarshal([]byte(out), &m); err != nil {
		t.Fatalf("not JSON: %v\n%s", err, out)
	}
	if string(m["results"]) != string(golden) {
		t.Fatalf("results changed:\n%s\nwant:\n%s", m["results"], golden)
	}
	var current []map[string]any
	if err := json.Unmarshal(m["current"], &current); err != nil || len(current) != 1 {
		t.Fatalf("current = %s, %v", m["current"], err)
	}
	for _, k := range []string{"entity_id", "kind", "doc", "state", "title", "snippet", "docs"} {
		if _, ok := current[0][k]; !ok {
			t.Errorf("current lacks %q: %v", k, current[0])
		}
	}
	for _, args := range [][]string{{"zzzz", "--json"}, {"parcelas", "--json", "--per-doc"}} {
		if out := search(t, projDir, args...); !strings.Contains(out, `"current": []`) {
			t.Errorf("%v: want current [] in:\n%s", args, out)
		}
	}
}

// F-0720 crit. 8: the MCP search tool answers the summary, and the whole
// answer in JSON with details.
func TestMCPSearchSummaryAndDetails(t *testing.T) {
	projDir, _ := summaryFixture(t, 7)
	cs, _, stop := startMCP(t, projDir)
	brief := callTool(t, cs, "search", map[string]any{"query": "parcelas"})
	full := callTool(t, cs, "search", map[string]any{"query": "parcelas", "details": true})
	if err := stop(); err != nil {
		t.Fatalf("cerne mcp: %v", err)
	}
	if !strings.HasPrefix(brief, group) || strings.Contains(brief, "«") {
		t.Errorf("default is not the summary:\n%s", brief)
	}
	if !json.Valid([]byte(full)) || !strings.Contains(full, `"snippet"`) || !strings.Contains(full, `"current"`) {
		t.Errorf("details is not the whole answer:\n%s", full)
	}
}

// F-0720 crit. 10: the search logs the ids of the group apart from the first
// three of the list, and marks --details; results stays what matched.
func TestSearchLogsGroupAndDetails(t *testing.T) {
	projDir, repoDir := summaryFixture(t, 7)
	search(t, projDir, "parcelas")
	search(t, projDir, "parcelas", "--details")
	log := app.RecentQueries(filepath.Dir(repoDir), 2)
	full, brief := log[0], log[1]
	if !reflect.DeepEqual(brief.Current, []string{"N-0001"}) || brief.Details ||
		!reflect.DeepEqual(brief.Top, []string{"F-0001", "F-0002", "F-0003"}) || brief.Results != 10 {
		t.Errorf("summary line = %+v", brief)
	}
	if !full.Details || !reflect.DeepEqual(full.Current, []string{"N-0001"}) || full.Top[0] != "N-0001" {
		t.Errorf("details line = %+v", full)
	}
}

// F-0720 crit. 5: --details lists at most maxWorkHits works, so a longer list
// of works is sent to --works, which has them all.
func TestSearchSummaryManyWorks(t *testing.T) {
	projDir, _, repoDir := setupProject(t)
	now := time.Now().UTC()
	for i := 1; i <= 12; i++ {
		if err := store.SaveFeature(repoDir, store.Feature{ID: fmt.Sprintf("F-%04d", i), Title: fmt.Sprintf("Cartao %d", i), State: domain.StateCandidate, CreatedAt: now, UpdatedAt: now}); err != nil {
			t.Fatal(err)
		}
	}
	for i := 1; i <= 9; i++ {
		w := store.Work{ID: fmt.Sprintf("W-%04d", i), Title: fmt.Sprintf("Cartao lote %d", i), State: domain.WorkActive, Actor: "ana", CreatedAt: now, UpdatedAt: now}
		if i > 7 {
			w.State = domain.WorkDone
		}
		if err := store.SaveWork(repoDir, w); err != nil {
			t.Fatal(err)
		}
	}
	out := search(t, projDir, "cartao")
	// Two of the twelve are past what --details lists: the count is a floor.
	want := "5+ more results: cerne search 'cartao' --details; 2 more active works and 2 closed works: cerne search 'cartao' --works; read one with cerne show <id>\n"
	if !strings.HasSuffix(out, want) {
		t.Fatalf("summary =\n%s\nwant the end:\n%s", out, want)
	}
	if all := search(t, projDir, "cartao", "--works"); strings.Count(all, "W-00") != 9 {
		t.Fatalf("--works =\n%s", all)
	}
	// Works alone: no --details step, nor "Nothing found".
	out = search(t, projDir, "lote")
	if strings.Contains(out, "--details") || strings.Contains(out, "Nothing found") ||
		!strings.HasSuffix(out, "\n2 more active works and 2 closed works: cerne search 'lote' --works; read one with cerne show <id>\n") {
		t.Fatalf("works only =\n%s", out)
	}
	// A --limit past --details leaves the rest to a larger one.
	if out := search(t, projDir, "cartao", "--limit", "10"); !strings.Contains(out, "\n2+ more results: cerne search 'cartao' --limit 20; 2 more active works") {
		t.Fatalf("--limit 10 =\n%s", out)
	}
	if out := search(t, projDir, "cartao", "--limit", "0"); strings.Contains(out, "Nothing found") {
		t.Fatalf("--limit 0 =\n%s", out)
	}
	if out := search(t, projDir, "cartao", "--limit", "12"); strings.Contains(out, "more results") {
		t.Fatalf("--limit 12 =\n%s", out)
	}
	if log := app.RecentQueries(filepath.Dir(repoDir), 1); log[0].Results != 12+maxWorkHits {
		t.Fatalf("the log of --limit 12 counts %d", log[0].Results)
	}
	// Crit. 6: --details lists ten, or --limit.
	for args, n := range map[string]int{"": 10, "3": 3} {
		cmd := []string{"cartao", "--details"}
		if args != "" {
			cmd = append(cmd, "--limit", args)
		}
		if out := search(t, projDir, cmd...); strings.Count(out, "[candidate] Cartao") != n {
			t.Fatalf("%v lists other than %d:\n%s", cmd, n, out)
		}
	}
	// Crit. 3: --limit -1 lists every match, as before.
	if out := search(t, projDir, "cartao", "--limit", "-1"); strings.Count(out, "[candidate] Cartao") != 12 {
		t.Fatalf("--limit -1 =\n%s", out)
	}
}

// F-0720 crit. 8: the MCP tool returns stdout alone, so its summary carries the
// warning of an old index.
func TestMCPSearchSummaryIndexAge(t *testing.T) {
	projDir := ageFixture(t, 25*time.Hour, true)
	cs, _, stop := startMCP(t, projDir)
	out := callTool(t, cs, "search", map[string]any{"query": "parcelas"})
	if err := stop(); err != nil {
		t.Fatalf("cerne mcp: %v", err)
	}
	if !strings.HasPrefix(out, "note: search index last synced 25h ago"+indexAgeSuffix) {
		t.Fatalf("no index age:\n%s", out)
	}
}

// F-0720 crit. 2, 6: a word the group matches by its stem alone never says
// that nothing was found.
func TestSearchDetailsGroupOnly(t *testing.T) {
	projDir, _, repoDir := setupProject(t)
	seedNote(t, repoDir, "N-0001", domain.NoteActive, "Valor estornado", "O valor estornado volta em 3 dias.")
	commitBackend(t, repoDir)
	out := search(t, projDir, "estornar", "--details")
	if !strings.Contains(out, "N-0001 [active] Valor estornado") || strings.Contains(out, "Nothing found") {
		t.Fatalf("--details =\n%s", out)
	}
}

// F-0720 crit. 1: a research has no state, so its line has no brackets.
func TestSummaryLineWithoutState(t *testing.T) {
	r := index.EntityResult{Result: index.Result{EntityID: "Q-0001", Kind: "research", Title: "Pergunta"}}
	if got := summaryLine(r); got != "Q-0001 Pergunta" {
		t.Fatalf("line = %q", got)
	}
}

// F-0721 crit. 5: the shown ids are the ones printed, in print order: --per-doc
// computes and prints no group in force, so none goes first.
func TestSearchPerDocLogsWhatItPrinted(t *testing.T) {
	projDir, repoDir := summaryFixture(t, 3)
	out := search(t, projDir, "parcelas", "--per-doc")
	var printed []string
	for _, m := range regexp.MustCompile(`(?m)^([A-Z]+-\d{4})\b`).FindAllStringSubmatch(out, -1) {
		if !slices.Contains(printed, m[1]) {
			printed = append(printed, m[1])
		}
	}
	line := app.RecentQueries(filepath.Dir(repoDir), 1)[0]
	if len(printed) == 0 || !reflect.DeepEqual(line.Shown, printed) {
		t.Fatalf("shown = %v, printed = %v\n%s", line.Shown, printed, out)
	}
}
