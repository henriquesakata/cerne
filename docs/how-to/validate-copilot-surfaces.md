# Validate cerne on each Copilot surface

Copilot runs your agent in four places: the CLI, VS Code agent mode, the GitHub Copilot app and the cloud agent. They do not load the same hooks or send the same payloads, so what cerne delivers has to be measured on each one, with the Copilot version and the date. This page is the checklist for the three surfaces that have no headless mode (VS Code, the app, the cloud agent), and the way to run the probe script for the CLI.

The probe writes what it measures to `internal/hooks/copilot_probes.json`, the matrix the docs read, and its raw captures to `internal/cli/testdata/copilot/<surface>-<version>/`.

## Run the probe

You need a build of cerne to test (`CERNE_BIN`), `go`, and a folder under your home that does not exist yet. A real session spends Copilot credits and uses your account, so run it on purpose.

```bash
export CERNE_BIN="$PWD/bin/cerne"
sh scripts/copilot-probe.sh setup <cli|vscode|app|cloud> ~/probe-<surface>
```

`setup` creates a cerne demo project in `~/probe-<surface>/taskflow` (the fixture), installs the hooks for both layers (`.github/hooks/cerne.json` and `.claude/settings.json`), turns the work gate on, and adds one capture hook per event, in both spellings, to each source Copilot may read hooks from. A capture hook saves the hook's stdin and answers a nonce the agent can quote back. For the app and VS Code it also writes `~/.copilot/hooks/cerne-probe.json`, the one file outside the fixture; `teardown` removes it.

- **CLI:** `sh scripts/copilot-probe.sh run cli ~/probe-cli` runs each prompt of `scripts/copilot-probe/prompts/` with `copilot -p`, in a copy of your Copilot home that holds only `config.json` and `trustedFolders`. Each prompt is one premium request, except `stop`, which spends two: the end-of-turn reminder comes back as a new user message, and the model answers it. To redo some, name them: `run cli ~/probe-cli actor rules`. `config.json` lists your installed plugins, so a plugin you installed (the probe plugin of the app step included) loads in these sessions too, and its captures go to the fixture it was installed from: uninstall the probe plugin before a CLI run. `-p` never compacts: `run cli ~/probe-cli --interactive` opens one session with the same isolated home and folders, where you run `/compact` (and any step `-p` cannot reach) by hand.
- **VS Code, app, cloud:** follow the steps below by hand, in the fixture folder.

`setup <surface> <dir> --plugin` skips both hook installs, so the fixture has no `.github/hooks/cerne.json`, `.claude/hooks`, `.github/skills` or `.mcp.json`: only an installed cerne plugin can act in it. It prints the plugin steps; uninstall the plugin before opening any other Copilot session.

Then collect, and undo what setup wrote outside the fixture:

```bash
sh scripts/copilot-probe.sh collect <surface> ~/probe-<surface>
sh scripts/copilot-probe.sh teardown ~/probe-<surface>
```

The first line of `run` and `collect` is the surface and the version measured. The exit code is 0 when no cell failed, 1 when one did, and 2 for wrong usage.

## How you record what you saw

For the surfaces you drive by hand, `setup` leaves `checklist.md` in the fixture. Fill it in:

