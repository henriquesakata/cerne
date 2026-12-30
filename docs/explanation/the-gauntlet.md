# The Gauntlet

[Documentation map](../../README.md#where-to-start)

The Gauntlet is an optional quality loop: each spec names a bar, a real reference the delivery is compared against, and the result quotes a judge's verdict against that bar.

It exists because a delivery with no outside reference is graded against a rubric its own builder wrote, and that rubric always passes. The bar is something that already exists, of the same kind as the delivery: another tool's screen, a published set of documents, a command's output. The spec carries it as a literal line, `Bar:` (`Barra:` in a project documented in Portuguese), and approving the spec accepts it. After the build, a critic and a judge, agents that did not build it, compare the delivery with the bar. The critic reads one file, from `cerne gauntlet artifact`: the criteria, the project rules in force for the files of the diff, and the diff. The judge ends with a verdict, and a loss opens another round.

A new project starts with it off (light mode), so the [first-week guide](../first-week.md) never asks you for a bar. A project turns it on when it wants its deliveries measured against something outside their own spec, and pays for it in the critic's and the judge's tokens.

## Which form a delivery takes

The bar line takes the form that fits the delivery, so it pays only for what helps it:

- Tests only: a single, local effect, or a fix with a regression test.
- Critic only: a change of behaviour, contract or format with nothing of the same class to put side by side.
- Critic and judge: a screen, a text, a prompt or an output someone reads, when there is a reference of the same class to compare.

The agent proposes the form in the bar line and the person's approve accepts it. A critic-only card (`Bar: critic only (<reason>)`, `Barra: só o crítico (<motivo>)`) owes one pass recorded with `cerne gauntlet critic`, and under the risk gate it waits for the person. `cerne settings list`, `cerne init` and the Settings screen say what the Gauntlet costs: the figure measured in your project once it has 3 measured features.
