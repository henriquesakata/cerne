package mcp

import (
	"context"
	"encoding/json"
	"errors"
	"reflect"
	"sort"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"
)

// fakeExec records every command line it is asked to run, with its stdin, and
// answers with a fixed JSON body, so the tool surface is tested without a cerne
// project.
type fakeExec struct {
	calls  [][]string
	stdins []string
}

func (f *fakeExec) run(args []string, stdin string) ([]byte, error) {
	f.calls = append(f.calls, args)
	f.stdins = append(f.stdins, stdin)
	if args[0] == "show" && len(args) > 1 && strings.HasPrefix(args[1], "N-") { // note_supersede's read: a note's shape
		return []byte(`{"kind":"note","entity":{"id":"` + args[1] + `","state":"active"}}`), nil
	}
	return []byte("{\"ok\": true}\n"), nil
}

// connect starts the server on an in-memory transport and returns a client
// session already past the initialize handshake.
func connect(t *testing.T, exec Exec) *sdk.ClientSession {
	t.Helper()
	return connectWith(t, exec, true)
}

// connectWith is connect with the server's writes on or off.
func connectWith(t *testing.T, exec Exec, write bool) *sdk.ClientSession {
	t.Helper()
	ctx := context.Background()
	st, ct := sdk.NewInMemoryTransports()
	if _, err := NewServer("test", exec, write).Connect(ctx, st, nil); err != nil {
		t.Fatalf("server connect: %v", err)
	}
	cs, err := sdk.NewClient(&sdk.Implementation{Name: "test-client", Version: "v0"}, nil).Connect(ctx, ct, nil)
	if err != nil {
		t.Fatalf("client connect (initialize): %v", err)
	}
	t.Cleanup(func() { _ = cs.Close() })
	return cs
}

// TestMCP_ListsTools: criterion 1 — after the handshake, tools/list names the
// read-only tools, each marked read-only; F-0530 crit. 1: and the write tools,
// none read-only, only note_supersede destructive.
// F-0536 crit. 3: the descriptions of note_new and reference_new send the agent
// to the tags tool before it creates a component.
func TestMCP_WriteDescriptionsCiteTags(t *testing.T) {
	cs := connect(t, (&fakeExec{}).run)
	res, err := cs.ListTools(context.Background(), nil)
	if err != nil {
		t.Fatalf("tools/list: %v", err)
	}
	seen := 0
	for _, tool := range res.Tools {
		if tool.Name != "note_new" && tool.Name != "reference_new" {
			continue
		}
		seen++
		if !strings.Contains(strings.ToLower(tool.Description), "read the tags tool before creating a component") {
			t.Errorf("%s description does not send the agent to the tags tool: %q", tool.Name, tool.Description)
		}
	}
	if seen != 2 {
		t.Fatalf("saw %d of note_new and reference_new", seen)
	}
}

func TestMCP_ListsTools(t *testing.T) {
	cs := connect(t, (&fakeExec{}).run)
	res, err := cs.ListTools(context.Background(), nil)
	if err != nil {
		t.Fatalf("tools/list: %v", err)
	}
	got := map[string]*sdk.ToolAnnotations{}
	for _, tool := range res.Tools {
		got[tool.Name] = tool.Annotations
	}
	for _, want := range []string{"status", "brief", "next", "search", "show", "context", "ask", "guide", "tags", "gaps"} {
		if a, ok := got[want]; !ok || a == nil || !a.ReadOnlyHint {
			t.Errorf("tool %s is missing or not annotated read-only: %+v", want, a)
		}
	}
	// note_supersede retires a live note: destructive; the other three only add.
	for want, destructive := range map[string]bool{"note_new": false, "note_supersede": true, "reference_new": false, "runbook_new": false, "research_new": false} {
		a, ok := got[want]
		if !ok || a == nil || a.ReadOnlyHint || a.DestructiveHint == nil || *a.DestructiveHint != destructive {
			t.Errorf("write tool %s is missing or not annotated as a write with destructive=%v: %+v", want, destructive, a)
		}
	}
}

