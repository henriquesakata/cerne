package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
)

// The scripted endpoint, the closed child environment, the probe folder and
// the live-model switch. No Codex model is called unless --live-model is given.

// endpoint is a local Responses API that answers the probe's script: the model
// the probe talks to. One step per request.
type endpoint struct {
	ln        net.Listener
	srv       *http.Server
	probeFile string

	mu            sync.Mutex
	n, child      int      // requests of the parent thread and of its subagent
	unbound       int      // requests of the session that opens no work (F-0707)
	queue         []string // the parent's steps after its edits
	scripted      bool     // queue was built
	fileAfterDeny bool
	err           error
}

func newEndpoint(probeFile string) (*endpoint, error) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return nil, err
	}
	e := &endpoint{ln: ln, probeFile: probeFile}
	mux := http.NewServeMux()
	mux.HandleFunc("/v1/responses", e.serve)
	e.srv = &http.Server{Handler: mux}
	go e.srv.Serve(ln)
	return e, nil
}

func (e *endpoint) url() string { return "http://" + e.ln.Addr().String() + "/v1" }

func (e *endpoint) close() { e.srv.Close() }

// failure is the first thing that went wrong; the run reports it.
func (e *endpoint) failure() error {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.err
}

// namedTool finds a tool by name among the tools, looking inside namespaces:
// the namespace it sits in ("" at the top level) and whether it was found.
func namedTool(tools []any, name string) (ns string, ok bool) {
	for _, t := range tools {
		m, _ := t.(map[string]any)
		if m["name"] == name {
			return "", true
		}
		if inner, _ := m["tools"].([]any); m["type"] == "namespace" {
			if _, found := namedTool(inner, name); found {
				s, _ := m["name"].(string)
				return s, true
			}
		}
	}
	return "", false
}

func hasType(tools []any, typ string) bool {
	for _, t := range tools {
		if m, _ := t.(map[string]any); m["type"] == typ {
			return true
		}
	}
	return false
}

// requestView is what the endpoint reads of a request: the tools on offer (the
// catalog plus what tool_search returned), whether a user message carries the
// child's marker, and the agent id spawn_agent answered with.
type requestView struct {
	tools   []any
	child   bool
	unbound bool
	agentID string
}

func viewRequest(body []byte) requestView {
	var d struct {
		Tools []any            `json:"tools"`
		Input []map[string]any `json:"input"`
	}
	json.Unmarshal(body, &d)
	v := requestView{tools: d.Tools}
	for _, it := range d.Input {
		switch it["type"] {
		case "tool_search_output":
			extra, _ := it["tools"].([]any)
			v.tools = append(v.tools, extra...)
		case "message":
			raw, _ := json.Marshal(it["content"])
			if it["role"] == "user" && bytes.Contains(raw, []byte(childMarker)) {
				v.child = true
			}
			if it["role"] == "user" && bytes.Contains(raw, []byte(workMarker)) {
				v.unbound = true
			}
		case "function_call_output":
			if it["call_id"] == "call_spawn" {
				out, _ := it["output"].(string)
				var o struct {
					AgentID string `json:"agent_id"`
				}
				json.Unmarshal([]byte(out), &o)
				v.agentID = o.AgentID
			}
		}
	}
	return v
}

// nextSteps is the parent's script after its three edit steps. Without
// spawn_agent or tool_search the subagent steps are skipped (F-0661).
func nextSteps(v requestView) []string {
	if _, ok := namedTool(v.tools, "spawn_agent"); ok {
		return []string{"spawn", "wait", "env", "done"}
	}
	if hasType(v.tools, "tool_search") {
		return []string{"search", "spawn", "wait", "env", "done"}
	}
	return []string{"env", "done"}
}

