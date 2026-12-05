# Create and work the backlog

[Documentation map](../../README.md#where-to-start)

This page assumes a project with a first card (the steps are in [Your first week with cerne](../first-week.md)):

<!-- quickstart -->
```bash
cerne init --name my-project
cerne feature new "Sign in with Google" --context "Users asked for social login."
```

The backlog is whatever you have not started. There are three kinds of card, from loosest to most committed:

- An idea: raw material nobody evaluated. The title is all it takes.
- A candidate feature: a demand worth a spec, [as in the first week](../first-week.md#ask-for-the-first-feature-and-approve-it).
- A task or a bug: an execution unit. A task decomposes a feature that is approved and still open (`--parent` is required); a bug you ask for is born approved.

<!-- quickstart -->
```bash
cerne idea new "Dark mode"
```

```text
I-0001 created (active) — Dark mode
```

```bash
cerne idea promote I-0001 --facet code --component <c>      # becomes a candidate feature, tagged
cerne task new "<step>" --parent <feature-id> --context "<what this step does>" --facet code --component <c>
cerne bug new "<what breaks>" --context "<what happens, where>" --on-behalf "<your words>" --facet code --component <c>
```

Tag every card, at creation or later with `cerne feature retag <id> --facet <f> --component <c>`: `cerne lint` lists the live cards with no tag. A task turns its parent into an epic, and `cerne lint` also flags an epic that is already done while a child is still open, so give a task a parent you have not accepted yet.

To work one: ask your agent to start it. The agent runs `cerne feature start <id>` and, for work that is not a card (a review, an investigation), `cerne work start "<what>" --ref <id>`. Both end with the index of the notes that inform that task and the command of its package, `cerne context <id>`: the task's document of the stage, its epic and the notes, decisions and sources that inform it, within a token budget: the notes and decisions linked to the task come with their body, the rest as id, title and a one-line gist; the agent opens another body with `cerne show <id>` when it needs it. Starting a task also registers what is in progress, so two agents do not do the same thing:

<!-- quickstart -->
```bash
cerne work start "Add Google sign-in button" --ref F-0001
cerne work list
cerne work done W-0001 --note "button shipped"
```