// E-0007 crit. 3
// TestMCP_WriteToolArgv (F-0530 crit. 2, 3, 4, 5 and 7): each write tool maps its fields
// onto the matching command with every flag value as --flag=value, hands the
// body over as stdin, and never adds --force, --file, --when or --no-archive.
func TestMCP_WriteToolArgv(t *testing.T) {
	cases := []struct {
		tool  string
		args  map[string]any
		want  []string
		stdin string
	}{
		{"note_new", map[string]any{"title": "SSH gotcha", "body": "go-git ignores ~/.ssh/config"},
			[]string{"note", "new", "SSH gotcha"}, "go-git ignores ~/.ssh/config"},
		{"note_new", map[string]any{"title": "t", "body": "b", "components": []any{"gitea", "kpack"}, "facets": []any{"infra"}, "informs": []any{"F-0001", "D-0002"}, "gist": "-pin the host key"},
			[]string{"note", "new", "t", "--component=gitea,kpack", "--facet=infra", "--informs=F-0001,D-0002", "--gist=-pin the host key"}, "b"},
		// F-0548 crit. 11
		{"research_new", map[string]any{"question": " Which SDD pains? ", "body": "## Method\nx"},
			[]string{"research", "new", "Which SDD pains?"}, "## Method\nx"},
		{"research_new", map[string]any{"question": "q", "body": "b", "sources": []any{"R-0001", "R-0002"}, "follows": []any{"Q-0001:contradicts", "Q-0002:confirms"},
			"components": []any{"sdd"}, "facets": []any{"process"}, "informs": []any{"I-0016"}},
			[]string{"research", "new", "q", "--sources=R-0001,R-0002", "--follows=Q-0001:contradicts", "--follows=Q-0002:confirms", "--component=sdd", "--facet=process", "--informs=I-0016"}, "b"},
		{"reference_new", map[string]any{"title": "MCP spec", "url": "https://modelcontextprotocol.io/spec", "body": "summary"},
			[]string{"reference", "new", "MCP spec", "--url=https://modelcontextprotocol.io/spec"}, "summary"},
		{"reference_new", map[string]any{"title": "t", "url": "u", "body": "b", "components": []any{"mcp"}, "facets": []any{"code"}, "informs": []any{"F-0530"}},
			[]string{"reference", "new", "t", "--url=u", "--component=mcp", "--facet=code", "--informs=F-0530"}, "b"},
		{"runbook_new", map[string]any{"body": "# Release\n\n1. tag"}, []string{"runbook", "new"}, "# Release\n\n1. tag"},
		{"runbook_new", map[string]any{"body": "steps", "title": "Release"}, []string{"runbook", "new", "Release"}, "steps"},
		// F-0808 crit. 3
		{"runbook_new", map[string]any{"body": "steps", "title": "Release", "components": []any{"ci", "release"}, "facets": []any{"process"}},
			[]string{"runbook", "new", "Release", "--component=ci,release", "--facet=process"}, "steps"},
		{"runbook_new", map[string]any{"body": "# Release\r\n\r\n1. tag\r\n"}, []string{"runbook", "new"}, "# Release\r\n\r\n1. tag\r\n"}, // CRLF is one line break
		// F-0530 crit. 6: the value checked is the value forwarded: titles, the
		// reason and the URL go trimmed, and a blank optional title goes as none.
		{"note_new", map[string]any{"title": " Real ", "body": "b"}, []string{"note", "new", "Real"}, "b"},
		{"reference_new", map[string]any{"title": " Real ", "url": " https://example.org/a ", "body": "b"}, []string{"reference", "new", "Real", "--url=https://example.org/a"}, "b"},
		{"runbook_new", map[string]any{"title": " Real ", "body": "b"}, []string{"runbook", "new", "Real"}, "b"},
		{"runbook_new", map[string]any{"title": " ", "body": "# Release\n\n1. tag"}, []string{"runbook", "new"}, "# Release\n\n1. tag"},
		{"note_supersede", map[string]any{"id": "N-0001", "reason": " r ", "title": " Real ", "body": "b"}, []string{"note", "supersede", "N-0001", "--reason=r", "--title=Real"}, "b"},
		{"note_supersede", map[string]any{"id": "N-0001", "reason": "r", "title": " ", "body": "# Fixed\n\nb"}, []string{"note", "supersede", "N-0001", "--reason=r"}, "# Fixed\n\nb"},
		{"note_supersede", map[string]any{"id": "N-0001", "reason": "-obsolete"}, []string{"note", "supersede", "N-0001", "--reason=-obsolete"}, ""},
		{"note_supersede", map[string]any{"id": "N-0001", "reason": "r", "by": "N-0002"}, []string{"note", "supersede", "N-0001", "--reason=r", "--by=N-0002"}, ""},
		{"note_supersede", map[string]any{"id": "N-0001", "reason": "r", "body": "fixed", "title": "New title"}, []string{"note", "supersede", "N-0001", "--reason=r", "--title=New title"}, "fixed"},
		{"note_supersede", map[string]any{"id": "N-0001", "reason": "r", "body": "fixed", "gist": "-ask first"}, []string{"note", "supersede", "N-0001", "--reason=r", "--gist=-ask first"}, "fixed"},
	}
	for _, c := range cases {
		fe := &fakeExec{}
		cs := connect(t, fe.run)
		res, err := cs.CallTool(context.Background(), &sdk.CallToolParams{Name: c.tool, Arguments: c.args})
		if err != nil || res.IsError {
			t.Errorf("%s %v: err=%v res=%+v", c.tool, c.args, err, res)
			continue
		}
		// note_supersede first reads the note (the golden-path check), then writes.
		calls := 1
		if c.tool == "note_supersede" {
			calls = 2
			if len(fe.calls) == 2 && (!reflect.DeepEqual(fe.calls[0], []string{"show", c.args["id"].(string), "--json", "--no-read-log"}) || fe.stdins[0] != "") {
				t.Errorf("%s %v: first call %q stdin %q, want show --json --no-read-log and no stdin", c.tool, c.args, fe.calls[0], fe.stdins[0])
			}
		}
		last := len(fe.calls) - 1
		if len(fe.calls) != calls || !reflect.DeepEqual(fe.calls[last], c.want) || fe.stdins[last] != c.stdin {
			t.Errorf("%s %v: executor got %q stdin %q, want %q stdin %q", c.tool, c.args, fe.calls, fe.stdins, c.want, c.stdin)
			continue
		}
		for _, a := range fe.calls[last] {
			for _, banned := range []string{"--force", "--file", "--when", "--no-archive"} {
				if a == banned || strings.HasPrefix(a, banned+"=") {
					t.Errorf("%s: argv carries %s", c.tool, banned)
				}
			}
		}
	}
}