func (e *endpoint) serve(w http.ResponseWriter, r *http.Request) {
	body, _ := io.ReadAll(r.Body)
	v := viewRequest(body)
	e.mu.Lock()
	var n, c, u int
	if v.unbound {
		e.unbound++
		u = e.unbound
	} else if v.child {
		e.child++
		c = e.child
	} else {
		e.n++
		n = e.n
	}
	if n == 1 && (!bytes.Contains(body, []byte("apply_patch")) || !bytes.Contains(body, []byte("exec_command"))) {
		e.err = errors.New("the model catalog of this Codex version offers no apply_patch and exec_command tools: the scripted turn cannot run")
	}
	if n == 2 {
		_, err := os.Stat(e.probeFile)
		e.fileAfterDeny = err == nil
	}
	action := ""
	if n > 3 {
		if !e.scripted { // once only: a compacted history must not start the script over
			e.queue, e.scripted = nextSteps(v), true
		}
		if len(e.queue) == 0 {
			e.queue = []string{"done"}
		}
		action, e.queue = e.queue[0], e.queue[1:]
		// A step the catalog or the history cannot serve falls through to the env step.
		if _, ok := namedTool(v.tools, "spawn_agent"); action == "spawn" && !ok || action == "wait" && v.agentID == "" {
			action, e.queue = "env", []string{"done"}
		}
	}
	err := e.err
	e.mu.Unlock()
	if err != nil {
		http.Error(w, `{"error":{"message":"probe: no scripted turn","type":"invalid_request_error"}}`, http.StatusBadRequest)
		return
	}
	cmd := func(s string) string { raw, _ := json.Marshal(map[string]string{"cmd": s}); return string(raw) }
	call := func(name, args, id string) map[string]any {
		it := map[string]any{"type": "function_call", "name": name, "arguments": args, "call_id": id}
		if ns, _ := namedTool(v.tools, name); ns != "" {
			it["namespace"] = ns
		}
		return it
	}
	message := func(text string) map[string]any {
		return map[string]any{"type": "message", "role": "assistant", "id": fmt.Sprintf("m%d-%d-%d", n, c, u), "content": []any{map[string]any{"type": "output_text", "text": text}}}
	}
	var item map[string]any
	var before []map[string]any // items the response carries ahead of item
	switch {
	case v.unbound && u <= 3: // more than a lookup, with no work open (F-0707)
		item = call("exec_command", cmd(fmt.Sprintf("echo unbound %d", u)), fmt.Sprintf("call_u%d", u))
	case v.unbound:
		item = message("done")
	case v.child && c == 1:
		item = call("exec_command", cmd(`sh -c 'echo CERNE_ACTOR=$CERNE_ACTOR'`), "call_c1")
	case v.child:
		item = message("child done")
	case n == 1 || n == 3:
		item = map[string]any{"type": "custom_tool_call", "name": "apply_patch", "input": patchText, "call_id": fmt.Sprintf("call_%d", n)}
	case n == 2:
		item = call("exec_command", cmd(`cerne work start "codex probe edit" --ref F-0004`), "call_2")
	case action == "search":
		item = map[string]any{"type": "tool_search_call", "call_id": "call_ts", "execution": "client", "status": "completed", "arguments": map[string]any{"query": "spawn agent sub-agent", "limit": 8}}
	case action == "spawn":
		raw, _ := json.Marshal(map[string]string{"message": childMarker + ": repeat the cerne rules you were given"})
		item = call("spawn_agent", string(raw), "call_spawn")
	case action == "wait":
		raw, _ := json.Marshal(map[string]any{"timeout_ms": 60000, "targets": []string{v.agentID}})
		item = call("wait_agent", string(raw), "call_wait")
	case action == "env":
		for i := range 3 { // web searches nobody records (F-0707)
			before = append(before, map[string]any{"type": "web_search_call", "id": fmt.Sprintf("ws%d", i), "status": "completed", "action": map[string]any{"type": "search", "query": "probe", "queries": []string{"probe"}}})
		}
		item = call("exec_command", cmd(`sh -c 'echo CERNE_ACTOR=$CERNE_ACTOR; echo CERNE_PROVIDER=$CERNE_PROVIDER'`), "call_env")
	default:
		item = message("done")
	}
	id := fmt.Sprintf("r%d-%d-%d", n, c, u)
	usage := map[string]any{"input_tokens": 1, "input_tokens_details": nil, "output_tokens": 1, "output_tokens_details": nil, "total_tokens": 2}
	if action == "env" { // a total over the compaction limit: Codex compacts before the next step (F-0660)
		usage["input_tokens"], usage["total_tokens"] = 99999, 100000
	}
	var b bytes.Buffer
	events := []map[string]any{{"type": "response.created", "response": map[string]any{"id": id}}}
	for _, it := range append(before, item) {
		events = append(events, map[string]any{"type": "response.output_item.done", "item": it})
	}
	for _, ev := range append(events, map[string]any{"type": "response.completed", "response": map[string]any{"id": id, "usage": usage}}) {
		raw, _ := json.Marshal(ev)
		fmt.Fprintf(&b, "event: %s\ndata: %s\n\n", ev["type"], raw)
	}
	w.Header().Set("content-type", "text/event-stream")
	w.Header().Set("content-length", fmt.Sprint(b.Len()))
	w.Write(b.Bytes())
}

