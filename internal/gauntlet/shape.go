package gauntlet

import (
	"fmt"
	"strings"

	"github.com/henriquesakata/cerne/internal/doclang"
)

// maxTableFiles keeps the table a pointer, not a second copy of the diff.
const maxTableFiles = 20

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
