package cost

import (
	"bytes"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"
)

// authorTail bounds how much of each transcript file AuthorModel reads: the
// running tool_use is the newest call of its file, so only the tail can hold
// it. ponytail: a sibling output past 1 MiB written after it hides it — the
// read then falls back like any unmatched call.
const authorTail = 1 << 20

// AuthorModel returns the model of the assistant running cerne with args (this
// process's os.Args[1:]) right now in Claude Code session sess (F-0375): the
// one whose Bash tool_use calls cerne with the same verb words (verbWords) and
// has no tool_result yet, in the main file or in a
// subagent's — the CLI does not know which subagent called it, so the pending
// call is what tells them apart. Pending calls with different models are
// ambiguous and give "" (never a guess). With no pending call — Claude Code
// may append the line after cerne has read (B-0160) — the files in use answer
// with their last assistant message, under the same rule: the main one, and
// each subagent's whose last turn has not ended (a final answer or an
// interrupt ends it, so a finished subagent does not count). The effort is
// read from the same line as the model (F-0670): the same model with different
// efforts gives the model and ""; a line without effort gives "". found is
// false when the session has no readable transcript with an assistant message.
func AuthorModel(roots []string, sess string, args []string) (model, effort string, found bool) {
	files, err := sessionFiles(roots, []string{sess})
	if err != nil {
		return "", "", false
	}
	var pending, inUse []authorCall
	var main authorCall
	var mainTS time.Time
	for _, f := range files[sess] {
		t, ok := scanAuthor(f.abs, sess, args)
		if !ok {
			continue
		}
		found = true
		pending = append(pending, t.pending...)
		switch {
		case strings.Contains(f.rel, "/subagents/"):
			if !t.ended {
				inUse = append(inUse, t.last)
			}
		case main.model == "" || t.lastTS.After(mainTS): // a moved session leaves an older copy
			main, mainTS = t.last, t.lastTS
		}
	}
	if len(pending) == 0 {
		if main.model == "" { // the main thread is always in use: unread, nothing agrees
			return "", "", found
		}
		pending = append(inUse, main)
	}
	slices.SortFunc(pending, func(a, b authorCall) int {
		return strings.Compare(a.model+"\x00"+a.effort, b.model+"\x00"+b.effort)
	})
	switch pending = slices.Compact(pending); {
	case pending[0].model != pending[len(pending)-1].model:
		return "", "", true
	case len(pending) > 1: // same model, different efforts: never a guess
		return pending[0].model, "", true
	}
	return pending[0].model, pending[0].effort, true
}

// authorCall is the model and effort of the assistant line that made a call.
type authorCall struct{ model, effort string }

// authorLine is the part of a transcript line AuthorModel reads.
type authorLine struct {
	Type      string `json:"type"`
	Timestamp string `json:"timestamp"`
	SessionID string `json:"sessionId"`
	Effort    string `json:"effort"` // B-0024; "" on older lines
	Message   struct {
		Model      string          `json:"model"`
		StopReason string          `json:"stop_reason"`
		Content    json.RawMessage `json:"content"`
	} `json:"message"`
}

// authorBlock is one content block: a text, a tool_use or a tool_result.
type authorBlock struct {
	Type      string `json:"type"`
	ID        string `json:"id"`
	Name      string `json:"name"`
	ToolUseID string `json:"tool_use_id"`
	Text      string `json:"text"`
	Input     struct {
		Command string `json:"command"`
	} `json:"input"`
}

var (
	assistantKey  = []byte(`"assistant"`)
	toolResultKey = []byte(`"tool_result"`)
)

// authorFile is what the tail of one transcript file tells AuthorModel.
type authorFile struct {
	pending []authorCall // calls running cerne with this verb, unanswered
	last    authorCall   // the last assistant message
	lastTS  time.Time
	ended   bool // the last turn is over: a final answer or an interrupt
}

// scanAuthor reads the tail of one transcript file. ok is false when the tail
// holds no assistant message of sess.
func scanAuthor(path, sess string, args []string) (file authorFile, ok bool) {
	tail, err := readTail(path, authorTail)
	if err != nil {
		return authorFile{}, false
	}
	calls := map[string]authorCall{} // tool_use id → model and effort, while unanswered
	for line := range bytes.SplitSeq(tail, []byte("\n")) {
		if !bytes.Contains(line, assistantKey) && !bytes.Contains(line, userKey) {
			continue
		}
		var l authorLine
		if json.Unmarshal(line, &l) != nil || (l.SessionID != "" && l.SessionID != sess) {
			continue
		}
		var blocks []authorBlock
		_ = json.Unmarshal(l.Message.Content, &blocks) // a string content has no blocks
		switch {
		case l.Type == "assistant" && l.Message.Model != "" && l.Message.Model != "<synthetic>":
			file.ended = l.Message.StopReason == "end_turn"
			ts, _ := time.Parse(time.RFC3339Nano, l.Timestamp)
			if !ok || !ts.Before(file.lastTS) {
				file.last, file.lastTS, ok = authorCall{l.Message.Model, l.Effort}, ts, true
			}
			for _, b := range blocks {
				if b.Type == "tool_use" && b.Name == "Bash" && Runs(b.Input.Command, args) {
					calls[b.ID] = authorCall{l.Message.Model, l.Effort}
				}
			}
		case l.Type == "user":
			file.ended = slices.ContainsFunc(blocks, func(b authorBlock) bool {
				return strings.HasPrefix(b.Text, "[Request interrupted by user")
			})
			for _, b := range blocks {
				if b.Type == "tool_result" {
					delete(calls, b.ToolUseID)
				}
			}
		}
	}
	for _, m := range calls {
		file.pending = append(file.pending, m)
	}
	return file, ok
}

