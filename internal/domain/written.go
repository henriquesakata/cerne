package domain

import (
	"context"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
)

// What a shell command writes (F-0823), read from its text alone: nothing is
// run nor expanded. The same reader as the bash: triggers splits the commands.
// ponytail: a script in another file, a path built in a variable, a program that
// generates files and PowerShell are not read; add the program here when it matters.

var (
	// scriptWriteRe is a python or node call that writes a file.
	scriptWriteRe = regexp.MustCompile(`write_text\(|\.write\(|writeFileSync|` +
		`\bopen\([^\n;]*?,\s*(?:mode\s*=\s*)?["'][rbtx+]*[wa][bt+]*["']|\.open\(\s*(?:mode\s*=\s*)?["'][wa][bt+]*["']`)
	// scriptTextRe is a quoted text of a script, on one line.
	scriptTextRe = regexp.MustCompile("'([^'\\n]*)'|\"([^\"\\n]*)\"|`([^`\\n]*)`")
	pythonRe     = regexp.MustCompile(`^python[0-9.]*$`)
	sedSuffixRe  = regexp.MustCompile(`^(\.[A-Za-z0-9]+)?$`)
)

const (
	// scriptDepth bounds the sh -c inside sh -c.
	scriptDepth = 3
	// maxWritten bounds the paths one command may name: past it the reader gives
	// up and says nothing, since a hook reads on a short deadline.
	maxWritten = 512
	// maxDir bounds the folder a chain of cd builds: past it the place is lost.
	maxDir = 4096
)

// WrittenPaths are the files command writes, as absolute paths, in order and
// without repeats. cwd is the folder it runs in, home what ~ stands for and
// stat says what is there. A path that cannot be read is left out, and so is a
// folder; a command naming more than maxWritten paths, or one not read before
// ctx is done, gives none.
func WrittenPaths(ctx context.Context, command, cwd, home string, stat func(string) (isDir, exists bool)) []string {
	w := writer{ctx: ctx, home: home, stat: stat, seen: map[string]bool{}, absent: map[string]bool{}}
	w.command(command, cwd, true, 0)
	if w.stopped() {
		return nil
	}
	return w.out
}

// MoveDir is dir after a cd to target, a word with its quotes removed. ok is
// false when the target cannot be read (a variable, a substitution, cd -).
func MoveDir(dir, target, home string) (string, bool) {
	if target == "~" || strings.HasPrefix(target, "~/") {
		if home == "" {
			return "", false
		}
		target = home + target[1:]
	}
	if target == "" || target == "-" || strings.ContainsAny(target, "$`~") {
		return "", false
	}
	if !filepath.IsAbs(target) {
		target = filepath.Join(dir, target)
	}
	return filepath.Clean(target), true
}

type writer struct {
	ctx  context.Context
	home string
	stat func(string) (isDir, exists bool)
	seen map[string]bool // the paths considered
	// absent are the bare words of scripts that are no file: no path, so they
	// do not count toward maxWritten, and each is asked about once.
	absent map[string]bool
	out  []string
}

// stopped reports whether the reading is over: too many paths, or no time left.
func (w *writer) stopped() bool { return len(w.seen) > maxWritten || w.ctx.Err() != nil }

// consider reports whether f is a path to look at: a new one, within the bound.
func (w *writer) consider(f string) bool {
	if f == "" || w.seen[f] || w.stopped() {
		return false
	}
	w.seen[f] = true
	return len(w.seen) <= maxWritten
}

// place is where the relative paths of a command count; ok is false when a cd
// before it cannot be read.
type place struct {
	dir string
	ok  bool
}

// move is p after a cd to target; only an absolute one restores a lost place.
func (w *writer) move(p place, target string) place {
	dir, ok := MoveDir(p.dir, target, w.home)
	if len(dir) > maxDir {
		return place{}
	}
	return place{dir, ok && (p.ok || filepath.IsAbs(dir) && (target[0] == '~' || filepath.IsAbs(target)))}
}

