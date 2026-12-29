package gauntlet

import (
	"fmt"
	"strings"

	"github.com/henriquesakata/cerne/internal/doclang"
)

type fixText struct {
	start, end, note, pass, major, minor, noProof string
}

var fixesText = map[doclang.Lang]fixText{
	doclang.PT: {"=== CONSERTOS A CONFERIR (início) ===", "=== CONSERTOS A CONFERIR (fim) ===",
		"Cada item abaixo foi registrado como corrigido. Confirme que o cenário inteiro deixou de acontecer; conserto parcial volta como achado.",
		"Passada", "grave", "menor", "sem prova"},
	doclang.EN: {"=== FIXES TO CONFIRM (start) ===", "=== FIXES TO CONFIRM (end) ===",
		"Each item below was recorded as fixed. Confirm that the whole scenario no longer happens; a partial fix comes back as a finding.",
		"Pass", "major", "minor", "no proof"},
}

// writeFixes writes nothing when no pass recorded a fix.
func writeFixes(b *strings.Builder, lang doclang.Lang, passes []CriticPass) {
	t, ok := fixesText[lang]
	if !ok {
		t = fixesText[doclang.PT]
	}
	var items strings.Builder
	for _, p := range passes {
		list := func(severity string, fixed []string) {
			for _, s := range fixed {
				fmt.Fprintf(&items, "- %s %d, %s: %s", t.pass, p.N, severity, oneLine(s))
				if !hasProof(s) {
					items.WriteString(" — " + t.noProof)
				}
				items.WriteString("\n")
			}
		}
		list(t.major, p.Fixed)
		list(t.minor, p.MinorFixed)
	}
	if items.Len() > 0 {
		b.WriteString(t.start + "\n" + t.note + "\n\n" + items.String() + t.end + "\n\n")
	}
}
