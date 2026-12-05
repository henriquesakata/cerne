# The problem

[Documentation map](../../README.md#where-to-start)

What sets cerne apart from a wiki, an agent memory or a documentation generator is that the work itself has a lifecycle: a feature moves from `candidate` to `done` only through gated commands, a decision is superseded instead of rewritten, and every transition is an event in git. Because state is data rather than prose, cerne can hand the agent a projection of what is true today, check the documentation for staleness without an LLM, and refuse an agent session that tries to approve its own spec.

When agents work on the same codebase for months, often several at once, the same failures come back:

- **Documentation only grows.** Specs, plans, ADRs and results pile up, and nothing mechanical separates the document that holds today from one rejected or superseded months ago.
- **Agents build on dead decisions.** An agent gives every document it finds the same weight, and confidently follows a design that was replaced.
- **Feature state lives in prose.** A "Status: WIP" line in a markdown file goes stale, and there is no reliable answer to "what is in progress, and who is on it?"
- **Context is too big, or missing.** Loading everything costs tokens and buries what matters; loading nothing means explaining the project again in every session.
- **Agents drift apart.** Without a reviewed spec and shared conventions, two agents solve the same concern in two different ways.
- **Knowledge stays in one session.** What an agent learned lives in its transcript, on one machine, inside one tool, and the next session repeats the mistake.

cerne treats project knowledge as data with a lifecycle, so each of these has a mechanical answer instead of a habit to remember.

![Three slides: documentation that only grows makes an agent build on dead decisions; the agent reads a projection of the current state from your git repo; the agent does the volume and you keep the two decisions](../assets/slides.gif)
