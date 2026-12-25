# F-0569: why the hidden test demands what it demands

Counted: 1, 2, 4, 5, 6, 7, 8. Criterion 3 needs the fields of another tool's edit payload, which the request does not give; 9 is a screen. Every case is a throwaway project with a local backend, its own HOME and cache, the built binary as `cerne` on PATH, and no agent CLI of the machine on PATH. Droid itself is never run.

**1.** Demands: with `--provider droid`, and with only a `.factory/` folder, hooks in effect on the five events, each running the cerne command of its job, with matchers that take the tools named (Claude's names too, as Droid does); the installed session start prints the board. In effect is read by the precedence the request states: an event in `settings.local.json` hides the same event of `hooks.json`, which hides that of `settings.json`; each file with or without the `hooks` key. With a team `settings.json` or a team `hooks.json`, the team's entries are still in effect after the install. With a team `settings.json`, cerne's are too. With a team `hooks.json`, cerne's are in effect, or the output, within three lines, names `hooks.json`, says they were not installed and says to add them there by hand (English or Portuguese words). Naming `hooks.json` in passing while writing to a file it hides fails. Not demanded: which file, or one group or several. Limits: the jobs are found by the names of the existing `cerne hook` commands, in the command line or in a script of the project it runs, so a new dispatcher with other names would fail; the notice is a word search over three lines.

**2.** Demands: after the installed SessionStart hooks run with Droid's `session_id` and `CLAUDE_ENV_FILE`, sourcing that file gives `CERNE_ACTOR=agent` and that `CERNE_SESSION`, and `approve` and `accept` are then refused, while both pass without it. Not demanded: how the file is written or the refusal's wording.

**4.** Demands: `.agents/skills/cerne-authoring/SKILL.md` and a mention in `AGENTS.md`; with Codex too, the mention appears no more times than with Droid alone and nothing goes to `.factory/skills`. Not demanded: the pointer's wording.

**5.** Demands: a `cerne` entry in `mcpServers` whose command is `cerne` (or a path to it) with first argument `mcp`, type absent or `stdio`, and another server left as it was.

**6.** Demands: the install output speaks of the trusted folder and of subagents; `cerne harness --json` has a degraded Droid row for subagents with its reason and a working row for the edit gate; one of the first three answers of `cerne guide "what is degraded or unverified when cerne runs on Droid?"` names Droid and subagents. Not demanded: the other rows or their reasons, and whether each state is the true one. The words are searched in English and Portuguese and a search cannot tell a negation or a false statement.

**7.** Demands: `cerne harness --json` lists, for Droid, the hooks, the skill, the pointer and the MCP server as `ok`, and as `missing` or `divergent` once removed (hooks in any of the three files); after a managed entry (the `Stop` hook) is taken out, `cerne next`, which renews the other agents, puts every hook back in effect; `cerne init` says `droid` more times when a `droid` binary is on PATH than when none is. Not demanded: the renewal of the MCP file, of which the criterion does not speak, item names, classes or the wording of `init`. An item counts for Droid when its consumers or its name say so.

**8.** Demands: a second hook and skill install changes no byte of the project; a corrupted `settings.json`, `mcp.json` or `hooks.json` keeps its bytes, and two lines of the output say skipped and name that file, or Droid and what was skipped (hooks, or MCP). The lines every install prints about what Droid lacks do not count. The delivery does so for all three: with a corrupted `hooks.json` it skips the hooks because that file exists. A `settings.json` case needs no such line when the hooks went to `hooks.json`. Not demanded: the text of the manual step.

Tried: a build of the delivery changed to merge into the team's `.factory/hooks.json` when there is one, and to write `settings.json` otherwise, passes all seven. A build that always writes `hooks.json` fails criterion 1, because it hides the hooks a team has in `settings.json`.

The request has no title line: this card's spec has none, and `scripts/benchmark.sh base` refuses a line that is not in the spec.

A criterion that fails runs once more, from clean folders, and the second answer counts: cerne gives git 5 seconds, and a loaded machine can miss that. It is the same for both sides.

## Another right implementation, per criterion

1 (a team `hooks.json` merged into) and 7 were run with the first build above. The rest were checked by reading the assertions, not built:

- 1: hooks as scripts under `.factory/hooks/` that call the same commands; one group per event.
- 2: the variables written by a script, or by a hook other than the board's.
- 4: another pointer text, written once.
- 5: the command as an absolute path, `type: stdio`.
- 6: a new guide entry only for what is degraded; other wording of the warning.
- 7: the items in another class, or the Codex items with `droid` among their consumers.
- 8: a corrupted file answered with another `skipped` line.

## Wordings run against the word searches

- Trusted folder: passes "run Droid once and trust this folder", "só roda em pasta confiável", "a TUI pede para confiar na pasta"; fails "restart the TUI".
- Subagents: passes "subagents start without the board", "o sub-agente nasce sem o quadro", "no SubagentStart hook"; fails "no compaction hook".
- Skipped: passes "skipped: not valid JSON", "pulado: JSON inválido", "arquivo ignorado, adicione à mão"; fails "created".
