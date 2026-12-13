package cli

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/henriquesakata/cerne/internal/app"
	"github.com/henriquesakata/cerne/internal/gitback"
)

// queryLog reads the query log of the project whose clone is repoDir.
func queryLog(t *testing.T, repoDir string) []app.QueryRecord {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join(filepath.Dir(repoDir), "querylog.ndjson"))
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		t.Fatal(err)
	}
	var out []app.QueryRecord
	for _, l := range strings.Split(strings.TrimSpace(string(raw)), "\n") {
		var q app.QueryRecord
		if json.Unmarshal([]byte(l), &q) == nil {
			out = append(out, q)
		}
	}
	return out
}

// queryProject is a project with one feature whose spec mentions "parcelas".
func queryProject(t *testing.T) (projDir, repoDir string) {
	t.Helper()
	projDir, _, repoDir = setupProject(t)
	id := newFeature(t, projDir, "Parcelamento", 1)
	writeDoc(t, repoDir, id, "spec.md", realDoc(id, "Dividir compras em parcelas mensais sem juros."))
	if _, err := gitback.CommitAndPush(repoDir, "spec"); err != nil {
		t.Fatal(err)
	}
	return projDir, repoDir
}

// F-0590 crit. 1: a terminal search adds a line with the command, the cli
// channel, the actor from CERNE_ACTOR, the text, the count and the top ids.
func TestSearchRecordsQuery(t *testing.T) {
	projDir, repoDir := queryProject(t)
	if out, err := execCerne(t, "search", "parcelas", "--dir", projDir); err != nil {
		t.Fatalf("search: %v\n%s", err, out)
	}
	t.Setenv("CERNE_ACTOR", "agent")
	if out, err := execCerne(t, "search", "zzzz", "--json", "--dir", projDir); err != nil {
		t.Fatalf("search: %v\n%s", err, out)
	}
	got := queryLog(t, repoDir)
	if len(got) != 2 {
		t.Fatalf("lines = %+v, want 2", got)
	}
	a, b := got[0], got[1]
	if a.Command != "search" || a.Channel != "cli" || a.Actor != "human" || a.Query != "parcelas" ||
		a.Results != 1 || strings.Join(a.Top, ",") != "F-0001" || a.TS.IsZero() {
		t.Fatalf("first = %+v", a)
	}
	if b.Actor != "agent" || b.Query != "zzzz" || b.Results != 0 || len(b.Top) != 0 {
		t.Fatalf("second = %+v", b)
	}
}

// F-0590 crit. 1: ask records too; --works lists works, not knowledge, and
// does not.
func TestAskRecordsQuery(t *testing.T) {
	projDir, repoDir := queryProject(t)
	if out, err := execCerne(t, "ask", "parcelas", "--dir", projDir); err != nil {
		t.Fatalf("ask: %v\n%s", err, out)
	}
	if out, err := execCerne(t, "search", "parcelas", "--works", "--dir", projDir); err != nil {
		t.Fatalf("search --works: %v\n%s", err, out)
	}
	got := queryLog(t, repoDir)
	if len(got) != 1 || got[0].Command != "ask" || got[0].Channel != "cli" || got[0].Query != "parcelas" ||
		got[0].Results == 0 || len(got[0].Top) == 0 {
		t.Fatalf("lines = %+v", got)
	}
}

// F-0590 crit. 1: the MCP search and ask tools run the same commands through
// jsonExec, recorded on the mcp channel.
func TestMCPSearchRecordsQueryAsMCP(t *testing.T) {
	projDir, repoDir := queryProject(t)
	t.Setenv("CERNE_ACTOR", "agent") // what cerne mcp sets for its client
	exec := jsonExec(projDir, false)
	if _, err := exec([]string{"search", "parcelas", "--json"}, ""); err != nil {
		t.Fatal(err)
	}
	if _, err := exec([]string{"ask", "parcelas", "--json"}, ""); err != nil {
		t.Fatal(err)
	}
	got := queryLog(t, repoDir)
	if len(got) != 2 || got[0].Channel != "mcp" || got[1].Channel != "mcp" ||
		got[0].Command != "search" || got[1].Command != "ask" || got[0].Actor != "agent" {
		t.Fatalf("lines = %+v", got)
	}
}