// abs is the file name stands for at p, "" when it cannot be told.
func (w *writer) abs(p place, name string) string {
	if name == "-" || strings.ContainsAny(name, "$`*?{}\n") {
		return ""
	}
	if strings.HasPrefix(name, "~") {
		if w.home == "" || !strings.HasPrefix(name, "~/") {
			return ""
		}
		name = w.home + name[1:]
	}
	if name == "" || !filepath.IsAbs(name) && !p.ok {
		return ""
	}
	if !filepath.IsAbs(name) {
		name = filepath.Join(p.dir, name)
	}
	if name = filepath.Clean(name); strings.HasPrefix(name, "/dev/") {
		return ""
	}
	return name
}

func (w *writer) add(p place, name string) {
	f := w.abs(p, name)
	if !w.consider(f) {
		return
	}
	if isDir, _ := w.stat(f); !isDir {
		w.out = append(w.out, f)
	}
}

// command reads line, run from cwd.
func (w *writer) command(line, cwd string, ok bool, depth int) {
	places := map[*subshell]place{nil: {cwd, ok}}
	for _, c := range lexCommands(line) {
		if w.stopped() {
			return
		}
		if c.remote {
			continue
		}
		at := placeOf(places, c.scope)
		for _, o := range c.outs {
			w.add(at, o)
		}
		if words := c.words[programAt(c.words):]; len(words) > 0 {
			if target, is := cdTarget(words); is {
				places[c.scope] = w.move(at, target)
			} else {
				w.program(at, words, inputOf(c), depth)
			}
		}
	}
}

// placeOf is the place of subshell s: its own after a cd in it, else the one of
// the subshell around it, which it keeps from then on.
func placeOf(places map[*subshell]place, s *subshell) place {
	var unset []*subshell
	at, ok := places[s]
	for !ok {
		unset = append(unset, s)
		s = s.parent
		at, ok = places[s]
	}
	for _, u := range unset {
		places[u] = at
	}
	return at
}

// wrapperValued are the short options of a wrapper that take the next word as
// their value.
var wrapperValued = map[string]string{"sudo": "ugCDhprtU", "doas": "uC", "env": "uCS", "nice": "n", "xargs": "InPLdEsa",
	"timeout": "sk", "flock": "wE", "stdbuf": "ioe", "time": "of", "watch": "n"}

// wrapperLong are the same options spelled long; with = the value is attached.
var wrapperLong = map[string]string{
	"sudo":    "--user --group --chdir --host --prompt --role --type --close-from",
	"env":     "--unset --chdir",
	"nice":    "--adjustment",
	"timeout": "--signal --kill-after",
	"xargs":   "--replace-str --max-args --max-procs --max-lines --delimiter --arg-file",
	"uv run":  "--with --with-requirements --python --project --directory --env-file --extra --group",
}

// programAt is where the program words runs is, past every wrapper, its options
// and operands: len(words) when there is none. Unlike commandStarts it picks
// one: a word that only may be a program writes nothing here.
func programAt(words []string) int {
	i := 0
	for {
		for i < len(words) && assignmentRe.MatchString(words[i]) {
			i++
		}
		if i >= len(words) {
			return len(words)
		}
		name, operands, n := wrapperAt(words[i:])
		if n == 0 {
			return i
		}
		valued, long := wrapperValued[name], strings.Fields(wrapperLong[name])
		for i += n; i < len(words) && strings.HasPrefix(words[i], "-"); i++ {
			if a := words[i]; len(a) == 2 && strings.IndexByte(valued, a[1]) >= 0 || slices.Contains(long, a) {
				i++
			}
		}
		i += operands
	}
}

// wrapperAt is the wrapper words starts with, the longest name first: its
// operands and how many words name it, none for a program.
func wrapperAt(words []string) (name string, operands, n int) {
	prog := path.Base(words[0])
	for n = min(3, len(words)); n > 0; n-- {
		name = strings.Join(append([]string{prog}, words[1:n]...), " ")
		if operands, ok := wrappers[name]; ok {
			return name, operands, n
		}
	}
	return "", 0, 0
}

