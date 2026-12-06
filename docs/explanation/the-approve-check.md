# What the approve check looks at

[Documentation map](../../README.md#where-to-start)

The check looks at the card's shape, not at the quality of the spec. It refuses a spec that is still the empty template, open `[CLARIFY: …]` questions, a card with no tag, a missing `Bar:` line when the Gauntlet is on, and a card with no capability once the project has a capability taxonomy. The context you gave at creation already counts as content, so the check can pass while the goal and the criteria are still empty: reading the spec before you approve is your part. Your agent writes the spec; the tag goes in with `--facet`/`--component` at creation or afterwards:
