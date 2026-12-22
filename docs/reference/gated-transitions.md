# Gated transitions

[Documentation map](../../README.md#where-to-start)

Each lifecycle transition of a feature, the command that makes it, what the command needs, and whether it is reserved for a human. Why two of them are: [How it works](../explanation/how-it-works.md#the-lifecycle-and-where-the-human-decides).

| Transition | Command | Needs | Reserved for a human |
|---|---|---|---|
| candidate → approved | `cerne feature approve <id>` | A real spec (not the empty template), with no open `[CLARIFY: …]` question and a tag (facet or component). When the Gauntlet is on, its `Bar:` line (`Barra:` in a project documented in Portuguese). Once the project has a capability taxonomy, a capability | Yes, by default |
| approved → in_development | `cerne feature start <id>` | A real plan | No |
| in_development → implemented | `cerne feature complete <id>` | A real result that cites every numbered criterion of the spec; with the Gauntlet on, also its `## Gauntlet` record | No |
| implemented → done | `cerne feature accept <id>` | Nothing the command checks: accepting is your reading of the result | Yes, by default |
| candidate, approved, in_development or implemented → rejected | `cerne feature reject <id> --reason "<why>"` | A reason; past candidate, no other session working on the card (or `--force`) | No |
| → superseded | `cerne feature supersede <id> --by <new-id> --reason "<why>"` | The feature that replaces it, and a reason | No |

- **`--check`.** `cerne feature approve <id> --check` lists what still blocks the approval and changes nothing.
- **Human by default.** `approve` and `accept` refuse an agent session (`CERNE_ACTOR=agent`, set by the hooks) unless `[gates]` in `.cernerc` sets them to `auto`.
- **Decisions.** A decision replaced by a newer one leaves with `cerne decision supersede`.
- **Every command.** `cerne --help`.
