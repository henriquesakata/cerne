package cost

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"
)

// ClaudeRoots returns the Claude Code config dirs whose projects/ hold the
// session transcripts: every comma-separated entry of $CLAUDE_CONFIG_DIR
// (Claude Code's own override), then ~/.config/claude and ~/.claude — the two
// places ccusage scans too — always, deduped. Sessions are looked up by UUID,
// so an extra root is harmless, and a hook whose environment differs from the
// terminal's still finds the transcript.
func ClaudeRoots() []string {
	var roots []string
	seen := map[string]bool{}
	add := func(dir string) {
		if dir = strings.TrimSpace(dir); dir != "" && !seen[filepath.Clean(dir)] {
			seen[filepath.Clean(dir)] = true
			roots = append(roots, filepath.Clean(dir))
		}
	}
	for _, dir := range strings.Split(os.Getenv("CLAUDE_CONFIG_DIR"), ",") {
		add(dir)
	}
	if home, err := os.UserHomeDir(); err == nil {
		add(filepath.Join(home, ".config", "claude"))
		add(filepath.Join(home, ".claude"))
	}
	return roots
}

// CursorRoots returns the Cursor config dirs whose projects/ hold the agent
// transcripts (F-0513): $CURSOR_CONFIG_DIR when set (hermetic tests), else
// ~/.cursor.
func CursorRoots() []string {
	if dir := strings.TrimSpace(os.Getenv("CURSOR_CONFIG_DIR")); dir != "" {
		return []string{filepath.Clean(dir)}
	}
	if home, err := os.UserHomeDir(); err == nil {
		return []string{filepath.Join(home, ".cursor")}
	}
	return nil
}

// cursorSessionFiles indexes the Cursor transcripts of sessions under every
// root (F-0513): <slug>/agent-transcripts/<sess>/<sess>.jsonl plus
// <sess>/subagents/*.jsonl, under any slug. As in sessionFiles, a session id
// only names a path once a listing has shown it. Unlike it, an entry that
// cannot be listed is skipped: these files feed no cost, only where a session
// is, and one unreadable folder of Cursor's must not hide every session.
func cursorSessionFiles(roots, sessions []string) map[string][]tfile {
	files := map[string][]tfile{}
	for _, root := range roots {
		projects := filepath.Join(root, "projects")
		slugs, _ := os.ReadDir(projects)
		for _, slug := range slugs {
			if !slug.IsDir() {
				continue
			}
			dir := filepath.Join(projects, slug.Name(), "agent-transcripts")
			entries, _ := os.ReadDir(dir)
			names := make(map[string]bool, len(entries))
			for _, e := range entries {
				names[e.Name()] = e.IsDir()
			}
			for _, sess := range sessions {
				if !names[sess] {
					continue
				}
				rel := slug.Name() + "/agent-transcripts"
				files[sess] = append(files[sess], tfile{rel: rel + "/" + sess + "/" + sess + ".jsonl", abs: filepath.Join(dir, sess, sess+".jsonl")})
				subs, _ := subagentFiles(dir, rel, sess)
				files[sess] = append(files[sess], subs...)
			}
		}
	}
	return files
}

// tfile is one transcript file of a session: rel is its path under projects/
// (stable across roots), abs where it is read.
type tfile struct{ rel, abs string }

// sessionFiles indexes the transcripts of sessions under every root: the main
// <slug>/<sess>.jsonl plus <slug>/<sess>/subagents/*.jsonl, under ANY slug —
// the slug is the launch cwd, which need not be this project's (a session
// launched in the main checkout working in a worktree, and vice versa).
// Lookups go through directory listings, so a session id is never used to
// build a path it could escape with.
func sessionFiles(roots, sessions []string) (map[string][]tfile, error) {
	files := map[string][]tfile{}
	seen := map[string]bool{} // rel: the first root wins
	add := func(sess, rel, abs string) {
		if !seen[rel] {
			seen[rel] = true
			files[sess] = append(files[sess], tfile{rel: rel, abs: abs})
		}
	}
	for _, root := range roots {
		projects := filepath.Join(root, "projects")
		slugs, err := readDir(projects)
		if err != nil {
			return nil, err
		}
		for _, slug := range slugs {
			if !slug.IsDir() {
				continue
			}
			dir := filepath.Join(projects, slug.Name())
			entries, err := readDir(dir)
			if err != nil {
				return nil, err
			}
			names := make(map[string]bool, len(entries))
			for _, e := range entries {
				names[e.Name()] = true
			}
			for _, sess := range sessions {
				if names[sess+".jsonl"] {
					add(sess, slug.Name()+"/"+sess+".jsonl", filepath.Join(dir, sess+".jsonl"))
				}
				if !names[sess] {
					continue
				}
				subs, err := subagentFiles(dir, slug.Name(), sess)
				if err != nil {
					return nil, err
				}
				for _, f := range subs {
					add(sess, f.rel, f.abs)
				}
			}
		}
	}
	return files, nil
}

