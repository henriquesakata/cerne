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
