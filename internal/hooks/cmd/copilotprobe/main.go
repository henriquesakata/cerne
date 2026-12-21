// Command copilotprobe is the Go half of scripts/copilot-probe.sh (F-0631):
// it merges capture hooks into a probe fixture, collects what a live Copilot
// session left there into test fixtures and the probe matrix, and validates
// the matrix. It lives outside the cerne binary and imports only
// internal/hooks.
//
// The probe never dumps the environment: a capture may hold only the names in
// envAllowed. The events.jsonl of a session is not a contract (R-0230), so it
// is read by named field and a missing field means "not seen", never
// "verified".
package main

import (
	"bufio"
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/henriquesakata/cerne/internal/hooks"
)

var errUsage = errors.New("bad usage")

func main() { os.Exit(run(os.Args[1:], os.Stdout, os.Stderr)) }

const (
	usage       = "usage: copilotprobe hooks|collect|validate|codex ..."
	probesRel   = "internal/hooks/copilot_probes.json"
	codexRel    = "internal/hooks/codex_probes.json"
	fixturesRel = "internal/cli/testdata/copilot"
)

func run(args []string, stdout, stderr io.Writer) int {
	if len(args) == 0 {
		fmt.Fprintln(stderr, usage)
		return 2
	}
	fs := flag.NewFlagSet(args[0], flag.ContinueOnError)
	fs.SetOutput(stderr)
	surface := fs.String("surface", "", "cli, vscode, app or cloud")
	dir := fs.String("dir", "", "probe fixture directory")
	repo := fs.String("repo", ".", "cerne repository root")
	capture := fs.String("capture", "", "absolute path of capture.sh")
	cerneBin := fs.String("cerne", "", "cerne binary the codex probe runs")
	live := fs.Bool("live-model", false, "codex: use the account's model instead of the scripted endpoint")
	keep := fs.Bool("keep", false, "codex: keep the probe folder")
	provider := fs.String("provider", "copilot", "copilot or codex (validate)")
	date := fs.String("date", "", "run date, YYYY-MM-DD (default today, UTC)")
	var do func() error
	switch args[0] {
	case "hooks":
		do = func() error { return cmdHooks(*surface, *dir, *capture) }
	case "collect":
		do = func() error {
			d := *date
			if d == "" {
				d = time.Now().UTC().Format("2006-01-02")
			}
			return cmdCollect(stdout, *surface, *dir, *repo, d)
		}
	case "codex":
		do = func() error {
			return cmdCodex(stdout, codexOpts{surface: *surface, dir: *dir, repo: *repo, cerne: *cerneBin, date: *date, live: *live, keep: *keep})
		}
	case "validate":
		do = func() error { return cmdValidate(*provider, *repo) }
	default:
		fmt.Fprintln(stderr, usage)
		return 2
	}
	if err := fs.Parse(args[1:]); err != nil {
		return 2
	}
	if args[0] != "validate" && (*surface == "" || *dir == "" && args[0] != "codex") || args[0] == "hooks" && *capture == "" {
		fmt.Fprintln(stderr, usage)
		return 2
	}
	if err := do(); err != nil {
		if errors.Is(err, errUsage) {
			fmt.Fprintln(stderr, usage)
			return 2
		}
		fmt.Fprintln(stderr, "copilotprobe:", err)
		return 1
	}
	return 0
}

// ───────────────────────────── hooks ─────────────────────────────

// probeEvents are the events R-0225 documents, plus the two the app showed.
var probeEvents = []string{
	"sessionStart", "sessionEnd", "userPromptSubmitted", "userPromptTransformed",
	"preToolUse", "postToolUse", "postToolUseFailure", "preMcpToolCall", "errorOccurred",
	"agentStop", "subagentStart", "subagentStop", "preCompact", "notification", "permissionRequest",
}

// pascalAlias holds the PascalCase aliases that are not the camelCase name
// with a capital letter.
var pascalAlias = map[string]string{"userPromptSubmitted": "UserPromptSubmit", "agentStop": "Stop"}

// eventTokens returns every event as written in a hook file, with the token
// capture.sh files its stdin under: camel-<name> and pascal-<Name>.
func eventTokens() (names, tokens []string) {
	for _, e := range probeEvents {
		p := pascalAlias[e]
		if p == "" {
			p = strings.ToUpper(e[:1]) + e[1:]
		}
		names = append(names, e, p)
		tokens = append(tokens, "camel-"+e, "pascal-"+p)
	}
	return
}

