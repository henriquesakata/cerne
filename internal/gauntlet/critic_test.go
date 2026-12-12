package gauntlet

import (
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/henriquesakata/cerne/internal/doclang"
)

func TestCriticPassCheck(t *testing.T) { // F-0593 crit. 2
	for _, c := range []struct {
		name string
		p    CriticPass
		want error
		msg  string
	}{
		{"sum short", CriticPass{N: 3, Majors: 2, Fixed: []string{"a"}}, ErrCriticSum, "pass 3: --majors 2 but 1 dispositions (--fixed, --refuted, --limit); every major needs exactly one"},
		{"adds up", CriticPass{N: 1, Majors: 3, Fixed: []string{"a"}, Refuted: []string{"b"}, Limits: []string{"c"}}, nil, ""},
		{"no major", CriticPass{N: 15}, nil, ""},
		{"pass 0", CriticPass{N: 0}, ErrCriticPass, "--pass must be 1 or more"},
		{"negative majors", CriticPass{N: 2, Majors: -1}, ErrCriticMajors, "pass 2: --majors -1: --majors must be 0 or more"},
		{"blank fixed", CriticPass{N: 1, Majors: 1, Fixed: []string{""}}, ErrCriticBlank, `pass 1: --fixed "": each disposition names its major: the text is blank`},
		{"blank refuted", CriticPass{N: 1, Majors: 2, Fixed: []string{"a"}, Refuted: []string{" \t\n"}}, ErrCriticBlank, "pass 1: --refuted"},
		{"blank limit", CriticPass{N: 1, Majors: 1, Limits: []string{"  "}}, ErrCriticBlank, "pass 1: --limit"},
	} {
		err := c.p.Check()
		if !errors.Is(err, c.want) || (c.want == nil) != (err == nil) || !strings.Contains(fmt.Sprint(err), c.msg) {
			t.Errorf("%s: err = %v, want %v containing %q", c.name, err, c.want, c.msg)
		}
	}
}

func TestRenderCritic(t *testing.T) { // F-0593 crit. 3
	passes := []CriticPass{
		{N: 4, Majors: 1, Limits: []string{"teto de\n  rodadas"}},
		{N: 1, Majors: 2, Fixed: []string{"a", "b"}},
	}
	for _, c := range []struct {
		l    doclang.Lang
		want string
	}{
		{doclang.PT, "Achados do crítico: 3 graves em 2 passadas (r1 2, r4 1) — corrigidos 2 (r1: a, b); refutados 0; aceitos como limite 1 (r4: teto de rodadas)"},
		{doclang.EN, "Critic findings: 3 majors in 2 passes (r1 2, r4 1) — fixed 2 (r1: a, b); refuted 0; accepted as a limit 1 (r4: teto de rodadas)"},
	} {
		if got := RenderCritic(passes, c.l); got != c.want {
			t.Errorf("%s:\n got %q\nwant %q", c.l, got, c.want)
		}
	}
	one := []CriticPass{{N: 2, Majors: 1, Refuted: []string{"x.go:3"}}}
	if got, want := RenderCritic(one, doclang.PT), "Achados do crítico: 1 grave em 1 passada (r2 1) — corrigidos 0; refutados 1 (r2: x.go:3); aceitos como limite 0"; got != want {
		t.Errorf("singular pt-BR:\n got %q\nwant %q", got, want)
	}
	if got, want := RenderCritic(one, doclang.EN), "Critic findings: 1 major in 1 pass (r2 1) — fixed 0; refuted 1 (r2: x.go:3); accepted as a limit 0"; got != want {
		t.Errorf("singular en:\n got %q\nwant %q", got, want)
	}
}

// The 14 passes of the F-0080 Gauntlet, counts only, neutral texts: the line
// the tech lead summed by hand to 34 and 33 adds up to 22 and 21.
func TestRenderCriticF0080(t *testing.T) { // F-0593 crit. 3
	counts := [][2]int{{1, 3}, {3, 4}, {4, 3}, {5, 1}, {6, 1}, {7, 1}, {8, 0}, {9, 1}, {10, 2}, {11, 1}, {12, 2}, {13, 2}, {14, 1}, {15, 0}}
	var passes []CriticPass
	k := 0
	for i := len(counts) - 1; i >= 0; i-- { // given out of order
		p := CriticPass{N: counts[i][0], Majors: counts[i][1]}
		for j := 0; j < p.Majors; j++ {
			k++
			if p.N == 12 && j == 0 {
				p.Refuted = append(p.Refuted, fmt.Sprintf("achado %d", k))
			} else {
				p.Fixed = append(p.Fixed, fmt.Sprintf("achado %d", k))
			}
		}
		if err := p.Check(); err != nil {
			t.Fatal(err)
		}
		passes = append(passes, p)
	}
	got := RenderCritic(passes, doclang.PT)
	for _, want := range []string{
		"Achados do crítico: 22 graves em 14 passadas (r1 3, r3 4, r4 3, r5 1, r6 1, r7 1, r8 0, r9 1, r10 2, r11 1, r12 2, r13 2, r14 1, r15 0) — ",
		"— corrigidos 21 (",
		"; refutados 1 (r12: ",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("line lacks %q:\n%s", want, got)
		}
	}
	if !strings.HasSuffix(got, "; aceitos como limite 0") {
		t.Errorf("line does not end with the empty limits:\n%s", got)
	}
}

func TestSetCritic(t *testing.T) { // F-0593 crit. 5
	const line = "Achados do crítico: 1 grave em 1 passada (r1 1) — corrigidos 1 (r1: a); refutados 0; aceitos como limite 0"
	in := "# R\n\n## Resultado\n\nAchados do crítico: fora da seção\n\n## Gauntlet\n\nBarra: x\nRodada 1 — derrota: \"q\"\n" +
		"- Achados do crítico: 34 graves, somados à mão\n  continuação\n  (mais uma)\n- Rodada 2 — vitória: \"q\"\n" +
		"Critic findings: outra linha\n\n## Outra\n\nfim\n"
	want := "# R\n\n## Resultado\n\nAchados do crítico: fora da seção\n\n## Gauntlet\n\nBarra: x\nRodada 1 — derrota: \"q\"\n" +
		"- " + line + "\n- Rodada 2 — vitória: \"q\"\n\n## Outra\n\nfim\n"
	if got := SetCritic(in, doclang.PT, line); got != want {
		t.Errorf("replace:\n got %q\nwant %q", got, want)
	}
	// A bulleted section: the bullets after the critic line are not its
	// continuation, and the replacement keeps the list marker.
	bullets := "## Gauntlet\n\n- Barra: x\n- Rodada 1 — derrota: \"q\"\n- Achados do crítico: 3 graves\n- Nota solta do TL: keep me\n- Outra: keep\n"
	if got, want := SetCritic(bullets, doclang.PT, line), "## Gauntlet\n\n- Barra: x\n- Rodada 1 — derrota: \"q\"\n- "+line+"\n- Nota solta do TL: keep me\n- Outra: keep\n"; got != want {
		t.Errorf("bullets:\n got %q\nwant %q", got, want)
	}
	// No critic line yet: where record --critic inserts it.
	if got, want := SetCritic(resultBarOnly, doclang.PT, line), insert(resultBarOnly, doclang.PT, line); got != want {
		t.Errorf("insert:\n got %q\nwant %q", got, want)
	}
	crlf := strings.ReplaceAll(in, "\n", "\r\n")
	if got := SetCritic(crlf, doclang.PT, line); got != strings.ReplaceAll(want, "\n", "\r\n") {
		t.Errorf("CRLF:\n got %q", got)
	}
}
