package gauntlet

import (
	"cmp"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"

	"github.com/henriquesakata/cerne/internal/doclang"
)

// Sentinels of a critic pass: each one refuses before anything is written.
var (
	ErrCriticSum    = errors.New("every major needs exactly one")
	ErrCriticPass   = errors.New("--pass must be 1 or more")
	ErrCriticMajors = errors.New("--majors must be 0 or more")
	ErrCriticBlank  = errors.New("each disposition names its major: the text is blank")
)

// CriticPass is one pass of the critic over a delivery (F-0593): the number
// the tech lead gave it, the majors the critic found and the disposition of
// each major, one text per finding.
type CriticPass struct {
	N       int      `json:"n"`
	Majors  int      `json:"majors"`
	Fixed   []string `json:"fixed"`
	Refuted []string `json:"refuted"`
	Limits  []string `json:"limits"`
}

// Check refuses a pass numbered below 1, a negative --majors, a disposition
// with a blank text, and dispositions that do not add up to the majors.
func (p CriticPass) Check() error {
	if p.N < 1 {
		return ErrCriticPass
	}
	if p.Majors < 0 {
		return fmt.Errorf("pass %d: --majors %d: %w", p.N, p.Majors, ErrCriticMajors)
	}
	for _, d := range []struct {
		flag  string
		texts []string
	}{{"fixed", p.Fixed}, {"refuted", p.Refuted}, {"limit", p.Limits}} {
		for _, s := range d.texts {
			if strings.TrimSpace(s) == "" {
				return fmt.Errorf("pass %d: --%s %q: %w", p.N, d.flag, s, ErrCriticBlank)
			}
		}
	}
	if k := len(p.Fixed) + len(p.Refuted) + len(p.Limits); k != p.Majors {
		return fmt.Errorf("pass %d: --majors %d but %d dispositions (--fixed, --refuted, --limit); %w", p.N, p.Majors, k, ErrCriticSum)
	}
	return nil
}

// RenderCritic assembles the critic line from passes in language l: the
// majors of each pass in pass order, then each disposition summed over the
// passes with its texts grouped by pass. A count of one is singular, and a
// count of zero has no parentheses.
func RenderCritic(passes []CriticPass, l doclang.Lang) string {
	passes = slices.SortedFunc(slices.Values(passes), func(a, b CriticPass) int { return cmp.Compare(a.N, b.N) })
	word := func(t doclang.Term) string { return doclang.Display(t, l) }
	count := func(n int, one, many doclang.Term) string {
		if n == 1 {
			return "1 " + word(one)
		}
		return fmt.Sprintf("%d %s", n, word(many))
	}
	disposition := func(t doclang.Term, texts func(CriticPass) []string) string {
		n, groups := 0, []string{}
		for _, p := range passes {
			var ts []string
			for _, s := range texts(p) {
				ts = append(ts, strings.Join(strings.Fields(s), " "))
			}
			if len(ts) > 0 {
				n += len(ts)
				groups = append(groups, fmt.Sprintf("r%d: %s", p.N, strings.Join(ts, ", ")))
			}
		}
		return word(t) + " " + parenthesized(fmt.Sprint(n), groups, "; ")
	}
	majors, perPass := 0, []string{}
	for _, p := range passes {
		majors += p.Majors
		perPass = append(perPass, fmt.Sprintf("r%d %d", p.N, p.Majors))
	}
	return word(doclang.CriticFindings) + ": " +
		parenthesized(count(majors, doclang.Major, doclang.Majors)+" "+word(doclang.Within)+" "+count(len(passes), doclang.Pass, doclang.Passes), perPass, ", ") +
		" — " + strings.Join([]string{
		disposition(doclang.Fixed, func(p CriticPass) []string { return p.Fixed }),
		disposition(doclang.Refuted, func(p CriticPass) []string { return p.Refuted }),
		disposition(doclang.AcceptedLimit, func(p CriticPass) []string { return p.Limits }),
	}, "; ")
}

// parenthesized is head followed by items joined by sep in parentheses, or
// head alone when there is none.
func parenthesized(head string, items []string, sep string) string {
	if len(items) == 0 {
		return head
	}
	return head + " (" + strings.Join(items, sep) + ")"
}

// wrapRe is a line that continues the one above it: indented, or a
// parenthetical. A list item is a sibling, never a continuation.
var wrapRe = regexp.MustCompile(`^(?:[ \t]+\S|\()`)

// listMarkerRe is the list or quote marker a replaced line keeps.
var listMarkerRe = regexp.MustCompile(`^[ \t]*(?:[-*+>]|\d+[.)])[ \t]+`)

// SetCritic puts line in place of the critic line of result's Gauntlet
// section, keeping its list marker, and of the lines that wrap it (indented,
// parentheticals that are not another record line). Any further critic line
// there goes too: the section keeps the one line assembled from every pass.
// Without a critic line, line goes where AddCritic puts it.
func SetCritic(result string, l doclang.Lang, line string) string {
	crlf := strings.Contains(result, "\r\n")
	text := strings.ReplaceAll(result, "\r\n", "\n")
	lines := strings.Split(text, "\n")
	masked := strings.Split(maskComments(text), "\n")
	start, end := gauntletSpan(masked)
	if start < 0 {
		return insert(result, l, line)
	}
	out := append([]string{}, lines[:start+1]...)
	found := false
	for i := start + 1; i < end; i++ {
		if !doclang.CriticLine(markersRe.ReplaceAllString(masked[i], "")) {
			out = append(out, lines[i])
			continue
		}
		if !found {
			out, found = append(out, listMarkerRe.FindString(lines[i])+line), true
		}
		for i+1 < end && wrapRe.MatchString(masked[i+1]) && !isRecordLine(masked[i+1]) {
			i++
		}
	}
	if !found {
		return insert(result, l, line)
	}
	text = strings.Join(append(out, lines[end:]...), "\n")
	if crlf {
		text = strings.ReplaceAll(text, "\n", "\r\n")
	}
	return text
}