// hookSource is one place Copilot may read hooks from (criterion 1a).
type hookSource struct {
	id     string
	rel    string // relative to the fixture
	claude bool   // Claude settings format (hooks[].command) instead of Copilot's (bash)
}

var fixtureSources = []hookSource{
	{"github-hooks", ".github/hooks/probe.json", false},
	{"github-settings", ".github/copilot/settings.json", false},
	{"claude-settings", ".claude/settings.json", true},
	{"claude-local", ".claude/settings.local.json", true},
	{"plugin", "probe-plugin/hooks.json", false},
}

const homeHooksID = "home-hooks"

func cmdHooks(surface, dir, capture string) error {
	dir, err := filepath.Abs(dir)
	if err != nil {
		return err
	}
	for _, s := range fixtureSources {
		if err := mergeHooks(filepath.Join(dir, filepath.FromSlash(s.rel)), s, dir, capture); err != nil {
			return err
		}
	}
	// ponytail: the plugin manifest is a guess at the Copilot plugin format;
	// the checklist has the owner install it and records not_run if it fails.
	if err := os.WriteFile(filepath.Join(dir, "probe-plugin", "plugin.json"), []byte("{\n  \"name\": \"cerne-probe\",\n  \"version\": \"0.0.1\",\n  \"description\": \"cerne live probe capture hooks\"\n}\n"), 0o644); err != nil {
		return err
	}
	if surface != "app" && surface != "vscode" {
		return nil
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return err
	}
	outside := filepath.Join(home, ".copilot", "hooks", "cerne-probe.json")
	if err := mergeHooks(outside, hookSource{id: homeHooksID}, dir, capture); err != nil {
		return err
	}
	raw, err := os.ReadFile(outside)
	if err != nil {
		return err
	}
	sum := sha256.Sum256(raw)
	return os.WriteFile(filepath.Join(dir, ".probe-outside"), []byte(hex.EncodeToString(sum[:])+"  "+outside+"\n"), 0o644)
}

