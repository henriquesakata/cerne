package gauntlet

import (
	"strings"
	"testing"

	"github.com/henriquesakata/cerne/internal/doclang"
)

// The fence lists each fix, of either severity, and nothing else, between the
// criteria and what else to attack.
func TestAssembleFixes(t *testing.T) { // F-0788 crit. 5
	passes := []CriticPass{
		{N: 1, Majors: 2, Fixed: []string{"crash on an empty list"}, Refuted: []string{"r.go:1"}},
		{N: 3, Majors: 1, Fixed: []string{"a; b\n | proof: x.go:2"}, Limits: []string{"teto"},
			Minors: intp(2), MinorFixed: []string{"c; d | proof: ran: go test -> ok"}, MinorRefuted: []string{"r.go:9"}, MinorLimits: []string{"later"}},
	}
	for lang, want := range map[doclang.Lang]string{
		doclang.PT: "=== CONSERTOS A CONFERIR (início) ===\n" +
			"Cada item abaixo foi registrado como corrigido. Confirme que o cenário inteiro deixou de acontecer; conserto parcial volta como achado.\n\n" +
			"- Passada 1, grave: crash on an empty list — sem prova\n" +
			"- Passada 3, grave: a; b | proof: x.go:2\n" +
			"- Passada 3, menor: c; d | proof: ran: go test -> ok\n" +
			"=== CONSERTOS A CONFERIR (fim) ===\n\n",
		doclang.EN: "=== FIXES TO CONFIRM (start) ===\n" +
			"Each item below was recorded as fixed. Confirm that the whole scenario no longer happens; a partial fix comes back as a finding.\n\n" +
			"- Pass 1, major: crash on an empty list — no proof\n" +
			"- Pass 3, major: a; b | proof: x.go:2\n" +
			"- Pass 3, minor: c; d | proof: ran: go test -> ok\n" +
			"=== FIXES TO CONFIRM (end) ===\n\n",
	} {
		got, err := Assemble(Input{Lang: lang, Spec: specPT, Diff: "d", Passes: passes})
		if err != nil {
			t.Fatal(err)
		}
		critEnd := fenceText[lang].critEnd + "\n\n"
		if !strings.Contains(got, critEnd+want+attackText[lang]) {
			t.Errorf("%s: fence missing or out of place:\n%s", lang, got)
		}
	}
	// Nothing fixed, no fence.
	got, err := Assemble(Input{Lang: doclang.EN, Spec: specPT, Diff: "d", Passes: []CriticPass{{N: 1, Majors: 1, Limits: []string{"x"}}}})
	if err != nil || strings.Contains(got, "FIXES TO CONFIRM") {
		t.Errorf("err=%v:\n%s", err, got)
	}
}