// TestMCP_GoldenPathStaysOut (F-0530 crit. 6 and 7): a golden-path note becomes
// an installed agent skill, so note_new refuses the component (however it is
// spelled) before any command runs, and note_supersede refuses a note that
// carries it after reading it, with or without a body, and never writes.
func TestMCP_GoldenPathStaysOut(t *testing.T) {
	// The command trims each item before it normalizes: an edge space must not
	// slip past as golden-path- or -golden-path.
	for _, comps := range [][]any{{"golden-path"}, {"gates", "Golden Path"}, {"golden-path "}, {" golden-path"}, {"\tGolden Path "}} {
		fe := &fakeExec{}
		text, isErr := callArgs(t, connect(t, fe.run), "note_new", map[string]any{"title": "t", "body": "b", "components": comps})
		if !isErr || !strings.Contains(text, "agent skill") || len(fe.calls) != 0 {
			t.Errorf("note_new %v: isError=%v text=%q calls=%q, want a refusal before any command", comps, isErr, text, fe.calls)
		}
		// A reference never becomes a skill today, but the tools keep one rule.
		fe = &fakeExec{}
		text, isErr = callArgs(t, connect(t, fe.run), "reference_new", map[string]any{"title": "t", "url": "u", "body": "b", "components": comps})
		if !isErr || !strings.Contains(text, "agent skill") || len(fe.calls) != 0 {
			t.Errorf("reference_new %v: isError=%v text=%q calls=%q, want a refusal before any command", comps, isErr, text, fe.calls)
		}
		// F-0808 crit. 3: a golden-path runbook becomes a skill too.
		fe = &fakeExec{}
		text, isErr = callArgs(t, connect(t, fe.run), "runbook_new", map[string]any{"body": "b", "components": comps})
		if !isErr || !strings.Contains(text, "agent skill") || len(fe.calls) != 0 {
			t.Errorf("runbook_new %v: isError=%v text=%q calls=%q, want a refusal before any command", comps, isErr, text, fe.calls)
		}
	}
	for _, args := range []map[string]any{
		{"id": "N-0001", "reason": "r"},
		{"id": "N-0001", "reason": "r", "body": "corrected"},
	} {
		var calls [][]string
		exec := func(a []string, _ string) ([]byte, error) {
			calls = append(calls, a)
			return []byte(`{"kind":"note","entity":{"id":"N-0001","components":["gates","golden-path"]}}`), nil
		}
		text, isErr := callArgs(t, connect(t, exec), "note_supersede", args)
		if !isErr || !strings.Contains(text, "a golden-path note can be promoted to an agent skill only through the CLI") {
			t.Errorf("note_supersede %v: isError=%v text=%q, want the golden-path refusal", args, isErr, text)
		}
		if len(calls) != 1 || calls[0][0] != "show" {
			t.Errorf("note_supersede %v: calls = %q, want only the read", args, calls)
		}
	}
}