// inputOf is the heredoc c reads: its own, or the one cat pipes into it.
func inputOf(c shellCmd) string {
	if c.body == "" && c.from != nil && slices.Equal(c.from.words, []string{"cat"}) {
		return c.from.body
	}
	return c.body
}

// cdTarget is where words go when they are a cd: home for a bare one, and an
// unreadable target for popd.
func cdTarget(words []string) (target string, is bool) {
	switch words[0] {
	case "popd":
		return "-", true
	case "cd", "pushd":
		if args := operands(words[1:]); len(args) > 0 {
			return args[0], true
		}
		if words[0] == "cd" && !slices.Contains(words, "-") {
			return "~", true
		}
		return "-", true
	}
	return "", false
}

// operands are the words of args that are no option.
func operands(args []string) []string {
	var out []string
	for i, a := range args {
		switch {
		case a == "--":
			return append(out, args[i+1:]...)
		case len(a) > 1 && a[0] == '-':
		default:
			out = append(out, a)
		}
	}
	return out
}

// program adds what the program words starts with writes.
func (w *writer) program(at place, words []string, body string, depth int) {
	prog, args := path.Base(words[0]), words[1:]
	switch {
	case prog == "tee":
		for _, f := range operands(args) {
			w.add(at, f)
		}
	case prog == "sed" || prog == "perl":
		for _, f := range editedInPlace(prog, args) {
			w.add(at, f)
		}
	case prog == "gofmt":
		w.gofmt(at, args)
	case prog == "cp" || prog == "mv":
		w.copied(at, args)
	case prog == "git":
		w.gitMove(at, args)
	case prog == "find" && depth < scriptDepth:
		w.findExec(at, args, depth)
	case prog == "node" || pythonRe.MatchString(prog):
		w.script(at, scriptOf(prog, args, body))
	case slices.Contains(shells, prog) && depth < scriptDepth:
		if script, is := shellScript(words); is {
			w.command(script, at.dir, at.ok, depth+1)
		}
	}
}

// editedInPlace are the files sed -i or perl -i rewrite: none without -i, and
// never the program.
func editedInPlace(prog string, args []string) []string {
	var files []string
	inPlace, program := false, false
	// An option of these takes the rest of its word, or the next one.
	valued := map[string]string{"sed": "ef", "perl": "eEMIm"}[prog]
	for i := 0; i < len(args); i++ {
		a := args[i]
		switch {
		case a == "--in-place" || strings.HasPrefix(a, "--in-place="):
			inPlace = true
		case a == "--expression" || a == "--file":
			program = true
			i++
		case strings.HasPrefix(a, "--expression=") || strings.HasPrefix(a, "--file="):
			program = true
		case strings.HasPrefix(a, "--"):
		case len(a) > 1 && a[0] == '-':
			for j := 1; j < len(a); j++ {
				if a[j] == 'i' { // the rest of the word is the suffix
					inPlace = true
					if prog == "sed" && j == len(a)-1 && i+1 < len(args) && sedSuffixRe.MatchString(args[i+1]) {
						i++ // BSD sed takes the suffix apart
					}
					break
				}
				if strings.IndexByte(valued, a[j]) >= 0 {
					program = program || strings.IndexByte("efE", a[j]) >= 0
					if j == len(a)-1 {
						i++
					}
					break
				}
			}
		default:
			files = append(files, a)
		}
	}
	if !inPlace {
		return nil
	}
	if !program && len(files) > 0 {
		return files[1:] // the first one is the program
	}
	return files
}

func (w *writer) gofmt(at place, args []string) {
	var files []string
	write := false
	for i := 0; i < len(args); i++ {
		switch a := args[i]; {
		case a == "-w":
			write = true
		case a == "-r":
			i++
		case !strings.HasPrefix(a, "-"):
			files = append(files, a)
		}
	}
	if !write {
		return
	}
	for _, f := range files {
		w.add(at, f)
	}
}

