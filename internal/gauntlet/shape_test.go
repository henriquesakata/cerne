package gauntlet

import (
	"fmt"
	"strings"
	"testing"

	"github.com/henriquesakata/cerne/internal/doclang"
)

func between(t *testing.T, s, start, end string) string {
	t.Helper()
	_, rest, ok := strings.Cut(s, start)
	body, _, closed := strings.Cut(rest, end)
	if !ok || !closed {
		t.Fatalf("no %q ... %q in:\n%s", start, end, s)
	}
	return body
}

func TestAssembleFileTable(t *testing.T) { // F-0773 crit. 1, 3, 7
	var files []FileLines
	for i := range 25 {
		files = append(files, FileLines{Path: fmt.Sprintf("f%02d.go", i), Before: i, After: 100, New: 100 - i})
	}
	for _, tc := range []struct {
		lang                               doclang.Lang
		start, end, note, head, left, diff string
	}{
		{doclang.PT, "=== TAMANHO DOS ARQUIVOS (início) ===", "=== TAMANHO DOS ARQUIVOS (fim) ===",
			"A tabela mostra onde o diff se concentrou; tamanho de arquivo ou de classe não é defeito.",
			"| antes | depois | novas | arquivo |", "Arquivos que ficaram de fora da tabela: 5.", "=== DIFF (início) ==="},
		{doclang.EN, "=== FILE SIZES (start) ===", "=== FILE SIZES (end) ===",
			"The table shows where the diff concentrated; the size of a file or of a class is not a defect.",
			"| before | after | new | file |", "Files left out of the table: 5.", "=== DIFF (start) ==="},
	} {
		got, err := Assemble(Input{Lang: tc.lang, Spec: specPT, Diff: "d", Files: files, Evidence: []Evidence{{Name: "e", Body: "x"}}})
		if err != nil {
			t.Fatal(err)
		}
		table := between(t, got, tc.start, tc.end)
		for _, want := range []string{tc.note, tc.head, "| 0 | 100 | 100 | f00.go |\n| 1 | 100 | 99 | f01.go |", "| 19 | 100 | 81 | f19.go |", tc.left} {
			if !strings.Contains(table, want) {
				t.Errorf("%s: table lacks %q:\n%s", tc.lang, want, table)
			}
		}
		if strings.Contains(table, "f20.go") {
			t.Errorf("%s: more than 20 files:\n%s", tc.lang, table)
		}
		_, after, _ := strings.Cut(got, tc.end)
		if !strings.Contains(after, tc.diff) || !strings.Contains(after, "=== E") {
			t.Errorf("%s: the table must come before the evidence and the diff:\n%s", tc.lang, got)
		}
	}
}

func TestAssembleFileTableBounds(t *testing.T) { // F-0773 crit. 1, 3
	var files []FileLines
	for i := range 20 {
		files = append(files, FileLines{Path: fmt.Sprintf("f%02d.go", i), After: 1, New: 1})
	}
	got, _ := Assemble(Input{Lang: doclang.EN, Spec: specPT, Diff: "d", Files: files})
	if !strings.Contains(got, "f19.go") || strings.Contains(got, "left out") {
		t.Errorf("20 files fit whole:\n%s", got)
	}
	got, _ = Assemble(Input{Lang: doclang.EN, Spec: specPT, Diff: "d"})
	if strings.Contains(got, "FILE SIZES") {
		t.Errorf("no file grew, yet there is a table:\n%s", got)
	}
}

// F-0773 crit. 2, 7
func TestAssembleWhatElseToAttack(t *testing.T) {
	for _, tc := range []struct {
		lang       doclang.Lang
		start, end string
		items      []string
	}{
		{doclang.PT, "=== O QUE MAIS ATACAR (início) ===", "=== O QUE MAIS ATACAR (fim) ===", []string{
			"- Método ou função grande, que junta vários passos: aponte o método e diga que passos ele junta.",
			"- Classe ou módulo que mistura responsabilidades: julgue pela coesão, por quem tem a informação (especialista) e pelo acoplamento",
			"O tamanho da classe não é achado.",
			"- Repetição dentro do próprio diff.",
			"- Teste que depende de fuso horário, idioma, relógio, ordem ou rede."}},
		{doclang.EN, "=== WHAT ELSE TO ATTACK (start) ===", "=== WHAT ELSE TO ATTACK (end) ===", []string{
			"- A large method or function that joins several steps: point at the method and say which steps it joins.",
			"- A class or module that mixes responsibilities: judge it by cohesion, by who holds the information (expert) and by coupling",
			"The size of the class is not a finding.",
			"- Repetition within the diff itself.",
			"- A test that depends on the time zone, the locale, the clock, ordering or the network."}},
	} {
		got, err := Assemble(Input{Lang: tc.lang, Spec: specPT, Diff: "d", Files: []FileLines{{Path: "a.go", After: 1, New: 1}}})
		if err != nil {
			t.Fatal(err)
		}
		block := between(t, got, tc.start, tc.end)
		for _, want := range tc.items {
			if !strings.Contains(block, want) {
				t.Errorf("%s: block lacks %q:\n%s", tc.lang, want, block)
			}
		}
		if strings.ContainsAny(block, "0123456789") {
			t.Errorf("%s: the block must name no number of lines:\n%s", tc.lang, block)
		}
		// Right after the criteria, before the table and the diff.
		if !strings.Contains(got, "===\n\n"+tc.start) || strings.Index(got, tc.start) > strings.Index(got, "| a.go |") {
			t.Errorf("%s: block out of place:\n%s", tc.lang, got)
		}
	}
}
