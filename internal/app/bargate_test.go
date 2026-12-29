package app

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/henriquesakata/cerne/internal/doccheck"
	"github.com/henriquesakata/cerne/internal/doclang"
)

// completeSpec appends every template section body lacks (F-0435: the approve
// refuses a spec without them), so fixtures keep testing the gate they name.
func completeSpec(body string) string {
	body = completeSections(body)
	if doccheck.HasRealContent([]byte(body)) {
		if _, ok := doccheck.SpecLevel([]byte(body)); !ok { // F-0611: the approve charges the level
			body += "\n**Nível:** padrão\n"
		}
	}
	return body
}

// completeSections adds the template sections a spec lacks, nothing else.
func completeSections(body string) string {
	if !doccheck.HasRealContent([]byte(body)) {
		return body // a stub stays a stub: the document gate refuses it first
	}
	for _, h := range doccheck.MissingSections([]byte(body), doclang.Spec, doclang.PT) {
		body += "\n## " + h + "\n\nN/A.\n"
	}
	return body
}

func writeSpecFixture(t *testing.T, repoDir, id, body string) {
	t.Helper()
	body = completeSpec(body)
	dir := filepath.Join(repoDir, "content", "features", id)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "spec.md"), []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestCheckSpecBar(t *testing.T) {
	cases := []struct {
		name    string
		spec    string
		wantErr bool
		wantIn  string // substring the teaching message must carry
	}{
		{"named reference passes", "# t\n\n## Verificação\n\nBarra: work_gate do cerne — .cernerc [gates]\nMétodo: comparação cega\n", false, ""},
		{"nao aplicavel with justification passes", "# t\n\nBarra: não aplicável (fix pontual sem artefato comparável, confirmado pelo humano) — padrão alternativo: teste de integração\n", false, ""},
		{"dispensada with quote passes", "# t\n\nBarra: dispensada por decisão humana (\"pode seguir sem barra dessa vez\")\n", false, ""},
		{"no bar line refuses", "# t\n\n## Verificação\n\nSó testes unitários.\n", true, "Barra:"},
		{"empty bar refuses", "# t\n\nBarra:\n", true, "no value"},
		{"nao aplicavel without parens refuses", "# t\n\nBarra: não aplicável\n", true, "justification"},
		{"dispensada without quote refuses", "# t\n\nBarra: dispensada por decisão humana\n", true, "quoted words"},
		{"bar only inside guide comment refuses", "# t\n\n## Problema\n\nProblema real descrito aqui.\n\n## Verificação\n<!-- uma das três formas: \"Barra: não\naplicável (<justificativa>)\" ou \"Barra: dispensada por decisão humana\". -->\n", true, "Barra:"},
		{"bar inside code fence passes", "# t\n\n## Verificação\n\n```\nBarra: lint:i18n-baseline do CI (F-0484)\nMétodo: comparação cega\n```\n", false, ""},
		{"unaccented nao aplicavel without parens refuses", "# t\n\nBarra: nao aplicavel\n", true, "justification"},
		{"stub spec passes (document gate's refusal, not this one's)", "# t\n\n## Verificação\n<!-- guia do template -->\n", false, ""},
		{"malformed first bar does not veto a valid later one", "# t\n\nBarra: não aplicável\n\n## Verificação\n\nBarra: referência nomeada — acesso real\n", false, ""},
		{"empty bar followed by another line refuses", "# t\n\n## Verificação\n\nBarra:\nMétodo: comparação cega\n", true, "no value"},
		{"template placeholder bar refuses", "# t\n\nBarra: <referência nomeada + acesso (URL, comando ou arquivo que um crítico abre)>\n", true, `"Barra:" holds only a <…> template placeholder`},
		{"nao aplicavel placeholder justification refuses", "# t\n\nBarra: não aplicável (<justificativa de 1 linha>) — padrão alternativo: <teste/benchmark/invariante>\n", true, "justification in parentheses, not a <…> template placeholder"},
		{"dispensada placeholder quote refuses", "# t\n\nBarra: dispensada por decisão humana (<citação curta da fala que dispensou>)\n", true, "quoted words in parentheses, not a <…> template placeholder"},
		{"nfd accents pass", "# t\n\nBarra: na\u0303o aplica\u0301vel (sem artefato compara\u0301vel, confirmado) \u2014 padra\u0303o alternativo: invariante\n", false, ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			repo := t.TempDir()
			writeSpecFixture(t, repo, "F-0001", tc.spec)
			err := CheckSpecBar(repo, "F-0001")
			if tc.wantErr {
				if !errors.Is(err, ErrSpecMissingBar) {
					t.Fatalf("want ErrSpecMissingBar, got %v", err)
				}
				if tc.wantIn != "" && !strings.Contains(err.Error(), tc.wantIn) {
					t.Fatalf("error %q lacks teaching substring %q", err, tc.wantIn)
				}
				// Every refusal is one line pointing at the check, which teaches
				// the three accepted forms (F-0308 crit. 11).
				if strings.Contains(err.Error(), "\n") || !strings.Contains(err.Error(), "cerne feature approve F-0001 --check") {
					t.Fatalf("error %q is not one line pointing at --check", err)
				}
				return
			}
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
		})
	}
}

// A missing spec passes — presence is the document gate's concern.
func TestCheckSpecBarMissingSpec(t *testing.T) {
	if err := CheckSpecBar(t.TempDir(), "F-0001"); err != nil {
		t.Fatalf("missing spec should pass, got %v", err)
	}
}