// findExec adds what the commands find hands each file to write.
func (w *writer) findExec(at place, args []string, depth int) {
	for i := 0; i < len(args); i++ {
		if args[i] != "-exec" && args[i] != "-execdir" {
			continue
		}
		end := i + 1
		for end < len(args) && args[end] != ";" && args[end] != "+" {
			end++
		}
		if words := args[i+1 : end]; len(words) > 0 {
			if words = words[programAt(words):]; len(words) > 0 {
				w.program(at, words, "", depth+1)
			}
		}
		i = end
	}
}

// targetOf splits the arguments of cp or mv into the folder -t names, "" without
// it, and the files.
func targetOf(args []string) (into string, files []string) {
	for i := 0; i < len(args); i++ {
		a := args[i]
		dir, long := strings.CutPrefix(a, "--target-directory")
		switch {
		case a == "--":
			return into, append(files, args[i+1:]...)
		case long && strings.HasPrefix(dir, "="):
			into = dir[1:]
		case long && dir == "" && i+1 < len(args):
			i++
			into = args[i]
		case strings.HasPrefix(a, "--"):
		case len(a) > 1 && a[0] == '-':
			if j := strings.IndexByte(a, 't'); j > 0 {
				if into = a[j+1:]; into == "" && i+1 < len(args) {
					i++
					into = args[i]
				}
			}
		default:
			files = append(files, a)
		}
	}
	return into, files
}

// copied adds where cp or mv put their sources: the destination, or the file
// inside it when it is a folder.
func (w *writer) copied(at place, args []string) {
	into, files := targetOf(args)
	if into == "" {
		if len(files) < 2 {
			return
		}
		dest := files[len(files)-1]
		files = files[:len(files)-1]
		isDir, _ := w.stat(w.abs(at, dest))
		if !isDir && !strings.HasSuffix(dest, "/") {
			w.add(at, dest)
			return
		}
		into = dest
	}
	for _, f := range files {
		w.add(at, path.Join(into, path.Base(f)))
	}
}

// gitMove is git mv, past the global options of git.
func (w *writer) gitMove(at place, args []string) {
	for i := 0; i < len(args); i++ {
		switch a := args[i]; {
		case a == "-C" && i+1 < len(args):
			i++
			at = w.move(at, args[i])
		case a == "-c":
			i++
		case !strings.HasPrefix(a, "-"):
			if a == "mv" {
				w.copied(at, args[i+1:])
			}
			return
		}
	}
}

// scriptOf is the script that goes in the command itself: the value of -c or
// -e, or the heredoc of a program that reads its input. "" when it runs a file.
func scriptOf(prog string, args []string, body string) string {
	node := prog == "node"
	for i := 0; i < len(args); i++ {
		a := args[i]
		inline := !node && len(a) > 1 && a[0] == '-' && a[1] != '-' && strings.HasSuffix(a, "c") ||
			node && (a == "-e" || a == "--eval" || a == "-p" || a == "--print" || a == "-pe")
		switch {
		case inline && i+1 < len(args):
			return args[i+1]
		case a == "-":
			return body
		case a == "-m" && !node:
			return ""
		case a == "-W" || a == "-X":
			i++
		case !strings.HasPrefix(a, "-"):
			return ""
		}
	}
	return body
}

// script adds every quoted path of a script that writes a file.
func (w *writer) script(at place, text string) {
	if !scriptWriteRe.MatchString(text) {
		return
	}
	for _, m := range scriptTextRe.FindAllStringSubmatch(text, -1) {
		if w.stopped() {
			return
		}
		name := m[1] + m[2] + m[3]
		if strings.ContainsAny(name, " \t\\:;,=()<>|\"'") {
			continue
		}
		// A bare word is a path only when it is there: 'w' and 'utf-8' are not.
		if !strings.ContainsAny(name, "/.") {
			f := w.abs(at, name)
			if w.seen[f] || w.absent[f] {
				continue
			}
			if _, exists := w.stat(f); !exists {
				w.absent[f] = true
				continue
			}
		}
		w.add(at, name)
	}
}
