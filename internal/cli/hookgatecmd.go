package cli

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"github.com/henriquesakata/cerne/internal/app"
	"github.com/henriquesakata/cerne/internal/cost"
	"github.com/henriquesakata/cerne/internal/domain"
	"github.com/henriquesakata/cerne/internal/project"
	"github.com/henriquesakata/cerne/internal/server"
	"github.com/henriquesakata/cerne/internal/store"
)

// Hook plumbing subcommands (F-0151). Both read the Claude Code hook JSON from
// stdin and are wired by `cerne hook install` (never typed by a user, so they
// stay hidden). Both are deliberately silent and always exit 0 on anything
// unexpected: a hook that errors or blocks on infra breaks every tool call in
// the host session — fail-open is the only acceptable failure mode. The gate's
// on/off switch ([gates] work_gate) is evaluated here at run time, not at
// install time, so toggling it needs no reinstall.

// postToolContext is the PostToolUse additionalContext envelope.
type postToolContext struct {
	HookSpecificOutput struct {
		HookEventName     string `json:"hookEventName"`
		AdditionalContext string `json:"additionalContext"`
	} `json:"hookSpecificOutput"`
}

// eventToolFailure is the event Claude Code fires, instead of PostToolUse,
// after a tool call that failed (R-0257).
const eventToolFailure = "PostToolUseFailure"

// hookInput is the common envelope of a PreToolUse/PostToolUse hook payload.
type hookInput struct {
	SessionID    string          `json:"session_id"`
	CWD          string          `json:"cwd"`
	ToolName     string          `json:"tool_name"`
	ToolInput    json.RawMessage `json:"tool_input"`
	ToolResponse json.RawMessage `json:"tool_response"`
	// HookEventName names the event Claude Code fired; on PostToolUseFailure
	// the call's output arrives in Error, a string "Exit code N\n<stdout>"
	// (R-0257, F-0642), and there is no tool_response.
	// Both are filled by decodeHookInput's own pass, so a payload that spells
	// them another way (Copilot's camelCase mapping) never decodes differently.
	ToolFailure bool            `json:"-"`
	Error       json.RawMessage `json:"-"`
	// ToolResult is Copilot's name for the tool response (F-0444).
	ToolResult json.RawMessage `json:"tool_result"`
	// AgentID is present only when the hook fires inside a subagent (whose
	// session_id is still the parent's); TranscriptPath is the session's
	// JSONL (F-0309).
	AgentID        string `json:"agent_id"`
	TranscriptPath string `json:"transcript_path"`
	// ParentAgentID is Copilot's: set inside a subagent, it names the main
	// session. decodeHookInput then makes it the SessionID (F-0625).
	ParentAgentID string `json:"parent_agent_id"`
	// StopReason is why a Copilot agentStop fired; Trigger says what started
	// a preCompact ("manual" or "auto").
	StopReason string `json:"stop_reason"`
	// ToolUseID names one tool call; Claude Code sends it (F-0667 dedups on it).
	ToolUseID string `json:"tool_use_id"`
	Trigger   string `json:"trigger"`
	// StopHookActive is set on a Stop payload when the stop is itself the
	// continuation of a Stop hook (F-0294).
	StopHookActive bool `json:"stop_hook_active"`
	// Prompt is the user's text on a UserPromptSubmit payload (B-0020).
	Prompt string `json:"prompt"`
	// Source is the SessionStart origin; "compact" after a compaction (F-0368).
	Source string `json:"source"`

	// Cursor is set when Cursor sent the payload (F-0428).
	Cursor *cursorInput `json:"-"`
}

// cursorInput holds the fields of a Cursor payload — Cursor runs the
// project's .claude hooks through its third-party import, with its own
// payload, marked by cursor_version (F-0428). They are decoded in a second
// pass so that another harness sending a key of the same name with another
// type never turns its hook into a decode error.
type cursorInput struct {
	CursorVersion  string          `json:"cursor_version"`
	ToolOutput     json.RawMessage `json:"tool_output"`
	WorkspaceRoots []string        `json:"workspace_roots"`
	ConversationID string          `json:"conversation_id"`
	LoopCount      int             `json:"loop_count"`
	Status         string          `json:"status"`
	// Model and ModelID name the session's model on every event (F-0513):
	// model_id is the canonical id, model the mode variant on sessionStart.
	Model   string `json:"model"`
	ModelID string `json:"model_id"`
	// HookEventName tells a shell call about to run (preToolUse) from one
	// that ran (postToolUse): what keeps a session's pending command (F-0513).
	HookEventName string `json:"hook_event_name"`
	// GenerationID and ToolUseID are Cursor's per-invocation identifiers,
	// used by the dedup layer (F-0527) to suppress the second execution of
	// the same hook call when both .cursor/hooks.json and .claude/settings.json
	// fire for the same event.
	GenerationID string `json:"generation_id"`
	ToolUseID    string `json:"tool_use_id"`
}

// cursor reports a payload delivered by Cursor, which is answered in Cursor's
// native envelope whatever --format says (F-0428).
func (in hookInput) cursor() bool { return in.Cursor != nil }

// codex reports a payload whose transcript is the Codex rollout of its own
// session (rollout-<time>-<session_id>.jsonl, F-0669): the one structural mark
// the installed Codex hook gives, since it carries no --format of its own.
func (in hookInput) codex() bool {
	b := filepath.Base(in.TranscriptPath)
	return in.SessionID != "" && strings.HasPrefix(b, "rollout-") && strings.HasSuffix(b, "-"+in.SessionID+".jsonl")
}

// recordCursorSession keeps the model a Cursor payload names for its session
// (F-0513), in the cache of the project the payload's workspace root names:
// model_id over model. Called by the decode, so every hook subcommand that
// reads a Cursor payload records it. No project, no record (an empty cwd would
// climb from the hook process's own folder). Fail-open.
func recordCursorSession(in hookInput) {
	if in.CWD == "" {
		return
	}
	cfg, _, err := project.LoadConfig(in.CWD)
	if err != nil {
		return
	}
	cacheDir, err := project.CacheDir(cfg.ProjectID)
	if err != nil {
		return
	}
	seen := app.CursorSeen{Model: in.Cursor.ModelID, TranscriptPath: in.TranscriptPath}
	if seen.Model == "" {
		seen.Model = in.Cursor.Model
	}
	// The cerne command the session's shell runs, from its preToolUse to its
	// postToolUse: what tells the writer apart among concurrent sessions
	// (F-0513 crit. 6), as the pending tool_use does on Claude Code.
	if in.ToolName == "Shell" {
		var ti struct {
			Command string `json:"command"`
		}
		_ = json.Unmarshal(in.ToolInput, &ti)
		switch in.Cursor.HookEventName {
		case "preToolUse":
			if runsCerne(ti.Command, cerneAnyRe) {
				seen.Pending = ti.Command
			}
		case "postToolUse":
			seen.Ran = ti.Command
		}
	}
	_ = app.RecordCursorSession(cacheDir, in.SessionID, seen)
}