// subagentFiles lists <dir>/<sess>/subagents/*.jsonl, dir being the project
// slug's directory.
func subagentFiles(dir, slug, sess string) ([]tfile, error) {
	subDir := filepath.Join(dir, sess, "subagents")
	entries, err := readDir(subDir)
	var files []tfile
	for _, e := range entries {
		if !e.IsDir() && strings.HasSuffix(e.Name(), ".jsonl") {
			files = append(files, tfile{rel: slug + "/" + sess + "/subagents/" + e.Name(), abs: filepath.Join(subDir, e.Name())})
		}
	}
	return files, err
}

// readDir lists dir: a missing dir is empty; any other failure is
// ErrTranscriptsUnreadable naming it — a denied read must never read as a
// pruned transcript (that would print a false zero).
func readDir(dir string) ([]os.DirEntry, error) {
	entries, err := os.ReadDir(dir)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrTranscriptsUnreadable, err)
	}
	return entries, nil
}

// msg is one deduplicated assistant message of a session.
type msg struct {
	key       string    // message.id + requestId; "" never deduplicates
	ts        time.Time // zero when unreadable: counted as unattributed
	session   string
	agent     string // subagent id; "" on the main thread
	model     string
	effort    string // the line's recorded effort; "" when none
	file      string // tfile.rel
	sidechain bool
	kind      string   // the subagent's agentType (its .meta.json); "" when none
	role      string   // set by attribution (roleOf)
	class     string   // judge, critic or "": what the subagent's transcript says it was (classifyRole, F-0396)
	cited     []string // the feature ids the subagent's first prompt cites (F-0411)
	committed bool     // the subagent ran `git commit` in a Bash call: a builder (F-0601)
	premium   float64  // Copilot: the call's premium-request multiplier when the user initiated it (F-0629); never tokens
	c         Counters
}

// rawLine is the part of a transcript line cost reads.
type rawLine struct {
	Type        string `json:"type"`
	Timestamp   string `json:"timestamp"`
	RequestID   string `json:"requestId"`
	SessionID   string `json:"sessionId"`
	IsSidechain bool   `json:"isSidechain"`
	AgentID     string `json:"agentId"`
	IsMeta      bool   `json:"isMeta"`
	Cwd         string `json:"cwd"` // where the session ran: what a Read's path is made relative to (F-0687)
	IsCompact   bool   `json:"isCompactSummary"`
	// A user line a tool call produced (a skill's body) names that call: it is
	// part of the turn, never a prompt (F-0528).
	SourceToolUseID         string `json:"sourceToolUseID"`
	SourceToolAssistantUUID string `json:"sourceToolAssistantUUID"`
	// "system" on a line the harness wrote (another session's message, a task
	// notice): it wakes the session but no person asked (F-0528 crit. 9).
	PromptSource string `json:"promptSource"`
	Effort       string `json:"effort"` // the reasoning effort Claude Code ran the turn at (B-0024); "" on older lines
	Message      struct {
		ID      string          `json:"id"`
		Model   string          `json:"model"`
		Content json.RawMessage `json:"content"` // only searched for tool_use / tool_result (F-0528)
		Usage   *struct {
			Input         int64 `json:"input_tokens"`
			CacheCreation int64 `json:"cache_creation_input_tokens"`
			CacheRead     int64 `json:"cache_read_input_tokens"`
			Output        int64 `json:"output_tokens"`
		} `json:"usage"`
	} `json:"message"`
}

var usageKey = []byte(`"usage"`)