// F-0590 crit. 2: a log that cannot be written changes neither the answer nor
// the exit code.
func TestQueryLogFailureKeepsSearch(t *testing.T) {
	projDir, repoDir := queryProject(t)
	want, err := execCerne(t, "search", "parcelas", "--json", "--dir", projDir)
	if err != nil {
		t.Fatal(err)
	}
	logPath := filepath.Join(filepath.Dir(repoDir), "querylog.ndjson")
	if err := os.RemoveAll(logPath); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(logPath, 0o755); err != nil { // a directory cannot be appended to
		t.Fatal(err)
	}
	got, err := execCerne(t, "search", "parcelas", "--json", "--dir", projDir)
	if err != nil || got != want {
		t.Fatalf("err %v\nwant %s\ngot %s", err, want, got)
	}
	if out, err := execCerne(t, "ask", "parcelas", "--dir", projDir); err != nil {
		t.Fatalf("ask: %v\n%s", err, out)
	}
}

// F-0590 crit. 1 (review round 1): the actor is the one the rest of cerne
// resolves, so an agent shell without CERNE_ACTOR (Claude Code's CLAUDECODE=1)
// is logged as an agent and a plain shell as the human.
func TestQueryActorFromAgentShell(t *testing.T) {
	projDir, repoDir := queryProject(t)
	t.Setenv("CLAUDECODE", "1")
	if out, err := execCerne(t, "search", "parcelas", "--dir", projDir); err != nil {
		t.Fatalf("search: %v\n%s", err, out)
	}
	t.Setenv("CLAUDECODE", "")
	if out, err := execCerne(t, "search", "parcelas", "--dir", projDir); err != nil {
		t.Fatalf("search: %v\n%s", err, out)
	}
	got := queryLog(t, repoDir)
	if len(got) != 2 || got[0].Actor != "agent" || got[1].Actor != "human" {
		t.Fatalf("lines = %+v, want agent then human", got)
	}
}

// F-0590 crit. 1 (review round 1): a search that found only works answered
// something: the count and the top ids include the works shown.
func TestSearchCountsWorkHits(t *testing.T) {
	projDir, repoDir := queryProject(t)
	if out, err := execCerne(t, "work", "start", "Migrar o kpack para buildpacks", "--dir", projDir); err != nil {
		t.Fatalf("work start: %v\n%s", err, out)
	}
	out, err := execCerne(t, "search", "kpack", "--dir", projDir)
	if err != nil || !strings.Contains(out, "W-0001") {
		t.Fatalf("search: %v\n%s", err, out)
	}
	got := queryLog(t, repoDir)
	if len(got) != 1 || got[0].Results != 1 || strings.Join(got[0].Top, ",") != "W-0001" {
		t.Fatalf("lines = %+v, want one result, W-0001", got)
	}
}

// F-0602 crit. 1: a search from the terminal and from the MCP tool keeps the
// session of who searched; with no session in the environment it stays empty.
func TestSearchRecordsSession(t *testing.T) {
	projDir, repoDir := queryProject(t)
	t.Setenv("CLAUDE_CODE_SESSION_ID", "")
	t.Setenv("CERNE_SESSION", "sess-1")
	if out, err := execCerne(t, "search", "parcelas", "--dir", projDir); err != nil {
		t.Fatalf("search: %v\n%s", err, out)
	}
	if _, err := jsonExec(projDir, false)([]string{"search", "parcelas", "--json"}, ""); err != nil {
		t.Fatal(err)
	}
	t.Setenv("CERNE_SESSION", "")
	if out, err := execCerne(t, "search", "parcelas", "--dir", projDir); err != nil {
		t.Fatalf("search: %v\n%s", err, out)
	}
	got := queryLog(t, repoDir)
	if len(got) != 3 || got[0].Session != "sess-1" || got[1].Session != "sess-1" || got[1].Channel != "mcp" || got[2].Session != "" {
		t.Fatalf("lines = %+v", got)
	}
}
