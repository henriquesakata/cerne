package cli

import (
	"strings"
	"testing"
)

// F-0779 crit. 13; F-0803 crit. 12: the end-of-turn reminder sends nobody to
// the plan, with a plan written or not.
func TestStopReminderNamesNoPlan(t *testing.T) {
	projDir, _, repoDir := setupProject(t)
	light := startCard(t, projDir, repoDir, "Alfa ajusta rótulo", 1, "leve", waivedBarLine)
	std := startCard(t, projDir, repoDir, "Bravo muda contrato", 2, "padrão", namedBarLines)
	parent := startCard(t, projDir, repoDir, "Charlie troca formato", 3, "leve", waivedBarLine)
	if out, err := execCerne(t, "task", "new", "Trocar ícone do botão", "--parent", parent, "--context", "c", "--dir", projDir); err != nil {
		t.Fatalf("task new: %v\n%s", err, out)
	}
	if out, err := execCerne(t, "bug", "new", "Salvar quebra", "--context", "O salvar falha", "--level", "padrão", "--dir", projDir); err != nil {
		t.Fatalf("bug new: %v\n%s", err, out)
	}
	for id, names := range map[string]bool{light: false, parent: false, "T-0001": false, "B-0001": false, std: false} {
		item, err := unsentResultItem(repoDir, id)
		if err != nil {
			t.Fatal(err)
		}
		if got := strings.Contains(item, "plan.md"); got != names {
			t.Errorf("%s: names plan.md = %v, want %v: %s", id, got, names, item)
		}
		// The generic reminder reads no card: true with and without a plan.
		if generic := genericCardReminder(id); strings.Contains(generic, "plan.md") || !strings.Contains(generic, "result.md") {
			t.Errorf("%s generic reminder: %s", id, generic)
		}
	}
}
