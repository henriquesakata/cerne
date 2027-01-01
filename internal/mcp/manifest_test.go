package mcp_test

import (
	"context"
	"encoding/json"
	"os"
	"slices"
	"testing"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/henriquesakata/cerne/internal/mcp"
)

// F-0455 criterion 6, F-0818 crit. 4: the MCPB manifest lists exactly the tools
// the server registers, so a tool added or removed on one side fails here.
// cerne:enforces N-0318
func TestMCPB_ToolsMatchServer(t *testing.T) {
	ctx := context.Background()
	st, ct := sdk.NewInMemoryTransports()
	noop := func([]string, string) ([]byte, error) { return []byte("{}"), nil }
	if _, err := mcp.NewServer("test", noop, true).Connect(ctx, st, nil); err != nil {
		t.Fatal(err)
	}
	cs, err := sdk.NewClient(&sdk.Implementation{Name: "test", Version: "v0"}, nil).Connect(ctx, ct, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer cs.Close()
	res, err := cs.ListTools(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile("../../packaging/mcpb/manifest.json")
	if err != nil {
		t.Fatal(err)
	}
	var manifest struct {
		Tools []struct {
			Name string `json:"name"`
		} `json:"tools"`
	}
	if err := json.Unmarshal(raw, &manifest); err != nil {
		t.Fatalf("packaging/mcpb/manifest.json: %v", err)
	}
	var served, listed []string
	for _, tool := range res.Tools {
		served = append(served, tool.Name)
	}
	for _, tool := range manifest.Tools {
		listed = append(listed, tool.Name)
	}
	slices.Sort(served)
	slices.Sort(listed)
	if !slices.Equal(served, listed) {
		t.Errorf("manifest tools %v, server tools %v: make \"tools\" of packaging/mcpb/manifest.json list what the server serves; why: cerne show N-0318", listed, served)
	}
}
