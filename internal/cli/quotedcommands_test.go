package cli

// A command an agent reads is run as written, so a quoted `cerne …` that does
// not exist costs it a failed call. This check reads the code formatting of
// the published pages and the quoted messages of the Go code (F-0818). It does
// not read the documents of a backend nor the commands of other tools.
// cerne:enforces N-0269

import (
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/spf13/cobra"
)

// notACommand are the pages that quote on purpose words that name no command,
// "<file> <words>", each with why.
var notACommand = map[string]string{
	"skills/cerne-authoring/SKILL.md feature show":                     "the skill warns that it does not exist",
	"skills/cerne-authoring/reference/lifecycle.md feature show":       "the skill warns that it does not exist",
	"docs/how-to/connect-agents.md --marketplace henriquesakata/cerne": "/plugin install, where cerne is the plugin name",
}

// quotedOnPurpose is the entry of notACommand that excuses a quote.
func quotedOnPurpose(q quote) (string, bool) {
	file, _, _ := strings.Cut(q.at, ":")
	key := file + " " + strings.Join(commandWords(q.line), " ")
	_, ok := notACommand[key]
	return key, ok
}

type quote struct {
	at   string // file:line
	line string // what follows "cerne "
}

var (
	// quotedInText is a cerne invocation inside a piece of code.
	quotedInText = regexp.MustCompile(`(?:^|[\s;&|($="'])(?:\./bin/)?cerne[ \t]+`)
	// quotedInGo is a command a message quotes, between backticks or single
	// quotes, alone or after another one ('cd x && cerne …').
	quotedInGo = regexp.MustCompile("`((?:[^`\n]*&& *)?(?:\\./bin/)?cerne [^`\n]*)`|'((?:[^'\n]*&& *)?(?:\\./bin/)?cerne [^'\n]*)'")
	inlineCode = regexp.MustCompile("`([^`]+)`")
	shellWord  = regexp.MustCompile(`"[^"]*"|'[^']*'|\[?<[^>]*>\]?|[^\s"']+`)
	printfVerb = regexp.MustCompile(`%(\[\d+\])?[-+#0-9.]*[a-zA-Z]`)
)

// commandWords are the words of a quoted line up to where the shell, or the
// prose, takes over.
func commandWords(line string) []string {
	var out []string
	for _, w := range shellWord.FindAllString(line, -1) {
		switch {
		case w == "cerne" || w == "|" || w == "||" || w == "&&" || w == "&" || w == "->" || w == "→" || w == "—" || w == "(" ||
			strings.HasPrefix(w, "#") || strings.HasPrefix(w, ">") || strings.HasPrefix(w, "2>"):
			return out
		}
		end := strings.HasSuffix(w, ";")
		if w[0] != '"' && w[0] != '\'' && w[0] != '<' {
			w = strings.Trim(w, "[](),.;:…")
		}
		if w != "" {
			out = append(out, w)
		}
		if end {
			break
		}
	}
	return out
}

// quoteProblem says what is wrong with a quoted command, "" when nothing is.
func quoteProblem(line string) string {
	words := commandWords(line)
	if len(words) > 0 && (words[0] == "help" || words[0] == "completion") {
		return "" // cobra adds them when it runs
	}
	cmd, path, known := commandOf(words)
	if !commandExists(strings.Join(path, " ")) {
		return "it is not a command of the CLI"
	}
	for _, w := range words {
		name, _, _ := strings.Cut(strings.TrimLeft(w, "-"), "=")
		_, legacy := legacyFlagOf[name]
		switch {
		case w == "substituir" || strings.HasPrefix(w, "-") && legacy:
			return w + " is a hidden pt-BR name: quote the English one"
		case w == "--":
			return ""
		case known && len(w) > 1 && w[0] == '-' && quotedWord.MatchString(name) && !hasFlag(cmd, name):
			return cmd.CommandPath() + " has no flag " + w
		}
	}
	return ""
}

