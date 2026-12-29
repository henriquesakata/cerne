package doccheck

import (
	"errors"
	"strings"
	"testing"
)

// F-0772 crit. 1
func TestCriticOnlyBarForms(t *testing.T) {
	for _, line := range []string{
		"Barra: só o crítico (mudança de regra, sem par)",
		"Barra: só o critico (motivo)",
		"Barra: so o critico (motivo)",
		"Barra: apenas o crítico (motivo)",
		"Barra: **só o crítico** (motivo)",
		"Barra: só o cri\u0301tico (motivo em NFD)",
		"Bar: critic only (a rule change, nothing to compare)",
		"Bar: Critic-only (reason)",
	} {
		t.Run(line, func(t *testing.T) {
			spec := []byte("# s\n\n## Verificação\n\n" + line + "\n")
			if _, err := SpecBar(spec); err != nil {
				t.Fatalf("SpecBar: %v", err)
			}
			if !BarCriticOnly(spec) || BarExempt(spec) || !BarNamed(spec) {
				t.Errorf("critic only %v, exempt %v, named %v; want true, false, true", BarCriticOnly(spec), BarExempt(spec), BarNamed(spec))
			}
			if q, err := SpecJudgeQuestion(spec); q != "" || err != nil {
				t.Errorf("judge question = %q, %v; want none owed", q, err)
			}
		})
	}
}

// F-0772 crit. 1
func TestCriticOnlyBarMalformed(t *testing.T) {
	for line, want := range map[string]string{
		"Barra: só o crítico":                  "needs its one-line reason in parentheses",
		"Barra: só o crítico ()":               "needs its one-line reason in parentheses",
		"Barra: só o crítico (  )":             "needs its one-line reason in parentheses",
		"Barra: só o crítico — porque sim":     "needs its one-line reason in parentheses",
		"Barra: só o crítico (<motivo>)":       "not a <…> template placeholder",
		"Bar: critic only":                     `"critic only" needs its one-line reason in parentheses`,
		"Bar: critic only (<one-line reason>)": "not a <…> template placeholder",
	} {
		t.Run(line, func(t *testing.T) {
			spec := []byte("# s\n\n" + line + "\n")
			_, err := SpecBar(spec)
			if !errors.Is(err, ErrBarMalformed) || !strings.Contains(err.Error(), want) {
				t.Errorf("err = %v, want ErrBarMalformed naming %q", err, want)
			}
			if BarCriticOnly(spec) {
				t.Error("a malformed line is no critic-only bar")
			}
		})
	}
}

// The other forms are not read as this one.
// F-0772 crit. 4
func TestOtherBarsAreNotCriticOnly(t *testing.T) {
	for _, line := range []string{
		"Barra: modo spec do Kiro — o crítico abre kiro.dev",
		"Barra: não aplicável (só o crítico olharia) — padrão alternativo: testes",
		"Barra: dispensada por decisão humana (\"só o crítico\")",
		"Barra: herdada de E-0001",
		"Bar: critics only love it — example.com",
	} {
		if BarCriticOnly([]byte(line + "\n")) {
			t.Errorf("%q read as critic only", line)
		}
	}
}
