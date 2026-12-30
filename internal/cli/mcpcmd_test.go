package cli

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strings"
	"sync"
	"testing"
	"time"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/henriquesakata/cerne/internal/app"
	"github.com/henriquesakata/cerne/internal/domain"
	"github.com/henriquesakata/cerne/internal/mcp"
	"github.com/henriquesakata/cerne/internal/project"
	"github.com/henriquesakata/cerne/internal/store"
)

// lockedBuf is a bytes.Buffer safe to fill from the client's read goroutine.
type lockedBuf struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (l *lockedBuf) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.b.Write(p)
}

func (l *lockedBuf) String() string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.b.String()
}

// teeReadCloser copies everything the client reads off the server's stdout.
type teeReadCloser struct {
	r   *os.File
	raw *lockedBuf
}

func (t teeReadCloser) Read(p []byte) (int, error) {
	n, err := t.r.Read(p)
	_, _ = t.raw.Write(p[:n])
	return n, err
}

func (t teeReadCloser) Close() error { return t.r.Close() }

// startMCP runs `cerne mcp --dir projDir` (no --dir when projDir is "") on the
// REAL process stdin/stdout (swapped for pipes), so a byte written to os.Stdout
// by anything — not just the SDK — lands in raw. stop closes the client, waits for the command and
// restores the process streams; it returns the command's error.
func startMCP(t *testing.T, projDir string, flags ...string) (cs *sdk.ClientSession, raw *lockedBuf, stop func() error) {
	t.Helper()
	return startMCPRoots(t, nil, "", projDir, flags...)
}

// startMCPRoots is startMCP with a client that announces the roots (file URIs),
// negotiating protocol (the SDK's latest when empty).
func startMCPRoots(t *testing.T, roots []string, protocol, projDir string, flags ...string) (cs *sdk.ClientSession, raw *lockedBuf, stop func() error) {
	t.Helper()
	inR, inW, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	outR, outW, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	oldIn, oldOut := os.Stdin, os.Stdout
	os.Stdin, os.Stdout = inR, outW
	restore := func() { os.Stdin, os.Stdout = oldIn, oldOut }
	// cerne mcp stamps CERNE_ACTOR=agent on this process when it is unset
	// (F-0530): restore it after the test, so later tests keep the human default.
	t.Setenv("CERNE_ACTOR", os.Getenv("CERNE_ACTOR"))

	done := make(chan error, 1)
	go func() {
		args := []string{"mcp"}
		if projDir != "" {
			args = append(args, "--dir", projDir)
		}
		out, err := execCerne(t, append(args, flags...)...)
		_ = outW.Close() // EOF for the client, even when mcp refuses to start
		if err != nil {
			err = fmt.Errorf("%w\n%s", err, out)
		}
		done <- err
	}()
	raw = &lockedBuf{}
	client := sdk.NewClient(&sdk.Implementation{Name: "test-client", Version: "v0"}, nil)
	for _, r := range roots {
		client.AddRoots(&sdk.Root{URI: r})
	}
	cs, err = client.
		Connect(context.Background(), &sdk.IOTransport{Reader: teeReadCloser{outR, raw}, Writer: inW}, &sdk.ClientSessionOptions{ProtocolVersion: protocol})
	if err != nil {
		_ = inW.Close()
		runErr := <-done
		restore()
		t.Fatalf("initialize: %v (cerne mcp: %v)", err, runErr)
	}
	var once sync.Once
	var runErr error
	stop = func() error {
		once.Do(func() {
			_ = cs.Close()
			runErr = <-done
			_ = inR.Close()
			restore()
		})
		return runErr
	}
	t.Cleanup(func() { _ = stop() })
	return cs, raw, stop
}

func callTool(t *testing.T, cs *sdk.ClientSession, name string, args map[string]any) string {
	t.Helper()
	res, err := cs.CallTool(context.Background(), &sdk.CallToolParams{Name: name, Arguments: args})
	if err != nil {
		t.Fatalf("tools/call %s %v: %v", name, args, err)
	}
	if res.IsError || len(res.Content) != 1 {
		var text strings.Builder
		for _, c := range res.Content {
			if tc, ok := c.(*sdk.TextContent); ok {
				text.WriteString(tc.Text)
			}
		}
		hint := ""
		if strings.Contains(text.String(), "unknown flag: --dir") {
			hint = "\ncerne mcp appends --dir to every tool: the command the tool runs must accept --dir " +
				"(declare it on that command in internal/cli, hidden and ignored if it uses no project). " +
				"A new tool also goes in the allCalls table and in the tool list of TestMCP_NoWriteTools, " +
				"both in internal/cli/mcpcmd_test.go."
		}
		t.Fatalf("tools/call %s %v: isError=%v, %d content: %s%s", name, args, res.IsError, len(res.Content), text.String(), hint)
	}
	return res.Content[0].(*sdk.TextContent).Text
}

// mcpFixture is a project with a feature, a decision and a note.
func mcpFixture(t *testing.T) (projDir, origin, repoDir string) {
	t.Helper()
	projDir, origin, repoDir = setupProject(t)
	seedBriefEntities(t, projDir)
	return projDir, origin, repoDir
}

// allCalls exercises every tool, some twice with different arguments, paired
// with the CLI command whose --json each must equal byte for byte.
var allCalls = []struct {
	tool string
	args map[string]any
	cli  []string
}{
	// F-0744 crit. 6
	{"status", map[string]any{}, []string{"status", "--json", "--open"}},
	{"status", map[string]any{"active": true}, []string{"status", "--json", "--open", "--active"}},
	{"status", map[string]any{"all": true}, []string{"status", "--json"}},
	{"brief", map[string]any{}, []string{"brief", "--json"}},
	{"brief", map[string]any{"all": true}, []string{"brief", "--json", "--all"}},
	{"next", map[string]any{}, []string{"next", "--json"}},
	{"search", map[string]any{"query": "Postgres", "details": true}, []string{"search", "Postgres", "--json", "--details"}},
	{"search", map[string]any{"query": "Conta", "limit": 1, "details": true}, []string{"search", "Conta", "--json", "--details", "--limit", "1"}},
	{"show", map[string]any{"id": "F-0001", "details": true}, []string{"show", "F-0001", "--json"}},
	{"show", map[string]any{"id": "N-0001", "details": true}, []string{"show", "N-0001", "--json"}},
	{"context", map[string]any{"id": "F-0001"}, []string{"context", "F-0001", "--json"}},
	{"context", map[string]any{"id": "F-0001", "budget": 1}, []string{"context", "F-0001", "--json", "--budget", "1"}},
	{"context", map[string]any{"id": "F-0001", "all": true}, []string{"context", "F-0001", "--json", "--all"}},
	{"context", map[string]any{"about": []any{"Postgres"}, "file": []any{"main.go"}}, []string{"context", "--json", "--about=Postgres", "--file=main.go"}}, // F-0774 crit. 9
	{"ask", map[string]any{"question": "qual banco usar?"}, []string{"ask", "qual banco usar?", "--json"}},
	{"guide", map[string]any{"query": "settings"}, []string{"guide", "settings", "--json"}},
	{"tags", map[string]any{}, []string{"tags", "--json"}},                           // F-0536 crit. 1
	{"gaps", map[string]any{}, []string{"gaps", "--json"}},                           // F-0604 crit. 7
	{"gaps", map[string]any{"days": 30}, []string{"gaps", "--json", "--days", "30"}}, // F-0604 crit. 7
}

