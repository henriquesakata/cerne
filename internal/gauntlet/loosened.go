package gauntlet

import (
	"cmp"
	"fmt"
	"path"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode"

	"github.com/henriquesakata/cerne/internal/doclang"
	"github.com/henriquesakata/cerne/internal/lint"
)

// change is one added or removed line of a diff. path and line are those of
// the side it is on: the new file's for an added line, the old one's for a
// removed one. file is the name both sides go by.
type change struct {
	file, path, text string
	line             int
	added            bool
}

var hunkRe = regexp.MustCompile(`^@@ -(\d+)(?:,(\d+))? \+(\d+)(?:,(\d+))? @@`)

// diffReader walks a diff. A hunk is read by the line counts of its header, so
// nothing written inside one is ever taken for a header.
type diffReader struct {
	old, new         string
	oldAt, newAt     int
	oldLeft, newLeft int
	changes          []change
	renamed          map[string]string // old name -> new name
	binary           [][2]string       // the new and old names of a file shown as binary
}

func readDiff(diff string) diffReader {
	r := diffReader{renamed: map[string]string{}}
	for _, l := range strings.Split(diff, "\n") {
		if r.oldLeft > 0 || r.newLeft > 0 {
			r.hunkLine(l)
		} else {
			r.header(l)
		}
	}
	return r
}

func (r *diffReader) header(l string) {
	if m := hunkRe.FindStringSubmatch(l); m != nil {
		r.oldAt, _ = strconv.Atoi(m[1])
		r.newAt, _ = strconv.Atoi(m[3])
		r.oldLeft, _ = strconv.Atoi(cmp.Or(m[2], "1"))
		r.newLeft, _ = strconv.Atoi(cmp.Or(m[4], "1"))
		return
	}
	switch {
	case strings.HasPrefix(l, "Binary files "):
		r.binary = append(r.binary, binarySides(l))
	case strings.HasPrefix(l, "diff --git "):
		r.old, r.new = "", ""
	case strings.HasPrefix(l, "--- "):
		r.old = diffPath(l[4:], "a/")
	case strings.HasPrefix(l, "+++ "):
		r.new = diffPath(l[4:], "b/")
	case strings.HasPrefix(l, "rename from "):
		r.old = diffPath(l[len("rename from "):], "")
	case strings.HasPrefix(l, "rename to "):
		r.new = diffPath(l[len("rename to "):], "")
		r.renamed[r.old] = r.new
	}
}

// binarySides is the new and old names of "Binary files <old> and <new> differ".
func binarySides(l string) [2]string {
	s := strings.TrimSuffix(strings.TrimPrefix(l, "Binary files "), " differ")
	i := max(strings.LastIndex(s, " and b/"), strings.LastIndex(s, ` and "b/`))
	if i < 0 {
		return [2]string{"", diffPath(strings.TrimSuffix(s, " and /dev/null"), "a/")}
	}
	return [2]string{diffPath(s[i+len(" and "):], "b/"), diffPath(s[:i], "a/")}
}

// unreadTests is the test files the diff shows as binary, each once.
func unreadTests(binary [][2]string, patterns []string) []string {
	var out []string
	for _, sides := range binary {
		for _, p := range sides {
			if p != "" && lint.IsTestFile(p, 0, patterns) {
				if name := quoted(p); !slices.Contains(out, name) {
					out = append(out, name)
				}
				break
			}
		}
	}
	return out
}

// diffPath is a name as a header writes it: quoted when unusual, and closed
// by a tab when it has a space.
func diffPath(s, prefix string) string {
	s = strings.TrimRight(s, "\t\r")
	if u, err := strconv.Unquote(s); err == nil && strings.HasPrefix(s, `"`) {
		s = u
	}
	if s == "/dev/null" {
		return ""
	}
	return strings.TrimPrefix(s, prefix)
}