// mergeHooks adds one capture hook per event spelling to the hook file at
// path, keeping everything already there (the cerne hooks included). Running
// it twice adds nothing.
func mergeHooks(path string, s hookSource, dir, capture string) error {
	doc := map[string]any{}
	if raw, err := os.ReadFile(path); err == nil {
		if err := json.Unmarshal(raw, &doc); err != nil {
			return fmt.Errorf("%s is not JSON: %w", path, err)
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return err
	}
	if !s.claude && s.id != "github-settings" && doc["version"] == nil {
		doc["version"] = 1
	}
	hs, _ := doc["hooks"].(map[string]any)
	if hs == nil {
		hs = map[string]any{}
	}
	names, tokens := eventTokens()
	for i, name := range names {
		cmd := fmt.Sprintf("PROBE_DIR='%s' sh '%s' %s %s", dir, capture, s.id, tokens[i])
		arr, _ := hs[name].([]any)
		if hasCommand(arr, cmd) {
			continue
		}
		if s.claude {
			hs[name] = append(arr, map[string]any{"hooks": []any{map[string]any{"type": "command", "command": cmd}}})
		} else {
			hs[name] = append(arr, map[string]any{"type": "command", "bash": cmd})
		}
	}
	doc["hooks"] = hs
	return writeJSON(path, doc)
}

func hasCommand(arr []any, cmd string) bool {
	raw, _ := json.Marshal(arr)
	want, _ := json.Marshal(cmd)
	return bytes.Contains(raw, want)
}

func writeJSON(path string, v any) error {
	var b bytes.Buffer
	enc := json.NewEncoder(&b)
	enc.SetEscapeHTML(false)
	enc.SetIndent("", "  ")
	if err := enc.Encode(v); err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	return os.WriteFile(path, b.Bytes(), 0o644)
}

// ──────────────────────────── validate ───────────────────────────

func cmdValidate(provider, repo string) error {
	rel, prov := probesRel, hooks.ProviderCopilot
	if provider == "codex" {
		rel, prov = codexRel, hooks.ProviderCodex
	} else if provider != "copilot" {
		return errUsage
	}
	raw, err := os.ReadFile(filepath.Join(repo, rel))
	if err != nil {
		return err
	}
	ps, err := hooks.ParseProbes(raw)
	if err != nil {
		return err
	}
	if err := hooks.ValidateProbes(prov, ps, hooks.ParityRows(), repo); err != nil {
		return err
	}
	if prov == hooks.ProviderCodex {
		return hooks.CheckCodexColumn(ps, hooks.ParityRows())
	}
	return nil
}

// ──────────────────────────── collect ────────────────────────────

// envAllowed is the closed list of environment names a capture may hold
// (F-0631 criterion 1c). Anything else could be a secret.
var envAllowed = map[string]bool{
	"COPILOT_CLI": true, "COPILOT_HOOK_DIR": true, "COPILOT_PROJECT_DIR": true, "COPILOT_HOOK_DEPTH": true,
	"COPILOT_AGENT_SESSION_ID": true, "AI_AGENT": true, "CLAUDECODE": true, "CERNE_ACTOR": true, "CERNE_PROVIDER": true,
}

var sourceIDs = []string{"github-hooks", "github-settings", "claude-settings", "claude-local", homeHooksID, "plugin"}

// Capabilities (parity rows) the collector can prove on its own.
const (
	capBoard   = "Live board at session start"
	capGate    = "Work gate (deny unregistered edits)"
	capStop    = "Stop closeout"
	capChannel = "Project channel mid-session (F-0325, B-0054)"
)

type effect struct {
	Seen string `json:"seen"`
}

type capture struct {
	source, token, name string // name: file name in the fixture capture dir
	n                   int
	raw                 []byte
}

var captureName = regexp.MustCompile(`^(.+)-(\d+)\.json$`)
var nonceRe = regexp.MustCompile(`PROBE-[A-Za-z0-9_-]+`)
var versionRe = regexp.MustCompile(`\d+\.\d+\.\d+[0-9A-Za-z.+-]*`)

func cmdCollect(stdout io.Writer, surface, dir, repo, date string) error {
	if !strings.Contains(" cli vscode app cloud ", " "+surface+" ") {
		return fmt.Errorf("unknown surface %q (cli, vscode, app or cloud)", surface)
	}
	dir, err := filepath.Abs(dir)
	if err != nil {
		return err
	}
	if repo, err = filepath.Abs(repo); err != nil {
		return err
	}
	home, _ := os.UserHomeDir()
	norm := newNormalizer(dir, home)

	caps, err := readCaptures(dir)
	if err != nil {
		return err
	}
	session := readSession(surface, dir)
	for _, c := range caps {
		var in struct {
			CWD string `json:"cwd"`
		}
		if json.Unmarshal(c.raw, &in) == nil {
			norm.worktree(in.CWD)
		}
	}
	for _, e := range session.events {
		if e.Type == "session.start" {
			ctx, _ := e.Data["context"].(map[string]any)
			norm.worktree(str(ctx, "cwd"))
		}
	}
	envs, err := readEnvs(dir, norm)
	if err != nil {
		return err
	}
	checklist, _ := os.ReadFile(filepath.Join(dir, "checklist.md"))
	manual := parseResults(string(checklist))

	version, err := resolveVersion(surface, dir, date, string(checklist), session)
	if err != nil {
		return err
	}
	fmt.Fprintf(stdout, "%s %s\n", surface, version)

	fxRel := filepath.ToSlash(filepath.Join(fixturesRel, surface+"-"+safeName(version)))
	cells, effects := measure(surface, caps, session, manual, string(checklist), fxRel)
	if surface == "cloud" {
		if id := firstMatch(`(?mi)^\W*Session:[ \t]*(\S+)`, string(checklist)); id != "" {
			for k, c := range cells {
				c.Note = strings.TrimSpace(c.Note + " (agent session " + id + ")")
				cells[k] = c
			}
		}
	}
	probe := hooks.ProbeRun{
		Surface: surface, SurfaceVersion: version, Date: date,
		CerneVersion: readTrim(filepath.Join(dir, "cerne-version.txt"), "unknown"),
		Plan:         readTrim(filepath.Join(dir, "plan.txt"), "unknown"),
		Cells:        cells,
	}

	// Build every output in memory first: a leak or a bad matrix writes nothing.
	files := map[string][]byte{}
	for _, c := range caps {
		if c.n != firstN(caps, c.source, c.token) {
			continue
		}
		out, err := norm.json(c.raw)
		if err != nil {
			out = norm.text(c.raw)
		}
		files[c.token+"."+c.source+".json"] = out
	}
	for where, kv := range envs {
		raw, _ := json.MarshalIndent(kv, "", "  ")
		files[filepath.Join("env", where+".json")] = append(raw, '\n')
	}
	if wt, err := os.ReadFile(filepath.Join(dir, "captures", "worktree.txt")); err == nil {
		files["worktree.txt"] = norm.text(wt)
	}
	if len(checklist) > 0 {
		files["checklist.md"] = norm.text(checklist)
	}
	// effects.json quotes the model's replies, which can name a path of the
	// fixture or of the HOME: it is normalized like every other file.
	eff, _ := json.MarshalIndent(effects, "", "  ")
	files["effects.json"] = norm.text(append(eff, '\n'))
	for name, b := range files {
		if err := norm.leak(name, b); err != nil {
			return err
		}
	}

	var ps []hooks.ProbeRun
	if raw, err := os.ReadFile(filepath.Join(repo, probesRel)); err == nil {
		if ps, err = hooks.ParseProbes(raw); err != nil {
			return err
		}
	}
	ps = hooks.MergeProbe(ps, probe)
	for k, c := range cells {
		if c.State != "verified" && c.Evidence == "" {
			c.Evidence = fxRel + "/effects.json"
			cells[k] = c
		}
	}
	fxDir := filepath.Join(repo, filepath.FromSlash(fxRel))
	if err := os.RemoveAll(fxDir); err != nil {
		return err
	}
	for name, b := range files {
		p := filepath.Join(fxDir, name)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			return err
		}
		if err := os.WriteFile(p, b, 0o644); err != nil {
			return err
		}
	}
	if err := hooks.ValidateProbes(hooks.ProviderCopilot, ps, hooks.ParityRows(), repo); err != nil {
		return err
	}
	if err := writeJSON(filepath.Join(repo, probesRel), ps); err != nil {
		return err
	}

	keys := make([]string, 0, len(cells))
	failed := 0
	for k := range cells {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		if c := cells[k]; c.State != "verified" {
			fmt.Fprintf(stdout, "%-9s %s: %s\n", c.State, k, c.Note)
			if c.State == "failed" {
				failed++
			}
		}
	}
	fmt.Fprintf(stdout, "%d cells, %d failed; fixtures in %s\n", len(cells), failed, fxRel)
	if failed > 0 {
		return fmt.Errorf("%d cell(s) failed on %s", failed, surface)
	}
	return nil
}

