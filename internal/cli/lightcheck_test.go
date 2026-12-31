package cli

import (
	"strings"
	"testing"
)

// F-0779 crit. 9
func TestApproveCheckSaysWhatALightCardSkips(t *testing.T) {
	projDir, _, repoDir := setupProject(t)
	for i, c := range []struct{ title, level, bar, want string }{
		{"Alfa ajusta rótulo", "leve", waivedBarLine, "Light level: approving accepts this card with no plan required, and a result born with only the Result and Acceptance sections."},
		{"Bravo muda contrato", "leve", namedBarLines, "Light level: approving accepts this card with no plan required, and a result born with only the Result and Acceptance sections, plus Gauntlet for its named bar."},
		{"Charlie troca formato", "padrão", namedBarLines, ""},
	} {
		id := newFeature(t, projDir, c.title, i+1)
		writeDocRaw(t, repoDir, id, "spec.md", lightSpec(id, c.level, c.bar))
		commitBackend(t, repoDir)
		out, err := execCerne(t, "feature", "approve", id, "--check", "--dir", projDir)
		if err != nil {
			t.Fatalf("check %s: %v\n%s", id, err, out)
		}
		if got := strings.Contains(out, "Light level:"); got != (c.want != "") || !strings.Contains(out, c.want) {
			t.Errorf("check of %s:\n%s\nwant line %q", id, out, c.want)
		}
	}
	// A bug never owed a plan: the level only shortens its result. The agent's
	// own, so it is born a candidate: a reported one has nothing to approve.
	if out, err := execCerne(t, "bug", "new", "Salvar quebra", "--context", "O salvar falha", "--level", "leve", "--origin", "agent", "--dir", projDir); err != nil {
		t.Fatalf("bug new: %v\n%s", err, out)
	}
	out, _ := execCerne(t, "feature", "approve", "B-0001", "--check", "--dir", projDir)
	if !strings.Contains(out, "Light level: approving accepts a result born with only the Result and Acceptance sections") || strings.Contains(out, "no plan") {
		t.Errorf("check of a light bug:\n%s", out)
	}
}