// TestMCP_SupersedePreReadFailsClosed (F-0530 crit. 6 and 7): when the read
// before note_supersede fails, is not JSON, has no entity or is not a note, the
// call is refused and the write never runs.
func TestMCP_SupersedePreReadFailsClosed(t *testing.T) {
	for name, answer := range map[string]func() ([]byte, error){
		"show error":    func() ([]byte, error) { return nil, errors.New("note N-0001 not found in backend") },
		"not JSON":      func() ([]byte, error) { return []byte("N-0001  note  [active]\n"), nil },
		"no entity":     func() ([]byte, error) { return []byte(`{"kind":"note"}`), nil },
		"another shape": func() ([]byte, error) { return []byte(`{"ok": true}`), nil },
		"not a note":    func() ([]byte, error) { return []byte(`{"kind":"feature","entity":{"id":"N-0001"}}`), nil },
		"null entity":   func() ([]byte, error) { return []byte(`{"kind":"note","entity":null}`), nil },
	} {
		var calls [][]string
		exec := func(a []string, _ string) ([]byte, error) {
			calls = append(calls, a)
			return answer()
		}
		if _, isErr := callArgs(t, connect(t, exec), "note_supersede", map[string]any{"id": "N-0001", "reason": "r", "body": "b"}); !isErr {
			t.Errorf("%s: accepted, want a refusal", name)
		}
		if len(calls) != 1 || calls[0][0] != "show" {
			t.Errorf("%s: calls = %q, want only the read", name, calls)
		}
	}
}

func callArgs(t *testing.T, cs *sdk.ClientSession, name string, args map[string]any) (string, bool) {
	t.Helper()
	res, err := cs.CallTool(context.Background(), &sdk.CallToolParams{Name: name, Arguments: args})
	if err != nil {
		t.Fatalf("call %s: protocol error %v, want a tool result", name, err)
	}
	return res.Content[0].(*sdk.TextContent).Text, res.IsError
}