func firstN(caps []capture, source, token string) int {
	first := -1
	for _, c := range caps {
		if c.source == source && c.token == token && (first < 0 || c.n < first) {
			first = c.n
		}
	}
	return first
}

func readTrim(path, fallback string) string {
	b, err := os.ReadFile(path)
	if s := strings.TrimSpace(string(b)); err == nil && s != "" {
		return s
	}
	return fallback
}

func firstMatch(re, s string) string {
	if m := regexp.MustCompile(re).FindStringSubmatch(s); m != nil {
		return m[1]
	}
	return ""
}

var unsafeName = regexp.MustCompile(`[^A-Za-z0-9._+-]`)

func safeName(s string) string { return unsafeName.ReplaceAllString(s, "-") }

func readCaptures(dir string) ([]capture, error) {
	var out []capture
	for _, id := range sourceIDs {
		ents, err := os.ReadDir(filepath.Join(dir, "captures", id))
		if err != nil {
			continue
		}
		for _, e := range ents {
			m := captureName.FindStringSubmatch(e.Name())
			if m == nil {
				continue
			}
			raw, err := os.ReadFile(filepath.Join(dir, "captures", id, e.Name()))
			if err != nil {
				return nil, err
			}
			var n int
			fmt.Sscanf(m[2], "%d", &n)
			token := m[1]
			if token == "camel-agentStop" && hasParentAgent(raw) {
				token = "camel-agentStop-subagent"
			}
			out = append(out, capture{source: id, token: token, name: e.Name(), n: n, raw: raw})
		}
	}
	return out, nil
}

// hasParentAgent reports whether a camelCase payload came from inside a
// subagent: only there does parentAgentId carry a value.
func hasParentAgent(raw []byte) bool {
	var in struct {
		Parent string `json:"parentAgentId"`
	}
	return json.Unmarshal(raw, &in) == nil && in.Parent != ""
}

// readEnvs reads captures/env/<where>.env; a name outside envAllowed fails
// with the file and line, never the value.
func readEnvs(dir string, norm *normalizer) (map[string]map[string]string, error) {
	out := map[string]map[string]string{}
	files, _ := filepath.Glob(filepath.Join(dir, "captures", "env", "*.env"))
	for _, f := range files {
		raw, err := os.ReadFile(f)
		if err != nil {
			return nil, err
		}
		kv := map[string]string{}
		for i, line := range strings.Split(string(raw), "\n") {
			line = strings.TrimSpace(line)
			if line == "" {
				continue
			}
			name, val, _ := strings.Cut(line, "=")
			if !envAllowed[name] {
				return nil, fmt.Errorf("%s:%d: environment name %q is not in the closed list", filepath.Base(f), i+1, name)
			}
			if sessionKeys[name] {
				val = "__SESSION__"
			}
			kv[name] = string(norm.text([]byte(val)))
		}
		out[strings.TrimSuffix(filepath.Base(f), ".env")] = kv
	}
	return out, nil
}