func hasFlag(cmd *cobra.Command, name string) bool {
	cmd.InitDefaultHelpFlag()
	cmd.InitDefaultVersionFlag()
	local, inherited := cmd.LocalFlags(), cmd.InheritedFlags()
	if len(name) == 1 {
		return local.ShorthandLookup(name) != nil || inherited.ShorthandLookup(name) != nil
	}
	return local.Lookup(name) != nil || inherited.Lookup(name) != nil
}

// commandOf walks to the command the words name and gives the words that name
// it. It is unknown after a placeholder where a subcommand belongs: whose flag
// follows cannot be told. A flag before the subcommand is looked past as cobra
// does, with the next word as its value unless the command knows it takes none.
func commandOf(words []string) (cmd *cobra.Command, path []string, known bool) {
	cmd = commandTree()
	for i := 0; i < len(words) && cmd.HasSubCommands(); i++ {
		w := words[i]
		if strings.HasPrefix(w, "-") {
			f := cmd.Flags().Lookup(strings.TrimLeft(w, "-"))
			if !strings.Contains(w, "=") && (f == nil || f.NoOptDefVal == "") && w != "-h" && w != "--help" && w != "--version" {
				i++
			}
			continue
		}
		path = append(path, w)
		j := slices.IndexFunc(cmd.Commands(), func(c *cobra.Command) bool { return c.Name() == w })
		if j < 0 {
			return cmd, path, false
		}
		cmd = cmd.Commands()[j]
	}
	return cmd, path, true
}

// invocations are what follows each cerne of a piece of code.
func invocations(code string) (out []string) {
	for _, m := range quotedInText.FindAllStringIndex(code, -1) {
		// a word inside a quoted argument or sentence is not an invocation
		if before := code[:m[0]+1]; strings.Count(before, `"`)%2 == 1 && strings.TrimSpace(before[m[0]:]) == "" {
			continue
		}
		out = append(out, code[m[1]:])
	}
	return out
}