// TestMCP_WriteToolsRefuseBadArgs (F-0530 crit. 6): a positional that starts
// with "-", a malformed id, a missing or blank required field, a list item that
// is blank, holds a comma or starts with "-", and an unknown field are refused
// before any command runs.
func TestMCP_WriteToolsRefuseBadArgs(t *testing.T) {
	cases := []struct {
		tool string
		args map[string]any
	}{
		{"note_new", map[string]any{"title": "-h", "body": "b"}},
		{"note_new", map[string]any{"title": "--force", "body": "b"}},
		{"note_new", map[string]any{"title": "t"}},
		{"note_new", map[string]any{"title": "t", "body": "   "}},
		{"note_new", map[string]any{"body": "b"}},
		{"note_new", map[string]any{"title": "t", "body": "b", "components": []any{"a,b"}}},
		{"note_new", map[string]any{"title": "t", "body": "b", "facets": []any{"-x"}}},
		{"note_new", map[string]any{"title": "t", "body": "b", "informs": []any{""}}},
		{"note_new", map[string]any{"title": "t", "body": "b", "force": true}},
		{"reference_new", map[string]any{"title": "t", "body": "b"}},
		{"reference_new", map[string]any{"title": "t", "url": " ", "body": "b"}},
		{"reference_new", map[string]any{"title": "-t", "url": "u", "body": "b"}},
		{"reference_new", map[string]any{"title": "t", "url": "u", "body": "b", "no_archive": true}},
		{"research_new", map[string]any{"question": "-q", "body": "b"}},
		{"research_new", map[string]any{"question": "q"}},
		{"research_new", map[string]any{"body": "b"}},
		{"research_new", map[string]any{"question": "q", "body": "b", "sources": []any{"R-1,R-2"}}},
		{"research_new", map[string]any{"question": "q", "body": "b", "follows": []any{"-Q-1:confirms"}}},
		{"research_new", map[string]any{"question": "q", "body": "b", "force": true}},
		{"runbook_new", map[string]any{"title": "t"}},
		{"runbook_new", map[string]any{"title": "-t", "body": "b"}},
		{"note_supersede", map[string]any{"id": "--help", "reason": "r"}},
		{"note_supersede", map[string]any{"id": "N-1", "reason": "r"}},
		{"note_supersede", map[string]any{"id": "N-0001"}},
		{"note_supersede", map[string]any{"id": "N-0001", "reason": "  "}},
		{"note_supersede", map[string]any{"id": "N-0001", "reason": "r", "by": "../N-0002"}},
		{"note_supersede", map[string]any{"id": "N-0001", "reason": "r", "body": " \n"}},
		// A one-line field with a line break or another control character
		// would inject lines into CONTEXT.md and the commit message.
		{"note_new", map[string]any{"title": "a\nb", "body": "b"}},
		{"note_new", map[string]any{"title": "a\rb", "body": "b"}},
		{"note_new", map[string]any{"title": "t", "body": "b", "gist": "do this\nthen that"}},
		{"note_supersede", map[string]any{"id": "N-0001", "reason": "r\n## injected"}},
		{"note_supersede", map[string]any{"id": "N-0001", "reason": "r", "body": "b", "title": "t\x00"}},
		{"note_supersede", map[string]any{"id": "N-0001", "reason": "r", "body": "b", "gist": "g\x1b[31m"}},
		{"reference_new", map[string]any{"title": "t\nx", "url": "u", "body": "b"}}, // an edge break trims away; an inner one stays
		{"reference_new", map[string]any{"title": "t", "url": "https://example.org/\r\nX: y", "body": "b"}},
		{"runbook_new", map[string]any{"title": "t\tx", "body": "b"}},
		// F-0808 crit. 3
		{"runbook_new", map[string]any{"body": "b", "components": []any{"a,b"}}},
		{"runbook_new", map[string]any{"body": "b", "facets": []any{"-x"}}},
		// A title the command derives from the body's "# " heading is checked too.
		{"runbook_new", map[string]any{"body": "# Release\rInjected\n\n1. tag"}},
		{"runbook_new", map[string]any{"body": "# Release \x1b[31mred\n\n1. tag"}},
		{"note_supersede", map[string]any{"id": "N-0001", "reason": "r", "body": "# Fixed\rInjected\n\ntext"}},
		// A blank title trims to none, so the command falls back to the heading:
		// the heading is what gets checked.
		{"note_supersede", map[string]any{"id": "N-0001", "reason": "r", "title": " ", "body": "# Corrigida\r## Injetada\n\ntexto"}},
		{"note_supersede", map[string]any{"id": "N-0001", "reason": "r", "title": "\t", "body": "# Corrigida\r## Injetada\n\ntexto"}},
		{"note_supersede", map[string]any{"id": "N-0001", "reason": "r", "title": " ", "body": "# Corrigida\r## Injetada\n\ntexto"}},
		{"runbook_new", map[string]any{"title": " ", "body": "# Release\rInjected\n\n1. tag"}},
	}
	// Control: each tool exists and accepts a well-formed call, so a refusal
	// below is the argument's, not an unknown tool's.
	for tool, args := range map[string]map[string]any{
		"note_new":       {"title": "t", "body": "b"},
		"reference_new":  {"title": "t", "url": "u", "body": "b"},
		"runbook_new":    {"body": "b"},
		"research_new":   {"question": "q", "body": "b"},
		"note_supersede": {"id": "N-0001", "reason": "r"},
	} {
		if res, err := connect(t, (&fakeExec{}).run).CallTool(context.Background(), &sdk.CallToolParams{Name: tool, Arguments: args}); err != nil || res.IsError {
			t.Fatalf("control %s %v: err=%v res=%+v", tool, args, err, res)
		}
	}
	for _, c := range cases {
		fe := &fakeExec{}
		cs := connect(t, fe.run)
		res, err := cs.CallTool(context.Background(), &sdk.CallToolParams{Name: c.tool, Arguments: c.args})
		if err == nil && !res.IsError {
			t.Errorf("%s %v: accepted, want refusal", c.tool, c.args)
		}
		if len(fe.calls) != 0 {
			t.Errorf("%s %v: executor ran %q, want no command", c.tool, c.args, fe.calls)
		}
	}
}

// TestMCP_BriefRunsBriefJSON: the brief tool runs `brief --json` and returns
// the executor's bytes untouched as the text content.
func TestMCP_BriefRunsBriefJSON(t *testing.T) {
	fe := &fakeExec{}
	cs := connect(t, fe.run)
	res, err := cs.CallTool(context.Background(), &sdk.CallToolParams{Name: "brief", Arguments: map[string]any{}})
	if err != nil || res.IsError {
		t.Fatalf("call brief: err=%v res=%+v", err, res)
	}
	if len(fe.calls) != 1 || len(fe.calls[0]) != 2 || fe.calls[0][0] != "brief" || fe.calls[0][1] != "--json" {
		t.Fatalf("executor calls = %q, want [[brief --json]]", fe.calls)
	}
	if text := res.Content[0].(*sdk.TextContent).Text; text != "{\"ok\": true}\n" {
		t.Fatalf("content = %q, want the executor's bytes", text)
	}
}