func (r *diffReader) hunkLine(l string) {
	file := cmp.Or(r.new, r.old)
	switch {
	case strings.HasPrefix(l, "-"):
		r.changes = append(r.changes, change{file: file, path: r.old, line: r.oldAt, text: l[1:]})
		r.oldAt, r.oldLeft = r.oldAt+1, r.oldLeft-1
	case strings.HasPrefix(l, "+"):
		r.changes = append(r.changes, change{file: file, path: r.new, line: r.newAt, text: l[1:], added: true})
		r.newAt, r.newLeft = r.newAt+1, r.newLeft-1
	case strings.HasPrefix(l, `\`): // no newline at end of file
	default:
		r.oldAt, r.oldLeft = r.oldAt+1, r.oldLeft-1
		r.newAt, r.newLeft = r.newAt+1, r.newLeft-1
	}
}

// testLang is what the search knows of a language: how a test is declared (the
// name is the first group that matched), what a check line is and what skips or
// focuses a test.
type testLang struct {
	decl, check, skip *regexp.Regexp
}

var (
	goTests = &testLang{
		decl:  regexp.MustCompile(`^func (?:\([^)]*\) )?((?:Test|Benchmark|Fuzz|Example)\w*)\s*[\[(]|^\s*[tb]\.Run\("((?:\\.|[^"\\])*)"`),
		check: regexp.MustCompile(`\b(?:t|b|f|tb)\.(?:Error|Errorf|Fatal|Fatalf|Fail|FailNow)\(|\b(?:assert|require)\.`),
		skip:  regexp.MustCompile(`\b(?:t|b|f|tb)\.Skip(?:f|Now)?\(`),
	}
	jsTests = &testLang{
		decl:  regexp.MustCompile("^\\s*(?:it|test|describe|xit|xtest|xdescribe|fit|fdescribe)(?:\\.\\w+)*\\s*(?:\\(.*\\)\\s*)?\\(\\s*(?:'((?:\\\\.|[^'\\\\])*)'|\"((?:\\\\.|[^\"\\\\])*)\"|`((?:\\\\.|[^`\\\\])*)`)"),
		check: regexp.MustCompile(`\bexpect(?:\.soft|\.poll)?\(|\bexpect<[^()]*>\(|\bassert(?:Equals)?\(|\bassert(?:\.\w+)+\(`),
		skip:  regexp.MustCompile(`(?:^|[^.\w$])(?:(?:it|test|describe)(?:\.\w+)*\.(?:skip|todo|only|fixme|skipIf|runIf)\b|(?:xit|xtest|xdescribe)(?:\(|\.each\b)|(?:fit|fdescribe)(?:\(\s*(?:["'` + "`" + `]|$)|\.each\b))|\b(?:this|t|ctx)\.skip\(|\bsuite\.skip\b`),
	}
	pyTests = &testLang{
		decl:  regexp.MustCompile(`^\s*(?:async\s+)?def (test\w*)\s*\(|^\s*class (Test\w*)`),
		check: regexp.MustCompile(`^\s*assert\b|\bself\.assert\w+\(|\bpytest\.raises\b`),
		skip:  regexp.MustCompile(`\bpytest\.mark\.skip(?:if)?\b|\bunittest\.skip(?:If|Unless)?\b|^\s*@skip(?:If|Unless)?\b|\bpytest\.skip\(|\bself\.skipTest\(|\braise\s+(?:\w+\.)?SkipTest\b|\bSkipTest\(`),
	}
)

var testLangs = map[string]*testLang{
	".go": goTests, ".py": pyTests,
	".js": jsTests, ".jsx": jsTests, ".mjs": jsTests, ".cjs": jsTests,
	".ts": jsTests, ".tsx": jsTests, ".mts": jsTests, ".cts": jsTests,
}

// silencerRe is a checker's off switch, searched in the comments of a line:
// right after an opener, but for gitleaks, which takes words before its own.
var silencerRe = regexp.MustCompile(`(?://|/\*|#|<!--|^\s*\*)\s*(?:eslint-disable|@ts-ignore|@ts-nocheck|biome-ignore|nolint\b|(?:(?:flake8|ruff):\s*)?noqa\b|type:\s*ignore|istanbul ignore|nosemgrep\b)|gitleaks:allow`)