// readSession reads the assistant messages of one session's files. Streaming
// writes one line per content block, each repeating the usage, so lines with
// the same message.id + requestId are ONE message: the max per counter (the
// last chunk carries the real output), the earliest ts, the rest from the
// first line. <synthetic> messages, non-assistant lines and lines stamped
// with another session's id (resume copies) are skipped; a file
// gone since the index is skipped, any other read failure is an error.
func readSession(sess string, files []tfile) ([]msg, []tick, error) {
	var msgs []msg
	var ticks []tick
	byKey := map[string]int{}
	tickAt := map[string]int{}
	seenRes := map[string]bool{} // tool_use ids whose result was counted
	seen := map[string]bool{}    // tool_use ids already counted in this session (F-0685)
	for _, f := range files {
		kind := agentType(f.abs)
		var scan roleScan
		subagent := strings.Contains(f.rel, "/subagents/")
		first, firstTick := len(msgs), len(ticks)
		acts := map[string]string{} // tool_use_id → activity, per file
		err := eachLine(f.abs, func(line []byte) {
			if subagent {
				scan.feed(line)
			}
			if bytes.Contains(line, userKey) {
				n := len(ticks)
				ticks = appendUserTick(ticks, line, sess, f.rel, kind)
				if len(ticks) > n { // a result repeated in the session counts once, like its call (F-0685)
					ticks[n].results = slices.DeleteFunc(ticks[n].results, func(r toolRes) bool {
						dup := seenRes[r.id]
						seenRes[r.id] = true
						return dup
					})
				}
				return
			}
			if !bytes.Contains(line, usageKey) {
				return
			}
			var l rawLine
			if json.Unmarshal(line, &l) != nil || l.Type != "assistant" || l.Message.Usage == nil || l.Message.Model == "<synthetic>" {
				return
			}
			// A resumed session's file repeats the original's lines under the
			// original's sessionId: they count only where they were produced.
			if l.SessionID != "" && l.SessionID != sess {
				return
			}
			u := l.Message.Usage
			m := msg{session: sess, agent: l.AgentID, model: l.Message.Model, effort: l.Effort, file: f.rel, sidechain: l.IsSidechain, kind: kind,
				c: Counters{Input: u.Input, CacheCreation: u.CacheCreation, CacheRead: u.CacheRead, Output: u.Output}}
			m.ts, _ = time.Parse(time.RFC3339Nano, l.Timestamp)
			act, calls := firstActivity(l.Message.Content, acts, l.Cwd)
			calls = slices.DeleteFunc(calls, func(c toolCall) bool { // streaming repeats a line: each id counts once
				if seen[c.id] {
					return true
				}
				seen[c.id] = true
				return false
			})
			if l.Message.ID != "" && l.RequestID != "" {
				m.key = l.Message.ID + "\x00" + l.RequestID
				if i, ok := byKey[m.key]; ok {
					tk := &ticks[tickAt[m.key]]
					if tk.activity == "" {
						tk.activity = act
					}
					tk.calls = append(tk.calls, calls...)
					// The tick ends at the message's last line: a long reply's
					// generation is work, the wait starts after it (F-0528).
					if m.ts.After(tk.m.ts) {
						tk.m.ts = m.ts
					}
					prev := &msgs[i]
					prev.c = prev.c.max(m.c)
					if !m.ts.IsZero() && (prev.ts.IsZero() || m.ts.Before(prev.ts)) {
						prev.ts = m.ts
					}
					return
				}
				byKey[m.key] = len(msgs)
				tickAt[m.key] = len(ticks)
			}
			msgs = append(msgs, m)
			ticks = append(ticks, tick{m: m, typ: tickAssistant, activity: act, calls: calls})
		})
		if errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if err != nil {
			return nil, nil, fmt.Errorf("%w: %v", ErrTranscriptsUnreadable, err)
		}
		if subagent {
			class := scan.classifyRole(kind)
			cited, committed := scan.citedIDs(), scan.committed
			for i := first; i < len(msgs); i++ {
				if msgs[i].file == f.rel {
					msgs[i].class, msgs[i].cited, msgs[i].committed = class, cited, committed
				}
			}
			for i := firstTick; i < len(ticks); i++ {
				ticks[i].m.class, ticks[i].m.cited, ticks[i].m.committed = class, cited, committed
			}
		}
		for i := firstTick; i < len(ticks); i++ {
			tk := &ticks[i]
			switch {
			case tk.typ == tickResult:
				if tk.activity = acts[tk.tool]; tk.activity == "" {
					tk.activity = actOther
				}
			case tk.typ == tickAssistant && tk.activity == "":
				tk.activity = actReply
			}
		}
	}
	// A line whose timestamp does not parse has no place in time: the pause
	// after it would start at year 1 (F-0528).
	ticks = slices.DeleteFunc(ticks, func(k tick) bool { return k.m.ts.IsZero() })
	return msgs, ticks, nil
}

// agentType is the agentType Claude Code records in the .meta.json beside a
// subagent's transcript (F-0384) — the one key read, never the content; ""
// when there is none (the main thread, an older Claude Code).
func agentType(transcript string) string {
	raw, err := os.ReadFile(strings.TrimSuffix(transcript, ".jsonl") + ".meta.json")
	var meta struct {
		AgentType string `json:"agentType"`
	}
	if err != nil || json.Unmarshal(raw, &meta) != nil {
		return ""
	}
	return meta.AgentType
}

// eachLine calls fn with every line of path. bufio.Reader, not Scanner:
// transcript lines run to several MB.
func eachLine(path string, fn func([]byte)) error {
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	defer f.Close()
	r := bufio.NewReader(f)
	for {
		line, err := r.ReadBytes('\n')
		if len(line) > 0 {
			fn(line)
		}
		if err == io.EOF {
			return nil
		}
		if err != nil {
			return err
		}
	}
}
