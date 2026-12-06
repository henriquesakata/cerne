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

What the server does outside a project, and the MCP Bundle, are in [MCP tools](../reference/mcp-tools.md).
