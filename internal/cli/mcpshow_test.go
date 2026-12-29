package cli

import (
	"context"
	"testing"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/henriquesakata/cerne/internal/domain"
)

// F-0778 crit. 7: the show tool returns what the command prints, byte for byte,
// whatever the kind and the state of the item; only doc and details change the
// command, and the command's refusal comes back as the tool's error.
func TestMCP_ShowMatchesTextCommand(t *testing.T) {
	projDir, _, repoDir := mcpFixture(t) // F-0001 candidate, D-0001, N-0001
	seedDocFeature(t, repoDir, "F-0002", domain.StateDone, realDoc("F-0002", "Spec."), realDoc("F-0002", "Plano."))
	writeDoc(t, repoDir, "F-0002", "result.md", realDoc("F-0002", "## Resultado\n\nFeito."))
	seedDocFeature(t, repoDir, "F-0003", domain.StateInDevelopment, realDoc("F-0003", "Spec."), realDoc("F-0003", "Plano."))
	commitBackend(t, repoDir)

	calls := []struct {
		args map[string]any
		cli  []string
	}{
		{map[string]any{"id": "F-0002"}, []string{"show", "F-0002"}},
		{map[string]any{"id": "F-0003"}, []string{"show", "F-0003"}},
		{map[string]any{"id": "N-0001"}, []string{"show", "N-0001"}},
		{map[string]any{"id": "D-0001"}, []string{"show", "D-0001"}},
		{map[string]any{"id": "F-0002", "doc": "result"}, []string{"show", "F-0002", "--doc", "result"}},
		{map[string]any{"id": "F-0002", "doc": "experience"}, []string{"show", "F-0002", "--doc", "experience"}},
		{map[string]any{"id": "F-0002", "details": true}, []string{"show", "F-0002", "--json"}},
		{map[string]any{"id": "F-0002", "doc": "spec", "details": true}, []string{"show", "F-0002", "--doc", "spec", "--json"}},
	}
	refused := []struct {
		args map[string]any
		cli  []string
		says string
	}{
		{map[string]any{"id": "N-0001", "doc": "result"}, []string{"show", "N-0001", "--doc", "result"}, "only features have spec/plan/result documents"},
		{map[string]any{"id": "F-0003", "doc": "result"}, []string{"show", "F-0003", "--doc", "result"}, "not written yet"},
	}
	cs, _, stop := startMCP(t, projDir)
	got := make([]string, len(calls))
	for i, c := range calls {
		got[i] = callTool(t, cs, "show", c.args)
	}
	errs := make([]string, len(refused))
	for i, c := range refused {
		res, err := cs.CallTool(context.Background(), &sdk.CallToolParams{Name: "show", Arguments: c.args})
		if err != nil || !res.IsError {
			t.Fatalf("show %v: err=%v res=%+v, want a tool error", c.args, err, res)
		}
		errs[i] = res.Content[0].(*sdk.TextContent).Text
	}
	if err := stop(); err != nil {
		t.Fatalf("cerne mcp: %v", err)
	}
	for i, c := range calls {
		want, _, err := execCerneSplit(t, append(c.cli, "--dir", projDir)...)
		if err != nil {
			t.Fatalf("cerne %v: %v", c.cli, err)
		}
		if got[i] != want {
			t.Errorf("show %v differs from cerne %v:\n--- tool\n%s\n--- cli\n%s", c.args, c.cli, got[i], want)
		}
	}
	wantAll(t, "delivered card", got[0], "\n## documents\n")
	for i, c := range refused {
		_, _, err := execCerneSplit(t, append(c.cli, "--dir", projDir)...)
		if err == nil || errs[i] != err.Error() {
			t.Errorf("show %v = %q, want the command's %v", c.args, errs[i], err)
		}
		wantAll(t, "refusal", errs[i], c.says)
	}
}
