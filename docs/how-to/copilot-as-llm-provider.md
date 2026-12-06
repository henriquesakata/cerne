# Copilot as cerne's AI provider

[Documentation map](../../README.md#where-to-start)

Commands that call a model (`cerne ask`, the draft commands, the dashboard's chat) can use your Copilot subscription through the Copilot CLI, with no API key. This is separate from Copilot as the agent that works in your project ([Connect your agents](connect-agents.md#github-copilot)). Set the mode in `.cernerc`:

```toml
# .cernerc
[llm]
mode = "copilot-cli"
```

Install the Copilot CLI and sign in once with `copilot login`. cerne runs it with every tool, MCP server and instruction file turned off, in an empty temporary folder and a throwaway `COPILOT_HOME`, so it only answers the prompt. On macOS the login lives in the keychain and carries over. On Linux and Windows the stored login may not be visible to that throwaway home: export `COPILOT_GITHUB_TOKEN` (a token with Copilot access) instead. By default Copilot picks the model (`auto`); set `llm.model` only to a model your subscription actually offers, because the CLI cannot list them and refuses one it does not offer.