func decodeHookInput(r io.Reader) (hookInput, error) {
	var raw json.RawMessage
	if err := json.NewDecoder(r).Decode(&raw); err != nil {
		return hookInput{}, err
	}
	var in hookInput
	if err := json.Unmarshal(raw, &in); err != nil {
		return in, err
	}
	var ev struct {
		Name  string          `json:"hook_event_name"`
		Error json.RawMessage `json:"error"`
	}
	if json.Unmarshal(raw, &ev) == nil && ev.Name == eventToolFailure {
		in.ToolFailure, in.Error = true, ev.Error
	}
	mergeCopilot(&in, raw)
	if len(in.ToolResponse) == 0 {
		in.ToolResponse = in.ToolResult
	}
	if len(in.ToolResponse) == 0 && in.ToolFailure {
		in.ToolResponse = in.Error // the regexes read the raw JSON either way
	}
	var c cursorInput
	if json.Unmarshal(raw, &c) == nil && c.CursorVersion != "" {
		in.Cursor = &c
		normalizeCursorInput(&in)
		recordCursorSession(in)
	}
	normalizeCopilotSubagent(&in)
	return in, nil
}

// normalizeCopilotSubagent gives a Copilot subagent's tool hook the identity
// Claude Code's carries (F-0628): the hook's sessionId is the subagent's
// agentId, with no agentId in the payload. When it names no folder but is the
// agentId of a line of a recent events.jsonl, the payload is the parent's
// session plus that agent. A miss leaves the payload as it came (N-0021).
func normalizeCopilotSubagent(in *hookInput) {
	if in.Cursor != nil || in.AgentID != "" || in.SessionID == "" || !copilotRunsClaudeHooks() {
		return
	}
	if place, ok := cost.CopilotLocate(cost.CopilotRoots(), in.SessionID); ok && place.Agent != "" {
		in.SessionID, in.AgentID = place.Folder, place.Agent
	}
}

// copilotCamel holds the camelCase spellings of the payload Copilot hands a
// hook registered under a camelCase event name (F-0625). Decoded in a pass of
// its own, after the snake_case one, which wins where both are present.
type copilotCamel struct {
	SessionID      string          `json:"sessionId"`
	AgentID        string          `json:"agentId"`
	ParentAgentID  string          `json:"parentAgentId"`
	ToolName       string          `json:"toolName"`
	ToolArgs       json.RawMessage `json:"toolArgs"`
	ToolResult     json.RawMessage `json:"toolResult"`
	ToolCallID     string          `json:"toolCallId"`
	TranscriptPath string          `json:"transcriptPath"`
	StopReason     string          `json:"stopReason"`
	Trigger        string          `json:"trigger"`
}

// mergeCopilot fills the fields of in that the snake_case pass left empty from
// the camelCase spellings, then settles who is the session and who the
// subagent: a payload with a parent agent belongs to the parent's session, and
// the agent is the id the payload names (agentId, else sessionId). toolArgs
// that is a JSON string of an object becomes the object; any other string
// (the apply_patch patch) stays a JSON string. toolResult is rewritten in the
// snake_case names toolFailed reads. A payload that is not a JSON object is
// left as the first pass decoded it.
func mergeCopilot(in *hookInput, raw []byte) {
	var c copilotCamel
	if json.Unmarshal(raw, &c) != nil {
		return
	}
	fill := func(dst *string, v string) {
		if *dst == "" {
			*dst = v
		}
	}
	fill(&in.SessionID, c.SessionID)
	fill(&in.AgentID, c.AgentID)
	fill(&in.ParentAgentID, c.ParentAgentID)
	fill(&in.ToolName, c.ToolName)
	fill(&in.ToolUseID, c.ToolCallID)
	fill(&in.TranscriptPath, c.TranscriptPath)
	fill(&in.StopReason, c.StopReason)
	fill(&in.Trigger, c.Trigger)
	if len(in.ToolInput) == 0 && len(c.ToolArgs) > 0 {
		in.ToolInput = c.ToolArgs
		var s string
		if json.Unmarshal(c.ToolArgs, &s) == nil {
			var obj map[string]json.RawMessage
			if json.Unmarshal([]byte(s), &obj) == nil && obj != nil {
				in.ToolInput = json.RawMessage(s)
			}
		}
	}
	if len(in.ToolResult) == 0 && len(c.ToolResult) > 0 {
		var r struct {
			Type string `json:"resultType"`
			Text string `json:"textResultForLlm"`
		}
		if json.Unmarshal(c.ToolResult, &r) == nil {
			in.ToolResult, _ = json.Marshal(map[string]string{"result_type": r.Type, "text_result_for_llm": r.Text})
		} else {
			in.ToolResult = c.ToolResult
		}
	}
	if in.ParentAgentID != "" {
		fill(&in.AgentID, in.SessionID)
		in.SessionID = in.ParentAgentID
	}
}

// normalizeCursorInput maps a Cursor payload onto the fields every hook reads
// (F-0428): tool_output is the shell result as a JSON string; the project is
// the workspace root (Cursor sends cwd "" or its own terminals dir); a missing
// session_id falls back to conversation_id; and loop_count > 0 marks the stop
// of a follow-up, Claude Code's stop_hook_active.
func normalizeCursorInput(in *hookInput) {
	c := in.Cursor
	if len(in.ToolResponse) == 0 {
		// The string's own content when it is JSON (the shell result object),
		// else the JSON string itself: ToolResponse stays valid JSON.
		var s string
		if json.Unmarshal(c.ToolOutput, &s) == nil && json.Valid([]byte(s)) {
			in.ToolResponse = json.RawMessage(s)
		} else {
			in.ToolResponse = c.ToolOutput
		}
	}
	if in.SessionID == "" {
		in.SessionID = c.ConversationID
	}
	if c.LoopCount > 0 {
		in.StopHookActive = true
	}
	in.CWD = workspaceDir(in.CWD, c.WorkspaceRoots)
}

// workspaceDir is cwd when it lies inside one of the workspace roots (symlinks
// resolved), else the first root (cwd when there is none).
func workspaceDir(cwd string, roots []string) string {
	for _, root := range roots {
		if cwd == "" {
			break
		}
		if rel, err := filepath.Rel(realPath(root), realPath(cwd)); err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
			return cwd
		}
	}
	if len(roots) > 0 {
		return roots[0]
	}
	return cwd
}

// copilotMayEdit reports whether a Copilot tool may edit a file: the raw
// toolName of a camelCase payload (create, edit, apply_patch), the Write the
// PascalCase alias maps create to, or no name at all. A view or a bash call is
// not one, whatever its input carries (F-0625).
func copilotMayEdit(tool string) bool {
	switch strings.ToLower(tool) {
	case "", "create", "edit", "write", "apply_patch":
		return true
	}
	return false
}

// writeToolContext answers a PostToolUse hook with msg as context, in the
// envelope of the harness that sent in (F-0428); Copilot reads it top-level.
func writeToolContext(cmd *cobra.Command, in hookInput, format, hook, msg string) error {
	enc := json.NewEncoder(cmd.OutOrStdout())
	event := "PostToolUse"
	var err error
	switch {
	case in.cursor():
		err = enc.Encode(cursorContext{AdditionalContext: msg})
	case format == "copilot":
		err = enc.Encode(copilotContext{AdditionalContext: msg})
	default:
		var out postToolContext
		if in.ToolFailure {
			event = eventToolFailure
		}
		out.HookSpecificOutput.HookEventName = event
		out.HookSpecificOutput.AdditionalContext = msg
		err = enc.Encode(out)
	}
	if err == nil {
		recordHook(in.CWD, in, format, app.HookRecord{Hook: hook, Event: event, Bytes: len(msg)}) // F-0668
	}
	return err
}

