package domain

import (
	"path"
	"regexp"
	"slices"
	"strings"
)

// Which words of a shell line a bash: trigger may start at (F-0748): those
// where a program runs. This is not a shell: it knows quotes, heredocs,
// substitutions, operators and the usual programs that run another one.
// ponytail: a program that runs another and is not listed here keeps its command out of reach; add it to the list.

var (
	assignmentRe = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*\+?=`)
	fdRe         = regexp.MustCompile(`^[0-9]+$`)
	shells       = []string{"sh", "bash", "zsh", "dash"}
	// wrappers run the command that follows them, their options and that many
	// operands (the image of docker run); the keywords of the shell do the same.
	wrappers = map[string]int{
		"sudo": 0, "doas": 0, "env": 0, "rtk": 0, "rtk proxy": 0, "nohup": 0, "time": 0, "caffeinate": 0, "command": 0, "exec": 0,
		"nice": 0, "stdbuf": 0, "setsid": 0, "xargs": 0, "watch": 0, "timeout": 1, "flock": 1,
		"npx": 0, "npm exec": 0, "pnpm": 0, "pnpm exec": 0, "pnpm dlx": 0, "yarn": 0, "uv run": 0, "poetry run": 0, "bundle exec": 0,
		"go run": 0, "python -m": 0, "python3 -m": 0,
		"docker run": 1, "docker exec": 1, "docker compose run": 1, "docker compose exec": 1, "docker-compose run": 1, "docker-compose exec": 1,
		"podman run": 1, "podman exec": 1, "kubectl exec": 1,
		"if": 0, "then": 0, "elif": 0, "else": 0, "do": 0, "while": 0, "until": 0, "!": 0, "{": 0,
	}
	// sshValued are the options of ssh that take a value.
	sshValued = "-B -b -c -D -E -e -F -I -i -J -L -l -m -O -o -p -Q -R -S -W -w"
)

// shellCommands splits line into its commands, each a list of words with the
// quotes removed. A quoted text is part of one word, a redirection and a
// heredoc body are left out, unless a shell runs the heredoc, and a substitution $(…) or `…` adds its own commands.
func shellCommands(line string) [][]string {
	var out [][]string
	for _, c := range lexCommands(line) {
		if len(c.words) > 0 {
			out = append(out, c.words)
		}
	}
	return out
}

// shellCmd is one command of a line: its words, the files its redirections
// write, the text of its heredoc, the innermost subshell it is in (nil for none)
// and whether another host runs it.
type shellCmd struct {
	words, outs []string
	body        string
	scope       *subshell
	remote      bool
	from        *shellCmd // the command piped into this one
}

// lexCommands is line as its commands, the ones with no word included when a
// redirection writes.
func lexCommands(line string) []shellCmd {
	var l lexer
	l.run(line, 0, 0)
	out := make([]shellCmd, len(l.cmds))
	for i, c := range l.cmds {
		out[i] = *c
	}
	return out
}

// subshell is one pair of parentheses, a substitution or a script, inside
// parent: a link, so that entering one costs the same at any depth.
type subshell struct{ parent *subshell }

type lexer struct {
	cmds   []*shellCmd
	last   *shellCmd // the last of cmds that has words: one only redirecting reads nothing
	scope  *subshell
	remote bool
	writes []int // the commands of cmds still redirecting, in order
	undone int // commands visited to undo redirections: a test bounds it
}

// enter opens a subshell and returns what leaves it.
func (l *lexer) enter() func() {
	outer := l.scope
	l.scope = &subshell{outer}
	return func() { l.scope = outer }
}

// What the next word is to the command.
const (
	wordPlain   = iota // one of its words
	wordRead           // a redirection that reads
	wordWrite          // a redirection that writes
	wordWriteFd        // >&: a descriptor when it is a number, else a file
)

// lexing is the command being read.
type lexing struct {
	l        *lexer
	cur      *shellCmd
	word     strings.Builder
	inWord   bool
	target   int
	heredocs []heredoc
	test     bool // inside [[ … ]], where > compares
}

type heredoc struct {
	delim string
	owner *shellCmd
}

func (x *lexing) add(t string) {
	x.word.WriteString(t)
	x.inWord = true
}

func (x *lexing) endWord() {
	if !x.inWord {
		return
	}
	switch w := x.word.String(); x.target {
	case wordPlain:
		x.test = w == "[[" && startsCommand(x.cur.words) || x.test && w != "]]"
		x.cur.words = append(x.cur.words, w)
	case wordWrite:
		x.cur.outs = append(x.cur.outs, w)
	case wordWriteFd:
		if w != "-" && !fdRe.MatchString(w) {
			x.cur.outs = append(x.cur.outs, w)
		}
	}
	x.target = wordPlain
	x.word.Reset()
	x.inWord = false
}

func (x *lexing) endCommand() {
	x.endWord()
	x.target = wordPlain
	if len(x.cur.words) > 0 || len(x.cur.outs) > 0 {
		x.cur.scope, x.cur.remote = x.l.scope, x.l.remote
		if len(x.cur.outs) > 0 {
			x.l.writes = append(x.l.writes, len(x.l.cmds))
		}
		x.l.cmds = append(x.l.cmds, x.cur)
		if len(x.cur.words) > 0 {
			x.l.last = x.cur
		}
		x.cur = &shellCmd{}
	}
}

// separate ends the command at the operator at i; after a lone | the next one
// reads what this one writes.
func (x *lexing) separate(s string, i int) {
	prev := x.cur
	x.endCommand()
	if s[i] == '|' && x.cur != prev && (i == 0 || s[i-1] != '|') && (i+1 == len(s) || s[i+1] != '|') {
		x.cur.from = prev
	}
}

// startsCommand reports whether the word after words is where a command starts.
func startsCommand(words []string) bool {
	return len(words) == 0 || slices.Contains([]string{"if", "then", "elif", "else", "while", "until", "do", "!", "{"}, words[len(words)-1])
}

// subshell lexes the parentheses that open at i and returns the index after
// them. What (( … )) holds is arithmetic: its > writes nothing.
func (x *lexing) subshell(s string, i int) int {
	x.endCommand()
	n := len(x.l.cmds)
	end := x.l.run(s, i+1, ')')
	if strings.HasPrefix(s[i:], "((") && strings.HasSuffix(s[:end], "))") {
		x.l.undo(n)
	}
	return end
}

// undo drops the redirections of the commands from n on. Each is visited once,
// however many (( … )) it is in.
func (l *lexer) undo(n int) {
	for i := len(l.writes) - 1; i >= 0 && l.writes[i] >= n; i-- {
		l.cmds[l.writes[i]].outs = nil
		l.writes = l.writes[:i]
		l.undone++
	}
}

// redirect reads the operator at i and returns the index after it.
func (x *lexing) redirect(s string, i int) int {
	fd := ""
	if s[i] != '&' && x.inWord && fdRe.MatchString(x.word.String()) {
		fd = x.word.String()
		x.word.Reset()
		x.inWord = false
	}
	x.endWord()
	start := i
	for i < len(s) && (s[i] == '<' || s[i] == '>' || s[i] == '&' || s[i] == '|') {
		i++
	}
	switch op := s[start:i]; {
	case op[0] == '<' || fd == "2" || x.test:
		x.target = wordRead
	case strings.HasSuffix(op, ">&"):
		x.target = wordWriteFd
	default:
		x.target = wordWrite
	}
	return i
}

// heredocBodies skips the bodies that start at i, keeps each on its command and
// lexes the one a shell reads.
func (x *lexing) heredocBodies(s string, i int) int {
	for _, h := range x.heredocs {
		body := i
		i = skipHeredoc(s, i, h.delim)
		h.owner.body = s[body:i]
		if c := x.l.last; c != nil && readsScript(c.words) {
			x.l.runScript(s[body:i], overSSH(c.words))
		}
	}
	x.heredocs = nil
	return i
}

// runScript lexes the text a shell reads, as a subshell, remote when another
// host runs it.
func (l *lexer) runScript(s string, remote bool) {
	defer l.enter()()
	outer := l.remote
	l.remote = l.remote || remote
	l.run(s, 0, 0)
	l.remote = outer
}

// run lexes s from i until the unmatched closer (0 for none) and returns the
// index after it. A closer makes it a subshell.
func (l *lexer) run(s string, i int, closer byte) int {
	if closer != 0 {
		defer l.enter()()
	}
	x := &lexing{l: l, cur: &shellCmd{}}
	for i < len(s) {
		c := s[i]
		switch {
		case c == closer:
			x.endCommand()
			return i + 1
		case c == '\\' && i+1 < len(s):
			if s[i+1] != '\n' { // else the line goes on
				x.add(s[i+1 : i+2])
			}
			i += 2
			continue
		case c == '\'':
			end := strings.IndexByte(s[i+1:], '\'')
			if end < 0 {
				end = len(s) - i - 1
			}
			x.add(s[i+1 : i+1+end])
			i += end + 2
			continue
		case c == '"':
			i = l.quoted(s, i+1, x.add)
			continue
		case c == '$' && strings.HasPrefix(s[i:], "$'"):
			i = ansiQuoted(s, i+2, x.add)
			continue
		case c == '$' && strings.HasPrefix(s[i:], "$((") && strings.Contains(s[i:], "))"): // arithmetic
			i += strings.Index(s[i:], "))") + 2
			x.add("$")
			continue
		case c == '$' && i+1 < len(s) && s[i+1] == '(':
			i = l.run(s, i+2, ')')
			x.add("$")
			continue
		case c == '`':
			i = l.run(s, i+1, '`')
			x.add("$")
			continue
		case c == '(':
			i = x.subshell(s, i)
			continue
		case c == '<' && strings.HasPrefix(s[i:], "<<<"):
			x.endWord()
			x.target = wordRead
			i += 3
			continue
		case c == '<' && strings.HasPrefix(s[i:], "<<"):
			x.endWord()
			delim, next := heredocDelimiter(s, i+2)
			x.heredocs = append(x.heredocs, heredoc{delim, x.cur})
			i = next
			continue
		case (c == '<' || c == '>') && i+1 < len(s) && s[i+1] == '(':
			i = l.run(s, i+2, ')')
			x.add("$")
			continue
		case c == '<', c == '>', c == '&' && i+1 < len(s) && s[i+1] == '>':
			i = x.redirect(s, i)
			continue
		case c == '#' && !x.inWord:
			if end := strings.IndexByte(s[i:], '\n'); end >= 0 {
				i += end
			} else {
				i = len(s)
			}
			continue
		case c == '\n':
			x.endCommand()
			i = x.heredocBodies(s, i+1)
			continue
		case c == ';' || c == '&' || c == '|' || c == ')':
			x.separate(s, i)
		case c == ' ' || c == '\t' || c == '\r':
			x.endWord()
		default:
			x.add(s[i : i+1])
		}
		i++
	}
	x.endCommand()
	return len(s)
}

