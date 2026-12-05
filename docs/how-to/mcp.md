# Agents without a shell: MCP

`cerne mcp` serves the project to any MCP client over stdio. Eight tools read: `status`, `brief`, `next`, `search`, `show`, `context` and `ask` return exactly what the command of the same name prints with `--json`, and `guide` answers how to use cerne itself from its skill, help and FAQ. None of them writes anything, and `ask` returns the ranked sources without calling a model. Five tools record knowledge the way the CLI does, with the same refusals: `note_new`, `note_supersede` (correct a note with new content, or retire it), `reference_new`, `runbook_new` and `research_new` (a research: question, method, findings and gaps). None passes `--force`, none creates or moves a feature or a decision, and none creates or changes a golden-path note, since those become agent skills. Writes are recorded as an agent unless `CERNE_ACTOR` says otherwise. `cerne mcp --read-only` serves only the eight reading tools.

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