// TestMCP_ToolArgv: every tool maps its typed fields, and only those, onto the
// matching command with --json, and a read tool hands the command no stdin.
func TestMCP_ToolArgv(t *testing.T) {
	cases := []struct {
		tool string
		args map[string]any
		want []string
	}{
		// F-0744 crit. 6: the live map by default, everything on request.
		{"status", map[string]any{}, []string{"status", "--json", "--open"}},
		{"status", map[string]any{"active": true}, []string{"status", "--json", "--open", "--active"}},
		{"status", map[string]any{"all": true}, []string{"status", "--json"}},
		{"status", map[string]any{"all": true, "active": true}, []string{"status", "--json", "--open", "--active"}},
		{"brief", map[string]any{}, []string{"brief", "--json"}},
		{"brief", map[string]any{"all": true}, []string{"brief", "--json", "--all"}},
		{"next", map[string]any{}, []string{"next", "--json"}},
		{"search", map[string]any{"query": "login google"}, []string{"search", "login google"}}, // F-0720 crit. 8
		// F-0764 crit. 7: base searches one linked base.
		{"search", map[string]any{"query": "x", "base": "plat"}, []string{"search", "x", "--base=plat"}},
		{"search", map[string]any{"query": "x", "history": true}, []string{"search", "x", "--history"}}, // F-0746 crit. 9
		{"search", map[string]any{"query": "x", "details": false, "limit": 5}, []string{"search", "x", "--limit", "5"}},
		{"search", map[string]any{"query": "x", "details": true}, []string{"search", "x", "--json", "--details"}}, // F-0720 crit. 8
		{"show", map[string]any{"id": "F-0363"}, []string{"show", "F-0363"}}, // F-0778 crit. 7
		{"show", map[string]any{"id": "RB-0001"}, []string{"show", "RB-0001"}},
		{"show", map[string]any{"id": "CV-0001"}, []string{"show", "CV-0001"}}, // F-0699 crit. 11
		// F-0778 crit. 7: only doc and details change the command.
		{"show", map[string]any{"id": "F-0363", "doc": "experience"}, []string{"show", "F-0363", "--doc", "experience"}},
		{"show", map[string]any{"id": "F-0363", "details": true}, []string{"show", "F-0363", "--json"}},
		{"show", map[string]any{"id": "F-0363", "doc": "plan", "details": true}, []string{"show", "F-0363", "--doc", "plan", "--json"}},
		{"ask", map[string]any{"question": "why sqlite?"}, []string{"ask", "why sqlite?", "--json"}},
		{"guide", map[string]any{"query": "change a setting"}, []string{"guide", "--json", "change a setting"}},
	}
	for _, c := range cases {
		fe := &fakeExec{}
		cs := connect(t, fe.run)
		res, err := cs.CallTool(context.Background(), &sdk.CallToolParams{Name: c.tool, Arguments: c.args})
		if err != nil || res.IsError {
			t.Errorf("%s %v: err=%v res=%+v", c.tool, c.args, err, res)
			continue
		}
		if len(fe.calls) != 1 || !reflect.DeepEqual(fe.calls[0], c.want) {
			t.Errorf("%s %v: executor calls = %q, want [%q]", c.tool, c.args, fe.calls, c.want)
		}
		if len(fe.stdins) != 1 || fe.stdins[0] != "" {
			t.Errorf("%s %v: stdin = %q, want none", c.tool, c.args, fe.stdins)
		}
	}
}

