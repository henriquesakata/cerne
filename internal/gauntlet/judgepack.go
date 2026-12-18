package gauntlet

import (
	"bytes"
	"crypto/rand"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/henriquesakata/cerne/internal/doclang"
)

var packTime = time.Date(2000, 1, 1, 0, 0, 0, 0, time.UTC)

// Sentinels of the judge pack: each one refuses before anything is created.
var (
	ErrPackCount    = errors.New("--ours and --bar need the same number of files, at least one")
	ErrPackNotEmpty = errors.New("the output folder exists and is not empty")
	ErrPackUnread   = errors.New("cannot read a file for the pack")
	ErrPackExt      = errors.New("the files of a pair need the same extension: a different one tells the sides apart")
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
// checked before anything is created. With a mask, every file and the question
// are masked and scanned first: a leftover term refuses the pack (ErrPackLeak).
func BuildPack(out string, ours, bar []string, side, question string, l doclang.Lang, m *Mask) (err error) {
	if len(ours) == 0 || len(ours) != len(bar) {
		return fmt.Errorf("%w (got %d and %d)", ErrPackCount, len(ours), len(bar))
	}
	if es, err := os.ReadDir(out); err == nil && len(es) > 0 {
		return fmt.Errorf("%s: %w", out, ErrPackNotEmpty)
	}
	other := "A"
	if side == "A" {
		other = "B"
	}
	type file struct {
		name string
		data []byte
	}
	var files []file
	var pairs [][2]string
	var leaks []string
	for i := range ours {
		var pair [2]string
		var texts []string
		cs := []struct{ side, path string }{{side, ours[i]}, {other, bar[i]}}
		for _, c := range cs {
			b, err := os.ReadFile(c.path)
			if err != nil {
				return fmt.Errorf("%w: %w", ErrPackUnread, err)
			}
			if m != nil {
				if !utf8.Valid(b) || bytes.IndexByte(b, 0) >= 0 {
					return fmt.Errorf("%s: %w", c.path, ErrMaskBinary)
				}
				masked := m.Apply(string(b))
				texts = append(texts, masked)
				b = []byte(masked)
			}
			name := fmt.Sprintf("%s-%d%s", c.side, i+1, filepath.Ext(c.path))
			files = append(files, file{name, b})
			pair[int(c.side[0]-'A')] = name
		}
		if eo, eb := filepath.Ext(ours[i]), filepath.Ext(bar[i]); eo != eb {
			return fmt.Errorf("pair %d (%q and %q): %w", i+1, eo, eb, ErrPackExt)
		}
		if m != nil {
			// the project name in both files of a pair tells no side apart (B-0129)
			apart := !m.names(texts[0]) || !m.names(texts[1])
			for j, c := range cs {
				leaks = append(leaks, m.Scan(c.path, texts[j], apart)...)
			}
		}
		pairs = append(pairs, pair)
	}
	if m != nil {
		question = m.Apply(question)
	}
	req := Request(question, pairs, l)
	if m != nil {
		// request.md is the same for both sides: the project name there tells no side apart (B-0129)
		for _, h := range m.Scan("request.md", req, false) { // the line of request.md is no use to the TL
			_, term, _ := strings.Cut(h, ": ")
			leaks = append(leaks, "request.md: "+term)
		}
		if len(leaks) > 0 {
			return fmt.Errorf("%w:\n%s", ErrPackLeak, strings.Join(leaks, "\n"))
		}
	}
	_, statErr := os.Stat(out)
	if err := os.MkdirAll(out, 0o755); err != nil {
		return err
	}
	var written []string
	defer func() { // a failed write leaves the folder as it was found
		if err == nil {
			return
		}
		if statErr != nil {
			_ = os.RemoveAll(out)
			return
		}
		for _, p := range written {
			_ = os.Remove(p)
		}
	}()
	files = append(files, file{"request.md", []byte(req)})
	// A neutral order and one mtime for every file and the folder: the order
	// the files were written in, or their times, would tell the sides apart.
	slices.SortFunc(files, func(a, b file) int { return strings.Compare(a.name, b.name) })
	for _, f := range files {
		p := filepath.Join(out, f.name)
		written = append(written, p)
		if err := os.WriteFile(p, f.data, 0o644); err != nil {
			return err
		}
	}
	for _, p := range append(slices.Collect(func(yield func(string) bool) {
		for _, f := range files {
			if !yield(filepath.Join(out, f.name)) {
				return
			}
		}
	}), out) {
		if err := os.Chtimes(p, packTime, packTime); err != nil {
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

var (
	// ErrMaskBinary refuses a non-text file when a mask is given.
	ErrMaskBinary = errors.New("with --mask every file must be text (valid UTF-8, no NUL byte)")
	// ErrPackLeak refuses a pack whose masked text still holds a term that gives the origin away.
	ErrPackLeak = errors.New("a term that reveals the origin is left after the mask")
)
