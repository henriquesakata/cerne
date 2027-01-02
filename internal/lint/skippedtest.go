package lint

import (
	"path"
	"regexp"
	"strings"
)

// blockComment is one "/* */" comment: it cannot run past its own closer.
const blockComment = `/\*[^*]*\*+(?:[^/*][^*]*\*+)*/`

// A test is always skipped (F-0833) only in the forms below: a skip that
// depends on a condition, and every other language, is read as before.
var (
	jsSkipDeclRe = regexp.MustCompile("^(?:(?:xit|xtest|xdescribe|(?:it|test|describe|test\\.describe)\\.skip|(?:it|test)\\.todo|test\\.fixme)\\.each\\b|(?:xit|xtest|xdescribe|(?:it|test|describe|test\\.describe)\\.skip|(?:it|test)\\.todo|test\\.fixme)\\s*\\(\\s*['\"`])")
	// a test, never a group or a hook: only its modifiers may follow
	jsTestDeclRe  = regexp.MustCompile("^(?:it|test)(?:\\.(?:only|each|concurrent|sequential|serial|fails|failing))*\\s*[(`]")
	jsBodyOpenRe  = regexp.MustCompile(`(?:=>|\bfunction\b[^(){}]*\([^()]*\))\s*\{`)
	jsSkipFirstRe = regexp.MustCompile(`^(?:\s|//[^\n]*|` + blockComment + `)*test\.(?:skip|fixme)\(\s*\)`)

	pySkipDecoRe = regexp.MustCompile(`^@(?:pytest\.mark|unittest)\.skip\b`)
	// header of a test function, comments and a docstring, then the skip
	// The signature takes one level of nested parentheses (a deeper one is not
	// recognized, which keeps the proof) and a docstring ends at its first closer.
	pySkipFirstRe = regexp.MustCompile(`^(?:async\s+)?def\s+test\w*\s*\((?:[^()]|\([^()]*\))*\)\s*(?:->[^:\n]*)?:` +
		`(?:\s|#[^\n]*)*(?:[rRuU]?(?:"""(?:[^"]|"[^"]|""[^"])*"""|'''(?:[^']|'[^']|''[^'])*'''|"[^"\n]*"|'[^'\n]*')(?:\s|;|#[^\n]*)*)?` +
		`(?:pytest\.skip|self\.skipTest)\(`)

	goSkipFirstRe = regexp.MustCompile(`^func\s+Test\w*\s*\([^)]*\)\s*\{` +
		`(?:\s|;|//[^\n]*|` + blockComment + `|t\.(?:Parallel|Helper)\(\))*t\.(?:Skip|Skipf|SkipNow)\(`)
)

// testLang is how the declarations of one language read.
type testLang struct {
	comments []string // openers of a line that is only a comment
	// head matches a line that may declare a test or a group: only its block
	// is read, which keeps the walk linear.
	head *regexp.Regexp
	// skips reports whether the declaration starting block is always skipped;
	// marked says a skip decorator sits above it.
	skips func(block []string, marked bool) bool
}

var (
	slashComments = []string{"//", "/*", "*"}
	jsHeadRe      = regexp.MustCompile(`^(?:it|test|describe|xit|xtest|xdescribe)\b`)
	pyHeadRe      = regexp.MustCompile(`^(?:async\s+def|def|class)\s`)
	goHeadRe      = regexp.MustCompile(`^func\s+Test`)
	// a line opening a branch: what is declared under it depends on a condition
	branchRe = regexp.MustCompile(`^(?:\}\s*)?(?:if|elif|else)\b`)
)

func testLangOf(file string) (testLang, bool) {
	switch path.Ext(file) {
	case ".js", ".jsx", ".mjs", ".cjs", ".ts", ".tsx", ".mts", ".cts":
		return testLang{slashComments, jsHeadRe, jsSkips}, true
	case ".py":
		return testLang{[]string{"#"}, pyHeadRe, pySkips}, true
	case ".go":
		return testLang{slashComments, goHeadRe, goSkips}, true
	}
	return testLang{}, false
}

func jsSkips(block []string, _ bool) bool {
	text := strings.TrimLeft(strings.Join(block, "\n"), " \t")
	if jsSkipDeclRe.MatchString(text) {
		return true
	}
	if !jsTestDeclRe.MatchString(text) {
		return false
	}
	body := jsBodyOpenRe.FindStringIndex(text)
	return body != nil && jsSkipFirstRe.MatchString(text[body[1]:])
}

func pySkips(block []string, marked bool) bool {
	return marked || pySkipFirstRe.MatchString(strings.TrimLeft(strings.Join(block, "\n"), " \t"))
}

// goSkips takes only a top-level function: an indented "func Test" is text.
func goSkips(block []string, _ bool) bool {
	return indentOf(block[0]) == 0 && goSkipFirstRe.MatchString(strings.Join(block, "\n"))
}

// blockEnd is the line after the block declared at line i: the first one not
// blank, not only closing, indented no deeper than it (F-0833 crit. 5).
func blockEnd(lines []string, i int) int {
	depth := indentOf(lines[i])
	j := i + 1
	for ; j < len(lines); j++ {
		t := strings.TrimSpace(lines[j])
		if t != "" && !strings.ContainsRune(")]}", rune(t[0])) && indentOf(lines[j]) <= depth {
			break
		}
	}
	return j
}

func indentOf(line string) int { return len(line) - len(strings.TrimLeft(line, " \t")) }

func onlyComment(trimmed string, openers []string) bool {
	for _, o := range openers {
		if strings.HasPrefix(trimmed, o) {
			return true
		}
	}
	return trimmed == ""
}

// skippedLines says which lines of the test file are in an always skipped
// test: its declaration, the comments, decorators and blank lines right above
// it, and its block. nil for a file that holds none or another language.
func skippedLines(file, text string) []bool {
	lang, ok := testLangOf(file)
	if !ok || !mayHoldSkip(text) {
		return nil
	}
	lines := strings.Split(text, "\n")
	out := make([]bool, len(lines))
	lead, marked := -1, false // the run of comments and decorators above
	branchEnd := 0            // the line after the branch being walked
	for i := 0; i < len(lines); i++ {
		t := strings.TrimSpace(lines[i])
		isComment := onlyComment(t, lang.comments)
		if isComment || strings.HasPrefix(t, "@") {
			if lead < 0 {
				lead = i
			}
			if !isComment {
				marked = marked || pySkipDecoRe.MatchString(t)
				i = blockEnd(lines, i) - 1 // the decorator's continuation lines
			}
			continue
		}
		if branchRe.MatchString(t) {
			branchEnd = max(branchEnd, blockEnd(lines, i))
		}
		if i >= branchEnd && lang.head.MatchString(t) {
			if end := blockEnd(lines, i); lang.skips(lines[i:end], marked) {
				from := i
				if lead >= 0 {
					from = lead
				}
				for j := from; j < end; j++ {
					out[j] = true
				}
			}
		}
		lead, marked = -1, false
	}
	return out
}

// mayHoldSkip spares the walk of a file with no word any skip is written with.
func mayHoldSkip(text string) bool {
	for _, w := range []string{"skip", "Skip", "todo", "fixme", "xit", "xtest", "xdescribe"} {
		if strings.Contains(text, w) {
			return true
		}
	}
	return false
}