// ── session (events.jsonl) ──

type evt struct {
	Type string
	Data map[string]any
}

type sessionLog struct {
	found   bool
	version string
	events  []evt
}

func str(m map[string]any, k string) string { s, _ := m[k].(string); return s }

// readSession reads the session log of a probe run. copilot -p starts one
// session per prompt, so a cli run reads every events.jsonl, one after the
// other; the app and VS Code name theirs in session-path.txt, one per line.
func readSession(surface, dir string) sessionLog {
	var paths []string
	switch surface {
	case "cli":
		paths, _ = filepath.Glob(filepath.Join(dir, "copilot-home", "session-state", "*", "events.jsonl"))
		sort.Strings(paths)
	case "app", "vscode":
		// One events.jsonl (or its session folder) per line: a run can span
		// sessions, such as one before the folder is trusted and one after.
		b, _ := os.ReadFile(filepath.Join(dir, "session-path.txt"))
		for _, path := range strings.Split(string(b), "\n") {
			if path = strings.TrimSpace(path); path == "" {
				continue
			}
			if fi, err := os.Stat(path); err == nil && fi.IsDir() {
				path = filepath.Join(path, "events.jsonl")
			}
			paths = append(paths, path)
		}
	}
	var s sessionLog
	for _, path := range paths {
		readEvents(path, &s)
	}
	return s
}

func readEvents(path string, s *sessionLog) {
	f, err := os.Open(path)
	if err != nil {
		return
	}
	defer f.Close()
	s.found = true
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 1<<20), 64<<20)
	for sc.Scan() {
		var e struct {
			Type string         `json:"type"`
			Data map[string]any `json:"data"`
		}
		if json.Unmarshal(sc.Bytes(), &e) != nil {
			continue
		}
		if e.Type == "session.start" && s.version == "" {
			s.version = str(e.Data, "copilotVersion")
		}
		s.events = append(s.events, evt{e.Type, e.Data})
	}
}

func resolveVersion(surface, dir, date, checklist string, s sessionLog) (string, error) {
	switch surface {
	case "cloud":
		return "cloud-" + date, nil
	case "cli":
		fromCLI := versionRe.FindString(readTrim(filepath.Join(dir, "surface-version.txt"), ""))
		if s.version != "" && fromCLI != "" && !strings.HasPrefix(s.version, fromCLI) && !strings.HasPrefix(fromCLI, s.version) {
			return "", fmt.Errorf("version mismatch: copilot --version says %s, session.start says %s", fromCLI, s.version)
		}
		if s.version != "" {
			return s.version, nil
		}
		if fromCLI != "" {
			return fromCLI, nil
		}
	default:
		if v := firstMatch(`(?mi)^\W*Version:[ \t]*(\S+)`, checklist); v != "" {
			if s.version != "" {
				v += "+rt" + s.version
			}
			return v, nil
		}
	}
	return "", fmt.Errorf("no %s version: expected session.start copilotVersion or a Version: line in checklist.md", surface)
}

// result lines of checklist.md: "- result: <cell> | <state> | <seen> | <note>".
type manualResult struct{ state, seen, note string }

func parseResults(checklist string) map[string]manualResult {
	out := map[string]manualResult{}
	for _, line := range strings.Split(checklist, "\n") {
		line = strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(line), "- "))
		rest, ok := strings.CutPrefix(line, "result:")
		if !ok {
			continue
		}
		parts := strings.Split(rest, "|")
		if len(parts) != 4 {
			continue
		}
		out[strings.TrimSpace(parts[0])] = manualResult{strings.TrimSpace(parts[1]), strings.TrimSpace(parts[2]), strings.TrimSpace(parts[3])}
	}
	return out
}

// ── measuring ──

func snippet(s string) string {
	s = strings.Join(strings.Fields(s), " ")
	if len(s) > 160 {
		s = s[:160]
	}
	return s
}

// nonceSeen returns the assistant text that quotes a nonce of the given hook
// kind. Only assistant.message counts: hook.end also carries the nonce the
// hook returned.
func nonceSeen(s sessionLog, kind string) string {
	for _, e := range s.events {
		if e.Type != "assistant.message" {
			continue
		}
		content := str(e.Data, "content")
		for _, n := range nonceRe.FindAllString(content, -1) {
			if strings.Contains(strings.ToLower(n), "-"+strings.ToLower(kind)+"-") {
				return "assistant.message: " + snippet(content)
			}
		}
	}
	return ""
}

