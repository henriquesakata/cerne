# Gated transitions

[Documentation map](../../README.md#where-to-start)

Each lifecycle transition of a feature, the command that makes it, what the command needs, and whether it is reserved for a human. Why two of them are: [How it works](../explanation/how-it-works.md#the-lifecycle-and-where-the-human-decides).

| Transition | Command | Needs | Reserved for a human |
|---|---|---|---|
| candidate → approved | `cerne feature approve <id>` | A real spec (not the empty template), with no open `[CLARIFY: …]` question and a tag (facet or component). When the Gauntlet is on, its `Bar:` line (`Barra:` in a project documented in Portuguese). Once the project has a capability taxonomy, a capability | Yes, by default |
| approved → in_development | `cerne feature start <id>` | A real plan, when the card needs one (below) | No |
| in_development → implemented | `cerne feature complete <id>` | A real result that cites every numbered criterion of the spec that no marked test proves; with the Gauntlet on, also its `## Gauntlet` record, or, for a critic-only bar, a pass recorded with `cerne gauntlet critic` | No |
| implemented → done | `cerne feature accept <id>` | Nothing the command checks: accepting is your reading of the result | Yes, by default |
| candidate, approved, in_development or implemented → rejected | `cerne feature reject <id> --reason "<why>"` | A reason; past candidate, no other session working on the card (or `--force`) | No |
| → superseded | `cerne feature supersede <id> --by <new-id> --reason "<why>"` | The feature that replaces it, and a reason | No |

- **Which card needs a plan.** A light feature, a bug and a task need none. A standard feature needs one unless `[gates] plan = "advanced"` in `.cernerc` (`standard`, the default, or any other value keeps it), a key only the owner changes. An advanced feature, one with no readable level and an epic always need one. `cerne feature approve <id> --check` says what applies, and a card already started keeps the rule it started under.
- **`--check`.** `cerne feature approve <id> --check` lists what still blocks the approval and changes nothing.
- **Who approves.** `[gates] approve` is `review` by default: `cerne spec review <id> --verdict approve` approves a feature or epic a person asked for, in the same write, when the latest round on the current text approves it, it is not on hold, no impediment is left, no round on that text asked for changes, fewer than 3 did since its last approval, and the critic answered that the change can be undone and is not structural (`--reversible yes --structural no`; `cerne guide "approval by impact"`). Otherwise the approval is a person's. An agent's `approve` passes on the same conditions. `human` keeps approval a person's, `auto` lets an agent approve, `tracker` follows the ticket.
- **Hold.** `--hold` at creation or `cerne feature set <id> --hold on` marks a card as waiting, with `--reason` (an agent owes it) and an optional `--until` date. On a candidate it also keeps it from any agent's approval until a person releases it (`--hold off`); on an approved or in-development card it only says why the card waits.
- **Acceptance is human by default.** `accept` refuses an agent session (`CERNE_ACTOR=agent`, set by the hooks) unless `[gates] accept` says otherwise.
- **Which bar.** Tests only: a single, local effect, or a fix with a regression test. Critic only: a change of behaviour, contract or format with nothing of the same class to put side by side. Critic and judge: a screen, a text, a prompt or an output someone reads, when there is a reference of the same class to compare. The agent proposes the form in the bar line and the person's approve accepts it. A critic-only card (`Bar: critic only (<reason>)`) owes one pass recorded with `cerne gauntlet critic`, and under the risk gate it waits for the person.
- **Decisions.** A decision replaced by a newer one leaves with `cerne decision supersede`.
- **Every command.** `cerne --help`.