// TestMCP_RejectsFlagLikeArgs: a client value never becomes a flag or a path —
// a value starting with "-", an id off cerne's pattern, an out-of-range limit
// or an unknown field is refused before any command runs.
func TestMCP_RejectsFlagLikeArgs(t *testing.T) {
	cases := []struct {
		tool string
		args map[string]any
	}{
		{"show", map[string]any{"id": "--help"}},
		{"show", map[string]any{"id": "F-1"}},
		{"show", map[string]any{"id": "f-0001"}},
		{"show", map[string]any{"id": "../F-0001"}},
		{"show", map[string]any{"id": "F-0001 --all"}},
		{"show", map[string]any{}},
		{"show", map[string]any{"id": "F-0001", "dir": "/etc"}},
		{"show", map[string]any{"id": "F-0001", "doc": "errata"}}, // F-0778 crit. 7
		{"show", map[string]any{"id": "F-0001", "doc": "--all"}},
		{"search", map[string]any{"query": "-x"}},
		{"search", map[string]any{"query": "--dir=/etc"}},
		{"search", map[string]any{"query": ""}},
		{"search", map[string]any{"query": "x", "limit": 0}},
		{"search", map[string]any{"query": "x", "limit": 51}},
		{"search", map[string]any{"query": "x", "base": "Plat --dir=/etc"}},
		{"ask", map[string]any{"question": "-h"}},
		{"guide", map[string]any{"query": "-h"}},
		{"guide", map[string]any{"query": "  "}},
		{"ask", map[string]any{"question": "   "}},
		{"status", map[string]any{"dir": "/etc"}},
		{"brief", map[string]any{"all": "yes"}},
	}
	for _, c := range cases {
		fe := &fakeExec{}
		cs := connect(t, fe.run)
		res, err := cs.CallTool(context.Background(), &sdk.CallToolParams{Name: c.tool, Arguments: c.args})
		if err == nil && !res.IsError {
			t.Errorf("%s %v: accepted, want refusal", c.tool, c.args)
		}
		if len(fe.calls) != 0 {
			t.Errorf("%s %v: executor ran %q, want no command", c.tool, c.args, fe.calls)
		}
	}
}

// TestMCP_InputSchemasCarryLimits: the published schemas state the boundary
// rules, so a client sees them before calling (the handler still checks).
func TestMCP_InputSchemasCarryLimits(t *testing.T) {
	cs := connect(t, (&fakeExec{}).run)
	res, err := cs.ListTools(context.Background(), nil)
	if err != nil {
		t.Fatalf("tools/list: %v", err)
	}
	prop := map[string]map[string]any{}
	for _, tool := range res.Tools {
		b, _ := json.Marshal(tool.InputSchema)
		var s struct {
			Properties map[string]map[string]any `json:"properties"`
		}
		if err := json.Unmarshal(b, &s); err != nil {
			t.Fatal(err)
		}
		for name, p := range s.Properties {
			prop[tool.Name+"."+name] = p
		}
	}
	for key, want := range map[string]map[string]any{
		"search.limit": {"minimum": 1.0, "maximum": 50.0},
		"search.query": {"minLength": 1.0},
		"show.id":      {"pattern": `^([a-z][a-z0-9-]*:)?(origin:([a-z][a-z0-9-]*:)*)?[A-Z]+-\d{4,}$`}, // F-0763 crit. 19: the id of a linked base too; F-0791: of a note's origin
		"ask.question": {"minLength": 1.0},
		"guide.query":  {"minLength": 1.0},
	} {
		for k, v := range want {
			if prop[key][k] != v {
				t.Errorf("%s.%s = %v, want %v (schema %v)", key, k, prop[key][k], v, prop[key])
			}
		}
	}
}

func callText(t *testing.T, cs *sdk.ClientSession, name string) (string, bool) {
	t.Helper()
	res, err := cs.CallTool(context.Background(), &sdk.CallToolParams{Name: name, Arguments: map[string]any{}})
	if err != nil {
		t.Fatalf("call %s: protocol error %v, want a tool result", name, err)
	}
	return res.Content[0].(*sdk.TextContent).Text, res.IsError
}

// TestMCP_HungCallTimesOutThenBusy: a command that never returns costs its
// caller one deadline (a tool error), the next call is refused as busy at
// once instead of queueing behind it, and service resumes when it finishes.
func TestMCP_HungCallTimesOutThenBusy(t *testing.T) {
	old := callTimeout
	callTimeout = 100 * time.Millisecond
	t.Cleanup(func() { callTimeout = old })
	release := make(chan struct{})
	var n atomic.Int32
	cs := connect(t, func([]string, string) ([]byte, error) {
		if n.Add(1) == 1 {
			<-release
		}
		return []byte("{}\n"), nil
	})

	if text, isErr := callText(t, cs, "brief"); !isErr || !strings.Contains(text, "timed out") {
		t.Fatalf("hung call: isError=%v text=%q, want a timeout tool error", isErr, text)
	}
	start := time.Now()
	if text, isErr := callText(t, cs, "next"); !isErr || !strings.Contains(text, "busy") {
		t.Fatalf("call behind a hung one: isError=%v text=%q, want busy", isErr, text)
	}
	if d := time.Since(start); d > callTimeout/2 {
		t.Fatalf("busy refusal took %v: it blocked", d)
	}
	close(release)
	deadline := time.Now().Add(5 * time.Second)
	for {
		if _, isErr := callText(t, cs, "status"); !isErr {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("service did not resume after the hung command returned")
		}
		time.Sleep(10 * time.Millisecond)
	}
	if got := n.Load(); got != 2 {
		t.Fatalf("exec ran %d times, want 2 (the busy call never runs)", got)
	}
}

