package mcp

import (
	"context"
	"slices"
	"testing"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"
)

// F-0791 crit. 10: show takes an id of a note's origin, so the command says
// whose it is.
func TestMCP_ShowForwardsAnOriginID(t *testing.T) {
	for _, id := range []string{"origin:N-0006", "plat:origin:N-0006", "plat:origin:outra:N-0001", "origin:origin:N-0006", "plat:origin:origin:N-0006", "plat:origin:outra:origin:N-0006"} {
		fe := &fakeExec{}
		res, err := connect(t, fe.run).CallTool(context.Background(), &sdk.CallToolParams{Name: "show", Arguments: map[string]any{"id": id}})
		if err != nil || res.IsError || len(fe.calls) != 1 || !slices.Contains(fe.calls[0], id) {
			t.Errorf("show %s: err=%v res=%+v calls=%v", id, err, res, fe.calls)
		}
	}
}