func newHookBindWorkCmd() *cobra.Command {
	var format string
	cmd := &cobra.Command{
		Use:    "bind-work",
		Short:  "PostToolUse plumbing: bind the session to the work/feature it just registered (F-0151)",
		Hidden: true,
		Args:   cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			runHookBindWork(cmd, format)
			return nil
		},
	}
	cmd.Flags().StringVar(&format, "format", "claude", "input contract: claude|codex|cursor|gemini|copilot|droid (F-0174)")
	return cmd
}

var (
	// workCreatedRe is the line `work start` prints for the work it minted
	// ("W-1755 created (active) — ..."). A chain that also lists works prints
	// other W- ids first, so the created one is told apart by its "(active)".
	// No leading \b: in the raw JSON response a newline is the two characters
	// `\n`, so an id on a later line follows a word character.
	workIDRe      = regexp.MustCompile(`\bW-\d{4,}\b`)
	workCreatedRe = regexp.MustCompile(`(W-\d{4,}) [^\s()]+ \(active\)`)
	// workAdoptedRe is the line a repeated `work start` prints for the work it
	// adopted (F-0642). workCreatedRe matches it too, so the created path
	// strips it first: an adopted id binds only by the session's proof.
	workAdoptedRe = regexp.MustCompile(`(W-\d{4,}) adopted \(active\)`)
	// startedIDRe is the id a confirmed `feature start` binds: a feature-family id,
	// the same kinds bindingLive accepts (F-0309).
	startedIDRe = regexp.MustCompile(`\b` + domain.FeatureIDPrefix() + `-\d{4,}\b`)
	// cardCreatedRe is the line every card-creating command prints for the id
	// it minted ("F-0486 created (candidate) …", F-0486). No leading \b, as in
	// workCreatedRe: in the raw JSON the line may follow a literal `\n`.
	cardCreatedRe = regexp.MustCompile(`(` + domain.FeatureIDPrefix() + `-\d{4,}) created \(`)
)

// cerneRunPrefix is what may stand before a cerne verb in a segment that runs
// it: VAR=x assignments, a wrapper that runs the rest as its command (rtk
// proxy, rtk, time, nice, command, env), a path to the binary (`cerne.exe` on
// Windows, B-0094), and cerne's global flags (B-0070: `rtk proxy cerne feature
// start … | tail` bound nothing).
// ponytail: literal wrapper list; one with value flags (`nice -n 5`) is not seen.
const cerneRunPrefix = `^(?:\w+=\S*\s+)*(?:` + cost.Wrappers + `\s+(?:\w+=\S*\s+)*)*(?:\S*/)?cerne(?:\.exe)?\s+(?:-\S+\s+)*`

var (
	// A command substitution runs a command of its own: `$(` and a backtick
	// open one, `)` and a backtick close it (B-0139).
	shellSepRe = regexp.MustCompile("&&|\\|\\||[;|&\\n)`]|\\$\\(")
	quotedRe   = regexp.MustCompile(`"[^"]*"|'[^']*'`)
	// substRe is a substitution inside double quotes, which the shell still
	// runs; an unclosed one runs to the quote that nested quotes cut it at.
	substRe             = regexp.MustCompile("\\$\\([^)]*\\)?|`[^`]*`?")
	cerneStartRe        = regexp.MustCompile(cerneRunPrefix + `work\s+start\b`)
	cerneTakeRe         = regexp.MustCompile(cerneRunPrefix + `handoff\s+take\b`)
	cerneFeatureStartRe = regexp.MustCompile(cerneRunPrefix + `feature\s+start\b`)
	cerneDreamRe        = regexp.MustCompile(cerneRunPrefix + `dream\b`)
	// dreamCarriesRe is the line of a delegated pass (F-0731). It must match
	// neither workCreatedRe nor workAdoptedRe: a work start of the same call
	// would lose its bind to the pass.
	dreamCarriesRe = regexp.MustCompile(`(W-\d{4,}) (?:still )?carries this pass \(active\)`)
	// A one-line loop or block runs its cerne after `do`, `then`, `else`, `{`
	// or `(` (F-0634); only the card opener reads it, binding stays as is.
	// ponytail: `xargs … cerne feature new` stays invisible.
	cerneCardNewRe = regexp.MustCompile(`^(?:(?:do|then|else|[{(])\s*)?` + strings.TrimPrefix(cerneRunPrefix, "^") + `(?:feature|task|bug|epic)\s+new\b`)
	cerneAnyRe     = regexp.MustCompile(cerneRunPrefix + `\w`) // any cerne verb (F-0513)
	helpFlagRe     = regexp.MustCompile(`(^|\s)(-h|--help)(\s|$)`)
	// heredocRe is a heredoc operator and its delimiter (<<EOF, <<-'EOF'),
	// never a here-string (<<<).
	heredocRe = regexp.MustCompile(`(?:^|[^<])<<-?[ \t]*['"]?(\w+)['"]?`)
	// cdRe is a cd that moves the commands after it; dirFlagRe the --dir a
	// cerne run takes. Both read a hidden segment (F-0566).
	cdRe      = regexp.MustCompile(`^\s*(?:cd|pushd)(?:\s+(\S+))?\s*$`)
	dirFlagRe = regexp.MustCompile(`\s--dir(?:=|\s+)(\S+)`)
)

// hideText blanks what a shell line does not run — the body of each heredoc
// and the content of each quoted string but the substitutions double quotes
// still run (B-0139) — keeping every byte in place, so an offset in the
// result is an offset in the command (F-0566).
// ponytail: a "<<" inside quotes still opens a heredoc; harmless but for a
// multi-line command, where it hides the lines after it.
func hideText(command string) string {
	lines := strings.SplitAfter(command, "\n")
	var ends []string // delimiters of the heredocs still open, in order
	for i, line := range lines {
		if len(ends) > 0 {
			body := strings.TrimSuffix(line, "\n")
			if strings.TrimLeft(body, "\t") == ends[0] {
				ends = ends[1:]
			}
			lines[i] = strings.Repeat(" ", len(body)) + line[len(body):]
			continue
		}
		for _, m := range heredocRe.FindAllStringSubmatch(line, -1) {
			ends = append(ends, m[1])
		}
	}
	return quotedRe.ReplaceAllStringFunc(strings.Join(lines, ""), func(q string) string {
		inner := q[1 : len(q)-1]
		blank := []byte(strings.Repeat("_", len(inner)))
		if q[0] == '"' {
			for _, loc := range substRe.FindAllStringIndex(inner, -1) {
				copy(blank[loc[0]:loc[1]], inner[loc[0]:loc[1]])
			}
		}
		return q[:1] + string(blank) + q[len(q)-1:]
	})
}

// segment is one command of a shell line: its hidden text (hideText) and
// where it starts in the line.
type segment struct {
	hidden string
	start  int
}

func segments(command string) []segment {
	hidden := hideText(command)
	var out []segment
	start := 0
	for _, sep := range append(shellSepRe.FindAllStringIndex(hidden, -1), []int{len(hidden), len(hidden)}) {
		end := sep[0]
		if op := hidden[sep[0]:sep[1]]; op == "$(" || op == "`" {
			// The opener stays with the command before it: `cd $(…)` is a cd
			// to a target the hook cannot read, never a bare cd home.
			end = sep[1]
		}
		out = append(out, segment{hidden[start:end], start})
		start = sep[1]
	}
	return out
}