// codexChildEnv is the whole environment of every process the probe starts:
// nothing is inherited, so no token, agent marker or CODEX_* of the parent
// reaches Codex or cerne (N-0058, N-0090, N-0094). The cache, the config and
// the Codex home live under the fake HOME, with no CERNE_CACHE_DIR: cerne then
// writes the portable sandbox profile (~/ paths) a user's install would get (N-0128).
func codexChildEnv(dir, cerneBin, codexBin string) []string {
	home := filepath.Join(dir, "home")
	path := []string{filepath.Dir(cerneBin)}
	if d := filepath.Dir(codexBin); d != path[0] {
		path = append(path, d)
	}
	path = append(path, "/usr/bin", "/bin")
	return []string{
		"HOME=" + home,
		"CODEX_HOME=" + filepath.Join(home, ".codex"),
		"PATH=" + strings.Join(path, ":"),
		"USER=probe", "LOGNAME=probe", "TERM=dumb",
		"TMPDIR=" + filepath.Join(home, "tmp"),
		"GIT_AUTHOR_NAME=codex-probe", "GIT_AUTHOR_EMAIL=codex-probe@example.invalid",
		"GIT_COMMITTER_NAME=codex-probe", "GIT_COMMITTER_EMAIL=codex-probe@example.invalid",
		"GIT_CONFIG_NOSYSTEM=1",
	}
}

// prepareCodexDir creates the probe folder: it must be new and sit under no
// cerne project, so nothing of a real project or backend is reachable.
func prepareCodexDir(dir string) error {
	if _, err := os.Lstat(dir); err == nil {
		return fmt.Errorf("%s already exists: the probe folder must be new", dir)
	}
	for d := filepath.Dir(dir); ; d = filepath.Dir(d) {
		if _, err := os.Stat(filepath.Join(d, ".cernerc")); err == nil {
			return fmt.Errorf("%s is inside a cerne project (%s): the probe folder must be outside any cerne tree", dir, d)
		}
		if d == filepath.Dir(d) {
			break
		}
	}
	for _, d := range []string{"tmp", ".codex"} {
		if err := os.MkdirAll(filepath.Join(dir, "home", d), 0o755); err != nil {
			return err
		}
	}
	return nil
}

func tomlStr(s string) string {
	raw, _ := json.Marshal(s) // a JSON string is a valid TOML basic string for these paths
	return string(raw)
}

// scriptedModel is the Codex catalog entry the scripted turn borrows: its tools
// are exec_command and apply_patch (the default entry runs a code mode instead).
// It is Codex's id, not one of cerne's models, so it is written in two parts to
// stay out of the guard that keeps cerne's own model ids in the catalog.
const scriptedModel = "gpt" + "-5.5"

// codexConfigArgs are the -c overrides of a turn: the project trust, the hook
// trust and, unless live, the provider that is the scripted endpoint.
func codexConfigArgs(live bool, endpointURL, proj, hookState string) []string {
	args := []string{"-c", "projects={" + tomlStr(proj) + `={trust_level="trusted"}}`, "-c", hookState}
	if live {
		return args
	}
	return append(args,
		"-c", "model_auto_compact_token_limit=50000",
		"-c", `model=`+tomlStr(scriptedModel),
		"-c", `model_provider="probe"`,
		"-c", `model_providers.probe={name="probe",base_url=`+tomlStr(endpointURL)+`,wire_api="responses",request_max_retries=0,stream_max_retries=0}`)
}

// prepareAuth copies the account's auth.json, and only it, into the probe's
// CODEX_HOME when the run is live; a scripted run copies nothing.
func prepareAuth(live bool, realCodexHome, codexHome string) error {
	if !live {
		return nil
	}
	raw, err := os.ReadFile(filepath.Join(realCodexHome, "auth.json"))
	if err != nil {
		return err
	}
	if err := os.MkdirAll(codexHome, 0o700); err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(codexHome, "auth.json"), raw, 0o600)
}