func hasCapture(caps []capture, kind string) bool {
	for _, c := range caps {
		if strings.HasSuffix(strings.ToLower(c.token), "-"+strings.ToLower(kind)) {
			return true
		}
	}
	return false
}

// denySeen finds a preToolUse deny that the tool did not follow: the first
// event after the hook.end that is not a hook event is not a tool start of the
// same tool. ponytail: parallel tool calls can interleave; a stricter pairing
// needs the toolCallId in the hook input.
func denySeen(s sessionLog) string {
	tools := map[string]string{}
	calls := map[string]string{} // toolCallId → toolName, from tool.execution_start
	for i, e := range s.events {
		switch e.Type {
		case "tool.execution_start":
			calls[str(e.Data, "toolCallId")] = str(e.Data, "toolName")
		case "hook.start":
			if in, ok := e.Data["input"].(map[string]any); ok {
				tools[str(e.Data, "hookInvocationId")] = str(in, "toolName")
			}
		case "hook.end":
			if !strings.EqualFold(str(e.Data, "hookType"), "preToolUse") {
				continue
			}
			// Copilot CLI 1.0.128 logs tool.execution_start before the hook, and
			// the hook's output maps the toolCallId to the denial; the effect is a
			// tool.execution_complete of that call with success false.
			if m, ok := e.Data["output"].(map[string]any); ok {
				for id, v := range m {
					if r, _ := v.(string); strings.HasPrefix(r, "Denied by preToolUse hook") {
						if completedFailed(s.events[i+1:], id) {
							return fmt.Sprintf("preToolUse denied %s (%s) and the call completed with success false: %s", calls[id], id, snippet(r))
						}
					}
				}
			}
			out, _ := json.Marshal(e.Data["output"])
			if !bytes.Contains(out, []byte(`"deny"`)) {
				continue
			}
			tool := tools[str(e.Data, "hookInvocationId")]
			ran := false
			for _, n := range s.events[i+1:] {
				if strings.HasPrefix(n.Type, "hook.") {
					continue
				}
				ran = n.Type == "tool.execution_start" && str(n.Data, "toolName") == tool
				break
			}
			if !ran {
				return fmt.Sprintf("preToolUse deny for %q and no tool.execution_start followed", tool)
			}
		}
	}
	return ""
}

// completedFailed reports whether the first tool.execution_complete of the
// call id failed.
func completedFailed(events []evt, id string) bool {
	for _, n := range events {
		if n.Type == "tool.execution_complete" && str(n.Data, "toolCallId") == id {
			ok, _ := n.Data["success"].(bool)
			return !ok
		}
	}
	return false
}

// blockSeen finds a stop-hook block whose reason shows up in a later user or
// assistant message (the next turn).
func blockSeen(s sessionLog) string {
	for i, e := range s.events {
		if e.Type != "hook.end" || !strings.EqualFold(str(e.Data, "hookType"), "agentStop") && !strings.EqualFold(str(e.Data, "hookType"), "stop") {
			continue
		}
		out, _ := e.Data["output"].(map[string]any)
		reason := strings.TrimSpace(str(out, "reason"))
		if reason == "" || !strings.Contains(strings.ToLower(str(out, "decision")), "block") {
			continue
		}
		if len(reason) > 40 {
			reason = reason[:40]
		}
		for _, n := range s.events[i+1:] {
			if (n.Type == "user.message" || n.Type == "assistant.message") && strings.Contains(str(n.Data, "content"), reason) {
				return n.Type + " in the next turn quotes the reason: " + snippet(str(n.Data, "content"))
			}
		}
	}
	return ""
}