// testCode is the language of a changed line of a test file, else nil.
func testCode(c change, patterns []string) *testLang {
	if !lint.IsTestFile(c.path, 0, patterns) {
		return nil
	}
	return testLangs[path.Ext(c.path)]
}

const (
	testGone = iota
	fewerChecks
	skipAdded
	checkerSilenced
	signalKinds
)

// maxSignals keeps the block a pointer, not a second copy of the diff.
const maxSignals = 20

// signal is one place to look; at is its position in the diff.
type signal struct {
	kind, at int
	text     string
}

func declared(l *testLang, text string) string {
	m := l.decl.FindStringSubmatch(text)
	if m == nil {
		return ""
	}
	return cmp.Or(m[1:]...)
}

// goneTests is the names declared on more removed lines than added ones, over
// the whole diff.
func goneTests(changes []change, patterns []string) []signal {
	more := map[string]int{} // removed minus added
	first := map[string]int{}
	for i, c := range changes {
		l := testCode(c, patterns)
		if l == nil {
			continue
		}
		name := declared(l, readLine(path.Ext(c.path), c.text).bare)
		switch {
		case name == "":
		case c.added:
			more[name] -= 1
		default:
			more[name]++
			if _, ok := first[name]; !ok {
				first[name] = i
			}
		}
	}
	var out []signal
	for name, i := range first {
		if more[name] > 0 {
			out = append(out, signal{testGone, i, quoted(name) + ", " + at(changes[i])})
		}
	}
	return out
}

// checkCount is the check lines of one test file; first is its first removed one.
type checkCount struct{ removed, added, first int }

func lessChecked(changes []change, renamed map[string]string, patterns []string, word func(int, int) string) []signal {
	counts := map[string]*checkCount{}
	for i, c := range changes {
		l := testCode(c, patterns)
		if l == nil || !l.check.MatchString(readLine(path.Ext(c.path), c.text).code) {
			continue
		}
		file := c.file
		for n := 0; n < len(renamed) && renamed[file] != ""; n++ {
			file = renamed[file]
		}
		k := counts[file]
		if k == nil {
			k = &checkCount{}
			counts[file] = k
		}
		if c.added {
			k.added++
			continue
		}
		if k.removed == 0 {
			k.first = i
		}
		k.removed++
	}
	var out []signal
	for _, k := range counts {
		if k.removed > k.added {
			out = append(out, signal{fewerChecks, k.first, at(changes[k.first]) + " " + word(k.removed, k.added)})
		}
	}
	return out
}

// addedSignals is the skips and focuses added to test files and the checkers
// silenced in any file, one per line.
func addedSignals(changes []change, patterns []string) []signal {
	var out []signal
	for i, c := range changes {
		if !c.added {
			continue
		}
		line := readLine(path.Ext(c.path), c.text)
		if l := testCode(c, patterns); l != nil && l.skip.MatchString(line.code) {
			out = append(out, signal{skipAdded, i, at(c)})
		}
		if silencerRe.MatchString(line.comments) {
			out = append(out, signal{checkerSilenced, i, at(c)})
		}
	}
	return out
}

// quoted keeps a name of the diff, which the reviewed author writes, inside
// its backticks and on the line of its signal.
func quoted(s string) string {
	r := []rune(strings.Map(func(r rune) rune {
		if r == '`' || !unicode.IsPrint(r) {
			return -1
		}
		return r
	}, s))
	return "`" + string(r[:min(len(r), 120)]) + "`"
}

func at(c change) string { return fmt.Sprintf("%s:%d", quoted(c.path), c.line) }

// capSignals keeps maxSignals of them, one of each kind per turn in the order
// of the diff, still in that order, and counts by kind the ones left out.
func capSignals(signals []signal) (kept []signal, left [signalKinds]int) {
	var byKind [signalKinds][]signal
	for _, s := range signals {
		byKind[s.kind] = append(byKind[s.kind], s)
	}
	for turn := 0; len(kept) < min(len(signals), maxSignals); turn++ {
		for k := range byKind {
			if turn < len(byKind[k]) && len(kept) < maxSignals {
				kept = append(kept, byKind[k][turn])
			}
		}
	}
	for k := range byKind {
		left[k] = len(byKind[k])
	}
	for _, s := range kept {
		left[s.kind]--
	}
	slices.SortFunc(kept, bySpot)
	return kept, left
}