// Wrappers is the regexp of the commands that run the command after them
// (B-0070, B-0160).
const Wrappers = `(?:rtk(?:\s+proxy)?|time|nice|command|env)`

var wrapperRe = regexp.MustCompile(`^` + Wrappers + `$`)

// Runs reports whether a shell command calls cerne with the verb words of
// args: a simple command that starts with cerne (any path ending in /cerne),
// after VAR=value prefixes and Wrappers, whose own verb words begin with those.
// Text in quotes or in another command's arguments is no call, and args
// with no verb words match nothing.
func Runs(command string, args []string) bool {
	want := verbWords(args)
	if len(want) == 0 {
		return false
	}
	for _, seg := range commandSegments(stripHeredocs(command)) {
		i := skipPrefixes(seg)
		if i < len(seg) && isCerne(filepath.Base(seg[i])) {
			if got := verbWords(seg[i+1:]); len(got) >= len(want) && slices.Equal(got[:len(want)], want) {
				return true
			}
		}
	}
	return false
}

// skipPrefixes is the index of the word a simple command really runs.
func skipPrefixes(seg []string) int {
	i := 0
	for i < len(seg) {
		switch {
		case i+1 < len(seg) && wrapperRe.MatchString(seg[i]+" "+seg[i+1]): // "rtk proxy"
			i += 2
		case wrapperRe.MatchString(seg[i]), envAssign.MatchString(seg[i]):
			i++
		default:
			return i
		}
	}
	return i
}

func isCerne(base string) bool { return base == "cerne" || base == "cerne.exe" }

// heredocStart finds the delimiter of a `<<EOF`, `<<-EOF` or `<<'EOF'` redirect.
var heredocStart = regexp.MustCompile(`(?:^|[^<])<<-?\s*['"]?([A-Za-z_][A-Za-z0-9_]*)['"]?`)

// stripHeredocs drops the body lines of heredocs: they are a command's stdin,
// not commands. ponytail: a `<<` inside quotes reads as a heredoc.
func stripHeredocs(command string) string {
	var out []string
	end := ""
	for _, line := range strings.Split(command, "\n") {
		if end != "" {
			if strings.TrimSpace(line) == end {
				end = ""
			}
			continue
		}
		if m := heredocStart.FindStringSubmatch(line); m != nil {
			end = m[1]
		}
		out = append(out, line)
	}
	return strings.Join(out, "\n")
}

// envAssign is a VAR=value prefix of a simple command.
var envAssign = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*=`)

// valueless are the flags that take no value before cerne's verb.
var valueless = map[string]bool{"--verbose": true, "-h": true, "--help": true, "--version": true}

// verbWords is the command a cerne argument list names: its first two words
// ("push", "feature spec"), skipping flags and, but for the valueless ones,
// the value after a flag written without '='.
func verbWords(args []string) []string {
	var words []string
	for i := 0; i < len(args) && len(words) < 2; i++ {
		switch a := args[i]; {
		case strings.HasPrefix(a, "-"):
			if !strings.Contains(a, "=") && !valueless[a] {
				i++
			}
		default:
			words = append(words, a)
		}
	}
	return words
}

// commandSegments splits a shell command into the words of its simple
// commands: quotes group and are removed, a backslash escapes, and an unquoted
// ; & | ( ) ` or newline ends a command. ponytail: no heredoc parsing — a
// line inside a heredoc body that starts with cerne reads as a call.
func commandSegments(command string) [][]string {
	var segs [][]string
	var words []string
	var cur strings.Builder
	inWord, esc := false, false
	var quote rune
	flush := func() {
		if inWord {
			words = append(words, cur.String())
			cur.Reset()
			inWord = false
		}
	}
	for _, r := range command {
		switch {
		case esc:
			cur.WriteRune(r)
			inWord, esc = true, false
		case quote != 0 && r == quote:
			quote = 0
		case quote == '"' && r == '\\':
			esc = true
		case quote != 0:
			cur.WriteRune(r)
		case r == '\\':
			esc, inWord = true, true
		case r == '\'' || r == '"':
			quote, inWord = r, true
		case r == ' ' || r == '\t':
			flush()
		case strings.ContainsRune(";&|()`\n", r):
			flush()
			if len(words) > 0 {
				segs = append(segs, words)
				words = nil
			}
		default:
			cur.WriteRune(r)
			inWord = true
		}
	}
	flush()
	if len(words) > 0 {
		segs = append(segs, words)
	}
	return segs
}

// readTail returns the last n bytes of path, starting at a line boundary.
func readTail(path string, n int64) ([]byte, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil {
		return nil, err
	}
	off := max(st.Size()-n, 0)
	buf, err := io.ReadAll(io.NewSectionReader(f, off, st.Size()-off))
	if err != nil {
		return nil, err
	}
	if off > 0 {
		if i := bytes.IndexByte(buf, '\n'); i >= 0 {
			buf = buf[i+1:]
		}
	}
	return buf, nil
}
