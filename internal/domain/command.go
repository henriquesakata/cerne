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
// ponytail: a program that runs another and is not listed here (uv run,
// kubectl exec, watch) keeps its command out of reach; add it to the list.

var (
	assignmentRe = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*\+?=`)
	durationRe   = regexp.MustCompile(`^[0-9]+(\.[0-9]+)?[smhd]?$`)
	shells       = []string{"sh", "bash", "zsh", "dash"}
	// wrappers run the command that follows them and their options; the
	// keywords of the shell do the same.
	wrappers = []string{"sudo", "doas", "env", "rtk", "nohup", "time", "caffeinate", "command", "exec", "nice",
		"timeout", "stdbuf", "setsid", "xargs", "npx", "if", "then", "elif", "else", "do", "while", "until", "!", "{"}
)

// shellCommands splits line into its commands, each a list of words with the
// quotes removed. A quoted text is part of one word, a heredoc body is left
// out, and a substitution $(…) or `…` adds its own commands.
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
	inWord := false
	endWord := func() {
		if inWord {
			words = append(words, word.String())
			word.Reset()
			inWord = false
		}
	}
	endCommand := func() {
		endWord()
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
			add("<<<")
			i += 3
			continue
		case c == '<' && strings.HasPrefix(s[i:], "<<"):
			endWord()
			delim, next := heredocDelimiter(s, i+2)
			heredocs = append(heredocs, delim)
			i = next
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
				i = skipHeredoc(s, i, delim)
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

// scriptHas looks into the text that words run: sh -c, eval and ssh.
func scriptHas(want, words []string, depth int) bool {
	var scripts []string
	switch prog := path.Base(words[0]); {
	case slices.Contains(shells, prog):
		for i := 1; i+1 < len(words) && strings.HasPrefix(words[i], "-"); i++ {
			if strings.HasSuffix(words[i], "c") {
				scripts = []string{words[i+1]}
			}
		}
	case prog == "eval":
		scripts = []string{strings.Join(words[1:], " ")}
	case prog == "ssh":
		for _, w := range words[1:] {
			if strings.Contains(w, " ") {
				scripts = append(scripts, w)
			}
		}
	}
	return slices.ContainsFunc(scripts, func(s string) bool { return triggerAt(want, s, depth+1) })
}

// commandStarts are the positions of words where a program may be run: the
// first, and whatever a wrapper, a shell running a file, go run, docker or
// find -exec hands over.
func commandStarts(words []string) []int {
	var out []int
	seen := map[int]bool{}
	var visit func(i int)
	visit = func(i int) {
		for i < len(words) && assignmentRe.MatchString(words[i]) {
			i++
		}
		if i >= len(words) || seen[i] {
			return
		}
		seen[i] = true
		out = append(out, i)
		// after are the arguments of a wrapper: its options, each with or
		// without a value, then the command.
		var after func(j int)
		after = func(j int) {
			for ; j < len(words); j++ {
				switch {
				case strings.HasPrefix(words[j], "-"):
					if j+1 < len(words) && !strings.HasPrefix(words[j+1], "-") {
						after(j + 2) // the option took a value
					}
				case !durationRe.MatchString(words[j]):
					visit(j)
					return
				}
			}
		}
		prog := path.Base(words[i])
		next := ""
		if i+1 < len(words) {
			next = words[i+1]
		}
		switch {
		case prog == "rtk" && next == "proxy":
			after(i + 2)
		case slices.Contains(wrappers, prog):
			after(i + 1)
		case slices.Contains(shells, prog):
			if !slices.ContainsFunc(words[i+1:], func(w string) bool { return strings.HasPrefix(w, "-") && strings.HasSuffix(w, "c") }) {
				after(i + 1) // it runs a file
			}
		case prog == "go" && next == "run":
			after(i + 2)
		case prog == "docker" && (next == "run" || next == "exec"):
			for j := i + 2; j < len(words); j++ { // options, image, then the command
				visit(j)
			}
		case prog == "find":
			for j := i + 1; j < len(words); j++ {
				if words[j] == "-exec" || words[j] == "-execdir" {
					visit(j + 1)
				}
			}
		}
	}
	visit(0)
	return out
}
