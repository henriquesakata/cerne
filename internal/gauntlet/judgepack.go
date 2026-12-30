package gauntlet

import (
	"bytes"
	"crypto/rand"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/henriquesakata/cerne/internal/doclang"
	"github.com/henriquesakata/cerne/internal/models"
)

var packTime = time.Date(2000, 1, 1, 0, 0, 0, 0, time.UTC)

// Sentinels of the judge pack: each one refuses before anything is created.
var (
	ErrPackCount    = errors.New("--ours and --bar need the same number of files, at least one")
	ErrPackNotEmpty = errors.New("the output folder exists and is not empty")
	ErrPackUnread   = errors.New("cannot read a file for the pack")
	ErrPackExt      = errors.New("the files of a pair need the same extension: a different one tells the sides apart")
	ErrPackUsage    = errors.New("--ours-usage and --bar-usage need one entry per --ours and --bar file")
)

// UsageRow is the token cost of one record of the pack: the four counters and
// their weighted sum (the cost report's number). Label is set by BuildPack.
type UsageRow struct {
	Label                                   string
	Weighted                                float64
	// Weights are the rates Weighted applied, for the formula (F-0776).
	Weights []models.Weights
	Input, CacheCreation, CacheRead, Output int64
}

// PackUsage is the cost of each --ours and --bar file, in the order given.
type PackUsage struct{ Ours, Bar []UsageRow }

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
func BuildPack(out string, ours, bar []string, side, question string, l doclang.Lang, m *Mask, usage *PackUsage) (err error) {
	if len(ours) == 0 || len(ours) != len(bar) {
		return fmt.Errorf("%w (got %d and %d)", ErrPackCount, len(ours), len(bar))
	}
	if usage != nil && (len(usage.Ours) != len(ours) || len(usage.Bar) != len(bar)) {
		return fmt.Errorf("%w (got %d and %d for %d and %d files)", ErrPackUsage, len(usage.Ours), len(usage.Bar), len(ours), len(bar))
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
	var rows []UsageRow
	var leaks []string
	for i := range ours {
		var pair [2]string
		var texts []string
		var pairRows [2]UsageRow
		cs := []struct{ side, path string }{{side, ours[i]}, {other, bar[i]}}
		for j, c := range cs {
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
			if usage != nil {
				row := usage.Ours[i]
				if j == 1 {
					row = usage.Bar[i]
				}
				row.Label = strings.TrimSuffix(name, filepath.Ext(name))
				pairRows[int(c.side[0]-'A')] = row
			}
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
		if usage != nil {
			rows = append(rows, pairRows[:]...)
		}
	}
	if m != nil {
		question = m.Apply(question)
	}
	req := Request(question, pairs, l, rows)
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

// FormatWeighted prints v whole: the weights give two decimals at most, so
// %.2f loses nothing; trailing zeros and the dot go, and pt-BR takes a comma.
func FormatWeighted(v float64, l doclang.Lang) string {
	s := strings.TrimRight(strings.TrimRight(strconv.FormatFloat(v, 'f', 2, 64), "0"), ".")
	if l == doclang.PT {
		s = strings.Replace(s, ".", ",", 1)
	}
	return s
}

// Request is the text of the judge's request.md: the spec's question, the
// pairs, the cost table of the records when given, the one-line quote and the fixed last line. It carries nothing of
// the feature: no id, title, bar line or source name.
func Request(question string, pairs [][2]string, l doclang.Lang, rows []UsageRow) string {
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
	if len(rows) > 0 {
		sb.WriteString("\n" + pick("Custo de cada registro (tokens ponderados, a conta do cerne cost):\n\n", "Cost of each record (weighted tokens, the cerne cost formula):\n\n"))
		sb.WriteString(pick("| Registro | Ponderado | Entrada | Gravação no cache | Leitura do cache | Saída |\n", "| Record | Weighted | Input | Cache write | Cache read | Output |\n"))
		sb.WriteString("|---|---|---|---|---|---|\n")
		for _, r := range rows {
			fmt.Fprintf(&sb, "| %s | %s | %d | %d | %d | %d |\n", r.Label, FormatWeighted(r.Weighted, l), r.Input, r.CacheCreation, r.CacheRead, r.Output)
		}
		sb.WriteString(usageFormula(rows, l))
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

// usageFormula states the sum the table used: each model's tokens by that
// model's rates. It lists the rate sets and names no model, which could tell
// the judge which side is which (F-0776).
func usageFormula(rows []UsageRow, l doclang.Lang) string {
	line := "- input × %g + cache write × %g (1 hour: %g) + cache read × %g + output × %g\n"
	text := "\nWeighted = the sum of each model's tokens by that model's rates. The rates used:\n"
	if l == doclang.PT {
		line = "- entrada × %g + gravação no cache × %g (1 hora: %g) + leitura do cache × %g + saída × %g\n"
		text = "\nPonderado = a soma dos tokens de cada modelo pelos pesos daquele modelo. Os pesos usados:\n"
	}
	var lines []string
	for _, r := range rows {
		for _, w := range r.Weights {
			long := w.CacheCreation1h
			if long == 0 {
				long = w.CacheCreation
			}
			s := fmt.Sprintf(line, w.Input, w.CacheCreation, long, w.CacheRead, w.Output)
			if l == doclang.PT {
				s = strings.ReplaceAll(s, ".", ",")
			}
			lines = append(lines, s)
		}
	}
	slices.Sort(lines)
	return text + strings.Join(slices.Compact(lines), "")
}
