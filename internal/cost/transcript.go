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
	for _, root := range roots {
		projects := filepath.Join(root, "projects")
		slugs, err := readDir(projects)
		if err != nil {
			return nil, err
		}
		found := make([][]sessFile, len(slugs))
		errs := make([]error, len(slugs))
		parallel(len(slugs), func(i int) {
			if slugs[i].IsDir() {
				found[i], errs[i] = slugFiles(filepath.Join(projects, slugs[i].Name()), slugs[i].Name(), sessions)
			}
		})
		for i := range slugs { // merged in listing order, as a serial walk
			if errs[i] != nil {
				return nil, errs[i]
			}
			for _, f := range found[i] {
				if !seen[f.rel] {
					seen[f.rel] = true
					files[f.sess] = append(files[f.sess], f.tfile)
				}
			}
		}
	}
	return files, nil
}

// sessFile is one transcript file and the session it belongs to.
type sessFile struct {
	sess string
	tfile
}

// slugFiles lists the transcripts of sessions under one project slug's
// directory dir.
func slugFiles(dir, slug string, sessions []string) ([]sessFile, error) {
	entries, err := readDir(dir)
	if err != nil {
		return nil, err
	}
	names := make(map[string]bool, len(entries))
	for _, e := range entries {
		names[e.Name()] = true
	}
	var files []sessFile
	for _, sess := range sessions {
		if names[sess+".jsonl"] {
			files = append(files, sessFile{sess, tfile{rel: slug + "/" + sess + ".jsonl", abs: filepath.Join(dir, sess+".jsonl")}})
		}
		if !names[sess] {
			continue
		}
		subs, err := subagentFiles(dir, slug, sess)
		if err != nil {
			return nil, err
		}
		for _, f := range subs {
			files = append(files, sessFile{sess, f})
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

// readSession reads the assistant messages of one session's files, uncached:
// a scan of each file and the fold over them (own keeps the scans between
// calls, B-0184).
func readSession(sess string, files []tfile) ([]msg, []tick, error) {
	return foldSession(sess, files, loadSessions("", []string{sess}, map[string][]tfile{sess: files})[sess])
}

// fileScan is what one transcript file says by itself, before anything is
// deduplicated across files: its events in file order and, for a subagent's,
// what the role scan saw. No message text, prompt or command is kept (N-0191).
type fileScan struct {
	Events []event
	Role   roleScan
}

// event is one kept line: an assistant message's (Type tickAssistant) or a
// user line's tick.
type event struct {
	Type                    tickType
	Key                     string // message.id + requestId; "" never deduplicates
	TS                      time.Time
	Agent, Model, Effort    string
	Sidechain               bool
	C                       Counters
	Calls                   []eventCall // every tool_use of the line, repeats too
	Tool                    string
	Human, Interrupt, Typed bool
	Results                 []eventResult
}

type eventCall struct{ ID, Name, Path, Activity string }

type eventResult struct {
	ID     string
	Failed bool
	Bytes  int64
	Images int
}

// add scans one line of sess's file rel. Non-assistant lines, <synthetic>
// messages and lines stamped with another session's id (resume copies) are
// skipped.
func (s *fileScan) add(line []byte, sess, rel string) {
	if strings.Contains(rel, "/subagents/") {
		s.Role.feed(line)
	}
	if bytes.Contains(line, userKey) {
		for _, k := range appendUserTick(nil, line, sess, rel, "") {
			e := event{Type: k.typ, TS: k.m.ts, Agent: k.m.agent, Sidechain: k.m.sidechain,
				Tool: k.tool, Human: k.human, Interrupt: k.interrupt, Typed: k.typed}
			for _, r := range k.results {
				e.Results = append(e.Results, eventResult{r.id, r.failed, r.bytes, r.images})
			}
			s.Events = append(s.Events, e)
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
	e := event{Type: tickAssistant, Agent: l.AgentID, Model: l.Message.Model, Effort: l.Effort, Sidechain: l.IsSidechain,
		C: Counters{Input: u.Input, CacheCreation: u.CacheCreation, CacheRead: u.CacheRead, Output: u.Output}}
	e.TS, _ = time.Parse(time.RFC3339Nano, l.Timestamp)
	if l.Message.ID != "" && l.RequestID != "" {
		e.Key = l.Message.ID + "\x00" + l.RequestID
	}
	acts := map[string]string{}
	_, calls := firstActivity(l.Message.Content, acts)
	for _, c := range calls {
		e.Calls = append(e.Calls, eventCall{c.id, c.name, c.path, acts[c.id]})
	}
	s.Events = append(s.Events, e)
}

// folder is what one session's files share while their events are replayed.
type folder struct {
	sess          string
	msgs          []msg
	ticks         []tick
	byKey, tickAt map[string]int
	seen, seenRes map[string]bool // tool_use ids already counted (F-0685), and their results
}

// foldSession replays the scans of one session's files, in order. Streaming
// writes one line per content block, each repeating the usage, so lines with
// the same message.id + requestId are ONE message: the max per counter (the
// last chunk carries the real output), the earliest ts, the rest from the
// first line. A file gone since the index is skipped, any other read failure
// is an error.
func foldSession(sess string, files []tfile, scans []loadedScan) ([]msg, []tick, error) {
	d := folder{sess: sess, byKey: map[string]int{}, tickAt: map[string]int{}, seen: map[string]bool{}, seenRes: map[string]bool{}}
	n := 0
	for _, l := range scans {
		n += len(l.scan.Events)
	}
	d.ticks = make([]tick, 0, n)
	for i, f := range files {
		l := scans[i]
		if errors.Is(l.err, fs.ErrNotExist) {
			continue
		}
		if l.err != nil {
			return nil, nil, fmt.Errorf("%w: %v", ErrTranscriptsUnreadable, l.err)
		}
		d.file(f.rel, l.kind, &l.scan)
	}
	// A line whose timestamp does not parse has no place in time: the pause
	// after it would start at year 1 (F-0528).
	ticks := slices.DeleteFunc(d.ticks, func(k tick) bool { return k.m.ts.IsZero() })
	return d.msgs, ticks, nil
}

// file replays one file, then stamps on it what only the whole file tells.
func (d *folder) file(rel, kind string, s *fileScan) {
	first, firstTick := len(d.msgs), len(d.ticks)
	acts := map[string]string{} // tool_use_id → activity, per file
	for _, e := range s.Events {
		if e.Type == tickAssistant {
			d.assistant(rel, kind, e, acts)
		} else {
			d.user(rel, kind, e)
		}
	}
	if strings.Contains(rel, "/subagents/") {
		class, cited, committed := s.Role.classifyRole(kind), s.Role.citedIDs(), s.Role.Committed
		for i := first; i < len(d.msgs); i++ {
			if d.msgs[i].file == rel {
				d.msgs[i].class, d.msgs[i].cited, d.msgs[i].committed = class, cited, committed
			}
		}
		for i := firstTick; i < len(d.ticks); i++ {
			d.ticks[i].m.class, d.ticks[i].m.cited, d.ticks[i].m.committed = class, cited, committed
		}
	}
	for i := firstTick; i < len(d.ticks); i++ {
		tk := &d.ticks[i]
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

// user adds a user line's tick; a result repeated in the session counts once,
// like its call (F-0685).
func (d *folder) user(rel, kind string, e event) {
	k := tick{typ: e.Type, tool: e.Tool, human: e.Human, interrupt: e.Interrupt, typed: e.Typed,
		m: msg{ts: e.TS, session: d.sess, agent: e.Agent, file: rel, sidechain: e.Sidechain, kind: kind}}
	for _, r := range e.Results {
		if !d.seenRes[r.ID] {
			d.seenRes[r.ID] = true
			k.results = append(k.results, toolRes{id: r.ID, failed: r.Failed, bytes: r.Bytes, images: r.Images})
		}
	}
	d.ticks = append(d.ticks, k)
}

// assistant adds an assistant line, merging it into its message when an
// earlier line of the session already holds it.
func (d *folder) assistant(rel, kind string, e event, acts map[string]string) {
	m := msg{key: e.Key, ts: e.TS, session: d.sess, agent: e.Agent, model: e.Model, effort: e.Effort, file: rel, sidechain: e.Sidechain, kind: kind, c: e.C}
	act := ""
	var calls []toolCall
	for _, c := range e.Calls {
		acts[c.ID] = c.Activity
		if act == "" {
			act = c.Activity
		}
		if !d.seen[c.ID] { // streaming repeats a line: each id counts once
			d.seen[c.ID] = true
			calls = append(calls, toolCall{id: c.ID, name: c.Name, path: c.Path})
		}
	}
	if m.key != "" {
		if i, ok := d.byKey[m.key]; ok {
			tk := &d.ticks[d.tickAt[m.key]]
			if tk.activity == "" {
				tk.activity = act
			}
			tk.calls = append(tk.calls, calls...)
			// The tick ends at the message's last line: a long reply's
			// generation is work, the wait starts after it (F-0528).
			if m.ts.After(tk.m.ts) {
				tk.m.ts = m.ts
			}
			prev := &d.msgs[i]
			prev.c = prev.c.max(m.c)
			if !m.ts.IsZero() && (prev.ts.IsZero() || m.ts.Before(prev.ts)) {
				prev.ts = m.ts
			}
			return
		}
		d.byKey[m.key] = len(d.msgs)
		d.tickAt[m.key] = len(d.ticks)
	}
	d.msgs = append(d.msgs, m)
	d.ticks = append(d.ticks, tick{m: m, typ: tickAssistant, activity: act, calls: calls})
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

// eachLine calls fn with every line of path.
func eachLine(path string, fn func([]byte)) error {
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	defer f.Close()
	return linesOf(f, fn)
}

// linesOf calls fn with every line of r, the last one even unterminated.
// bufio.Reader, not Scanner: transcript lines run to several MB.
func linesOf(src io.Reader, fn func([]byte)) error {
	r := bufio.NewReader(src)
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
