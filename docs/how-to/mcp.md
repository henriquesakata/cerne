# Agents without a shell: MCP

[Documentation map](../../README.md#where-to-start)

The tools the server offers, and what it refuses, are in [MCP tools](../reference/mcp-tools.md).

In a project-scoped config (for example a `.mcp.json` at the project root, which the client starts from there):

```json
{
  "mcpServers": {
    "cerne": { "command": "cerne", "args": ["mcp"] }
  }
}
```

In a global client config, name the project with `--dir`:

```json
{
  "mcpServers": {
    "cerne": { "command": "cerne", "args": ["mcp", "--dir", "/path/to/your/project"] }
  }
}
```

Outside a cerne project the server still starts, with only the `guide` tool, and tells the agent that `cerne init` starts a project.

Clients that install MCP Bundles (MCPB) can take the server straight from a release: every release after 0.14.3 ships `cerne_<tag>.mcpb`, with the binaries for every platform. The client asks for the project folder and starts `cerne mcp --dir` on it; the folder must already be a cerne project. The bundle is also what the [official MCP Registry](https://registry.modelcontextprotocol.io) entry `io.github.henriquesakata/cerne` points to.