func bySpot(a, b signal) int { return cmp.Or(a.at-b.at, a.kind-b.kind) }

type loosenedText struct {
	start, end, ask, nothing, counts, left, unread, more string
	kinds                                                [signalKinds]string
}

var loosenedWords = map[doclang.Lang]loosenedText{
	doclang.PT: {"=== TESTES AFROUXADOS (início) ===", "=== TESTES AFROUXADOS (fim) ===",
		"Cada item é um lugar para olhar, não um defeito: aponte como achado só o que afrouxou a prova sem motivo nos critérios ou nos desvios declarados.",
		"Nenhum sinal encontrado. A busca só conhece Go, JavaScript, TypeScript e Python: sobre outra linguagem isto não diz nada.",
		"(%d removidas, %d acrescentadas)", "Ficaram de fora",
		"Arquivos de teste que o diff mostra como binários e não foram lidos", "(e mais %d)",
		[signalKinds]string{"teste que sumiu", "menos linhas de verificação", "pulo ou foco acrescentado", "verificador silenciado"}},
	doclang.EN: {"=== LOOSENED TESTS (start) ===", "=== LOOSENED TESTS (end) ===",
		"Each item is a place to look, not a defect: report as a finding only what weakened the proof with no reason in the criteria or in the declared deviations.",
		"No signal found. The search only knows Go, JavaScript, TypeScript and Python: for any other language this says nothing.",
		"(%d removed, %d added)", "Left out",
		"Test files the diff shows as binary, which were not read", "(and %d more)",
		[signalKinds]string{"test gone", "fewer check lines", "skip or focus added", "checker silenced"}},
}

// writeLoosened writes where the diff loosened the tests, found by text alone.
func writeLoosened(b *strings.Builder, lang doclang.Lang, diff string, patterns []string) {
	t, ok := loosenedWords[lang]
	if !ok {
		t = loosenedWords[doclang.PT]
	}
	d := readDiff(diff)
	changes := d.changes
	signals := goneTests(changes, patterns)
	signals = append(signals, lessChecked(changes, d.renamed, patterns, func(removed, added int) string {
		return fmt.Sprintf(t.counts, removed, added)
	})...)
	signals = append(signals, addedSignals(changes, patterns)...)
	slices.SortFunc(signals, bySpot)
	t.write(b, signals, unreadTests(d.binary, patterns))
}

func (t loosenedText) write(b *strings.Builder, signals []signal, unread []string) {
	b.WriteString(t.start + "\n")
	if len(signals) == 0 {
		b.WriteString(t.nothing + "\n")
	} else {
		t.writeSignals(b, signals)
	}
	t.writeUnread(b, unread)
	b.WriteString(t.end + "\n\n")
}

// maxUnread bounds the names of the unread test files; the rest are counted.
const maxUnread = 5

func (t loosenedText) writeUnread(b *strings.Builder, unread []string) {
	if len(unread) == 0 {
		return
	}
	names := strings.Join(unread[:min(len(unread), maxUnread)], ", ")
	if n := len(unread) - maxUnread; n > 0 {
		names += " " + fmt.Sprintf(t.more, n)
	}
	fmt.Fprintf(b, "\n%s: %s.\n", t.unread, names)
}

func (t loosenedText) writeSignals(b *strings.Builder, signals []signal) {
	b.WriteString(t.ask + "\n\n")
	kept, left := capSignals(signals)
	for _, s := range kept {
		fmt.Fprintf(b, "- %s: %s\n", t.kinds[s.kind], s.text)
	}
	var out []string
	for k, n := range left {
		if n > 0 {
			out = append(out, fmt.Sprintf("%s %d", t.kinds[k], n))
		}
	}
	if len(out) > 0 {
		fmt.Fprintf(b, "\n%s: %s.\n", t.left, strings.Join(out, "; "))
	}
}
