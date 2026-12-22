package cli

import (
	"strings"
	"testing"
	"time"
)

// B-0148: a subagent's compaction reaches the PreCompact hook with the parent's
// session id and the child's agent id (Codex 0.169.0, measured with no model).
// It records nothing for the parent, whose own compaction still counts, and
// the parent's Stop does not claim a compaction that never happened.
func TestSubagentCompactionLeavesParentAlone(t *testing.T) {
	for _, tc := range []struct{ format, sub, main string }{
		{"codex",
			`{"session_id":"sess-a","agent_id":"child","agent_type":"default","hook_event_name":"PreCompact","trigger":"auto","cwd":"__PROJ__"}`,
			`{"session_id":"sess-a","hook_event_name":"PreCompact","trigger":"auto","cwd":"__PROJ__"}`},
		{"claude",
			`{"session_id":"sess-a","agent_id":"child","agent_type":"Explore","hook_event_name":"PreCompact","trigger":"auto","cwd":"__PROJ__"}`,
			`{"session_id":"sess-a","hook_event_name":"PreCompact","trigger":"auto","cwd":"__PROJ__"}`},
		{"copilot",
			`{"sessionId":"child","parentAgentId":"sess-a","trigger":"auto","cwd":"__PROJ__"}`,
			`{"sessionId":"sess-a","trigger":"auto","cwd":"__PROJ__"}`},
	} {
		t.Run(tc.format, func(t *testing.T) {
			projDir, cacheDir, _ := boundWork(t, "sess-a")
			at := func(in string) string { return strings.Replace(in, `"__PROJ__"`, jsonString(projDir), 1) }
			if _, err := execCerneStdin(t, at(tc.sub), "hook", "precompact", "--format", tc.format); err != nil {
				t.Fatal(err)
			}
			if got := compactionLines(t, cacheDir, "sess-a"); len(got) != 0 {
				t.Fatalf("the subagent's compaction was recorded for its parent: %q", got)
			}
			out, err := execCerneStdin(t, at(`{"session_id":"sess-a","hook_event_name":"Stop","cwd":"__PROJ__"}`), "hook", "stop-check")
			if err != nil || !strings.Contains(out, "W-0001 is still active") || strings.Contains(out, "compacted") {
				t.Fatalf("parent's Stop: %q, %v; want the open work and no compaction", out, err)
			}
			if _, err := execCerneStdin(t, at(tc.main), "hook", "precompact", "--format", tc.format); err != nil {
				t.Fatal(err)
			}
			if got := compactionLines(t, cacheDir, "sess-a"); len(got) != 1 || !strings.HasPrefix(got[0], "W-0001 ") {
				t.Fatalf("the parent's own compaction was not recorded: %q", got)
			}
		})
	}
}

// B-0148: a subagent's tool hook does not take the resume that answers its
// parent's compaction; the parent gets it at its own next tool call.
func TestSubagentToolLeavesParentCompactionResume(t *testing.T) {
	projDir, _, repoDir := boundWork(t, "sess-a")
	saveHO(t, repoDir, "HO-0002", "W-0001", "run the suite", time.Now().UTC())
	at := func(in string) string { return strings.Replace(in, `"__PROJ__"`, jsonString(projDir), 1) }
	if _, err := execCerneStdin(t, at(`{"sessionId":"sess-a","trigger":"auto","cwd":"__PROJ__"}`), "hook", "precompact", "--format", "copilot"); err != nil {
		t.Fatal(err)
	}
	const tool = `"toolName":"bash","toolArgs":{"command":"ls"},"cwd":"__PROJ__"}`
	sub, err := execCerneStdin(t, at(`{"sessionId":"child","parentAgentId":"sess-a",`+tool), "hook", "tool-notes", "--after", "--format", "copilot")
	if err != nil || strings.Contains(sub, "AFTER COMPACTION") {
		t.Fatalf("subagent took its parent's resume: %q, %v", sub, err)
	}
	main, err := execCerneStdin(t, at(`{"sessionId":"sess-a",`+tool), "hook", "tool-notes", "--after", "--format", "copilot")
	if err != nil || !strings.Contains(main, "AFTER COMPACTION") || !strings.Contains(main, "HO-0002") {
		t.Fatalf("parent lost its resume: %q, %v", main, err)
	}
}