// TestMCP_ToolMatchesJSONCommand: F-0536 crit. 1; criterion 2 — every tool answers exactly the
// bytes its command prints with --json, and a second call with other arguments
// is not polluted by the first (fresh cli.Root per call).
// F-0729 crit. 1, 3: callTool says the fix; the preflight runs this test.
func TestMCP_ToolMatchesJSONCommand(t *testing.T) {
	projDir, _, _ := mcpFixture(t)
	cs, _, stop := startMCP(t, projDir)
	got := make([]string, len(allCalls))
	for i, c := range allCalls {
		got[i] = callTool(t, cs, c.tool, c.args)
	}
	if err := stop(); err != nil {
		t.Fatalf("cerne mcp: %v", err)
	}
	for i, c := range allCalls {
		want, _, err := execCerneSplit(t, append(c.cli, "--dir", projDir)...)
		if err != nil {
			t.Fatalf("cerne %v: %v", c.cli, err)
		}
		if !json.Valid([]byte(want)) {
			t.Fatalf("cerne %v printed non-JSON:\n%s", c.cli, want)
		}
		if got[i] != want {
			t.Errorf("tool %s %v differs from cerne %v:\n--- tool\n%s\n--- cli\n%s", c.tool, c.args, c.cli, got[i], want)
		}
	}
	// And as a user types it: from the project root, no --dir.
	t.Chdir(projDir)
	for i, c := range allCalls {
		want, _, err := execCerneSplit(t, c.cli...)
		if err != nil {
			t.Fatalf("cerne %v (cwd = project): %v", c.cli, err)
		}
		if got[i] != want {
			t.Errorf("tool %s %v differs from cerne %v run in the project:\n--- tool\n%s\n--- cli\n%s", c.tool, c.args, c.cli, got[i], want)
		}
	}
}

