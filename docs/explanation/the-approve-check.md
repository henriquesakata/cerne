# What the approve check looks at

[Documentation map](../../README.md#where-to-start)

`cerne feature approve <id> --check` looks at the card's shape, not at the quality of the spec. A program can tell whether a spec is still the empty template, still has open questions or has no tag; it cannot tell whether the goal is the right one. So the check only clears the way, and the reading stays with you.

That has one consequence worth knowing. The context you gave at creation already counts as content, so the check can pass while the goal and the criteria are still empty: reading the spec before you approve is your part. What exactly the check refuses is in [Gated transitions](../reference/gated-transitions.md).