func measure(surface string, caps []capture, s sessionLog, manual map[string]manualResult, checklist, fxRel string) (map[string]hooks.ProbeCell, map[string]effect) {
	cells := map[string]hooks.ProbeCell{}
	effects := map[string]effect{}
	effRef := fxRel + "/effects.json#"
	setVerified := func(key, seen, note string) {
		effects[key] = effect{Seen: seen}
		cells[key] = hooks.ProbeCell{State: "verified", Evidence: effRef + key, Note: note}
	}
	setOther := func(key, state, note string) {
		cells[key] = hooks.ProbeCell{State: state, Note: note}
	}

	anyCap := len(caps) > 0
	for _, r := range hooks.ParityRows() {
		if r.Copilot == hooks.NotApplicable {
			continue
		}
		key := r.Capability
		setOther(key, "not_run", "no automatic proof for this capability on "+surface+"; add a result line to checklist.md")
		kind, proof := "", ""
		switch key {
		case capBoard:
			kind = "sessionStart"
		case capChannel:
			kind = "postToolUse"
		case capGate:
			if proof = denySeen(s); proof != "" {
				setVerified(key, proof, "")
			}
		case capStop:
			if proof = blockSeen(s); proof != "" {
				setVerified(key, proof, "")
			}
		}
		if kind != "" && hasCapture(caps, kind) {
			if proof = nonceSeen(s, kind); proof != "" {
				setVerified(key, proof, "")
			} else {
				setOther(key, "failed", kind+" capture fired on "+surface+" but its nonce never appeared in assistant.message")
			}
		}
	}

	if surface != "cloud" {
		for _, id := range sourceIDs {
			if id == homeHooksID && surface == "cli" {
				continue
			}
			key := "source:" + id
			var files []string
			for _, c := range caps {
				if c.source == id {
					files = append(files, c.source+"/"+c.name)
				}
			}
			switch {
			case len(files) > 0:
				setVerified(key, "stdin captured: "+strings.Join(files, ", "), "")
			case !anyCap:
				setOther(key, "not_run", "no session captured on "+surface)
			case id == "plugin":
				setOther(key, "not_run", "the plugin is installed by hand; no capture from it on "+surface)
			default:
				setOther(key, "failed", surface+" did not load this source: no capture from it")
			}
		}
	}
	seen := map[string]bool{}
	for _, c := range caps {
		if seen[c.token] {
			continue
		}
		seen[c.token] = true
		key := "payload:" + c.token
		var m map[string]any
		_ = json.Unmarshal(c.raw, &m)
		names := make([]string, 0, len(m))
		for k := range m {
			names = append(names, k)
		}
		sort.Strings(names)
		setVerified(key, "stdin captured: "+c.source+"/"+c.name, "top-level keys: "+strings.Join(names, ", "))
	}

	// Manual results win: they carry what no capture can prove (VS Code,
	// the cloud agent, the capabilities without an automatic proof).
	for key, m := range manual {
		note := m.note
		if m.state == "verified" {
			setVerified(key, m.seen, note)
		} else {
			if m.seen != "" {
				effects[key] = effect{Seen: m.seen}
			}
			cells[key] = hooks.ProbeCell{State: m.state, Evidence: fxRel + "/checklist.md", Note: note}
		}
	}
	return cells, effects
}

// ── normalization ──

type normalizer struct {
	pairs    [][2]string // longest path first
	home     string
	sessions []string
}

var sessionKeys = map[string]bool{"sessionId": true, "session_id": true, "COPILOT_AGENT_SESSION_ID": true, "parentAgentId": true, "parent_agent_id": true}

// agentKeys carry a subagent's id. It gets a placeholder of its own, and so
// does a sessionId equal to it (the agentStop fired inside the subagent), so
// a fixture keeps the subagent and its parent session apart.
var agentKeys = map[string]bool{"agentId": true, "agent_id": true}

func newNormalizer(dir, home string) *normalizer {
	n := &normalizer{home: home}
	add := func(p, ph string) {
		for _, v := range []string{p, evalOr(p)} {
			if v != "" && v != "/" {
				n.pairs = append(n.pairs, [2]string{v, ph})
			}
		}
	}
	add(filepath.Join(dir, "copilot-home"), "__COPILOT_HOME__")
	add(dir, "__PROJ__")
	// The prompts hand the agent the probe scripts by absolute path, so the
	// captures quote the cerne checkout that ran the probe: the one collect
	// runs from or any other worktree of it. Its folder layout is private,
	// not evidence.
	if wd, err := os.Getwd(); err == nil {
		for _, p := range checkouts(wd) {
			add(p, "__CERNE__")
		}
	}
	add(home, "__HOME__")
	return n
}

// checkouts lists wd and every worktree of its git repository, longest
// first: a linked worktree may sit inside the main one.
func checkouts(wd string) []string {
	ps := []string{wd}
	if out, err := exec.Command("git", "-C", wd, "worktree", "list", "--porcelain").Output(); err == nil {
		for _, l := range strings.Split(string(out), "\n") {
			if p, ok := strings.CutPrefix(l, "worktree "); ok {
				ps = append(ps, p)
			}
		}
	}
	slices.SortStableFunc(ps, func(a, b string) int { return len(b) - len(a) })
	return ps
}

