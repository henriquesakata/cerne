package cli

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/henriquesakata/cerne/internal/app"
)

// F-0792 crit. 3, 4, 5, 7: cerne context counts the notes only the card's
// text brings and says how to get them, --all lists them, and the text, --json
// and the MCP tool carry the same items. A counted note was not delivered.
func TestContextTextNotes(t *testing.T) {
	noSession(t)
	projDir := contextProject(t)
	for _, title := range []string{"Conta digital pede documento", "Abrir conta exige selfie"} {
		mustCerne(t, "note", "new", title, "--dir", projDir)
	}
	const line = "2 notes only share words with this card, and such notes rarely serve: not listed (--all lists them)\n"

	read := func(extra ...string) (app.TaskPack, string) {
		t.Helper()
		text := mustCerne(t, append([]string{"context", "F-0001", "--dir", projDir}, extra...)...)
		js := mustCerne(t, append([]string{"context", "F-0001", "--json", "--dir", projDir}, extra...)...)
		var p app.TaskPack
		if err := json.Unmarshal([]byte(js), &p); err != nil {
			t.Fatalf("%v\n%s", err, js)
		}
		var inText []string
		for _, l := range outLines(text) {
			if strings.HasPrefix(l, "[") {
				inText = append(inText, strings.Fields(l)[1])
			}
		}
		if !slices.Equal(inText, itemIDs(p)) || strings.Contains(text, line) != (p.TextLeftOut == 2) {
			t.Fatalf("text %v, json %v, field %d:\n%s", inText, itemIDs(p), p.TextLeftOut, text)
		}
		return p, js
	}
	cut, cutJSON := read()
	if cut.TextLeftOut != 2 || !slices.Equal(itemIDs(cut), []string{"N-0001", "N-0002"}) {
		t.Fatalf("default: items %v, field %d", itemIDs(cut), cut.TextLeftOut)
	}
	if log := deliveryLog(t, filepath.Join(os.Getenv("CERNE_CACHE_DIR"), "demo", "repo")); strings.Contains(log, `"note":"N-0003"`) || strings.Contains(log, `"note":"N-0004"`) {
		t.Fatalf("a counted note was logged as delivered:\n%s", log)
	}
	all, allJSON := read("--all")
	if all.TextLeftOut != 0 || strings.Contains(allJSON, "text_left_out") || len(all.Items) != 4 ||
		!slices.Equal(itemIDs(all)[:2], itemIDs(cut)) {
		t.Fatalf("--all: items %v\n%s", itemIDs(all), allJSON)
	}

	cs, _, stop := startMCP(t, projDir)
	viaCut := callTool(t, cs, "context", map[string]any{"id": "F-0001"})
	viaAll := callTool(t, cs, "context", map[string]any{"id": "F-0001", "all": true})
	if err := stop(); err != nil {
		t.Fatalf("cerne mcp: %v", err)
	}
	for _, c := range []struct{ via, want string }{{viaCut, cutJSON}, {viaAll, allJSON}} {
		if strings.TrimSpace(c.via) != strings.TrimSpace(c.want) {
			t.Fatalf("MCP context:\n%s\nwant:\n%s", c.via, c.want)
		}
	}
}

func itemIDs(p app.TaskPack) []string {
	var out []string
	for _, it := range p.Items {
		out = append(out, it.ID)
	}
	return out
}

// F-0792 crit. 10: the help of the command and of --all say that the notes of
// the card's text are counted, and how to see them.
func TestContextTextNotesHelp(t *testing.T) {
	cmd := newContextCmd()
	for what, c := range map[string]struct {
		text  string
		wants []string
	}{
		"long":  {cmd.Long, []string{"only share words with the card are counted, not listed", "--all lists up to five", "text_left_out"}},
		"--all": {cmd.Flags().Lookup("all").Usage, []string{"only share words with the card (up to five)"}},
	} {
		for _, want := range c.wants {
			if !strings.Contains(c.text, want) {
				t.Errorf("%s lacks %q:\n%s", what, want, c.text)
			}
		}
		if strings.Contains(c.text, "(d) up to five") {
			t.Errorf("%s still promises up to five without --all", what)
		}
	}
}