// runIndex is the segment that runs the cerne verb re matches, -1 when none.
func runIndex(segs []segment, re *regexp.Regexp) int {
	for i, s := range segs {
		seg := strings.TrimSpace(s.hidden)
		if re.MatchString(seg) && !helpFlagRe.MatchString(seg) {
			return i
		}
	}
	return -1
}

// runDir is the directory the cerne verb re matches runs in: cwd, moved by
// each cd before it and by its own --dir (F-0566). ok is false when a target
// cannot be read (a variable, a substitution, cd -): the backend alone decides.
func runDir(command, cwd string, re *regexp.Regexp) (dir string, ok bool) {
	segs := segments(command)
	i := runIndex(segs, re)
	dir = cwd
	for j := 0; j <= i; j++ {
		loc := cdRe.FindStringSubmatchIndex(segs[j].hidden)
		if j == i {
			loc = dirFlagRe.FindStringSubmatchIndex(segs[j].hidden)
		}
		if loc == nil {
			continue
		}
		target := "~" // a bare cd goes home
		if loc[2] >= 0 {
			target = command[segs[j].start+loc[2] : segs[j].start+loc[3]]
		}
		if dir, ok = moveDir(dir, target); !ok {
			return "", false
		}
	}
	return dir, true
}

// moveDir is dir after a cd to target, the target unquoted and ~ expanded.
func moveDir(dir, target string) (string, bool) {
	if n := len(target); n >= 2 && (target[0] == '"' || target[0] == '\'') && target[n-1] == target[0] {
		target = target[1 : n-1]
	}
	if target == "~" || strings.HasPrefix(target, "~/") {
		home, err := os.UserHomeDir()
		if err != nil {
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

// runsCerne reports whether a Bash command line actually RUNS the cerne verb
// re matches (`cerne work start`, `cerne handoff take`): it sits at the start
// of a command (after ; && || | & ) or a newline, or opening a $( ) or
// backtick substitution, B-0139; optional VAR=x prefixes), outside quotes
// but a substitution's, and is not a --help call. Quoted text is blanked first, so
// `echo "cerne work start"` and `git commit -m "... work start"` are
// mentions, not runs (F-0876).
func runsCerne(command string, re *regexp.Regexp) bool {
	return cerneRun(command, re) != ""
}

// dreamOtherRe is what makes a cerne dream something else than a pass: the
// collection or a subcommand, which may quote a "created (active)" line.
var dreamOtherRe = regexp.MustCompile(`\s(--ingest|pending|accept|reject|forget)(\s|=|$)`)

// dreamPassRun reports whether the line runs a dreaming pass.
func dreamPassRun(command string) bool {
	return slices.ContainsFunc(segments(command), func(s segment) bool {
		seg := strings.TrimSpace(s.hidden)
		return cerneDreamRe.MatchString(seg) && !dreamOtherRe.MatchString(seg) && !helpFlagRe.MatchString(seg)
	})
}

// shellExitRe is the status line Copilot appends to a shell tool's result.
var shellExitRe = regexp.MustCompile(`completed with exit code (\d+)>`)

// toolFailed reports a Bash call that failed: the word "Error" in its response
// (Claude Code and the others), or — Copilot, probed on 1.0.112, where a failed
// command still has result_type "success" — a non-zero exit code in
// text_result_for_llm, or a result_type other than success (F-0444).
func toolFailed(in hookInput) bool {
	if strings.Contains(string(in.ToolResponse), "Error") {
		return true
	}
	var r struct {
		Type string `json:"result_type"`
		Text string `json:"text_result_for_llm"`
	}
	if json.Unmarshal(in.ToolResult, &r) != nil {
		return false
	}
	if r.Type != "" && r.Type != "success" {
		return true
	}
	m := shellExitRe.FindStringSubmatch(r.Text)
	return m != nil && m[1] != "0"
}

// cerneRun is the first command of the line that runs the cerne verb re
// matches, as runsCerne decides it, with its quoted text hidden; "" when
// none. A line in the body of a heredoc is text, never a run (F-0566).
func cerneRun(command string, re *regexp.Regexp) string {
	segs := segments(command)
	if i := runIndex(segs, re); i >= 0 {
		return strings.TrimSpace(segs[i].hidden)
	}
	return ""
}

// bindWindow is how far back an effect the hook confirms may lie: Claude
// Code's Bash runs at most 10 minutes, and the payload carries no start time
// (F-0566).
const bindWindow = 15 * time.Minute

// inCall reports whether at falls within the call that just ended.
func inCall(at time.Time) bool {
	age := time.Since(at)
	return age > -time.Minute && age <= bindWindow
}

// createdInCall is the first id a created-line re finds in the response that
// the backend confirms as created within the call; "" when none (F-0566). A
// chain may print an older "created" line (a log) before the real one.
func createdInCall(re *regexp.Regexp, resp []byte, createdAt func(id string) (time.Time, error)) string {
	if ids := createdAllInCall(re, resp, createdAt); len(ids) > 0 {
		return ids[0]
	}
	return ""
}

// createdAllInCall is every distinct id a created-line re finds in the
// response that the backend confirms as created within the call, in output
// order: a loop that creates a batch of cards names them all (F-0634).
func createdAllInCall(re *regexp.Regexp, resp []byte, createdAt func(id string) (time.Time, error)) []string {
	var ids []string
	seen := map[string]bool{}
	for _, m := range re.FindAllSubmatch(resp, -1) {
		id := string(m[1])
		if seen[id] {
			continue
		}
		seen[id] = true
		if at, err := createdAt(id); err == nil && inCall(at) {
			ids = append(ids, id)
		}
	}
	return ids
}

// Unbound warnings: the minted id never reached the hook (F-0876; take F-0376).
const (
	unboundWorkStartFmt = "cerne: the work may have been created, but this session is NOT bound to it (%s): the output of `cerne work start` did not reach the hook intact (redirected or filtered). The Edit gate keeps denying until it is bound. Run the same `cerne work start` command again, flags included, alone as the whole Bash call (no pipe, redirect or chain): if this session opened that work it adopts it and creates nothing. When that refuses because the work has no recorded session, `cerne work start \"<description>\" --from W-…` takes the unbound work over in one step (check with `cerne work current <session-id>`)."
	ambiguousWorkStart  = "cerne: this session is NOT bound: the call may have opened more than one of its works (%s) and the hook cannot tell which one this call made. Run the same `cerne work start` command again, flags included, alone as the whole Bash call to bind one (it adopts the work of the same title), and close the extra ones with `cerne work done`."
	unboundTake         = "cerne: the handoff may have been taken, but this session is NOT bound to the new work (%s): the output of `cerne handoff take` did not reach the hook intact (redirected, filtered, or the command failed). The Edit gate keeps denying until it is bound. The take is done, so do not re-run it: find the new W- in `cerne work list` (it carries the origin's title) and run `cerne work start \"<description>\" --from W-…` alone, without a pipe, redirect or chain, so this session binds."
)

// bindLostOutput is the work a `work start`/`handoff take` call left whose
// created line never reached the hook (F-0642): the session's own work opened
// in the call that no other session holds, when exactly one; else a warning —
// the ids when several, the orphans of this machine when none belongs to the
// session. warn is false where the call is known to have failed on its own
// (an "Error" in a PostToolUse output). Returns the id to bind (or "") and the
// note ("" for none); a read error is silence (N-0021).
func bindLostOutput(cacheDir, repoDir, sess, agent, unbound string, warn bool) (id, note string) {
	since := time.Now().Add(-bindWindow)
	mine, err := app.SessionWorks(repoDir, sess, since)
	if err != nil {
		return "", ""
	}
	// Only an orphan binds: a work any key holds is never moved, and a key that
	// already holds a live work does not take a second one on a guess.
	var ids []string
	if _, held, err := app.CurrentBinding(cacheDir, repoDir, sess, agent); err == nil && !held {
		for _, w := range mine {
			if !app.BoundAnywhere(cacheDir, w.ID) {
				ids = append(ids, w.ID)
			}
		}
	}
	switch {
	case len(ids) == 1:
		return ids[0], ""
	case !warn:
		return "", ""
	case len(ids) > 1:
		return "", fmt.Sprintf(ambiguousWorkStart, strings.Join(ids, ", "))
	}
	if orphans, err := app.UnclaimedRecent(cacheDir, repoDir, sess, since); err == nil && len(orphans) > 0 {
		return "", fmt.Sprintf(unbound, strings.Join(orphans, ", "))
	}
	return "", ""
}

// runHookBindWork inspects a finished Bash call: when it was a successful
// `cerne work start` / `cerne feature start` / `cerne handoff take`, the
// minted (or started) id is bound to the session — to the (session, agent)
// key inside a subagent (F-0376) — so the work gate recognizes it. Silent
// no-op on anything else.
func runHookBindWork(cmd *cobra.Command, format string) {
	in, err := decodeHookInput(cmd.InOrStdin())
	if err != nil {
		return
	}
	if in.cursor() {
		format = "cursor" // F-0428: a Cursor payload, whatever the wrapper passed
	}
	// Gemini hands session/cwd through env (R-0036), like the gate.
	if format == "gemini" {
		if in.SessionID == "" {
			in.SessionID = os.Getenv("GEMINI_SESSION_ID")
		}
		if in.CWD == "" {
			if in.CWD = os.Getenv("GEMINI_CWD"); in.CWD == "" {
				in.CWD = os.Getenv("GEMINI_PROJECT_DIR")
			}
		}
	}
	if in.SessionID == "" {
		return
	}
	if copilotPluginYields(in.CWD) { // F-0626
		return
	}
	cfg, projDir, err := project.LoadConfig(in.CWD)
	if err != nil {
		return
	}
	cacheDir, err := project.CacheDir(cfg.ProjectID)
	if err != nil {
		return
	}
	repoDir, err := guardedRepoDir(cacheDir, cfg, projDir)
	if err != nil {
		return // F-0434: fail open, never through a foreign clone
	}
	if layerGate(cacheDir, in, format) { // F-0625
		return
	}
	// F-0527: dedup between .cursor/hooks.json and .claude/settings.json.
	if !claimCursorHookCall(cacheDir, "bind-work", in) {
		return
	}
	// F-0361: every Bash call is a sign of life for the session's binding.
	_ = app.TouchBinding(cacheDir, in.SessionID, in.AgentID)
	var ti struct {
		Command string `json:"command"`
	}
	_ = json.Unmarshal(in.ToolInput, &ti)
	if !strings.Contains(ti.Command, "cerne") {
		return
	}
	_ = app.SeeEnforceCommandAfter(cacheDir, projDir, in.SessionID, in.AgentID, ti.Command) // F-0754
	// The cost ledger trusts the delivering contract first: only a Claude Code
	// payload can be a claude-code bind, and only under its CLAUDECODE marker.
	// A Cursor payload is Cursor's, whatever the process env says (F-0513),
	// and a --format copilot payload is the Copilot CLI's (F-0629).
	harness := cost.CurrentHarness()
	switch {
	case in.cursor():
		harness = "cursor"
	case in.codex():
		harness = cost.HarnessCodex
	case format == "copilot":
		harness = cost.HarnessCopilot
	case format != "claude":
		harness = "other"
	}
	// F-0566: the text only filters; the backend confirms. A run moved to
	// another project (cd, --dir) is that project's business, never this
	// session's ledger; a target the hook cannot read leaves it to the backend.
	here := func(re *regexp.Regexp) bool {
		dir, ok := runDir(ti.Command, in.CWD, re)
		if !ok || dir == in.CWD || dir == filepath.Clean(in.CWD) {
			return true
		}
		other, _, err := project.LoadConfig(dir)
		return err == nil && other.ProjectID == cfg.ProjectID
	}
	workCreated := func(id string) (time.Time, error) {
		w, err := store.LoadWork(repoDir, id)
		return w.CreatedAt, err
	}
	// Everything the call has to tell the agent leaves in ONE envelope.
	var notes []string
	defer func() {
		if len(notes) > 0 {
			_ = writeToolContext(cmd, in, format, app.HookBind, strings.Join(notes, "\n\n"))
		}
	}()
	// F-0486: a card the session created records it as the card's opener — a
	// mark of its own, never a binding (a candidate is no live binding, and a
	// bind would move the session's cost to the new card). A chain that also
	// starts or takes something still binds below.
	if cerneRun(ti.Command, cerneCardNewRe) != "" && here(cerneCardNewRe) {
		cardCreated := func(id string) (time.Time, error) {
			f, err := store.LoadFeature(repoDir, id)
			return f.CreatedAt, err
		}
		born := createdAllInCall(cardCreatedRe, in.ToolResponse, cardCreated)
		for _, c := range born {
			if err := app.RecordMark(cacheDir, in.SessionID, in.AgentID, harness, c, app.RoleOpened); err != nil {
				fmt.Fprintf(cmd.ErrOrStderr(), "warning: card opener not recorded: %v\n", err)
			}
		}
		// F-0634: a card born with a seed spec, no tag or no capability is
		// told now, not only at the end of the turn. A read error is silence.
		if !project.CardBirthReminder(projDir) {
			born = nil
		}
		if lines, err := incompleteCards(repoDir, projDir, born); err == nil {
			for _, l := range lines {
				id, codes, _ := strings.Cut(l, " ")
				notes = append(notes, fmt.Sprintf("cerne: %s was born incomplete %s. A card is registered complete in the same act: write its spec now (cerne feature spec %s --file spec.md), tag it, link its capability, and run 'cerne feature approve %s --check' until only open clarifications remain — in this turn, before the next card.", id, codes, id, id))
			}
		}
	}
	// Only a command that RUNS the verb binds: one quoted in an echo, a prompt
	// or a commit message is a mention, even when another command of the line
	// prints what a start would ("in_development", "W-… created (active)";
	// B-0094).
	var id string
	// A failed call that reaches PostToolUse (Copilot, others) says "Error" and
	// is not told off; PostToolUseFailure is the failure itself, and the
	// backend decides (F-0642).
	warnLost := in.ToolFailure || !toolFailed(in)
	started := startedIDRe.FindString(cerneRun(ti.Command, cerneFeatureStartRe))
	switch {
	case runsCerne(ti.Command, cerneStartRe):
		// The W- id is minted by the command; it appears in the response, and
		// the backend holds it created within the call (F-0566). A call that
		// failed reaches here as PostToolUseFailure with the output in error
		// (F-0642); a lost output binds by the session's proof instead.
		if !here(cerneStartRe) {
			break
		}
		id = createdInCall(workCreatedRe, workAdoptedRe.ReplaceAll(in.ToolResponse, nil), workCreated)
		if id == "" {
			for _, m := range workAdoptedRe.FindAllSubmatch(in.ToolResponse, -1) {
				if adoptedBySession(cacheDir, repoDir, in.SessionID, string(m[1])) {
					id = string(m[1])
					break
				}
			}
		}
		if id == "" {
			var note string
			if id, note = bindLostOutput(cacheDir, repoDir, in.SessionID, in.AgentID, unboundWorkStartFmt, warnLost); note != "" {
				notes = append(notes, note)
			}
		}
	case runsCerne(ti.Command, cerneTakeRe):
		// The take prints "HO-… taken by … — W-… created (active) — …"; a
		// refused take prints no "(active)" and binds nothing (F-0376).
		if !here(cerneTakeRe) {
			break
		}
		if id = createdInCall(workCreatedRe, in.ToolResponse, workCreated); id == "" {
			var note string
			if id, note = bindLostOutput(cacheDir, repoDir, in.SessionID, in.AgentID, unboundTake, warnLost); note != "" {
				notes = append(notes, note)
			}
		}
	case started != "" && here(cerneFeatureStartRe):
		// The F-/E-/T- id is the argument of the run; bind only if the clone
		// confirms the transition happened in this call: in development, with
		// its feature.started inside the window. The output is not read: a
		// pipe may cut it (B-0002), and a refused start may cite the state
		// (F-0566).
		if f, err := store.LoadFeature(repoDir, started); err == nil && f.State == domain.StateInDevelopment {
			if at, err := app.LastStart(repoDir, started); err == nil && inCall(at) {
				id = started
			}
		}
	}
	// F-0731: a delegated pass opens a work for its cost and prints it in a line
	// of its own, which the arms above do not read. Last, so it never costs the other verbs of the call their
	// bind; only a work this session opened, and never over a live
	// registration — a subagent on a card stays on it.
	if id == "" && dreamPassRun(ti.Command) && here(cerneDreamRe) {
		if _, held, err := app.CurrentBinding(cacheDir, repoDir, in.SessionID, in.AgentID); err == nil && !held {
			for _, m := range dreamCarriesRe.FindAllSubmatch(in.ToolResponse, -1) {
				if adoptedBySession(cacheDir, repoDir, in.SessionID, string(m[1])) {
					id = string(m[1])
					break
				}
			}
		}
	}
	if id == "" {
		return
	}
	// Still exit 0 (fail-open), but a bind that cannot be recorded — e.g. a
	// dotted session id (F-0376) — must not vanish without a word.
	if err := app.BindSessionAgent(cacheDir, in.SessionID, in.AgentID, harness, id, earlierTurns(cacheDir, in, ti.Command, &notes)); err != nil {
		fmt.Fprintf(cmd.ErrOrStderr(), "warning: session binding not recorded: %v\n", err)
	}
}

const earlierElsewhere = "cerne: the earlier turns were not included: this session also counts in another cerne project, and this one cannot tell which turns are that one's. The work counts from this turn."

// earlierTurns is whether this bind takes the session's earlier turns (B-0191):
// the call asked, and no other project's ledger names the session.
func earlierTurns(cacheDir string, in hookInput, command string, notes *[]string) bool {
	if in.AgentID != "" || !asksEarlierTurns(command) {
		return false
	}
	if cost.NamedElsewhere(cacheDir, in.SessionID) {
		*notes = append(*notes, earlierElsewhere)
		return false
	}
	return true
}

// asksEarlierTurns reports whether the line's `work start` carries
// --earlier-turns (B-0191), read as the shell splits it: a quoted flag counts,
// a title or a comment that cites it does not.
// ponytail: the segment comes from hideText, which does not know escaped quotes;
// a title with them and a separator fails closed.
func asksEarlierTurns(command string) bool {
	command = strings.ReplaceAll(command, "\\\n", " ") // a continued line
	segs := segments(command)
	i := runIndex(segs, cerneStartRe)
	if i < 0 {
		return false
	}
	argv, _, err := server.ShellSplit(command[segs[i].start:][:len(segs[i].hidden)])
	if err != nil {
		return false
	}
	asked := false
	for _, word := range argv {
		word, _, _ = strings.Cut(word, ">") // a redirection glued to it
		if name, value, has := strings.Cut(word, "="); name == "--earlier-turns" {
			if !has {
				value = "true"
			}
			asked, _ = strconv.ParseBool(value) // what cobra takes; the last one wins
		}
	}
	return asked
}

func newHookWorkGateCmd() *cobra.Command {
	var format string
	cmd := &cobra.Command{
		Use:    "work-gate",
		Short:  "PreToolUse plumbing: deny Edit/Write in a session with no live registration (F-0151)",
		Hidden: true,
		Args:   cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			runHookWorkGate(cmd, format)
			return nil
		},
	}
	cmd.Flags().StringVar(&format, "format", "claude", "deny envelope: claude|codex|cursor|gemini|copilot|droid (F-0174)")
	return cmd
}

// gateDeny is the PreToolUse decision envelope Claude Code expects — and,
// documented identical, Codex (R-0035).
type gateDeny struct {
	HookSpecificOutput struct {
		HookEventName            string `json:"hookEventName"`
		PermissionDecision       string `json:"permissionDecision"`
		PermissionDecisionReason string `json:"permissionDecisionReason"`
	} `json:"hookSpecificOutput"`
}

// cursorGateDeny is Cursor's native preToolUse permission envelope (R-0037).
type cursorGateDeny struct {
	Permission   string `json:"permission"`
	AgentMessage string `json:"agent_message"`
}

// copilotGateDeny is Copilot's PreToolUse decision: top-level fields, not the
// nested hookSpecificOutput of Claude Code (F-0444).
type copilotGateDeny struct {
	PermissionDecision       string `json:"permissionDecision"`
	PermissionDecisionReason string `json:"permissionDecisionReason"`
}

// geminiGateDeny is Gemini's BeforeTool decision envelope (R-0036).
type geminiGateDeny struct {
	Decision string `json:"decision"`
	Reason   string `json:"reason"`
}

// runHookWorkGate evaluates one Edit/Write call. Every early return is an
// allow (no output); only a project file in an unbound session prints the
// deny decision, in the envelope of the requested provider format.
func runHookWorkGate(cmd *cobra.Command, format string) {
	in, err := decodeHookInput(cmd.InOrStdin())
	if err != nil {
		return
	}
	if in.cursor() {
		format = "cursor" // F-0428: a Cursor payload, whatever the wrapper passed
	}
	// Gemini's hook runtime hands session/cwd through env, not the payload
	// (R-0036: GEMINI_SESSION_ID, GEMINI_CWD/GEMINI_PROJECT_DIR).
	if format == "gemini" {
		if in.SessionID == "" {
			in.SessionID = os.Getenv("GEMINI_SESSION_ID")
		}
		if in.CWD == "" {
			if in.CWD = os.Getenv("GEMINI_CWD"); in.CWD == "" {
				in.CWD = os.Getenv("GEMINI_PROJECT_DIR")
			}
		}
	}
	if format == "copilot" && in.CWD == "" { // F-0444: project dir from the host env, then the process cwd
		in.CWD = os.Getenv("COPILOT_PROJECT_DIR")
	}
	if format == "copilot" && !copilotMayEdit(in.ToolName) {
		return // the matcher of a camelCase entry may be ignored: a view has a path too (F-0625)
	}
	if copilotPluginYields(in.CWD) { // F-0626
		return
	}
	cfg, projDir, err := project.LoadConfig(in.CWD)
	if err != nil {
		return
	}
	cacheDir, err := project.CacheDir(cfg.ProjectID)
	if err != nil {
		return
	}
	if layerGate(cacheDir, in, format) { // F-0625
		return
	}
	// F-0527: dedup between .cursor/hooks.json and .claude/settings.json.
	if !claimCursorHookCall(cacheDir, "work-gate", in) {
		return
	}
	repoDir, err := guardedRepoDir(cacheDir, cfg, projDir)
	if err != nil { // F-0434: fail-open, but an enabled gate says it did not check (B-0122)
		if cfg.Gates.WorkGateEnabled() {
			warnGateUnchecked(cmd, format, err)
		}
		return
	}
	_ = app.TouchBinding(cacheDir, in.SessionID, in.AgentID) // F-0361: sign of life
	paths := editedPaths(in.ToolInput)
	for i, p := range paths { // Copilot's patch paths are relative to its cwd
		if !filepath.IsAbs(p) {
			base := in.CWD
			if base == "" {
				base, _ = os.Getwd()
			}
			paths[i] = filepath.Join(base, p) // never left relative
		}
	}
	var rels []string // F-0754: who writes a mark is not who checks it
	for _, p := range paths {
		if rel, err := filepath.Rel(realPath(projDir), realPath(p)); err == nil {
			rels = append(rels, filepath.ToSlash(rel))
		}
	}
	_ = app.SeeEnforceEdit(cacheDir, projDir, in.SessionID, in.AgentID, rels, in.ToolInput)
	// F-0540: before the work-gate toggle, a new Superpowers spec/plan file is
	// sent to cerne whether or not the gate is on.
	if reason := superpowersRedirect(projDir, paths); reason != "" {
		if err := encodeDeny(cmd.OutOrStdout(), format, reason); err != nil {
			fmt.Fprintln(cmd.ErrOrStderr(), err)
		} else {
			recordHook(in.CWD, in, format, app.HookRecord{Hook: app.HookGate, Event: "PreToolUse", Bytes: len(reason)}) // F-0668
		}
		return
	}
	first := ""
	if len(paths) > 0 {
		first = paths[0]
	}
	if !cfg.Gates.WorkGateEnabled() || first == "" {
		injectGateNotes(cmd, in, format, cacheDir, repoDir, projDir, first)
		return
	}
	allow, reason := true, ""
	for _, p := range paths {
		var r string
		if allow, r = app.WorkGateCheck(cacheDir, repoDir, projDir, in.SessionID, in.AgentID, p, cfg.Gates.WorkGateAllow); !allow {
			reason = r
			break
		} else if r != "" {
			reason = r
		}
	}
	if allow {
		if reason != "" { // allowed by fail-open: say why on stderr (F-0376)
			fmt.Fprintln(cmd.ErrOrStderr(), "warning: "+reason)
		}
		injectGateNotes(cmd, in, format, cacheDir, repoDir, projDir, first)
		return
	}
	// F-0170: the deny message is also a teaching moment — append the
	// project's own pointer (e.g. its convention catalog) when configured.
	if hint := cfg.Gates.WorkGateHint; hint != "" {
		reason += " — " + hint
	}
	if err := encodeDeny(cmd.OutOrStdout(), format, reason); err != nil {
		fmt.Fprintln(cmd.ErrOrStderr(), err)
	} else {
		recordHook(in.CWD, in, format, app.HookRecord{Hook: app.HookGate, Event: "PreToolUse", Bytes: len(reason)}) // F-0668
	}
}

// warnGateUnchecked tells that the work gate let an edit through without
// checking it (B-0122): on stderr for the person and, where the harness reads
// a PreToolUse context (the formats injectGateNotes serves), to the agent.
func warnGateUnchecked(cmd *cobra.Command, format string, cause error) {
	msg := "cerne work gate not checked — this edit and the next are allowed until it is fixed: " + cause.Error()
	fmt.Fprintln(cmd.ErrOrStderr(), "warning: "+msg)
	if format != "claude" && format != "codex" || os.Getenv("COPILOT_CLI") == "1" {
		return
	}
	var c sessionContext
	c.HookSpecificOutput.HookEventName = "PreToolUse"
	c.HookSpecificOutput.AdditionalContext = msg
	_ = json.NewEncoder(cmd.OutOrStdout()).Encode(c)
}

// encodeDeny writes the pre-tool deny decision in the envelope of format.
func encodeDeny(w io.Writer, format, reason string) error {
	var payload any
	switch format {
	case "cursor":
		payload = cursorGateDeny{Permission: "deny", AgentMessage: reason}
	case "gemini":
		payload = geminiGateDeny{Decision: "deny", Reason: reason}
	case "copilot":
		payload = copilotGateDeny{PermissionDecision: "deny", PermissionDecisionReason: reason}
	default: // claude and codex share the envelope (R-0035)
		var d gateDeny
		d.HookSpecificOutput.HookEventName = "PreToolUse"
		d.HookSpecificOutput.PermissionDecision = "deny"
		d.HookSpecificOutput.PermissionDecisionReason = reason
		payload = d
	}
	return json.NewEncoder(w).Encode(payload)
}

// patchFileRe matches the file lines of an apply_patch text.
var patchFileRe = regexp.MustCompile(`(?m)^\*\*\* (?:(?:Add|Update|Delete) File|Move to): (.+?)\s*$`)

// editedPaths lists the files an edit tool call targets: file_path, or path
// (Copilot's own arguments), or the files an apply_patch text names — the
// whole tool_input on Copilot (probed, F-0444), tool_input.command on Codex
// (seen live, F-0457), any key on Droid's ApplyPatch (undocumented, F-0569).
func editedPaths(toolInput json.RawMessage) []string {
	var obj struct {
		FilePath string `json:"file_path"`
		Path     string `json:"path"`
		Command  string `json:"command"`
	}
	var patch string
	if json.Unmarshal(toolInput, &obj) == nil {
		if obj.FilePath != "" {
			return []string{obj.FilePath}
		}
		if obj.Path != "" {
			return []string{obj.Path}
		}
		if patch = obj.Command; !isPatch(patch) {
			if patch = patchField(toolInput); patch == "" {
				return nil
			}
		}
	} else if json.Unmarshal(toolInput, &patch) != nil {
		return nil
	}
	var out []string
	for _, m := range patchFileRe.FindAllStringSubmatch(patch, -1) {
		out = append(out, m[1])
	}
	return out
}

// patchField returns the apply_patch text held under any key of a tool input
// object, or "".
func patchField(toolInput json.RawMessage) string {
	var m map[string]any
	_ = json.Unmarshal(toolInput, &m)
	for _, v := range m {
		if s, ok := v.(string); ok && isPatch(s) {
			return s
		}
	}
	return ""
}

// isPatch reports whether text is an apply_patch body, never a shell command.
func isPatch(text string) bool {
	return strings.HasPrefix(strings.TrimSpace(text), "*** Begin Patch")
}

// injectGateNotes delivers, on an allowed edit, the session's card notices
// (F-0504) and the notes citing the edited file (F-0366): the instant a known
// gotcha matters. PreToolUse additionalContext is documented for Claude Code
// (R-0034) and Codex shares the envelope (R-0035); Cursor and Gemini document
// no context on an allowed preToolUse, so they get none. Fail-open: any error
// is silence.
func injectGateNotes(cmd *cobra.Command, in hookInput, format, cacheDir, repoDir, projDir, filePath string) {
	// The Copilot CLI also runs these .claude hooks (COPILOT_CLI=1) and ignores
	// their output: taking the notices or marking the notes seen here would
	// silence its own post-tool hook, the one it documents (F-0457, B-0054).
	if format != "claude" && format != "codex" || copilotRunsClaudeHooks() {
		return
	}
	notes, ids := notesOnEditBlock(cacheDir, repoDir, projDir, in.SessionID, filePath, "")
	block := noticesThen(cacheDir, in.SessionID, in.AgentID, notes)
	if block == "" {
		return
	}
	var c sessionContext
	c.HookSpecificOutput.HookEventName = "PreToolUse"
	c.HookSpecificOutput.AdditionalContext = block
	if json.NewEncoder(cmd.OutOrStdout()).Encode(c) == nil {
		recordHook(in.CWD, in, format, app.HookRecord{Hook: app.HookGate, Event: "PreToolUse", Bytes: len(block), Notes: ids}) // F-0668
	}
}

// notesBudget is the hard deadline of the notes lookup: a busy index or a slow
// listing must never hold an edit (F-0366).
const notesBudget = 150 * time.Millisecond

// notesOnEditBlock lists up to 3 not-yet-shown active notes citing or
// declaring filePath (suffix marks an edit already made, F-0457), or "" (no
// setting, no file inside the repo, no index, no match, any failure).
func notesOnEditBlock(cacheDir, repoDir, projDir, sess, filePath, suffix string) (string, []string) {
	if filePath == "" {
		return "", nil
	}
	abs := filePath
	if !filepath.IsAbs(abs) {
		abs = filepath.Join(projDir, abs)
	}
	rel, err := filepath.Rel(realPath(projDir), realPath(abs))
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return "", nil
	}
	rel = filepath.ToSlash(rel)
	// The caveats first (F-0699), whatever the notes switch says.
	caveats := caveatsBlock(cacheDir, sess, suffix, func(ctx context.Context) ([]store.Caveat, error) {
		return app.CaveatsForPath(ctx, cacheDir, repoDir, rel)
	})
	if !project.NotesOnEdit(projDir) {
		return caveats, nil
	}
	notes, ids := pathNotesBlock(cacheDir, repoDir, projDir, sess, rel, suffix)
	return joinBlocks(caveats, notes), ids
}

// pathNotesBlock is the notes block of notesOnEditBlock for the repo-relative
// path rel.
func pathNotesBlock(cacheDir, repoDir, projDir, sess, rel, suffix string) (string, []string) {
	if _, err := os.Stat(filepath.Join(cacheDir, "index.db")); err != nil {
		return "", nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), notesBudget)
	defer cancel()
	notes, err := app.NotesForPath(ctx, cacheDir, repoDir, rel, app.UniqueNames(ctx, projDir))
	if err != nil || ctx.Err() != nil {
		return "", nil
	}
	seen := app.SeenNotes(cacheDir, sess)
	var fresh []app.PathNote
	for _, n := range notes {
		if !seen[n.ID] {
			fresh = append(fresh, n)
		}
	}
	if len(fresh) == 0 {
		return "", nil
	}
	// The held ones leave the whole list, so the count of the rest has none of
	// them (F-0815).
	id := func(n app.PathNote) string { return n.ID }
	held := heldNotes(cacheDir, repoDir, sess, rel, itemsOf(notes, id))
	out := func(n app.PathNote) bool { return held[n.ID] }
	notes, fresh = slices.DeleteFunc(notes, out), slices.DeleteFunc(fresh, out)
	fresh = uncovered(cacheDir, repoDir, projDir, fresh, id)
	if len(fresh) == 0 {
		return "", nil
	}
	shown := firstThree(repoDir, fresh, func(n app.PathNote) string { return n.ID }, func(c string) bool {
		p, ok := strings.CutPrefix(c, "path:")
		return ok && domain.PathTriggerScore("edit:"+p, rel) > 0 // the file, or a folder it is in
	})
	var ids []string
	for _, n := range shown {
		ids = append(ids, n.ID)
	}
	// No usable session id: dedup is impossible, and the same notes on every
	// edit are worse than silence.
	if app.MarkNotesSeen(cacheDir, sess, ids) != nil {
		return "", nil
	}
	app.RecordNoteDeliveries(cacheDir, time.Now(), app.DeliveryEdit, rel, sess, ids)
	mark := project.UnreviewedMark(projDir)
	var b strings.Builder
	fmt.Fprintf(&b, "cerne notes on %s%s:", rel, suffix)
	for _, n := range shown {
		b.WriteString(noteLine(n.ID, n.Title, n.Gist, n.Unreviewed && mark))
	}
	// Same basis as `note list --path`: every match beyond the ones listed here.
	if rest := len(notes) - len(shown); rest > 0 {
		fmt.Fprintf(&b, "\n(+%d: cerne note list --path %s)", rest, shellArg(rel))
	}
	return b.String(), ids
}

