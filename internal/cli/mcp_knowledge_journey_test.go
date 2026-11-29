package cli

import (
	"regexp"
	"strings"
	"testing"
)

// TestMCP_KnowledgeJourney: the knowledge project's whole journey, with no LLM
// and no shell for the agent. Init marks the project and closes with knowledge
// steps; one MCP session records three facts and corrects one; a NEW server and
// client on the same project finds them and reads the correction as current.
// This lives in internal/cli because startMCP drives an in-process client over
// the real `cerne mcp` command path there.
//
// E-0007 crit. 2, 4
func TestMCP_KnowledgeJourney(t *testing.T) {
	gitignoreEnv(t)
	dir := gitRepoDir(t)
	out, err := execInit(t, "--name", "know", "--knowledge", "--docs-language", "en", "--dir", dir)
	if err != nil {
		t.Fatalf("init: %v\n%s", err, out)
	}
	if !strings.Contains(out, "2. Ask your agent:") || strings.Contains(out, "Approve the spec") {
		t.Fatalf("init closing is not the knowledge one:\n%s", out)
	}

	created := regexp.MustCompile(`([A-Z]+-\d{4}) (?:created|registered)`)
	id := func(text string) string {
		m := created.FindStringSubmatch(text)
		if m == nil {
			t.Fatalf("no created id in %q", text)
		}
		return m[1]
	}

	// Session 1: three facts and one correction.
	cs, _, stop := startMCP(t, dir)
	backup := id(callTool(t, cs, "note_new", map[string]any{"title": "Backup retention", "body": "The backup runs on Sunday at 02:00 and keeps 30 days.\n"}))
	ref := id(callTool(t, cs, "reference_new", map[string]any{"title": "RFC 5321 line limit", "url": "https://www.rfc-editor.org/rfc/rfc5321", "body": "SMTP lines are limited to 998 characters plus CRLF.\n"}))
	callTool(t, cs, "note_new", map[string]any{"title": "Saturday on-call", "body": "The on-call engineer covers Saturday.\n"})
	text := callTool(t, cs, "note_supersede", map[string]any{"id": backup, "reason": "retention changed", "body": "The backup runs on Sunday at 02:00 and keeps 90 days.\n"})
	current := id(text)
	if current == backup {
		t.Fatalf("the successor reuses the old id %s", backup)
	}
	if err := stop(); err != nil {
		t.Fatalf("cerne mcp session 1: %v", err)
	}

	// Session 2: a new server and client on the same project.
	cs, _, stop = startMCP(t, dir)
	found := callTool(t, cs, "search", map[string]any{"query": "backup"})
	if !strings.Contains(found, current) {
		t.Errorf("search %q lacks the current note %s:\n%s", "backup", current, found)
	}
	if all := callTool(t, cs, "show", map[string]any{"id": current}); !strings.Contains(all, "90 days") {
		t.Errorf("show %s lacks the 90-day body:\n%s", current, all)
	}
	if old := callTool(t, cs, "show", map[string]any{"id": backup}); !strings.Contains(old, "superseded") || !strings.Contains(old, current) {
		t.Errorf("show %s does not say superseded by %s:\n%s", backup, current, old)
	}
	if r := callTool(t, cs, "show", map[string]any{"id": ref}); !strings.Contains(r, "https://www.rfc-editor.org/rfc/rfc5321") {
		t.Errorf("show %s lacks the URL:\n%s", ref, r)
	}
	if err := stop(); err != nil {
		t.Fatalf("cerne mcp session 2: %v", err)
	}
}
