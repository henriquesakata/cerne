package gauntlet

import (
	"crypto/rand"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/henriquesakata/cerne/internal/doclang"
)

// Sentinels of the judge pack: each one refuses before anything is created.
var (
	ErrPackCount    = errors.New("--ours and --bar need the same number of files, at least one")
	ErrPackNotEmpty = errors.New("the output folder exists and is not empty")
	ErrPackUnread   = errors.New("cannot read a file for the pack")
)

// DrawSide picks the side of the delivery, "A" or "B". A var so a test fixes it.
var DrawSide = realDrawSide

func realDrawSide() (string, error) {
	var b [1]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", err
	}
	return string("AB"[b[0]&1]), nil
}

// BuildPack writes the blind judge's folder into out: the i-th of ours as
// <side>-<i><ext>, the i-th of bar as <other side>-<i><ext>, byte for byte,
// and a request.md in language l. Counts, the folder and every file are
// checked before anything is created.
func BuildPack(out string, ours, bar []string, side, question string, l doclang.Lang) error {
	if len(ours) == 0 || len(ours) != len(bar) {
		return fmt.Errorf("%w (got %d and %d)", ErrPackCount, len(ours), len(bar))
	}
	if es, err := os.ReadDir(out); err == nil && len(es) > 0 {
		return fmt.Errorf("%s: %w", out, ErrPackNotEmpty)
	}
	other := map[string]string{"A": "B", "B": "A"}[side]
	type file struct {
		name string
		data []byte
	}
	var files []file
	var pairs [][2]string
	for i := range ours {
		var pair [2]string
		for _, c := range []struct{ side, path string }{{side, ours[i]}, {other, bar[i]}} {
			b, err := os.ReadFile(c.path)
			if err != nil {
				return fmt.Errorf("%w: %w", ErrPackUnread, err)
			}
			name := fmt.Sprintf("%s-%d%s", c.side, i+1, filepath.Ext(c.path))
			files = append(files, file{name, b})
			pair[map[string]int{"A": 0, "B": 1}[c.side]] = name
		}
		pairs = append(pairs, pair)
	}
	if err := os.MkdirAll(out, 0o755); err != nil {
		return err
	}
	files = append(files, file{"request.md", []byte(Request(question, pairs, l))})
	for _, f := range files {
		if err := os.WriteFile(filepath.Join(out, f.name), f.data, 0o644); err != nil {
			return err
		}
	}
	return nil
}

// Request is the text of the judge's request.md: the spec's question, the
// pairs, the one-line quote and the fixed last line. It carries nothing of
// the feature: no id, title, bar line or source name.
func Request(question string, pairs [][2]string, l doclang.Lang) string {
	var sb strings.Builder
	pt := l == doclang.PT
	pick := func(p, e string) string {
		if pt {
			return p
		}
		return e
	}
	sb.WriteString(pick("Compare os pares abaixo e responda a uma pergunta só.\n\n", "Compare the pairs below and answer one question.\n\n"))
	sb.WriteString(pick("Pergunta: ", "Question: ") + question + "\n\n" + pick("Pares:\n", "Pairs:\n"))
	for _, p := range pairs {
		fmt.Fprintf(&sb, "- %s / %s\n", p[0], p[1])
	}
	v, tie := "VERDICT", "TIE"
	if pt {
		v, tie = "VEREDITO", "EMPATE"
	}
	sb.WriteString("\n" + pick(
		"Antes do veredito, escreva uma linha só com a frase que decide, entre aspas.\n",
		"Before the verdict, write one line with the sentence that decides, in quotes.\n"))
	fmt.Fprintf(&sb, "%s%s: A, %s: B %s %s: %s\n", pick("A última linha é exatamente uma destas: ", "The last line is exactly one of: "), v, v, pick("ou", "or"), v, tie)
	return sb.String()
}