// TestMCP_PanicBecomesToolError: a command that panics answers its caller with
// a tool error and leaves the server serving.
func TestMCP_PanicBecomesToolError(t *testing.T) {
	var n atomic.Int32
	cs := connect(t, func([]string, string) ([]byte, error) {
		if n.Add(1) == 1 {
			panic("boom")
		}
		return []byte("{}\n"), nil
	})
	if text, isErr := callText(t, cs, "brief"); !isErr || !strings.Contains(text, "boom") {
		t.Fatalf("panicking call: isError=%v text=%q, want a tool error naming the panic", isErr, text)
	}
	if text, isErr := callText(t, cs, "brief"); isErr {
		t.Fatalf("call after a panic: %q, want service to go on", text)
	}
}

// TestToolNamesMatchServer (F-0444): ToolNames is the set served with writes
// off; F-0530 crit. 1, 7, 8: with writes on, ToolNames plus WriteToolNames,
// exactly.
func TestToolNamesMatchServer(t *testing.T) {
	for _, c := range []struct {
		write bool
		want  []string
	}{
		{false, ToolNames},
		{true, append(append([]string(nil), ToolNames...), WriteToolNames...)},
	} {
		res, err := connectWith(t, (&fakeExec{}).run, c.write).ListTools(context.Background(), nil)
		if err != nil {
			t.Fatal(err)
		}
		var served []string
		for _, tool := range res.Tools {
			served = append(served, tool.Name)
		}
		sort.Strings(served)
		want := append([]string(nil), c.want...)
		sort.Strings(want)
		if !reflect.DeepEqual(served, want) {
			t.Fatalf("write=%v: want %v, served %v", c.write, c.want, served)
		}
	}
	if !reflect.DeepEqual(WriteToolNames, []string{"note_new", "note_supersede", "reference_new", "runbook_new", "research_new"}) {
		t.Fatalf("WriteToolNames = %v: a new write tool needs its own spec (F-0530 crit. 7)", WriteToolNames)
	}
}

// F-0767 crit. 14: promoting is a person's act: MCP has no tool for it.
func TestMCP_NoPromoteTool(t *testing.T) {
	res, err := connectWith(t, (&fakeExec{}).run, true).ListTools(context.Background(), nil)
	if err != nil {
		t.Fatalf("tools/list: %v", err)
	}
	for _, tool := range res.Tools {
		if strings.Contains(tool.Name, "promot") || strings.Contains(tool.Name, "candidate") {
			t.Errorf("MCP gained the tool %s", tool.Name)
		}
	}
}

// F-0774 crit. 9: the context tool takes exactly one of id and about, file
// only with about, and a value that starts with "-" goes as a value.
func TestMCP_ContextAbout(t *testing.T) {
	for _, c := range []struct {
		args map[string]any
		want []string // nil: refused before any command
	}{
		{map[string]any{"id": "F-0001"}, []string{"context", "F-0001", "--json"}},
		{map[string]any{"about": []any{"a, b", "-c"}}, []string{"context", "--json", "--about=a, b", "--about=-c"}},
		{map[string]any{"about": []any{"a"}, "file": []any{"main.go", "-x.go"}, "budget": 9, "all": true},
			[]string{"context", "--json", "--about=a", "--file=main.go", "--file=-x.go", "--budget", "9", "--all"}},
		{map[string]any{"id": "F-0001", "about": []any{"a"}}, nil},
		{map[string]any{}, nil},
		{map[string]any{"about": []any{}}, nil},
		{map[string]any{"id": "F-0001", "file": []any{"main.go"}}, nil},
		{map[string]any{"file": []any{"main.go"}}, nil},
	} {
		fe := &fakeExec{}
		text, isErr := callArgs(t, connect(t, fe.run), "context", c.args)
		switch {
		case c.want == nil && (!isErr || len(fe.calls) != 0):
			t.Errorf("%v: isError=%v text=%q calls=%q, want a refusal", c.args, isErr, text, fe.calls)
		case c.want != nil && (isErr || len(fe.calls) != 1 || !reflect.DeepEqual(fe.calls[0], c.want)):
			t.Errorf("%v: isError=%v text=%q calls=%q, want %q", c.args, isErr, text, fe.calls, c.want)
		}
	}
}
