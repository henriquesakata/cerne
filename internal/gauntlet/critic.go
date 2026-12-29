package gauntlet

import (
	"cmp"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/henriquesakata/cerne/internal/doclang"
)

// Sentinels of a critic pass: each one refuses before anything is written.
var (
	ErrCriticSum    = errors.New("needs exactly one")
	ErrCriticPass   = errors.New("--pass must be 1 or more")
	ErrCriticMajors = errors.New("--majors must be 0 or more")
	ErrCriticBlank  = errors.New("the text is blank")
	ErrCriticMinors = errors.New("--minors must be 0 or more")
	ErrCriticProof  = errors.New(`a fix names its proof: write "<the finding's whole scenario>; <the fix> | proof: <proof>", ` +
		`the proof one place, one file:line with nothing after it or "ran: <command> -> <what it showed>" ` +
		`(a second place or a caveat goes before "| proof:"), as in "an empty list panics; guard added | proof: list.go:42"`)
)

// CriticPass is one pass of the critic over a delivery (F-0593): the number
// the tech lead gave it, the majors and the minors the critic found and the
// disposition of each, one text per finding.
type CriticPass struct {
	N       int      `json:"n"`
	Majors  int      `json:"majors"`
	Fixed   []string `json:"fixed"`
	Refuted []string `json:"refuted"`
	Limits  []string `json:"limits"`
	// Minors nil is a pass with no record of them, never zero (F-0788).
	Minors       *int     `json:"minors"`
	MinorFixed   []string `json:"minor_fixed"`
	MinorRefuted []string `json:"minor_refuted"`
	MinorLimits  []string `json:"minor_limits"`
}

// findings is one severity of a pass, so that majors and minors are checked
// and rendered by the same code.
type findings struct {
	noun, prefix           string
	n                      int
	negative               error
	fixed, refuted, limits []string
}

func (p CriticPass) majorFindings() findings {
	return findings{"major", "", p.Majors, ErrCriticMajors, p.Fixed, p.Refuted, p.Limits}
}

func (p CriticPass) minorFindings() findings {
	f := findings{"minor", "minor-", 0, ErrCriticMinors, p.MinorFixed, p.MinorRefuted, p.MinorLimits}
	if p.Minors != nil {
		f.n = *p.Minors
	}
	return f
}

// Check refuses a pass numbered below 1, a negative count, a disposition with
// a blank text, a fix without its proof, and dispositions that do not add up
// to their count.
func (p CriticPass) Check() error {
	if p.N < 1 {
		return ErrCriticPass
	}
	for _, f := range []findings{p.majorFindings(), p.minorFindings()} {
		if err := f.check(p.N); err != nil {
			return err
		}
	}
	return nil
}

func (f findings) check(pass int) error {
	if f.n < 0 {
		return fmt.Errorf("pass %d: --%ss %d: %w", pass, f.noun, f.n, f.negative)
	}
	for _, d := range []struct {
		flag  string
		texts []string
	}{{"fixed", f.fixed}, {"refuted", f.refuted}, {"limit", f.limits}} {
		for _, s := range d.texts {
			if strings.TrimSpace(s) == "" {
				return fmt.Errorf("pass %d: --%s%s %q: each disposition names its %s: %w", pass, f.prefix, d.flag, s, f.noun, ErrCriticBlank)
			}
			if d.flag == "fixed" && !hasProof(s) {
				return fmt.Errorf("pass %d: --%sfixed %q: %w", pass, f.prefix, s, ErrCriticProof)
			}
		}
	}
	if k := len(f.fixed) + len(f.refuted) + len(f.limits); k != f.n {
		return fmt.Errorf("pass %d: --%ss %d but %d dispositions (--%sfixed, --%srefuted, --%slimit); every %s %w",
			pass, f.noun, f.n, k, f.prefix, f.prefix, f.prefix, f.noun, ErrCriticSum)
	}
	return nil
}

var fileLineRe = regexp.MustCompile(`^\S+:(\d+)(?:-(\d+))?$`)

// fileLine reports one file:line, or a range of lines that exists: no line 0
// and no end before the start.
func fileLine(s string) bool {
	m := fileLineRe.FindStringSubmatch(s)
	if m == nil {
		return false
	}
	start, errStart := strconv.Atoi(m[1])
	end, errEnd := strconv.Atoi(cmp.Or(m[2], m[1]))
	return errStart == nil && errEnd == nil && start > 0 && end >= start
}

