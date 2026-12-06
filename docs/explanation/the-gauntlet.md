# The Gauntlet

[Documentation map](../../README.md#where-to-start)

The Gauntlet is an optional quality loop: each spec names a bar, a real reference the delivery is compared against, and the result quotes a judge's verdict against that bar.

It exists because a delivery with no outside reference is graded against a rubric its own builder wrote, and that rubric always passes. The bar is something that already exists, of the same kind as the delivery: another tool's screen, a published set of documents, a command's output. The spec carries it as a literal line, `Bar:` (`Barra:` in a project documented in Portuguese), and approving the spec accepts it. After the build, a critic and a judge, agents that did not build it, compare the delivery with the bar. The judge ends with a verdict, and a loss opens another round.

A new project starts with it off (light mode), so the [first-week guide](../first-week.md) never asks you for a bar. Turn it on when you want deliveries measured against something outside their own spec: in the dashboard settings, or with `cerne settings set gates.gauntlet on --scope project`.
