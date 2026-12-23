package cli

import (
	"encoding/json"
	"strings"
	"testing"
)

// F-0603 crit. 2, 7: cerne search also searches with the term of the glossary
// note that forbids a word of the query, says which swap it made and by which
// note in English, and --json carries it in swaps; with no swap, neither.
func TestSearchGlossarySwap(t *testing.T) {
	projDir, _, _ := setupProject(t)
	newTerm(t, projDir, "Fuso horário", "The client's offset from UTC.", "timezone")
	if out, err := execCerne(t, "note", "new", "Fuso horário dos relatórios", "--force", "--dir", projDir); err != nil {
		t.Fatalf("note new: %v\n%s", err, out)
	}

	out, err := execCerne(t, "search", "timezone", "--dir", projDir)
	if err != nil {
		t.Fatalf("search: %v\n%s", err, out)
	}
	if !strings.Contains(out, `Also searched with "Fuso horário" in place of "timezone" (glossary note N-0001).`) ||
		!strings.Contains(out, "N-0002 [active] Fuso horário dos relatórios") {
		t.Fatalf("want the swap line and the note found by the term:\n%s", out)
	}

	out, err = execCerne(t, "search", "timezone", "--json", "--dir", projDir)
	if err != nil {
		t.Fatalf("search --json: %v\n%s", err, out)
	}
	var data struct {
		Results []struct {
			EntityID string `json:"entity_id"`
		} `json:"results"`
		Swaps []struct{ From, To, Note string } `json:"swaps"`
	}
	if err := json.Unmarshal([]byte(out), &data); err != nil {
		t.Fatalf("not JSON: %v\n%s", err, out)
	}
	if len(data.Swaps) != 1 || data.Swaps[0].From != "timezone" || data.Swaps[0].To != "Fuso horário" || data.Swaps[0].Note != "N-0001" {
		t.Fatalf("swaps = %+v", data.Swaps)
	}
	ids := map[string]int{}
	for _, r := range data.Results {
		ids[r.EntityID]++
	}
	if ids["N-0002"] != 1 || ids["N-0001"] != 1 {
		t.Fatalf("results = %v, want N-0001 and N-0002 once each", ids)
	}

	// The MCP search tool runs the same command: the swap reaches the agent.
	cs, _, stop := startMCP(t, projDir)
	if got := callTool(t, cs, "search", map[string]any{"query": "timezone", "details": true}); !strings.Contains(got, `"swaps"`) || !strings.Contains(got, "N-0002") {
		t.Errorf("MCP search lacks the swap or the note:\n%s", got)
	}
	if err := stop(); err != nil {
		t.Fatalf("cerne mcp: %v", err)
	}

	out, err = execCerne(t, "search", "relatórios", "--json", "--dir", projDir)
	if err != nil || strings.Contains(out, "swaps") {
		t.Fatalf("no swap must leave swaps out: %v\n%s", err, out)
	}
	out, _ = execCerne(t, "search", "relatórios", "--dir", projDir)
	if strings.Contains(out, "Also searched") {
		t.Fatalf("no swap must print no swap line:\n%s", out)
	}
}