// hasProof reports the form "<scenario>; <fix> | proof: <proof>", read at the
// last mark. Only the form: no file is opened and no command is run.
func hasProof(s string) bool {
	const mark = "| proof:"
	i := strings.LastIndex(s, mark)
	if i < 0 {
		return false
	}
	scenario, fix, _ := strings.Cut(s[:i], ";")
	if strings.TrimSpace(scenario) == "" || strings.TrimSpace(fix) == "" {
		return false
	}
	proof := strings.TrimSpace(s[i+len(mark):])
	if ran, ok := strings.CutPrefix(proof, "ran:"); ok {
		command, shown, _ := strings.Cut(ran, "->")
		return strings.TrimSpace(command) != "" && strings.TrimSpace(shown) != ""
	}
	return fileLine(proof)
}

// RenderCritic assembles the critic line from passes in language l: the
// majors of each pass in pass order and each disposition summed over the
// passes with its texts grouped by pass, then the same of the minors. A count
// of one is singular, and a count of zero has no parentheses.
func RenderCritic(passes []CriticPass, l doclang.Lang) string {
	passes = slices.SortedFunc(slices.Values(passes), func(a, b CriticPass) int { return cmp.Compare(a.N, b.N) })
	w := words(l)
	majors := w.part(passes, CriticPass.majorFindings, func(n int) string { return w.count(n, doclang.Major, doclang.Majors) }, "")
	return w.word(doclang.CriticFindings) + ": " + majors + "; " + w.minors(passes)
}

// words writes the line's vocabulary in one language.
type words doclang.Lang

func (w words) word(t doclang.Term) string { return doclang.Display(t, doclang.Lang(w)) }

func (w words) count(n int, one, many doclang.Term) string {
	if n == 1 {
		return "1 " + w.word(one)
	}
	return fmt.Sprintf("%d %s", n, w.word(many))
}

// minors covers the passes that recorded them and names the others: an
// unrecorded count is never written as zero.
func (w words) minors(passes []CriticPass) string {
	var recorded []CriticPass
	var missing []string
	for _, p := range passes {
		if p.Minors == nil {
			missing = append(missing, fmt.Sprintf("r%d", p.N))
			continue
		}
		recorded = append(recorded, p)
	}
	head := w.word(doclang.Minors) + ": "
	if len(recorded) == 0 {
		return head + w.word(doclang.NoRecord)
	}
	note := ""
	if len(missing) > 0 {
		note = ", " + w.word(doclang.NoRecordFor) + " " + strings.Join(missing, ", ")
	}
	return head + w.part(recorded, CriticPass.minorFindings, strconv.Itoa, note)
}

// part is one severity: its total over the passes, note, and its dispositions.
func (w words) part(passes []CriticPass, of func(CriticPass) findings, total func(int) string, note string) string {
	n, perPass := 0, []string{}
	for _, p := range passes {
		n += of(p).n
		perPass = append(perPass, fmt.Sprintf("r%d %d", p.N, of(p).n))
	}
	disposition := func(t doclang.Term, texts func(findings) []string) string {
		n, groups := 0, []string{}
		for _, p := range passes {
			var ts []string
			for _, s := range texts(of(p)) {
				ts = append(ts, oneLine(s))
			}
			if len(ts) > 0 {
				n += len(ts)
				groups = append(groups, fmt.Sprintf("r%d: %s", p.N, strings.Join(ts, ", ")))
			}
		}
		return w.word(t) + " " + parenthesized(fmt.Sprint(n), groups, "; ")
	}
	head := total(n) + " " + w.word(doclang.Within) + " " + w.count(len(passes), doclang.Pass, doclang.Passes)
	return parenthesized(head, perPass, ", ") + note + " — " + strings.Join([]string{
		disposition(doclang.Fixed, func(f findings) []string { return f.fixed }),
		disposition(doclang.Refuted, func(f findings) []string { return f.refuted }),
		disposition(doclang.AcceptedLimit, func(f findings) []string { return f.limits }),
	}, "; ")
}

// oneLine is s with its white space collapsed.
func oneLine(s string) string { return strings.Join(strings.Fields(s), " ") }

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