// ansiQuoted reads a $'…' text from i and returns the index after it.
func ansiQuoted(s string, i int, add func(string)) int {
	for add(""); i < len(s) && s[i] != '\''; i++ {
		if s[i] == '\\' && i+1 < len(s) {
			i++
		}
		add(s[i : i+1])
	}
	return i + 1
}

// quoted reads a double-quoted text from i, running its substitutions, and
// returns the index after the closing quote.
func (l *lexer) quoted(s string, i int, add func(string)) int {
	add("")
	for i < len(s) {
		switch c := s[i]; {
		case c == '"':
			return i + 1
		case c == '\\' && i+1 < len(s):
			add(s[i+1 : i+2])
			i += 2
		case c == '$' && i+1 < len(s) && s[i+1] == '(':
			i = l.run(s, i+2, ')')
		case c == '`':
			i = l.run(s, i+1, '`')
		default:
			add(s[i : i+1])
			i++
		}
	}
	return i
}

// heredocDelimiter reads the word after "<<" at i and returns it unquoted,
// with the index after it.
func heredocDelimiter(s string, i int) (string, int) {
	if i < len(s) && s[i] == '-' {
		i++
	}
	for i < len(s) && (s[i] == ' ' || s[i] == '\t') {
		i++
	}
	start := i
	for i < len(s) && !strings.ContainsRune(" \t\n;&|()<>", rune(s[i])) {
		i++
	}
	return strings.NewReplacer(`'`, "", `"`, "", `\`, "").Replace(s[start:i]), i
}

// skipHeredoc is the index after the line that closes the heredoc delim.
// Leading tabs are taken for every form, not only <<-.
func skipHeredoc(s string, i int, delim string) int {
	for i < len(s) {
		line, _, found := strings.Cut(s[i:], "\n")
		i += len(line)
		if found {
			i++
		}
		if strings.TrimLeft(line, "\t") == delim {
			break
		}
	}
	return i
}

// triggerAt reports whether want are the words of a command of line, from
// where it starts. depth bounds the scripts inside scripts.
func triggerAt(want []string, line string, depth int) bool {
	for _, words := range shellCommands(line) {
		for _, start := range commandStarts(words) {
			if wordsAt(want, words[start:]) || depth < 3 && scriptHas(want, words[start:], depth) {
				return true
			}
		}
	}
	return false
}

// wordsAt reports whether words begins with want; a program invoked by path
// also answers to its base name.
func wordsAt(want, words []string) bool {
	return len(words) >= len(want) && (words[0] == want[0] || path.Base(words[0]) == want[0]) && slices.Equal(want[1:], words[1:len(want)])
}

// overSSH reports whether words hand their input to another host.
func overSSH(words []string) bool {
	return slices.ContainsFunc(commandStarts(words), func(i int) bool { return path.Base(words[i]) == "ssh" })
}

// readsScript reports whether words is a shell that takes its commands from the
// input, or ssh, whose host does.
func readsScript(words []string) bool {
	return slices.ContainsFunc(commandStarts(words), func(i int) bool {
		prog := path.Base(words[i])
		return prog == "ssh" || slices.Contains(shells, prog) && !slices.ContainsFunc(words[i+1:], func(w string) bool { return !strings.HasPrefix(w, "-") })
	})
}

// shellScript is the text sh -c runs; ok is false when words, a shell, runs a
// file or its input instead.
func shellScript(words []string) (script string, ok bool) {
	for i := 1; i < len(words) && strings.HasPrefix(words[i], "-"); i++ {
		switch {
		case words[i] == "-o" || words[i] == "-O":
			i++
		case !strings.HasPrefix(words[i], "--") && strings.HasSuffix(words[i], "c"):
			if i++; i < len(words) && words[i] == "--" {
				i++
			}
			if i < len(words) {
				return words[i], true
			}
		}
	}
	return "", false
}

// scriptHas looks into the text that words run: sh -c, eval and ssh.
func scriptHas(want, words []string, depth int) bool {
	script := ""
	switch prog := path.Base(words[0]); {
	case slices.Contains(shells, prog):
		script, _ = shellScript(words)
	case prog == "eval":
		script = strings.Join(words[1:], " ")
	case prog == "ssh":
		i := 1
		for ; i < len(words) && strings.HasPrefix(words[i], "-"); i++ {
			if slices.Contains(strings.Fields(sshValued), words[i]) {
				i++
			}
		}
		if i+1 < len(words) { // after the host
			script = strings.Join(words[i+1:], " ")
		}
	}
	return script != "" && triggerAt(want, script, depth+1)
}

// commandStarts are the positions of words where a program may be run: the
// first, and whatever a wrapper, a shell running a file or find -exec hands
// over.
func commandStarts(words []string) []int {
	var out []int
	visited := map[int]bool{}
	type spot struct{ at, operands int }
	passed := map[spot]bool{} // each place is walked once: this runs in a hook
	todo := []spot{{0, -1}}   // operands -1: a program may start here
	for len(todo) > 0 {
		i, operands := todo[0].at, todo[0].operands
		p := todo[0]
		todo = todo[1:]
		if passed[p] || i >= len(words) {
			continue
		}
		passed[p] = true
		if operands >= 0 { // the arguments of a wrapper
			switch {
			case strings.HasPrefix(words[i], "-"): // with or without a value
				todo = append(todo, spot{i + 1, operands}, spot{i + 2, operands})
			case operands > 0:
				todo = append(todo, spot{i + 1, operands - 1})
			default:
				todo = append(todo, spot{i, -1})
			}
			continue
		}
		for i < len(words) && assignmentRe.MatchString(words[i]) {
			i++
		}
		if i >= len(words) || visited[i] {
			continue
		}
		visited[i] = true
		out = append(out, i)
		prog := path.Base(words[i])
		for n := 1; n <= 3 && i+n <= len(words); n++ {
			name := strings.Join(append([]string{prog}, words[i+1:i+n]...), " ")
			if operands, ok := wrappers[name]; ok {
				todo = append(todo, spot{i + n, operands})
			}
		}
		switch {
		case slices.Contains(shells, prog):
			if _, ok := shellScript(words[i:]); !ok {
				todo = append(todo, spot{i + 1, 0}) // it runs a file
			}
		case prog == "find":
			for j := i + 1; j < len(words); j++ {
				if words[j] == "-exec" || words[j] == "-execdir" {
					todo = append(todo, spot{j + 1, -1})
				}
			}
		}
	}
	return out
}
