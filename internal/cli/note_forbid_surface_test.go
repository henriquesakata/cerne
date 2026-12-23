package cli

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// F-0550 crit. 10: the warning shows among the debts of cerne next and does not
// fail the command or the lint.
func TestNextShowsForbiddenTermDebt(t *testing.T) {
	projDir, _, _ := setupProject(t)
	newTerm(t, projDir, "Cobrança", "Cobrar do cliente.", "boleto")
	body := filepath.Join(t.TempDir(), "body.md")
	if err := os.WriteFile(body, []byte("# Regra\n\nEmita o boleto no fim do mês.\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if out, err := execCerne(t, "note", "new", "Regra de emissão", "--component", "billing", "--file", body, "--dir", projDir); err != nil {
		t.Fatalf("note new: %v\n%s", err, out)
	}
	out, err := execCerne(t, "next", "--dir", projDir)
	if err != nil || !strings.Contains(out, "FORBIDDEN-TERM content/notes/") || !strings.Contains(out, `uses "boleto"`) {
		t.Fatalf("next (%v):\n%s", err, out)
	}
	if out, err := execCerne(t, "lint", "--dir", projDir); err != nil || !strings.Contains(out, "FORBIDDEN-TERM") {
		t.Fatalf("lint must print the warning and still pass (%v):\n%s", err, out)
	}
}

// F-0550 crit. 5: note show --json carries forbid.
func TestNoteShowJSONForbid(t *testing.T) {
	projDir, _, _ := setupProject(t)
	newTerm(t, projDir, "Cobrança", "Cobrar do cliente.", "boleto,fatura")
	out, err := execCerne(t, "note", "show", "N-0001", "--json", "--dir", projDir)
	if err != nil {
		t.Fatalf("note show --json: %v\n%s", err, out)
	}
	var got struct {
		ID     string   `json:"id"`
		Forbid []string `json:"forbid"`
	}
	if err := json.Unmarshal([]byte(out), &got); err != nil || got.ID != "N-0001" || !slices.Equal(got.Forbid, []string{"boleto", "fatura"}) {
		t.Fatalf("json: %v\n%s", err, out)
	}
}
