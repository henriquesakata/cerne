package gauntlet

import (
	"fmt"
	"strings"

	"github.com/henriquesakata/cerne/internal/doclang"
)

// maxTableFiles keeps the table a pointer, not a second copy of the diff.
const maxTableFiles = 20

// attackText is what the critic looks for besides the criteria. It names no
// number of lines: a limit depends on the language and the project.
var attackText = map[doclang.Lang]string{
	doclang.PT: `=== O QUE MAIS ATACAR (início) ===
Além dos critérios, ataque:
- Método ou função grande, que junta vários passos: aponte o método e diga que passos ele junta.
- Classe ou módulo que mistura responsabilidades: julgue pela coesão, por quem tem a informação (especialista) e pelo acoplamento, e diga o que está junto e não devia. O tamanho da classe não é achado.
- Repetição dentro do próprio diff.
- Teste que depende de fuso horário, idioma, relógio, ordem ou rede.
- Segurança, se o diff recebe dado externo, decide quem pode, guarda segredo ou apaga: confira quem escreve cada valor em que o código confia, se a permissão é checada em todos os caminhos, se um segredo chega aonde outros possam ler, e se o alvo do que é apagado pode ser trocado. Diga quem ataca, por onde entra e o que consegue; sem esse caminho, não é achado. O achado vale mesmo quando um critério manda fazer o que o causa.
=== O QUE MAIS ATACAR (fim) ===
`,
	doclang.EN: `=== WHAT ELSE TO ATTACK (start) ===
Besides the criteria, attack:
- A large method or function that joins several steps: point at the method and say which steps it joins.
- A class or module that mixes responsibilities: judge it by cohesion, by who holds the information (expert) and by coupling, and say what is together and should not be. The size of the class is not a finding.
- Repetition within the diff itself.
- A test that depends on the time zone, the locale, the clock, ordering or the network.
- Security, if the diff takes outside data, decides who may act, holds a secret or deletes: check who writes each value the code trusts, whether permission is checked on every path, whether a secret lands where others can read it, and whether the target of a delete can be swapped. Say who attacks, where they get in and what they gain; without that path it is not a finding. The finding stands even when a criterion asks for the very behavior that causes it.
=== WHAT ELSE TO ATTACK (end) ===
`,
}

func writeWhatElse(b *strings.Builder, lang doclang.Lang) {
	text, ok := attackText[lang]
	if !ok {
		text = attackText[doclang.PT]
	}
	b.WriteString(text + "\n")
}

type shapeText struct {
	start, end, note, head, left string
}

var tableText = map[doclang.Lang]shapeText{
	doclang.PT: {"=== TAMANHO DOS ARQUIVOS (início) ===", "=== TAMANHO DOS ARQUIVOS (fim) ===",
		"A tabela mostra onde o diff se concentrou; tamanho de arquivo ou de classe não é defeito.",
		"| antes | depois | novas | arquivo |", "Arquivos que ficaram de fora da tabela"},
	doclang.EN: {"=== FILE SIZES (start) ===", "=== FILE SIZES (end) ===",
		"The table shows where the diff concentrated; the size of a file or of a class is not a defect.",
		"| before | after | new | file |", "Files left out of the table"},
}

// writeFileTable writes nothing when no file was created or enlarged.
func writeFileTable(b *strings.Builder, lang doclang.Lang, files []FileLines) {
	if len(files) == 0 {
		return
	}
	t, ok := tableText[lang]
	if !ok {
		t = tableText[doclang.PT]
	}
	shown := files[:min(len(files), maxTableFiles)]
	b.WriteString(t.start + "\n" + t.note + "\n\n" + t.head + "\n|---:|---:|---:|---|\n")
	for _, f := range shown {
		fmt.Fprintf(b, "| %d | %d | %d | %s |\n", f.Before, f.After, f.New, f.Path)
	}
	if n := len(files) - len(shown); n > 0 {
		fmt.Fprintf(b, "\n%s: %d.\n", t.left, n)
	}
	b.WriteString(t.end + "\n\n")
}