// TestMCP_JSONExecFeedsStdin (F-0530 crit. 2): the executor hands the stdin it gets to
// the command, so a write tool's body reaches the command like a piped one.
func TestMCP_JSONExecFeedsStdin(t *testing.T) {
	projDir, _, repoDir := mcpFixture(t)
	out, err := jsonExec(projDir, false)([]string{"note", "new", "Stdin probe"}, "Corpo vindo do stdin.\n")
	if err != nil {
		t.Fatalf("note new: %v", err)
	}
	if !strings.Contains(string(out), "N-0002 created") {
		t.Fatalf("output = %q, want N-0002 created", out)
	}
	body, err := os.ReadFile(filepath.Join(repoDir, "content", "notes", "N-0002.md"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(body), "Corpo vindo do stdin.") {
		t.Fatalf("note body = %q, want the stdin", body)
	}
}

// TestMCP_StdoutOnlyProtocol: every byte the process writes to stdout during a
// session that calls every tool is a JSON-RPC 2.0 frame.
func TestMCP_StdoutOnlyProtocol(t *testing.T) {
	projDir, _, _ := mcpFixture(t)
	cs, raw, stop := startMCP(t, projDir)
	for _, c := range allCalls {
		callTool(t, cs, c.tool, c.args)
	}
	// A failing command (its cobra "Error:" line goes to stderr) and a refused
	// argument must not leak onto stdout either.
	for _, args := range []map[string]any{{"id": "F-9999"}, {"id": "--help"}} {
		if res, err := cs.CallTool(context.Background(), &sdk.CallToolParams{Name: "show", Arguments: args}); err == nil && !res.IsError {
			t.Fatalf("show %v succeeded, want a failure", args)
		}
	}
	if err := stop(); err != nil {
		t.Fatalf("cerne mcp: %v", err)
	}
	assertOnlyFrames(t, raw, len(allCalls)+1) // initialize + one response per call
}

// assertOnlyFrames fails unless every stdout line is a JSON-RPC 2.0 frame and
// there are at least min of them.
func assertOnlyFrames(t *testing.T, raw *lockedBuf, min int) {
	t.Helper()
	frames := 0
	sc := bufio.NewScanner(strings.NewReader(raw.String()))
	sc.Buffer(make([]byte, 1<<20), 16<<20)
	for sc.Scan() {
		var msg struct {
			JSONRPC string `json:"jsonrpc"`
		}
		if err := json.Unmarshal(sc.Bytes(), &msg); err != nil || msg.JSONRPC != "2.0" {
			t.Fatalf("stdout line is not a JSON-RPC frame: %q", sc.Text())
		}
		frames++
	}
	if frames < min {
		t.Fatalf("only %d frames on stdout:\n%s", frames, raw.String())
	}
}

// TestMCP_CommandErrorIsToolError: a command that fails (show of a well-formed
// id that does not exist) reaches the client as a tool result with IsError and
// the command's own error message — not as a protocol error.
func TestMCP_CommandErrorIsToolError(t *testing.T) {
	projDir, _, _ := mcpFixture(t)
	_, _, cliErr := execCerneSplit(t, "show", "F-9999", "--json", "--dir", projDir)
	if cliErr == nil {
		t.Fatal("cerne show F-9999 succeeded")
	}
	cs, _, stop := startMCP(t, projDir)
	res, err := cs.CallTool(context.Background(), &sdk.CallToolParams{Name: "show", Arguments: map[string]any{"id": "F-9999"}})
	if err != nil {
		t.Fatalf("protocol error %v, want a tool error", err)
	}
	if !res.IsError || len(res.Content) != 1 {
		t.Fatalf("result = %+v, want one IsError content", res)
	}
	if text := res.Content[0].(*sdk.TextContent).Text; text != cliErr.Error() {
		t.Fatalf("tool error = %q, want the command's %q", text, cliErr.Error())
	}
	if err := stop(); err != nil {
		t.Fatalf("cerne mcp: %v", err)
	}
}

// TestMCP_OutsideProject: F-0456 criteria 1 and 2 (they replace F-0363's
// criterion 3, which refused here) — outside a cerne project `cerne mcp` still
// speaks MCP, serves only the offline guide tool with the bytes of
// `cerne guide --json`, and its initialize instructions say the folder is not a
// cerne project and that `cerne init` starts one. Both ways in: --dir naming a
// folder without .cernerc, and no --dir from such a cwd.
func TestMCP_OutsideProject(t *testing.T) {
	t.Setenv("CERNE_CACHE_DIR", t.TempDir())
	t.Setenv("CERNE_ROOT", "")
	plain := t.TempDir()
	t.Chdir(plain)
	want, _, err := execCerneSplit(t, "guide", "settings", "--json")
	if err != nil {
		t.Fatalf("cerne guide: %v", err)
	}
	for _, dir := range []string{plain, ""} {
		cs, raw, stop := startMCP(t, dir)
		ins := cs.InitializeResult().Instructions
		for _, w := range []string{"living documentation", "not a cerne project", "guide", "cerne init"} {
			if !strings.Contains(ins, w) {
				t.Errorf("--dir %q: instructions lack %q: %q", dir, w, ins)
			}
		}
		res, err := cs.ListTools(context.Background(), nil)
		if err != nil {
			t.Fatalf("tools/list: %v", err)
		}
		if len(res.Tools) != 1 || res.Tools[0].Name != "guide" {
			t.Fatalf("--dir %q: tools = %+v, want only guide", dir, res.Tools)
		}
		if got := callTool(t, cs, "guide", map[string]any{"query": "settings"}); got != want {
			t.Errorf("--dir %q: guide differs from cerne guide --json:\n--- tool\n%s\n--- cli\n%s", dir, got, want)
		}
		if err := stop(); err != nil {
			t.Fatalf("--dir %q: cerne mcp: %v", dir, err)
		}
		assertOnlyFrames(t, raw, 3) // initialize, tools/list, tools/call
	}
}

// TestMCP_DirSubfolderIsNotTheProject: F-0456 criterion 5 — mcp skips the
// root --dir gate but keeps its rule: a --dir naming a subfolder of a project
// gets the guide-only server, never the project above it.
func TestMCP_DirSubfolderIsNotTheProject(t *testing.T) {
	projDir, _, _ := setupProject(t)
	sub := filepath.Join(projDir, "sub")
	if err := os.Mkdir(sub, 0o755); err != nil {
		t.Fatal(err)
	}
	cs, _, stop := startMCP(t, sub)
	res, err := cs.ListTools(context.Background(), nil)
	if err != nil {
		t.Fatalf("tools/list: %v", err)
	}
	if len(res.Tools) != 1 || res.Tools[0].Name != "guide" {
		t.Fatalf("tools = %+v, want only guide (the parent project must not be served)", res.Tools)
	}
	if err := stop(); err != nil {
		t.Fatalf("cerne mcp: %v", err)
	}
}

// TestMCP_RefusalsKept: F-0456 criterion 4 — only a missing project falls back
// to the guide: a .cernerc that does not load refuses with the error `cerne
// status` gives, and --project-files still refuses a folder without .cernerc.
func TestMCP_RefusalsKept(t *testing.T) {
	t.Setenv("CERNE_CACHE_DIR", t.TempDir())
	t.Setenv("CERNE_ROOT", "")
	broken := t.TempDir()
	if err := os.WriteFile(filepath.Join(broken, ".cernerc"), []byte("project_id = [\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	_, _, statusErr := execCerneSplit(t, "status", "--dir", broken)
	mOut, _, mcpErr := execCerneSplit(t, "mcp", "--dir", broken)
	if statusErr == nil || mcpErr == nil || mcpErr.Error() != statusErr.Error() {
		t.Fatalf("broken .cernerc: mcp = %v, want the status refusal %v", mcpErr, statusErr)
	}
	if mOut != "" {
		t.Fatalf("broken .cernerc: stdout must stay empty, got %q", mOut)
	}
	fOut, _, filesErr := execCerneSplit(t, "mcp", "--project-files", "--dir", t.TempDir())
	if !errors.Is(filesErr, project.ErrNoProject) || fOut != "" {
		t.Fatalf("--project-files outside a project: err = %v, stdout = %q; want ErrNoProject and no output", filesErr, fOut)
	}
	// F-0530: --read-only is accepted beside --project-files and changes nothing.
	if _, _, err := execCerneSplit(t, "mcp", "--project-files", "--read-only", "--dir", t.TempDir()); !errors.Is(err, project.ErrNoProject) {
		t.Fatalf("--project-files --read-only outside a project: err = %v, want ErrNoProject", err)
	}
}

// TestMCP_NoWriteTools: criterion 4 — every listed tool is read-only, the set is
// exactly the ten reading tools, and calling them all leaves the backend (the
// origin and the cached clone: HEAD and files) untouched. F-0530 crit. 8: this
// is the server started with --read-only. F-0536 crit. 4: tags is a read, so it is
// still served.
func TestMCP_NoWriteTools(t *testing.T) {
	projDir, origin, repoDir := mcpFixture(t)
	headBefore, cloneBefore, originBefore := gitHead(t, repoDir), treeDigest(t, repoDir), gitHead(t, origin)
	cs, _, stop := startMCP(t, projDir, "--read-only")
	if ins := cs.InitializeResult().Instructions; ins != "" { // F-0456 criterion 3
		t.Errorf("inside a project the server sends no instructions, got %q", ins)
	}
	res, err := cs.ListTools(context.Background(), nil)
	if err != nil {
		t.Fatalf("tools/list: %v", err)
	}
	var names []string
	for _, tool := range res.Tools {
		names = append(names, tool.Name)
		if tool.Annotations == nil || !tool.Annotations.ReadOnlyHint {
			t.Errorf("tool %s is not read-only", tool.Name)
		}
	}
	sort.Strings(names)
	if strings.Join(names, ",") != "ask,brief,context,gaps,guide,next,search,show,status,tags" {
		t.Fatalf("tools = %v, want exactly the ten reading tools", names)
	}
	for _, c := range allCalls {
		callTool(t, cs, c.tool, c.args)
	}
	if err := stop(); err != nil {
		t.Fatalf("cerne mcp: %v", err)
	}
	if after := gitHead(t, repoDir); after != headBefore {
		t.Fatalf("backend clone HEAD moved: %s -> %s", headBefore, after)
	}
	if treeDigest(t, repoDir) != cloneBefore {
		t.Fatal("backend clone files changed")
	}
	if after := gitHead(t, origin); after != originBefore {
		t.Fatalf("origin HEAD moved: %s -> %s", originBefore, after)
	}
}

// mcpCall is one tools/call answer: the text and whether it is a tool error.
// A protocol error fails the test: a refusal must reach the client as a tool
// result.
func mcpCall(t *testing.T, cs *sdk.ClientSession, name string, args map[string]any) (string, bool) {
	t.Helper()
	res, err := cs.CallTool(context.Background(), &sdk.CallToolParams{Name: name, Arguments: args})
	if err != nil {
		t.Fatalf("tools/call %s %v: protocol error %v, want a tool result", name, args, err)
	}
	if len(res.Content) != 1 {
		t.Fatalf("tools/call %s %v: %+v", name, args, res)
	}
	return res.Content[0].(*sdk.TextContent).Text, res.IsError
}

// wantDoc fails unless the backend document at rel carries exactly body.
func wantDoc(t *testing.T, repoDir, rel, id, body string) {
	t.Helper()
	got, err := os.ReadFile(filepath.Join(repoDir, rel))
	if err != nil {
		t.Fatal(err)
	}
	if want := "---\ncerne_id: " + id + "\n---\n\n" + strings.TrimSpace(body) + "\n"; string(got) != want {
		t.Fatalf("%s = %q, want %q", rel, got, want)
	}
}

// E-0007 crit. 3
// TestMCP_WriteToolsServed: F-0530 crit. 1 and 7 — by default the server adds
// exactly note_new, note_supersede, reference_new and runbook_new to the nine
// reading tools, none annotated read-only and only note_supersede destructive, while the
// reading tools stay read-only; no tool names a feature, epic, task, bug or
// decision.
func TestMCP_WriteToolsServed(t *testing.T) {
	projDir, _, _ := mcpFixture(t)
	cs, _, stop := startMCP(t, projDir)
	res, err := cs.ListTools(context.Background(), nil)
	if err != nil {
		t.Fatalf("tools/list: %v", err)
	}
	var names []string
	for _, tool := range res.Tools {
		names = append(names, tool.Name)
		a := tool.Annotations
		switch {
		case slices.Contains(mcp.WriteToolNames, tool.Name):
			// note_supersede retires a live note; the other three only add.
			destructive := tool.Name == "note_supersede"
			if a == nil || a.ReadOnlyHint || a.DestructiveHint == nil || *a.DestructiveHint != destructive {
				t.Errorf("write tool %s annotations = %+v, want readOnly false and destructive %v", tool.Name, a, destructive)
			}
		case a == nil || !a.ReadOnlyHint:
			t.Errorf("reading tool %s is not read-only", tool.Name)
		}
		for _, w := range []string{"feature", "epic", "task", "bug", "decision"} {
			if strings.Contains(tool.Name, w) {
				t.Errorf("tool %s touches a %s", tool.Name, w)
			}
		}
	}
	sort.Strings(names)
	if strings.Join(names, ",") != "ask,brief,context,gaps,guide,next,note_new,note_supersede,reference_new,research_new,runbook_new,search,show,status,tags" {
		t.Fatalf("tools = %v, want the ten reading tools and the five write tools", names)
	}
	if err := stop(); err != nil {
		t.Fatalf("cerne mcp: %v", err)
	}
}

// E-0007 crit. 2
// TestMCP_WriteToolsRecord: F-0530 crit. 2, 3 and 4 — note_new, reference_new
// and runbook_new record in the fixture's origin what the commands record, with
// the body sent as stdin, and answer with the created id; the session's stdout
// stays JSON-RPC frames only.
func TestMCP_WriteToolsRecord(t *testing.T) {
	projDir, origin, repoDir := mcpFixture(t)
	before := gitHead(t, origin)
	cs, raw, stop := startMCP(t, projDir)

	noteBody := "O índice SQLite é cache derivado: apague e reconstrua, nunca edite.\n"
	text := callTool(t, cs, "note_new", map[string]any{"title": "Índice é cache derivado", "body": noteBody,
		"components": []any{"sqlite"}, "facets": []any{"data"}, "informs": []any{"F-0001"}, "gist": "Rebuild the index, never edit it"})
	if !strings.Contains(text, "N-0002 created") {
		t.Fatalf("note_new = %q, want the created id", text)
	}
	refBody := "Tools carry annotations: readOnlyHint, destructiveHint.\n"
	if text := callTool(t, cs, "reference_new", map[string]any{"title": "MCP tool annotations", "url": "https://modelcontextprotocol.io/specification",
		"body": refBody, "components": []any{"mcp"}, "informs": []any{"F-0001"}}); !strings.Contains(text, "R-0001 registered") {
		t.Fatalf("reference_new = %q, want the created id", text)
	}
	rbBody := "# Publicar release\n\n1. Crie a tag.\n2. Confira o CI.\n"
	if text := callTool(t, cs, "runbook_new", map[string]any{"body": rbBody, "components": []any{"release"}, "facets": []any{"process"}}); !strings.Contains(text, "RB-0001 created") {
		t.Fatalf("runbook_new = %q, want the created id", text)
	}
	if err := stop(); err != nil {
		t.Fatalf("cerne mcp: %v", err)
	}
	assertOnlyFrames(t, raw, 4)

	if after := gitHead(t, origin); after == before || after != gitHead(t, repoDir) {
		t.Fatalf("origin %s (before %s), clone %s: the writes must be pushed", after, before, gitHead(t, repoDir))
	}
	wantDoc(t, repoDir, "content/notes/N-0002.md", "N-0002", noteBody)
	wantDoc(t, repoDir, "content/references/R-0001.md", "R-0001", refBody)
	wantDoc(t, repoDir, "content/runbooks/RB-0001.md", "RB-0001", rbBody)
	n, err := store.LoadNote(repoDir, "N-0002")
	if err != nil || n.Title != "Índice é cache derivado" || !slices.Equal(n.Components, []string{"sqlite"}) || !slices.Equal(n.Facets, []string{"data"}) ||
		!slices.Equal(n.Informs, []string{"F-0001"}) || n.Gist != "Rebuild the index, never edit it" {
		t.Fatalf("note = %+v (%v)", n, err)
	}
	r, err := store.LoadReference(repoDir, "R-0001")
	if err != nil || r.URL != "https://modelcontextprotocol.io/specification" || !r.External || !slices.Equal(r.Informs, []string{"F-0001"}) {
		t.Fatalf("reference = %+v (%v)", r, err)
	}
	if rb, err := store.LoadRunbook(repoDir, "RB-0001"); err != nil || rb.Title != "Publicar release" ||
		!slices.Equal(rb.Components, []string{"release"}) || !slices.Equal(rb.Facets, []string{"process"}) { // F-0808 crit. 3
		t.Fatalf("runbook = %+v (%v)", rb, err)
	}
}

// E-0007 crit. 2
// TestMCP_NoteSupersedeTool: F-0530 crit. 5 — with a body, note_supersede
// corrects a note in one call: the successor keeps the title and the tags,
// takes the gist given, and the old note ends superseded by it; with by, an
// existing note replaces it; with neither, the note is retired.
func TestMCP_NoteSupersedeTool(t *testing.T) {
	projDir, _, repoDir := mcpFixture(t)
	cs, _, stop := startMCP(t, projDir)
	callTool(t, cs, "note_new", map[string]any{"title": "Gate remoto exige procuração", "body": "Primeira versão.", "components": []any{"gates"}, "facets": []any{"process"}, "gist": "Peça a procuração"})
	text := callTool(t, cs, "note_supersede", map[string]any{"id": "N-0002", "reason": "corrigida", "body": "Versão corrigida.", "gist": "Peça a procuração assinada"})
	if !strings.Contains(text, "N-0003 created") || !strings.Contains(text, "N-0002: active → superseded") ||
		!strings.Contains(text, "  N-0003 inherits from N-0002: facets process · components gates · informs — · when —; gist: Peça a procuração assinada\n") {
		t.Fatalf("note_supersede with body = %q, want the ids, the transition and what the successor carries", text)
	}
	callTool(t, cs, "note_supersede", map[string]any{"id": "N-0001", "reason": "coberta pela N-0003", "by": "N-0003"})
	callTool(t, cs, "note_new", map[string]any{"title": "Nota temporária de sessão", "body": "x"})
	callTool(t, cs, "note_supersede", map[string]any{"id": "N-0004", "reason": "obsoleta"})
	// F-0530 crit. 6: a title with edge spaces is stored trimmed, as checked.
	callTool(t, cs, "note_new", map[string]any{"title": "Nota de título aparado", "body": "x"})
	callTool(t, cs, "note_supersede", map[string]any{"id": "N-0005", "reason": "r", "title": " Título aparado ", "body": "y"})
	if err := stop(); err != nil {
		t.Fatalf("cerne mcp: %v", err)
	}
	if n, err := store.LoadNote(repoDir, "N-0006"); err != nil || n.Title != "Título aparado" {
		t.Errorf("N-0006 title = %q (%v), want it trimmed", n.Title, err)
	}
	for id, by := range map[string]string{"N-0002": "N-0003", "N-0001": "N-0003", "N-0004": ""} {
		if n, err := store.LoadNote(repoDir, id); err != nil || n.State != domain.NoteSuperseded || n.SupersededBy != by {
			t.Errorf("%s = %+v (%v), want superseded by %q", id, n, err, by)
		}
	}
	succ, err := store.LoadNote(repoDir, "N-0003")
	if err != nil || succ.State != domain.NoteActive || succ.Title != "Gate remoto exige procuração" ||
		!slices.Equal(succ.Components, []string{"gates"}) || !slices.Equal(succ.Facets, []string{"process"}) || succ.Gist != "Peça a procuração assinada" {
		t.Fatalf("successor = %+v (%v), want active with the old title and tags and the new gist", succ, err)
	}
	wantDoc(t, repoDir, "content/notes/N-0003.md", "N-0003", "Versão corrigida.")
}

// TestMCP_WritesCarryAnAgentActor: F-0530 crit. 2 — client configs set no
// CERNE_ACTOR, so cerne mcp stamps CERNE_ACTOR=agent when it is unset: writes
// through the server record an agent actor, not the human default, and
// note_supersede (a lifecycle verb) still runs under it.
func TestMCP_WritesCarryAnAgentActor(t *testing.T) {
	projDir, _, repoDir := mcpFixture(t)
	t.Setenv("CERNE_ACTOR", "")
	os.Unsetenv("CERNE_ACTOR")
	cs, _, stop := startMCP(t, projDir)
	callTool(t, cs, "note_new", map[string]any{"title": "Escrita pelo cliente MCP", "body": "Primeira."})
	callTool(t, cs, "note_supersede", map[string]any{"id": "N-0002", "reason": "corrigida", "body": "Segunda."})
	if err := stop(); err != nil {
		t.Fatalf("cerne mcp: %v", err)
	}
	evs, err := store.ReadEvents(repoDir)
	if err != nil {
		t.Fatal(err)
	}
	last := evs[len(evs)-3:]
	for i, want := range [][2]string{{"note.created", "N-0002"}, {"note.created", "N-0003"}, {"note.superseded", "N-0002"}} {
		if last[i].Type != want[0] || last[i].EntityID != want[1] || !strings.HasPrefix(last[i].Actor, "agent:") {
			t.Errorf("event %d = %s %s by %q, want %s %s by an agent", i, last[i].Type, last[i].EntityID, last[i].Actor, want[0], want[1])
		}
	}
}

// TestMCP_WriteRefusals: F-0530 crit. 6 and 7 — a refused write reaches the
// client as a tool error with the command's or the boundary's message, and
// leaves the origin and the cached clone as they were. Golden-path notes, which
// can be promoted to a skill only through the CLI, are neither created nor changed through MCP.
func TestMCP_WriteRefusals(t *testing.T) {
	projDir, origin, repoDir := mcpFixture(t)
	golden := filepath.Join(t.TempDir(), "golden.md")
	mustWrite(t, golden, "Rode o release pelo script.\n")
	if out, err := execCerne(t, "note", "new", "Caminho dourado do release", "--component", "golden-path", "--file", golden, "--dir", projDir); err != nil {
		t.Fatalf("seed golden-path note: %v\n%s", err, out)
	}
	cs, _, stop := startMCP(t, projDir)
	callTool(t, cs, "note_new", map[string]any{"title": "Vocabulário de teste", "body": "x", "components": []any{"testing"}})
	callTool(t, cs, "reference_new", map[string]any{"title": "Fonte única", "url": "https://example.org/a", "body": "x"})
	originBefore, cloneBefore, treeBefore := gitHead(t, origin), gitHead(t, repoDir), treeDigest(t, repoDir)
	for _, c := range []struct {
		name, tool string
		args       map[string]any
		want       string
	}{
		{"duplicate note (F-0324)", "note_new", map[string]any{"title": "SSH gotcha", "body": "outro corpo"}, "note_supersede"},
		{"duplicate reference (F-0324)", "reference_new", map[string]any{"title": "Outra fonte", "url": "https://example.org/a", "body": "x"}, "R-0001"},
		{"near component (E-0005)", "note_new", map[string]any{"title": "Outro assunto bem diferente", "body": "x", "components": []any{"tests"}}, `use "testing"`},
		{"successor similar to another live note", "note_supersede", map[string]any{"id": "N-0003", "reason": "r", "title": "SSH gotcha", "body": "x"}, "N-0001"},
		{"unknown note", "note_supersede", map[string]any{"id": "N-0999", "reason": "r"}, "N-0999"},
		{"body with by", "note_supersede", map[string]any{"id": "N-0003", "reason": "r", "by": "N-0001", "body": "x"}, "--by"},
		{"title starting with -", "note_new", map[string]any{"title": "--force", "body": "x"}, `starts with "-"`},
		{"list item with a comma", "note_new", map[string]any{"title": "Lista quebrada", "body": "x", "components": []any{"a,b"}}, ""},
		{"title with a line break", "note_new", map[string]any{"title": "Título\n## Linha injetada", "body": "x"}, "must be one line"},
		// A blank title trims to none and the command takes the heading.
		{"blank title over a broken heading", "note_supersede", map[string]any{"id": "N-0003", "reason": "r", "title": " ", "body": "# Corrigida\r## Injetada\n\ntexto"}, "must be one line"},
		{"NBSP title over a broken heading", "note_supersede", map[string]any{"id": "N-0003", "reason": "r", "title": " ", "body": "# Corrigida\r## Injetada\n\ntexto"}, "must be one line"},
		{"new golden-path note", "note_new", map[string]any{"title": "Nova instrução de agente", "body": "x", "components": []any{"golden-path"}}, "a golden-path note can be promoted to an agent skill only through the CLI"},
		{"golden-path with a trailing space", "note_new", map[string]any{"title": "Instrução com espaço depois", "body": "x", "components": []any{"golden-path "}}, "a golden-path note can be promoted to an agent skill only through the CLI"},
		{"golden-path with a leading space", "note_new", map[string]any{"title": "Instrução com espaço antes", "body": "x", "components": []any{" golden-path"}}, "a golden-path note can be promoted to an agent skill only through the CLI"},
		{"golden-path reference", "reference_new", map[string]any{"title": "Fonte marcada", "url": "https://example.org/b", "body": "x", "components": []any{"golden-path"}}, "a golden-path note can be promoted to an agent skill only through the CLI"},
		{"retire a golden-path note", "note_supersede", map[string]any{"id": "N-0002", "reason": "r"}, "a golden-path note can be promoted to an agent skill only through the CLI"},
		{"correct a golden-path note", "note_supersede", map[string]any{"id": "N-0002", "reason": "r", "body": "Instrução trocada."}, "a golden-path note can be promoted to an agent skill only through the CLI"},
	} {
		text, isErr := mcpCall(t, cs, c.tool, c.args)
		if !isErr || !strings.Contains(text, c.want) {
			t.Errorf("%s: isError=%v text=%q, want a tool error naming %q", c.name, isErr, text, c.want)
		}
	}
	if err := stop(); err != nil {
		t.Fatalf("cerne mcp: %v", err)
	}
	if gitHead(t, origin) != originBefore || gitHead(t, repoDir) != cloneBefore || treeDigest(t, repoDir) != treeBefore {
		t.Fatal("a refused write changed the origin or the clone")
	}
}

// TestMCP_RefusalsNameOnlyWhatTheClientCanDo: F-0537 crit. 1, 2, 4 — a client
// without --force (F-0530) and without a retire tool is told the step it can
// take: the existing id, note_supersede, or a human at the CLI. Nothing is
// written.
func TestMCP_RefusalsNameOnlyWhatTheClientCanDo(t *testing.T) {
	projDir, origin, repoDir := mcpFixture(t)
	cs, _, stop := startMCP(t, projDir)
	callTool(t, cs, "note_new", map[string]any{"title": "Vocabulário de teste", "body": "x", "components": []any{"testing"}})
	callTool(t, cs, "reference_new", map[string]any{"title": "Fonte única", "url": "https://example.org/a", "body": "x"})
	originBefore, cloneBefore, treeBefore := gitHead(t, origin), gitHead(t, repoDir), treeDigest(t, repoDir)
	for _, c := range []struct {
		name, tool string
		args       map[string]any
		want, deny []string
	}{
		{"duplicate note", "note_new", map[string]any{"title": "SSH gotcha", "body": "outro corpo"},
			[]string{"N-0001", "already recorded", "call note_supersede with id N-0001", "cannot pass --force"}, []string{"proceed with --force", "cerne note supersede"}},
		{"duplicate reference", "reference_new", map[string]any{"title": "Outra fonte", "url": "https://example.org/a", "body": "x"},
			[]string{"R-0001", "already recorded", "show tool (id R-0001)", "cannot pass --force", "ask a human"}, []string{"proceed with --force", "retire", "note_supersede"}},
		{"near component", "note_new", map[string]any{"title": "Outro assunto bem diferente", "body": "x", "components": []any{"tests"}},
			[]string{`use "testing"`, "cannot pass --force", "ask a human"}, []string{"pass --force if", "cerne tags"}},
		{"two new near names", "note_new", map[string]any{"title": "Outro assunto qualquer", "body": "x", "components": []any{"kpack", "kpacks"}},
			[]string{`"kpacks" is close to "kpack"`, "keep one", "cannot pass --force"}, []string{"pass --force if"}},
	} {
		text, isErr := mcpCall(t, cs, c.tool, c.args)
		if !isErr {
			t.Errorf("%s: want a tool error, got %q", c.name, text)
		}
		for _, w := range c.want {
			if !strings.Contains(text, w) {
				t.Errorf("%s: %q does not say %q", c.name, text, w)
			}
		}
		for _, d := range c.deny {
			if strings.Contains(text, d) {
				t.Errorf("%s: %q still says %q", c.name, text, d)
			}
		}
	}
	if err := stop(); err != nil {
		t.Fatalf("cerne mcp: %v", err)
	}
	if gitHead(t, origin) != originBefore || gitHead(t, repoDir) != cloneBefore || treeDigest(t, repoDir) != treeBefore {
		t.Fatal("a refused write changed the origin or the clone")
	}
}

// TestMCP_ToolCommandsNeverTouchProcessStdio: the commands behind the MCP
// tools write only through cmd.OutOrStdout/ErrOrStderr. A direct os.Stdout,
// os.Stdin, fmt.Print* or os.Exit would corrupt the protocol channel (stdout)
// or kill the server, so any appearance in their sources fails here.
func TestMCP_ToolCommandsNeverTouchProcessStdio(t *testing.T) {
	banned := regexp.MustCompile(`os\.Stdout|os\.Stdin|os\.Exit\(|fmt\.Print(ln|f)?\(`)
	for _, name := range []string{"status", "brief", "next", "search", "show", "context", "ask", "note", "reference", "runbook"} {
		src, err := os.ReadFile(name + "cmd.go")
		if err != nil {
			t.Fatal(err)
		}
		for i, line := range strings.Split(string(src), "\n") {
			if m := banned.FindString(line); m != "" {
				t.Errorf("%scmd.go:%d uses %s — write through cmd.OutOrStdout()/ErrOrStderr() instead (cerne mcp serves it over stdio)", name, i+1, m)
			}
		}
	}
}

// TestMCP_DirFlagDocumented: MCP clients rarely honour a cwd for stdio
// servers, so a global config names the project with --dir: it is visible.
func TestMCP_DirFlagDocumented(t *testing.T) {
	out, err := execCerne(t, "mcp", "--help")
	if err != nil {
		t.Fatalf("mcp --help: %v", err)
	}
	if !strings.Contains(out, "--dir") {
		t.Fatalf("mcp --help does not document --dir:\n%s", out)
	}
}

// TestMCP_HelpNamesEveryTool: the help's tool list is the one the server
// registers, so a new tool cannot ship undocumented (guide did); F-0530: the
// write tools included, and the --read-only switch that drops them.
func TestMCP_HelpNamesEveryTool(t *testing.T) {
	out, err := execCerne(t, "mcp", "--help")
	if err != nil {
		t.Fatalf("mcp --help: %v", err)
	}
	if !strings.Contains(out, "--read-only") {
		t.Fatalf("mcp --help does not document --read-only:\n%s", out)
	}
	ctx := context.Background()
	st, ct := sdk.NewInMemoryTransports()
	if _, err := mcp.NewServer("test", func([]string, string) ([]byte, error) { return nil, nil }, true).Connect(ctx, st, nil); err != nil {
		t.Fatalf("server connect: %v", err)
	}
	cs, err := sdk.NewClient(&sdk.Implementation{Name: "test-client", Version: "v0"}, nil).Connect(ctx, ct, nil)
	if err != nil {
		t.Fatalf("client connect: %v", err)
	}
	defer cs.Close()
	res, err := cs.ListTools(ctx, nil)
	if err != nil {
		t.Fatalf("tools/list: %v", err)
	}
	line := regexp.MustCompile(`Tools: ([a-z_, ]+)\.`).FindStringSubmatch(out)
	if line == nil {
		t.Fatalf("mcp --help has no \"Tools: …\" line:\n%s", out)
	}
	listed := map[string]bool{}
	for _, name := range strings.Split(line[1], ", ") {
		listed[name] = true
	}
	for _, tool := range res.Tools {
		if !listed[tool.Name] {
			t.Errorf("mcp --help does not name the %q tool; its list: %s", tool.Name, line[1])
		}
	}
	if len(listed) != len(res.Tools) {
		t.Errorf("mcp --help names %d tools, the server registers %d", len(listed), len(res.Tools))
	}
}

// TestMCP_AskMakesNoModelCall: with a byo-key [llm] pointing at an endpoint
// nobody listens on, the plain `ask` tries the model and reports the failure
// on stderr (control: the config is live; F-0346 falls back to the sources),
// while the MCP ask tool answers with the sources and no such attempt.
func TestMCP_AskMakesNoModelCall(t *testing.T) {
	projDir, _, _ := mcpFixture(t)
	rc := filepath.Join(projDir, ".cernerc")
	data, err := os.ReadFile(rc)
	if err != nil {
		t.Fatal(err)
	}
	mustWrite(t, rc, string(data)+"\n[llm]\nmode = \"byo-key\"\nbase_url = \"http://127.0.0.1:1\"\nkey_env = \"CERNE_TEST_KEY\"\n")
	t.Setenv("CERNE_TEST_KEY", "test-key")
	if _, stderr, _ := execCerneSplit(t, "ask", "qual banco usar?", "--dir", projDir); !strings.Contains(stderr, "the model failed") {
		t.Fatalf("control: plain ask did not try the unreachable model; stderr:\n%s", stderr)
	}
	if _, stderr, err := execCerneSplit(t, "ask", "qual banco usar?", "--json", "--dir", projDir); err != nil || strings.Contains(stderr, "model") {
		t.Fatalf("ask --json touched the model: err=%v stderr=%q", err, stderr)
	}

	cs, _, stop := startMCP(t, projDir)
	text := callTool(t, cs, "ask", map[string]any{"question": "qual banco usar?"})
	if err := stop(); err != nil {
		t.Fatalf("cerne mcp: %v", err)
	}
	var got struct {
		Sources []json.RawMessage `json:"sources"`
	}
	if err := json.Unmarshal([]byte(text), &got); err != nil || len(got.Sources) == 0 {
		t.Fatalf("ask tool = %q (err %v), want sources", text, err)
	}
}

func TestMCPProjectFileSnapshot(t *testing.T) {
	dir := t.TempDir()
	gitRun(t, dir, "init", "-q")
	write := func(name, text string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(dir, name), []byte(text), 0600); err != nil {
			t.Fatal(err)
		}
	}
	write(".cernerc", "project_id = \"demo\"\nbackend = \"unused.git\"\n")
	write("Stage.yaml", "sky:\n  sunrise\n")
	write("credentials.json", "private")
	write("scene.bin", "binary\x00data")
	gitRun(t, dir, "add", ".")
	gitRun(t, dir, "commit", "-qm", "fixture")
	write("Stage.yaml", "uncommitted")
	write("local.yaml", "untracked")
	cs, _, _ := startMCP(t, dir, "--project-files")
	if got := callTool(t, cs, "find_files", map[string]any{"query": "YAML"}); got != "Stage.yaml" {
		t.Fatalf("paths = %q", got)
	}
	if got := callTool(t, cs, "read_file", map[string]any{"path": "Stage.yaml", "start": 2}); got != "2\t  sunrise\n" {
		t.Fatalf("excerpt = %q", got)
	}
	for _, path := range []string{"local.yaml", "credentials.json", ".cernerc", "../Stage.yaml", "scene.bin"} {
		res, err := cs.CallTool(t.Context(), &sdk.CallToolParams{Name: "read_file", Arguments: map[string]any{"path": path}})
		if err != nil || !res.IsError {
			t.Errorf("read %q: %v %v", path, res, err)
		}
	}
}

// TestCodexChatTurnWritesNothing (F-0439 criterion 4): a Codex chat turn gets
// the project-files server and cerne's read tools. Calling every tool of both
// leaves the project, the cache (clone and index) and the origin as they were.
func TestCodexChatTurnWritesNothing(t *testing.T) {
	projDir, origin, repoDir := mcpFixture(t)
	if err := os.WriteFile(filepath.Join(projDir, "Stage.yaml"), []byte("sky: sunrise\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	gitRun(t, projDir, "init", "-q")
	gitRun(t, projDir, "add", "Stage.yaml")
	gitRun(t, projDir, "commit", "-qm", "stage")
	cache := os.Getenv("CERNE_CACHE_DIR")
	if cache == "" {
		t.Fatal("setupProject must isolate CERNE_CACHE_DIR")
	}
	proj, cch, clone, orig := treeDigest(t, projDir), treeDigest(t, cache), treeDigest(t, repoDir), gitHead(t, origin)
	headProj := gitHead(t, projDir)

	// A tool that fails early is a no-op the hashes cannot see: every tool the
	// turn is given must run for real (callTool fails on an error result) and
	// answer something. The turn's server is read-only (F-0530 crit. 8).
	called := map[string]bool{}
	cs, _, stop := startMCP(t, projDir, "--read-only")
	for _, c := range allCalls {
		if strings.TrimSpace(callTool(t, cs, c.tool, c.args)) == "" {
			t.Errorf("tool %s %v answered nothing", c.tool, c.args)
		}
		called[c.tool] = true
	}
	for _, name := range mcp.ToolNames {
		if !called[name] {
			t.Errorf("tool %s is given to the turn but never called here", name)
		}
	}
	if err := stop(); err != nil {
		t.Fatalf("cerne mcp: %v", err)
	}
	cs, _, stop = startMCP(t, projDir, "--project-files")
	if got := callTool(t, cs, "find_files", map[string]any{"query": "stage"}); got != "Stage.yaml" {
		t.Fatalf("find_files = %q", got)
	}
	callTool(t, cs, "read_file", map[string]any{"path": "Stage.yaml"})
	if err := stop(); err != nil {
		t.Fatalf("cerne mcp --project-files: %v", err)
	}
	if treeDigest(t, projDir) != proj || gitHead(t, projDir) != headProj {
		t.Error("the project changed")
	}
	if treeDigest(t, cache) != cch {
		t.Error("the cache changed")
	}
	if treeDigest(t, repoDir) != clone || gitHead(t, origin) != orig {
		t.Error("the backend clone or origin changed")
	}
}

// F-0604 crit. 7: with a query log present, the gaps tool on a --read-only
// server answers the list and leaves the cache (log included), the clone, the
// origin and the project as they were; a write-enabled server logs the call
// like any command (F-0591), which is the only trace.
func TestMCPGapsReadOnlyWritesNothing(t *testing.T) {
	projDir, origin, repoDir := mcpFixture(t)
	cache := os.Getenv("CERNE_CACHE_DIR")
	app.RecordQuery(filepath.Dir(repoDir), time.Now().Add(-time.Hour), "search", "mcp", "agent", "kubernetes", 0, nil)
	proj, cch, clone, orig := treeDigest(t, projDir), treeDigest(t, cache), treeDigest(t, repoDir), gitHead(t, origin)

	cs, _, stop := startMCP(t, projDir, "--read-only")
	if got := callTool(t, cs, "gaps", map[string]any{"days": 3}); !strings.Contains(got, "kubernetes") {
		t.Fatalf("gaps = %q, want the logged miss", got)
	}
	if err := stop(); err != nil {
		t.Fatalf("cerne mcp: %v", err)
	}
	if treeDigest(t, projDir) != proj || treeDigest(t, cache) != cch || treeDigest(t, repoDir) != clone || gitHead(t, origin) != orig {
		t.Error("a read-only gaps call changed the project, the cache, the clone or the origin")
	}
	if got := callLog(t, filepath.Dir(repoDir)); len(got) != 0 {
		t.Errorf("read-only call log = %+v, want none", got)
	}

	cs, _, stop = startMCP(t, projDir)
	callTool(t, cs, "gaps", map[string]any{})
	if err := stop(); err != nil {
		t.Fatalf("cerne mcp: %v", err)
	}
	if got := callLog(t, filepath.Dir(repoDir)); len(got) != 1 || got[0].Command != "gaps" || got[0].Channel != "mcp" {
		t.Errorf("write-enabled call log = %+v, want one gaps line", got)
	}
}

func indexFiles(t *testing.T, cache string) []string {
	t.Helper()
	var out []string
	_ = filepath.WalkDir(cache, func(p string, d os.DirEntry, _ error) error {
		if d != nil && !d.IsDir() && filepath.Base(p) == "index.db" {
			out = append(out, p)
		}
		return nil
	})
	return out
}

// TestCodexChatColdIndexRebuildsOnlyTheDerivedCache (F-0439 criterion 4): the
// warm case is TestCodexChatTurnWritesNothing (the cache digest is unchanged).
// On a cold index `search` rebuilds index.db — a derived, rebuildable cache,
// accepted — and still leaves the project, the backend clone and the origin
// untouched.
func TestCodexChatColdIndexRebuildsOnlyTheDerivedCache(t *testing.T) {
	projDir, origin, repoDir := mcpFixture(t)
	cache := os.Getenv("CERNE_CACHE_DIR")
	for _, f := range indexFiles(t, cache) {
		if err := os.Remove(f); err != nil {
			t.Fatal(err)
		}
	}
	proj, clone, orig := treeDigest(t, projDir), treeDigest(t, repoDir), gitHead(t, origin)
	cs, _, stop := startMCP(t, projDir)
	if got := callTool(t, cs, "search", map[string]any{"query": "Postgres"}); !strings.Contains(got, "Postgres") {
		t.Fatalf("search on a cold index = %q", got)
	}
	if err := stop(); err != nil {
		t.Fatal(err)
	}
	if len(indexFiles(t, cache)) == 0 {
		t.Error("expected the cold search to rebuild index.db")
	}
	if treeDigest(t, projDir) != proj || treeDigest(t, repoDir) != clone || gitHead(t, origin) != orig {
		t.Error("a cold search changed the project, the clone or the origin")
	}
}

// B-0115: the context tool of a --read-only server delivers the package and
// leaves the cache (the note-delivery log included), the clone, the origin and
// the project as they were; a write-enabled server still records the delivery.
func TestMCPContextReadOnlyRecordsNoDelivery(t *testing.T) {
	projDir := contextProject(t)
	repoDir := filepath.Join(os.Getenv("CERNE_CACHE_DIR"), "demo", "repo")
	cache := os.Getenv("CERNE_CACHE_DIR")
	proj, cch, clone := treeDigest(t, projDir), treeDigest(t, cache), treeDigest(t, repoDir)

	cs, _, stop := startMCP(t, projDir, "--read-only")
	if got := callTool(t, cs, "context", map[string]any{"id": "F-0001"}); !strings.Contains(got, "N-0001") {
		t.Fatalf("context = %q, want the linked note", got)
	}
	if err := stop(); err != nil {
		t.Fatalf("cerne mcp: %v", err)
	}
	if n := deliveries(t, repoDir, "N-0001"); n != 0 {
		t.Errorf("read-only deliveries = %d, want 0", n)
	}
	if treeDigest(t, projDir) != proj || treeDigest(t, cache) != cch || treeDigest(t, repoDir) != clone {
		t.Error("a read-only context call changed the project, the cache or the clone")
	}

	cs, _, stop = startMCP(t, projDir)
	callTool(t, cs, "context", map[string]any{"id": "F-0001"})
	if err := stop(); err != nil {
		t.Fatalf("cerne mcp: %v", err)
	}
	if n := deliveries(t, repoDir, "N-0001"); n != 1 {
		t.Errorf("write-enabled deliveries = %d, want 1", n)
	}
}

// TestMCP_PluginRootServesTheClientRoot (F-0626 crit. 9): a server a plugin
// starts in its own root (PLUGIN_ROOT, no --dir) asks the client for its roots
// and serves the first one that is a cerne project — never the plugin's own
// .cernerc, whose backend is not the user's.
func TestMCP_PluginRootServesTheClientRoot(t *testing.T) { // F-0626 crit. 9
	projDir, _, _ := mcpFixture(t)
	t.Setenv("CERNE_ROOT", "")
	pluginRoot := t.TempDir()
	if err := os.WriteFile(filepath.Join(pluginRoot, ".cernerc"), []byte("project_id = \"plugin-root-project\"\nbackend = \"/nonexistent/backend.git\"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PLUGIN_ROOT", pluginRoot)
	plain := t.TempDir()
	want, _, err := execCerneSplit(t, "brief", "--json", "--dir", projDir)
	if err != nil {
		t.Fatal(err)
	}
	toolNames := func(cs *sdk.ClientSession) []string {
		res, err := cs.ListTools(context.Background(), nil)
		if err != nil {
			t.Fatalf("tools/list: %v", err)
		}
		var names []string
		for _, tl := range res.Tools {
			names = append(names, tl.Name)
		}
		return names
	}
	cases := []struct {
		name  string
		cwd   string
		roots []string
		proto string
		tools int
	}{
		{"a root with a cerne project", pluginRoot, []string{"file://" + plain, "file://" + projDir}, "2025-11-25", 15},
		{"no roots", pluginRoot, nil, "2025-11-25", 1},
		{"no root is a cerne project", pluginRoot, []string{"file://" + plain}, "2025-11-25", 1},
		// Protocol 2026-07-28 forbids roots/list mid-request (SEP-2322): the guide only, no error.
		{"a client on protocol 2026-07-28", pluginRoot, []string{"file://" + projDir}, "", 1},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			t.Chdir(c.cwd)
			cs, _, stop := startMCPRoots(t, c.roots, c.proto, "")
			if names := toolNames(cs); len(names) != c.tools {
				t.Fatalf("tools = %v, want %d", names, c.tools)
			}
			if c.tools > 1 {
				if got := callTool(t, cs, "brief", nil); got != want {
					t.Errorf("brief is not the client root's:\n--- tool\n%s\n--- cli\n%s", got, want)
				}
			}
			if err := stop(); err != nil {
				t.Fatalf("cerne mcp: %v", err)
			}
		})
	}
	if _, err := os.Stat(filepath.Join(os.Getenv("CERNE_CACHE_DIR"), "plugin-root-project")); !os.IsNotExist(err) {
		t.Errorf("the plugin root's project was resolved: cache stat err %v", err)
	}

	// Control: a cwd outside PLUGIN_ROOT is served as before, roots or not.
	t.Run("outside the plugin root", func(t *testing.T) {
		t.Chdir(projDir)
		cs, _, stop := startMCPRoots(t, []string{"file://" + plain}, "2025-11-25", "")
		if names := toolNames(cs); len(names) != 15 {
			t.Fatalf("tools = %v, want the cwd project's 15", names)
		}
		if err := stop(); err != nil {
			t.Fatal(err)
		}
	})
}

// TestMCP_PluginRootServesSessionCwd (F-0626 crit. 9): Copilot CLI speaks MCP
// 2026-07-28 (no initialize, no roots) but puts the session directory in
// COPILOT_SESSION_CWD; a server a plugin starts in its own root serves the
// project found from it, never the plugin's own .cernerc.
func TestMCP_PluginRootServesSessionCwd(t *testing.T) { // F-0626 crit. 9
	projDir, _, _ := mcpFixture(t)
	t.Setenv("CERNE_ROOT", "")
	pluginRoot := t.TempDir()
	if err := os.WriteFile(filepath.Join(pluginRoot, ".cernerc"), []byte("project_id = \"plugin-root-project\"\nbackend = \"/nonexistent/backend.git\"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PLUGIN_ROOT", pluginRoot)
	sub := filepath.Join(projDir, "deep", "er")
	if err := os.MkdirAll(sub, 0o755); err != nil {
		t.Fatal(err)
	}
	inside := filepath.Join(pluginRoot, "sub")
	if err := os.MkdirAll(inside, 0o755); err != nil {
		t.Fatal(err)
	}
	want, _, err := execCerneSplit(t, "brief", "--json", "--dir", projDir)
	if err != nil {
		t.Fatal(err)
	}
	cases := []struct {
		name  string
		env   string
		tools int
	}{
		{"the project itself", projDir, 15},
		{"a subfolder of the project", sub, 15},
		{"inside the plugin root counts as absent", inside, 1},
		{"outside any project", t.TempDir(), 1},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			t.Chdir(pluginRoot)
			t.Setenv("COPILOT_SESSION_CWD", c.env)
			cs, _, stop := startMCPRoots(t, nil, "2025-11-25", "")
			res, err := cs.ListTools(context.Background(), nil)
			if err != nil {
				t.Fatalf("tools/list: %v", err)
			}
			if len(res.Tools) != c.tools {
				t.Fatalf("tools = %d, want %d", len(res.Tools), c.tools)
			}
			if c.tools > 1 {
				if got := callTool(t, cs, "brief", nil); got != want {
					t.Errorf("brief is not the session project's:\n--- tool\n%s\n--- cli\n%s", got, want)
				}
			}
			if err := stop(); err != nil {
				t.Fatalf("cerne mcp: %v", err)
			}
		})
	}
	if _, err := os.Stat(filepath.Join(os.Getenv("CERNE_CACHE_DIR"), "plugin-root-project")); !os.IsNotExist(err) {
		t.Errorf("the plugin root's project was resolved: cache stat err %v", err)
	}
}

// F-0774 crit. 9: through the real command, a file outside the project is
// refused.
func TestMCPContextAboutRefusesAPathOutside(t *testing.T) {
	projDir := contextProject(t)
	cs, _, stop := startMCP(t, projDir)
	res, err := cs.CallTool(context.Background(), &sdk.CallToolParams{Name: "context",
		Arguments: map[string]any{"about": []any{"conta"}, "file": []any{"../x.go"}}})
	if err != nil || !res.IsError {
		t.Fatalf("err=%v res=%+v", err, res)
	}
	if text := res.Content[0].(*sdk.TextContent).Text; !strings.Contains(text, errOutsideProject.Error()) {
		t.Errorf("refusal: %s", text)
	}
	if err := stop(); err != nil {
		t.Fatalf("cerne mcp: %v", err)
	}
}