// flatTitle flattens a title so it cannot break the block's line structure.
func flatTitle(s string) string {
	return strings.Join(strings.Fields(s), " ")
}

// noteLine is one note of a hook block: "\n- <id> — <title>", plus, when the
// note has a gist (F-0459), "\n  <gist>" — flattened and capped again, since
// the entity may have been edited by hand in the clone.
func noteLine(id, title, gist string, unreviewed bool) string {
	line := "\n- " + id + " — " + flatTitle(title)
	if unreviewed {
		line += app.UnreviewedMark // F-0622
	}
	if g := flatTitle(gist); g != "" {
		line += "\n  " + capRunes(g, domain.GistMax)
	}
	return line
}

// capRunes cuts s to n runes, with an ellipsis when it was longer.
func capRunes(s string, n int) string {
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	return string(r[:n-1]) + "…"
}

// realPath resolves symlinks (macOS /var vs /private/var) even for a path that
// does not exist yet, by resolving its nearest existing ancestor.
func realPath(p string) string {
	if r, err := filepath.EvalSymlinks(p); err == nil {
		return r
	}
	if d := filepath.Dir(p); d != p {
		return filepath.Join(realPath(d), filepath.Base(p))
	}
	return p
}

// adoptedBySession confirms the line "W-… adopted (active)" of a `work start`
// that ran: the work is active, its work.started names this session, and no
// other session holds it (F-0642 crit. 8).
func adoptedBySession(cacheDir, repoDir, sess, id string) bool {
	w, err := store.LoadWork(repoDir, id)
	if err != nil || w.State != domain.WorkActive {
		return false
	}
	owner, err := app.StartedSession(repoDir, id)
	return err == nil && owner == sess && !app.BoundToOtherSession(cacheDir, id, sess)
}