// worktree adds a session folder the surface made under the HOME, outside
// the fixture (the app runs each session in a git worktree named after the
// account): its path becomes __WORKTREE__ and its name, which is also the
// session's branch, __WORKTREE_NAME__. The pairs go before the HOME pair.
func (n *normalizer) worktree(p string) {
	if !filepath.IsAbs(p) || !strings.HasPrefix(n.paths(p), "__HOME__/") {
		return
	}
	var add [][2]string
	for _, v := range []string{p, evalOr(p)} {
		add = append(add, [2]string{v, "__WORKTREE__"})
	}
	if name := filepath.Base(p); len(name) >= 6 {
		add = append(add, [2]string{name, "__WORKTREE_NAME__"})
	}
	i := slices.IndexFunc(n.pairs, func(q [2]string) bool { return q[1] == "__HOME__" })
	if i < 0 {
		i = len(n.pairs)
	}
	n.pairs = slices.Concat(n.pairs[:i:i], add, n.pairs[i:])
}

func evalOr(p string) string {
	if r, err := filepath.EvalSymlinks(p); err == nil {
		return r
	}
	return p
}

// elsewhereRe matches what is left of a HOME path after the known folders
// got their placeholders; a dot folder (.copilot/…) stays.
var elsewhereRe = regexp.MustCompile(`__HOME__/[^.\s"'\\<>|:;,()\[\]{}` + "`" + `][^\s"'\\<>|:;,()\[\]{}` + "`" + `]*`)

func (n *normalizer) paths(s string) string {
	for _, p := range n.pairs {
		s = wholeFolder(p[0]).ReplaceAllString(s, p[1]+"${1}")
	}
	// Any other folder under the HOME is someone's layout, not evidence.
	s = elsewhereRe.ReplaceAllString(s, "__HOME__/__ELSEWHERE__")
	// cerne names the agent actor by its machine pseudonym (F-0442).
	return machineRe.ReplaceAllString(s, "agent:__MACHINE__")
}

var machineRe = regexp.MustCompile(`agent:m-[0-9a-f]{8}\b`)

// wholeFolder matches path p only where its last name ends: <p>-demo is a
// sibling folder, not p.
func wholeFolder(p string) *regexp.Regexp {
	return regexp.MustCompile(regexp.QuoteMeta(p) + `([^A-Za-z0-9._-]|$)`)
}

func (n *normalizer) text(b []byte) []byte { return []byte(n.paths(string(b))) }

// json normalizes one captured stdin: paths become placeholders and session
// ids become __SESSION__, in values and in the strings that embed them.
func (n *normalizer) json(raw []byte) ([]byte, error) {
	var v any
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	if err := dec.Decode(&v); err != nil {
		return nil, err
	}
	var ids, agents []string
	var collect func(any)
	collect = func(v any) {
		switch x := v.(type) {
		case map[string]any:
			for k, e := range x {
				if s, ok := e.(string); ok && s != "" {
					if agentKeys[k] {
						agents = append(agents, s)
					} else if sessionKeys[k] {
						ids = append(ids, s)
					}
				}
				collect(e)
			}
		case []any:
			for _, e := range x {
				collect(e)
			}
		}
	}
	collect(v)
	ids = slices.DeleteFunc(ids, func(id string) bool { return slices.Contains(agents, id) })
	var walk func(any) any
	walk = func(v any) any {
		switch x := v.(type) {
		case map[string]any:
			for k, e := range x {
				if s, ok := e.(string); ok && (sessionKeys[k] || agentKeys[k]) {
					x[k] = "__SESSION__"
					if agentKeys[k] || slices.Contains(agents, s) {
						x[k] = "__AGENT__"
					}
					continue
				}
				x[k] = walk(e)
			}
			return x
		case []any:
			for i, e := range x {
				x[i] = walk(e)
			}
			return x
		case string:
			s := n.paths(x)
			for _, id := range agents {
				s = strings.ReplaceAll(s, id, "__AGENT__")
			}
			for _, id := range ids {
				s = strings.ReplaceAll(s, id, "__SESSION__")
			}
			return s
		}
		return v
	}
	var b bytes.Buffer
	enc := json.NewEncoder(&b)
	enc.SetEscapeHTML(false)
	enc.SetIndent("", "  ")
	if err := enc.Encode(walk(v)); err != nil {
		return nil, err
	}
	return b.Bytes(), nil
}

// leak fails when a fixture still carries the HOME path.
func (n *normalizer) leak(name string, b []byte) error {
	for _, p := range n.pairs {
		if p[1] == "__HOME__" && bytes.Contains(b, []byte(p[0])) {
			return fmt.Errorf("%s still contains the HOME path after normalization", name)
		}
	}
	return nil
}
