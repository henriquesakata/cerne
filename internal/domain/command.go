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
	var l lexer
	l.run(line, 0, 0)
	return l.cmds
}

type lexer struct{ cmds [][]string }

// run lexes s from i until the unmatched closer (0 for none) and returns the
// index after it.
func (l *lexer) run(s string, i int, closer byte) int {
	var words []string
	var word strings.Builder
	var heredocs []string
	inWord, target := false, false // target: the next word is a redirection's
	endWord := func() {
		if inWord {
			if !target {
				words = append(words, word.String())
			}
			target = false
			word.Reset()
			inWord = false
		}
	}
	endCommand := func() {
		endWord()
		target = false
		if len(words) > 0 {
			l.cmds = append(l.cmds, words)
			words = nil
		}
	}
	add := func(t string) {
		word.WriteString(t)
		inWord = true
	}
	for i < len(s) {
		c := s[i]
		switch {
		case c == closer:
			endCommand()
			return i + 1
		case c == '\\' && i+1 < len(s):
			if s[i+1] != '\n' { // else the line goes on
				add(s[i+1 : i+2])
			}
			i += 2
			continue
		case c == '\'':
			end := strings.IndexByte(s[i+1:], '\'')
			if end < 0 {
				end = len(s) - i - 1
			}
			add(s[i+1 : i+1+end])
			i += end + 2
			continue
		case c == '"':
			i = l.quoted(s, i+1, add)
			continue
		case c == '$' && strings.HasPrefix(s[i:], "$'"):
			i += 2
			for add(""); i < len(s) && s[i] != '\''; i++ {
				if s[i] == '\\' && i+1 < len(s) {
					i++
				}
				add(s[i : i+1])
			}
			i++
			continue
		case c == '$' && strings.HasPrefix(s[i:], "$((") && strings.Contains(s[i:], "))"): // arithmetic
			i += strings.Index(s[i:], "))") + 2
			add("$")
			continue
		case c == '$' && i+1 < len(s) && s[i+1] == '(':
			i = l.run(s, i+2, ')')
			add("$")
			continue
		case c == '`':
			i = l.run(s, i+1, '`')
			add("$")
			continue
		case c == '(':
			endCommand()
			i = l.run(s, i+1, ')')
			continue
		case c == '<' && strings.HasPrefix(s[i:], "<<<"):
			endWord()
			target = true
			i += 3
			continue
		case c == '<' && strings.HasPrefix(s[i:], "<<"):
			endWord()
			delim, next := heredocDelimiter(s, i+2)
			heredocs = append(heredocs, delim)
			i = next
			continue
		case (c == '<' || c == '>') && i+1 < len(s) && s[i+1] == '(':
			i = l.run(s, i+2, ')')
			add("$")
			continue
		case c == '<', c == '>', c == '&' && i+1 < len(s) && s[i+1] == '>':
			if c != '&' && inWord && fdRe.MatchString(word.String()) {
				word.Reset()
				inWord = false
			}
			endWord()
			for i < len(s) && (s[i] == '<' || s[i] == '>' || s[i] == '&' || s[i] == '|') {
				i++
			}
			target = true
			continue
		case c == '#' && !inWord:
			if end := strings.IndexByte(s[i:], '\n'); end >= 0 {
				i += end
			} else {
				i = len(s)
			}
			continue
		case c == '\n':
			endCommand()
			i++
			for _, delim := range heredocs {
				body := i
				i = skipHeredoc(s, i, delim)
				if n := len(l.cmds); n > 0 && readsScript(l.cmds[n-1]) {
					l.run(s[body:i], 0, 0)
				}
			}
			heredocs = nil
			continue
		case c == ';' || c == '&' || c == '|' || c == ')':
			endCommand()
		case c == ' ' || c == '\t' || c == '\r':
			endWord()
		default:
			add(s[i : i+1])
		}
		i++
	}
	endCommand()
	return len(s)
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
