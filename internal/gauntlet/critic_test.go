package gauntlet

import (
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/henriquesakata/cerne/internal/doclang"
)

// proved is a fix in the form a pass accepts.
const proved = "cenario; conserto | proof: a.go:1"

func intp(n int) *int { return &n }

func TestCriticPassCheck(t *testing.T) { // F-0593 crit. 2
	for _, c := range []struct {
		name string
		p    CriticPass
		want error
		msg  string
	}{
		{"sum short", CriticPass{N: 3, Majors: 2, Fixed: []string{proved}}, ErrCriticSum, "pass 3: --majors 2 but 1 dispositions (--fixed, --refuted, --limit); every major needs exactly one"},
		{"adds up", CriticPass{N: 1, Majors: 3, Fixed: []string{proved}, Refuted: []string{"b"}, Limits: []string{"c"}}, nil, ""},
		{"no major", CriticPass{N: 15}, nil, ""},
		{"pass 0", CriticPass{N: 0}, ErrCriticPass, "--pass must be 1 or more"},
		{"negative majors", CriticPass{N: 2, Majors: -1}, ErrCriticMajors, "pass 2: --majors -1: --majors must be 0 or more"},
		{"blank fixed", CriticPass{N: 1, Majors: 1, Fixed: []string{""}}, ErrCriticBlank, `pass 1: --fixed "": each disposition names its major: the text is blank`},
		{"blank refuted", CriticPass{N: 1, Majors: 2, Fixed: []string{proved}, Refuted: []string{" \t\n"}}, ErrCriticBlank, "pass 1: --refuted"},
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
		{doclang.PT, "Achados do crítico: 3 graves em 2 passadas (r1 2, r4 1) — corrigidos 2 (r1: a, b); refutados 0; aceitos como limite 1 (r4: teto de rodadas); menores: sem registro"},
		{doclang.EN, "Critic findings: 3 majors in 2 passes (r1 2, r4 1) — fixed 2 (r1: a, b); refuted 0; accepted as a limit 1 (r4: teto de rodadas); minors: no record"},
	} {
		if got := RenderCritic(passes, c.l); got != c.want {
			t.Errorf("%s:\n got %q\nwant %q", c.l, got, c.want)
		}
	}
	one := []CriticPass{{N: 2, Majors: 1, Refuted: []string{"x.go:3"}}}
	if got, want := RenderCritic(one, doclang.PT), "Achados do crítico: 1 grave em 1 passada (r2 1) — corrigidos 0; refutados 1 (r2: x.go:3); aceitos como limite 0; menores: sem registro"; got != want {
		t.Errorf("singular pt-BR:\n got %q\nwant %q", got, want)
	}
	if got, want := RenderCritic(one, doclang.EN), "Critic findings: 1 major in 1 pass (r2 1) — fixed 0; refuted 1 (r2: x.go:3); accepted as a limit 0; minors: no record"; got != want {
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
				p.Fixed = append(p.Fixed, fmt.Sprintf("achado %d; feito | proof: a.go:%d", k, k))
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
	if !strings.HasSuffix(got, "; aceitos como limite 0; menores: sem registro") {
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

// The minors are counted apart and checked as the majors are.
func TestCriticPassCheckMinors(t *testing.T) { // F-0788 crit. 1, 2
	for _, c := range []struct {
		name string
		p    CriticPass
		want error
		msg  string
	}{
		{"zero in both", CriticPass{N: 1, Minors: intp(0)}, nil, ""},
		{"adds up", CriticPass{N: 1, Minors: intp(3), MinorFixed: []string{proved}, MinorRefuted: []string{"b"}, MinorLimits: []string{"c"}}, nil, ""},
		{"negative", CriticPass{N: 2, Minors: intp(-1)}, ErrCriticMinors, "pass 2: --minors -1: --minors must be 0 or more"},
		{"sum short", CriticPass{N: 3, Minors: intp(2), MinorLimits: []string{"a"}}, ErrCriticSum, "pass 3: --minors 2 but 1 dispositions (--minor-fixed, --minor-refuted, --minor-limit); every minor needs exactly one"},
		{"sum over", CriticPass{N: 3, Minors: intp(0), MinorRefuted: []string{"a"}}, ErrCriticSum, "--minors 0 but 1 dispositions"},
		{"blank", CriticPass{N: 1, Minors: intp(1), MinorLimits: []string{" "}}, ErrCriticBlank, `pass 1: --minor-limit " ": each disposition names its minor: the text is blank`},
		{"no record takes none", CriticPass{N: 1, MinorLimits: []string{"a"}}, ErrCriticSum, "--minors 0 but 1"},
		{"minors do not pay a major", CriticPass{N: 1, Majors: 1, Minors: intp(1), MinorLimits: []string{"a"}}, ErrCriticSum, "--majors 1 but 0"},
	} {
		err := c.p.Check()
		if !errors.Is(err, c.want) || (c.want == nil) != (err == nil) || !strings.Contains(fmt.Sprint(err), c.msg) {
			t.Errorf("%s: err = %v, want %v containing %q", c.name, err, c.want, c.msg)
		}
	}
}

// Only the form of the proof is checked, after the last "| proof:".
func TestCriticPassCheckProof(t *testing.T) { // F-0788 crit. 3
	for text, ok := range map[string]bool{
		"an empty list panics; guard added | proof: list.go:42":            true,
		"an empty list panics; guard added | proof: pkg/list_test.go:4-19": true,
		"a; b; c | proof: ran: go test ./list -> ok, 3 tests":              true,
		"a; b | proof: nope | proof: list.go:1":                            true,
		"a; b | proof: list.go:1 | proof: nope":                            false,
		"guard added":                                                      false,
		"a; b | proof:":                                                    false,
		"a; b | proof:   ":                                                 false,
		"a; b | proof: the unit test":                                      false,
		"a; b | proof: list.go":                                            false,
		"a; b | proof: list.go:3-3":                                        true,
		"a; b | proof: list.go:0":                                          false,
		"a; b | proof: list.go:0-4":                                        false,
		"a; b | proof: list.go:9-3":                                        false,
		"a; b | proof: list.go: 42":                                        false,
		"a; b | proof: see list.go:42":                                     false,
		"a; b | proof: ran: go test ./list":                                false,
		"a; b | proof: ran: go test ./list -> ":                            false,
		"a; b | proof: ran: -> ok":                                         false,
		"the fix alone | proof: list.go:42":                                false,
		"; guard added | proof: list.go:42":                                false,
		"an empty list panics; | proof: list.go:42":                        false,
	} {
		for flag, p := range map[string]CriticPass{
			"--fixed":       {N: 1, Majors: 1, Fixed: []string{text}},
			"--minor-fixed": {N: 1, Minors: intp(1), MinorFixed: []string{text}},
		} {
			err := p.Check()
			if ok != (err == nil) || (!ok && !errors.Is(err, ErrCriticProof)) {
				t.Errorf("%s %q: err = %v, want accepted=%v", flag, text, err, ok)
				continue
			}
			if ok {
				continue
			}
			// The refusal shows the refused text and a ready example.
			// F-0788 crit. 3: and says the proof is one place.
			for _, want := range []string{"pass 1: " + flag + " " + fmt.Sprintf("%q", text), "| proof: list.go:42", "ran: <command> -> <what it showed>",
				"the proof one place", "one file:line with nothing after it", `a second place or a caveat goes before "| proof:"`} {
				if !strings.Contains(err.Error(), want) {
					t.Errorf("%s %q: refusal lacks %q: %v", flag, text, want, err)
				}
			}
		}
	}
}

// The minors end the line: counted apart, silent about a pass with no record
// of them only when there is none, and never zero for an unrecorded one.
func TestRenderCriticMinors(t *testing.T) { // F-0788 crit. 4
	old := CriticPass{N: 1, Majors: 1, Fixed: []string{"a"}}
	two := CriticPass{N: 2, Minors: intp(1), MinorFixed: []string{"b"}}
	three := CriticPass{N: 3, Minors: intp(2), MinorFixed: []string{"c"}, MinorLimits: []string{"d\n e"}}
	for name, c := range map[string]struct {
		passes []CriticPass
		pt, en string
	}{
		"mixed": {[]CriticPass{three, old, two},
			"; menores: 3 em 2 passadas (r2 1, r3 2), sem registro em r1 — corrigidos 2 (r2: b; r3: c); refutados 0; aceitos como limite 1 (r3: d e)",
			"; minors: 3 in 2 passes (r2 1, r3 2), no record for r1 — fixed 2 (r2: b; r3: c); refuted 0; accepted as a limit 1 (r3: d e)"},
		"all recorded": {[]CriticPass{two, three},
			"; menores: 3 em 2 passadas (r2 1, r3 2) — corrigidos 2 (r2: b; r3: c); refutados 0; aceitos como limite 1 (r3: d e)",
			"; minors: 3 in 2 passes (r2 1, r3 2) — fixed 2 (r2: b; r3: c); refuted 0; accepted as a limit 1 (r3: d e)"},
		"one, zero": {[]CriticPass{{N: 4, Minors: intp(0)}},
			"; menores: 0 em 1 passada (r4 0) — corrigidos 0; refutados 0; aceitos como limite 0",
			"; minors: 0 in 1 pass (r4 0) — fixed 0; refuted 0; accepted as a limit 0"},
		"two without record": {[]CriticPass{old, {N: 5}, two},
			"; menores: 1 em 1 passada (r2 1), sem registro em r1, r5 — corrigidos 1 (r2: b); refutados 0; aceitos como limite 0",
			"; minors: 1 in 1 pass (r2 1), no record for r1, r5 — fixed 1 (r2: b); refuted 0; accepted as a limit 0"},
		"all old": {[]CriticPass{old, {N: 5}}, "; menores: sem registro", "; minors: no record"},
	} {
		for l, want := range map[doclang.Lang]string{doclang.PT: c.pt, doclang.EN: c.en} {
			line := RenderCritic(c.passes, l)
			if !strings.HasSuffix(line, want) {
				t.Errorf("%s %s:\n got %q\nwant suffix %q", name, l, line, want)
			}
			if !doclang.CriticLine(line) {
				t.Errorf("%s %s: not read as the critic line: %q", name, l, line)
			}
		}
	}
}