// markdownQuotes reads the code of a page: the lines of its fenced blocks and
// its inline spans, which may wrap.
func markdownQuotes(file, text string) []quote {
	var out []quote
	add := func(line int, code string) {
		for _, rest := range invocations(code) {
			out = append(out, quote{file + ":" + strconv.Itoa(line), rest})
		}
	}
	var para []string
	fenced, first := false, 0
	var held string // a command a trailing \ continues, from line start
	start := 0
	flush := func() {
		prose := strings.Join(para, "\n")
		for _, m := range inlineCode.FindAllStringSubmatchIndex(prose, -1) {
			add(first+strings.Count(prose[:m[2]], "\n"), strings.ReplaceAll(prose[m[2]:m[3]], "\n", " "))
		}
		para = nil
	}
	for i, l := range strings.Split(text, "\n") {
		t := strings.TrimSpace(l)
		switch {
		case strings.HasPrefix(t, "```") || strings.HasPrefix(t, "~~~"):
			flush()
			add(start, held)
			held = ""
			fenced = !fenced
		case fenced:
			if held == "" {
				start = i + 1
			}
			if part, more := strings.CutSuffix(t, `\`); more {
				held += part + " "
				continue
			}
			add(start, held+l)
			held = ""
		case t == "":
			flush()
		default:
			if para == nil {
				first = i + 1
			}
			para = append(para, l)
		}
	}
	flush()
	return out
}

// goQuotes reads the string literals of a Go file, comments left out, and a
// concatenation as one text with <x> for what is not a literal.
func goQuotes(fset *token.FileSet, f *ast.File) []quote {
	var out []quote
	var text func(e ast.Expr) string
	text = func(e ast.Expr) string {
		switch x := e.(type) {
		case *ast.BasicLit:
			if s, err := strconv.Unquote(x.Value); err == nil && x.Kind == token.STRING {
				return s
			}
		case *ast.BinaryExpr:
			if x.Op == token.ADD {
				return text(x.X) + text(x.Y)
			}
		case *ast.ParenExpr:
			return text(x.X)
		}
		return "<x>"
	}
	ast.Inspect(f, func(n ast.Node) bool {
		e, ok := n.(ast.Expr)
		if !ok {
			return true
		}
		if b, ok := e.(*ast.BinaryExpr); ok && (b.Op != token.ADD || !strings.Contains(text(b), "cerne ")) {
			return true
		}
		if _, ok := e.(*ast.BinaryExpr); !ok {
			if l, ok := e.(*ast.BasicLit); !ok || l.Kind != token.STRING {
				return true
			}
		}
		s := printfVerb.ReplaceAllString(text(e), "<x>")
		pos := fset.Position(e.Pos())
		for _, m := range quotedInGo.FindAllStringSubmatch(s, -1) {
			for _, rest := range invocations(m[1] + m[2]) {
				out = append(out, quote{pos.Filename + ":" + strconv.Itoa(pos.Line), rest})
			}
		}
		return false
	})
	return out
}

// publishedQuotes are the quotes of docs/ (the benchmark and the process
// records left out), skills/, the FAQ of the guide and the Go messages.
func publishedQuotes(t *testing.T) []quote {
	t.Helper()
	var out []quote
	root := filepath.Join("..", "..")
	fset := token.NewFileSet()
	for _, dir := range []string{"docs", "skills", "internal", "cmd"} {
		err := filepath.WalkDir(filepath.Join(root, dir), func(path string, d os.DirEntry, err error) error {
			if err != nil {
				return err
			}
			rel := filepath.ToSlash(strings.TrimPrefix(path, root+string(filepath.Separator)))
			if d.IsDir() {
				if rel == "docs/benchmark" || rel == "docs/process" || d.Name() == "testdata" {
					return filepath.SkipDir
				}
				return nil
			}
			page := strings.HasSuffix(rel, ".md") && (dir == "docs" || dir == "skills" || rel == "internal/guide/faq.md")
			code := strings.HasSuffix(rel, ".go") && !strings.HasSuffix(rel, "_test.go") && (dir == "internal" || dir == "cmd")
			if page {
				b, err := os.ReadFile(path)
				if err != nil {
					return err
				}
				out = append(out, markdownQuotes(rel, string(b))...)
			}
			if code {
				b, err := os.ReadFile(path)
				if err != nil {
					return err
				}
				f, err := parser.ParseFile(fset, rel, b, 0)
				if err != nil {
					return err
				}
				out = append(out, goQuotes(fset, f)...)
			}
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	return out
}

// F-0818 crit. 6: every quoted command and flag exists in the CLI.
func TestEveryQuotedCommandExists(t *testing.T) {
	quotes := publishedQuotes(t)
	if len(quotes) < 1000 {
		t.Fatalf("only %d quotes read: the reader of this check is broken (cerne show N-0269)", len(quotes))
	}
	used := map[string]bool{}
	for _, q := range quotes {
		why := quoteProblem(q.line)
		if why == "" {
			continue
		}
		if key, ok := quotedOnPurpose(q); ok {
			used[key] = true
			continue
		}
		words := strings.Join(commandWords(q.line), " ")
		t.Errorf("%s: `cerne %s`: %s. Quote the command as 'cerne <command> --help' lists it, or, if it is quoted as one that does not exist, add its page and words to notACommand in internal/cli/quotedcommands_test.go; why: cerne show N-0269", q.at, words, why)
	}
	for words := range notACommand {
		if !used[words] {
			t.Errorf("notACommand lists %q, which nothing quotes any more: remove it (cerne show N-0269)", words)
		}
	}
}

// F-0818 crit. 6: a command a fenced block continues over lines is one command,
// told at the line where it starts.
func TestEveryQuotedCommandContinuedIsReadWhole(t *testing.T) {
	var got []string
	for _, q := range markdownQuotes("p.md", "text\n\n```sh\ncerne note list \\\n    [--all] \\\n    --nope\ncerne next\n```\n") {
		got = append(got, q.at+" "+strings.Join(commandWords(q.line), " "))
	}
	if want := []string{"p.md:4 note list --all --nope", "p.md:7 next"}; !slices.Equal(got, want) {
		t.Errorf("read %q, want %q", got, want)
	}
}

// F-0818 crit. 6: the local build and every command of a chain are read, in a
// page and in a Go message.
func TestEveryQuotedCommandOfAChainIsRead(t *testing.T) {
	src := "package p\nvar a = \"run 'cerne next && cerne errata' or './bin/cerne ui' or 'cd /x && cerne pull', don't ask cerne why it isn't\"\n"
	fset := token.NewFileSet()
	f, err := parser.ParseFile(fset, "p.go", src, 0)
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, q := range append(markdownQuotes("p.md", "`./bin/cerne status`\n"), goQuotes(fset, f)...) {
		got = append(got, q.at+" "+strings.Join(commandWords(q.line), " "))
	}
	if want := []string{"p.md:1 status", "p.go:2 next", "p.go:2 errata", "p.go:2 ui", "p.go:2 pull"}; !slices.Equal(got, want) {
		t.Errorf("read %q, want %q", got, want)
	}
}

// F-0818 crit. 6: an exception holds in the page that needs it, not in every
// page: quoting 'cerne feature show' anywhere else is the mistake.
func TestEveryQuotedCommandExceptionIsOfItsPage(t *testing.T) {
	for q, want := range map[quote]bool{
		{"skills/cerne-authoring/SKILL.md:16", "feature show"}:        true,
		{"skills/cerne-authoring/SKILL.md:16", "feature show F-0001"}: false,
		{"docs/first-week.md:16", "feature show"}:                     false,
	} {
		if _, got := quotedOnPurpose(q); got != want {
			t.Errorf("%s: `cerne %s` quoted on purpose %v, want %v", q.at, q.line, got, want)
		}
	}
}

// F-0818 crit. 6: what the check reads and what it refuses.
func TestEveryQuotedCommandShapeIsRead(t *testing.T) {
	for line, bad := range map[string]bool{
		"errata":                               true,
		"backend bases":                        true,
		"backend list":                         false,
		"note list --covered --json":           false,
		"note list --nope":                     true,
		"note_new":                             true,
		"pull --dry_run":                       true,
		"note list -h":                         false,
		"note link N-0001 --informs F-0001":    false,
		"note link <id> --nope":                true,
		"note <verb> --nope":                   false,
		`note new "a --nope title" --gist "x"`: false,
		"ui --port=7718 # --nope":              false,
		"next | head --nope":                   false,
		"decision substituir D-0001":           true,
		"hook work-gate":                       false,
		"completion zsh":                       false,
		"help note":                            false,
		"--version":                            false,
		"0.22.0":                               false,
		"--dir x note list --json":             false,
		"--dir=x note list --nope":             true,
		"--dir x errata":                       true,
		"--json note list":                     true,
	} {
		if got := quoteProblem(line); (got != "") != bad {
			t.Errorf("cerne %s: problem %q, want one: %v", line, got, bad)
		}
	}
	page := markdownQuotes("p.md", "the cerne binary, `cerne one\ntwo`.\n\n```sh\n$ cerne three \"why cerne is\"\n```\n")
	fset := token.NewFileSet()
	f, err := parser.ParseFile(fset, "p.go", "package p\n// 'cerne comment'\nvar a = \"run 'cerne \" + \"note %s' then\"\nvar b = \"`cerne four`\"\n", parser.ParseComments)
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, q := range append(page, goQuotes(fset, f)...) {
		got = append(got, q.at+" "+q.line)
	}
	want := []string{"p.md:1 one two", `p.md:5 three "why cerne is"`, "p.go:3 note <x>", "p.go:4 four"}
	if !slices.Equal(got, want) {
		t.Errorf("read %q, want %q", got, want)
	}
}