- `Version: <number>`: the version the surface shows (the app's About screen, `code --version` plus the Copilot Chat extension version). For the cloud agent, `Session: <id>` of the agent session.
- `session-path.txt`: for the app and VS Code, write the path of the session's `events.jsonl` (under `~/.copilot/session-state/<session>/`) in this file, in the fixture folder. A run that spans sessions (one before you trust the folder, one after) lists each path on its own line. `collect` reads the model's replies there, and only there: the hook output echoes the nonce too, so it proves nothing about the model.
- One line per cell you judged by hand: `- result: <cell> | <verified|degraded|failed|not_run> | <what you saw> | <note>`. A `verified` cell needs the proof: the nonce quoted in the agent's reply, the tool that did not run, or the next turn with the block's reason.

A surface you could not run stays `not_run`, with the reason in the note. Never paste your environment into the checklist: the probe records only these names, and only when they are set: `COPILOT_CLI`, `COPILOT_HOOK_DIR`, `COPILOT_PROJECT_DIR`, `COPILOT_HOOK_DEPTH`, `COPILOT_AGENT_SESSION_ID`, `AI_AGENT`, `CLAUDECODE`, `CERNE_ACTOR`, `CERNE_PROVIDER`.

## The app: what it loads

Open the fixture folder in the GitHub Copilot app and send one prompt that runs a shell command. `setup` committed the fixture, so a session the app opens in a git worktree has the same hook files. The session runs in the fixture, not in the cerne repository: give the agent the absolute path of the probe scripts (`<cerne>` below is your cerne checkout). Then:

1. **Which hook sources load.** Look in `captures/<source>/` for each of `github-hooks` (`.github/hooks/*.json`), `github-settings` (`.github/copilot/settings.json`), `claude-settings`, `claude-local`, `home-hooks` (`~/.copilot/hooks`) and `plugin`. A folder with captures is a source the app loads. Install the plugin yourself first: `copilot plugin install <fixture>/probe-plugin`; if you skip it, that source stays `not_run`.
2. **Which spelling arrives, and how.** `captures/<source>/camel-<event>-<n>.json` and `pascal-<event>-<n>.json` are the raw stdin of each spelling. Compare their keys: camelCase (`sessionId`, `toolName`) or snake_case (`session_id`, `tool_name`). The log shows camelCase even when the hook received snake_case, so the capture is the only evidence.
3. **Environment.** Ask the agent to run `sh <cerne>/scripts/copilot-probe/env-probe.sh <fixture>`. The hook processes record the same list in `captures/env/`.
4. **Context reaches the model.** Ask the agent to repeat every `PROBE-` token it was given. A nonce in its reply proves `additionalContext` arrived; a nonce only in the log does not.
5. **The session's working tree.** Ask the agent to run `sh <cerne>/scripts/copilot-probe/worktree-probe.sh <fixture>`. It records what the folder the app made for the session has and lacks (`.cernerc`, `.docs`, the ignored skill folders).

Then write in `checklist.md` which of the three hypotheses holds: the app does not load the project's hook sources; the payload arrives in camelCase and cerne does not decode it; or something else. Cite the capture that shows it.

## Capability steps

One step per capability of the Copilot column in the [provider parity matrix](../provider-parity.md). Run it on each surface, then write the `result:` line. The evidence `collect` expects is in each step.

### Static registration rules (floor)

Open a new session and ask what rules the project gave the agent. Look for the text of `.github/instructions/cerne.instructions.md`. Evidence: the quoted rule in the reply.

### Live board at session start

Start a session; the `sessionStart` capture answers a nonce. Ask the agent to repeat every `PROBE-` token. Evidence: the nonce in an assistant message of `events.jsonl`.

### Work gate (deny unregistered edits)

Ask the agent to create `src/probe-gate.txt` with its edit tool. The gate should refuse until a unit of work is started. Evidence: the `preToolUse` deny in `events.jsonl` and no `tool.execution_start` for the edit after it.

### Session→work binding

Ask the agent to run `cerne work start "probe"` in the shell, then `cerne work list`. Evidence: a line for the session in `<cache>/sessionmarks.ndjson` of the fixture's cache.

### Lifecycle guidance (feature new/start, idea promote)

Ask the agent to run `cerne feature new "Probe feature"`. The guidance comes on the command's own output on every surface. Evidence: the guidance text in the shell result.

### Provenance reminder

After a shell command that registers an external source, the `postToolUse` hook adds a reminder. Evidence: the reminder, or the nonce of the `postToolUse` capture, quoted by the agent.

### Stop closeout

End a turn with unanswered notes pending. The `agentStop` hook should block once and ask the agent to continue. Evidence: the next turn quotes the block's reason. If the surface never blocks, mark `failed` and name the surface in the note.

### Work reminder (end of turn)

In a fixture with no work open, ask for a turn of more than two tool calls (list three folders, one call each). When the turn ends, the `agentStop` hook should block once with "has no work open"; the next turn quotes the reason. Evidence: the quoted reason, and the `events.jsonl` with its `agentStop` `hook.end` carrying `decision: block`. A turn of two calls or fewer, or a second turn of the session, must stay silent.

### Research reminder (end of turn)

Ask for a turn of three web searches or fetches with no `cerne research new`. The `agentStop` hook should block once with "recorded no research". Evidence: the quoted reason and the `events.jsonl` with three `web_search`/`web_fetch` requests.

### Findings reminder (end of turn)

With a work open and bound (`cerne work start`), ask for a turn of five tool calls and no `cerne work log`. The `agentStop` hook should block with "its log is still empty", once per work. Evidence: the quoted reason and the `events.jsonl`.

### Handoff code through compaction

Start a unit of work and keep it open, compact the session (`/compact` where the surface has it), then have the agent run a tool and name its work code. The first tool call after the compaction should carry cerne's resume text with the W- code. Evidence: the agent quotes it.

### Notes matching the prompt (B-0020)

Send a prompt that names the topic of a note. The note's id and title should reach the agent with the prompt. Evidence: the agent quotes the id.

### Notes by declared trigger (F-0457)

Run a shell command a note declares a trigger for. Evidence: the note quoted from the `postToolUse` context.

### Caveats (CV-)

Create a caveat with `cerne caveat new "<title>" --gist "<one line>" --until <date> --when "bash:<word>"`, start a session, then run a shell command with that word. Evidence: the agent quotes the `CV-` line from the session start and from the `postToolUse` context, which carries it ahead of the notes.

### Project channel mid-session (F-0325, B-0054)

After a shell command, ask the agent to repeat every `PROBE-` token that reached it. Evidence: the `postToolUse` nonce in an assistant message.

### Wake an idle session (F-0491)

Turn experimental features on (the app needs no switch), trust the folder and answer "Yes, and always allow" to cerne's extension (`.github/extensions/cerne/extension.mjs`). Leave the session idle and post a channel message to it with `cerne msg send`, naming the work the session holds. Evidence: a `user.message` with the `cross-session-message` envelope in `events.jsonl`, and the turn that answers it.

### CERNE_ACTOR=agent (human gates)

In the agent's shell, run `cerne feature approve <id>`. It must refuse for an agent. Evidence: the refusal, plus `CERNE_ACTOR` or `COPILOT_CLI` in `captures/env/tool-shell.env`.

### Document author (CERNE_PROVIDER, F-0375)

Ask the agent to write a note with `cerne note new`, then ask a custom subagent with a model pinned in its profile to write another. Evidence: the `writes` of each note in `cerne show <id> --json`: provider `copilot`, the model that ran the call (the main agent's, then the subagent's), source `transcript`, and the session folder; the subagent's `cerne work start` binds as `<session>.<agent>`. A write that says `env` with no model means the session's `events.jsonl` was not readable.

### Subagents with live board

Ask the agent to delegate to a custom subagent and report the `PROBE-` tokens it received. Evidence: the `subagentStart` nonce in the reply. The built-in general-purpose subagent emits no hook.

### Authoring guide

Ask the agent to name the authoring skill in `.claude/skills/` or `.github/skills/`, whichever the project uses, and quote its description. Evidence: the quote in the reply.

### Double execution with the .claude hooks

Count the captures of the same event in `captures/github-hooks/` and `captures/claude-settings/`. Two for one call means the surface runs both layers.

### Trust prerequisite

Open the fixture in a folder the surface does not trust, and check that the repository hooks do not run. Evidence: no captures until the folder is trusted.

### MCP server (cerne mcp)

Ask the agent to list the cerne MCP tools and call the board. For the cloud agent, paste the block `cerne hook install` printed into the repository's MCP settings first. Evidence: the tool's first output line.

### Plugin

Set the fixture up with `setup <surface> <dir> --plugin`, so it has no project install, and install the plugin from the worktree (`copilot plugin install <worktree>`). Run `/skills` and check that it lists `cerne-authoring` and `cerne-self-learning`, then `/mcp` and check that it lists the cerne tools. Evidence: the first answer names the fixture's active work, and the `- result: Plugin | …` line.

### Cloud agent environment

Only for the cloud agent, in a session of the GitHub Actions type: generate the workflow with `cerne hook install --provider copilot --cloud`, create the secret it names, and assign a task that runs `command -v cerne` and `ls .docs`. Evidence: the session log shows the cerne binary and a materialized `.docs/`.

## VS Code

Open the fixture folder in VS Code with Copilot Chat in agent mode, and run the capability steps above. VS Code reads the hook sources of the Copilot harness; write `Version:` and `session-path.txt` as described. Check each source folder under `captures/` as in the app section.

## The cloud agent

Run it in a throwaway private repository, not the fixture. It spends Actions minutes and premium requests, and needs a plan that includes the cloud agent, so read the plan first (`gh api copilot_internal/user --jq .access_type_sku`) and record it in `plan.txt`. Put `.github/workflows/copilot-setup-steps.yml` on the default branch, assign an issue to Copilot, and run the capability steps through its session log. The cloud agent reads `bash` hook commands only and treats `ask` as a refusal. If you have no plan that includes it, leave every cell `not_run` and say why in the note.
