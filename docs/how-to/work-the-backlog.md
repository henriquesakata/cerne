# Create and work the backlog

[Documentation map](../../README.md#where-to-start)

This page assumes a project with a first card (the steps are in [Your first week with cerne](../first-week.md)):

<!-- quickstart -->
```bash
cerne init --name my-project
cerne feature new "Sign in with Google" --context "Users asked for social login."
```

Then add the cards you need, one kind at a time ([Kinds of card](../reference/kinds-of-card.md) says which is which):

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

Tag every card, at creation or later with `cerne feature retag <id> --facet <f> --component <c>`: `cerne lint` lists the live cards with no tag. A task turns its parent into an epic, and `cerne lint` also flags an epic that is already done while a child is still open, so give a task a parent you have not accepted yet. A task can be registered while its parent is still a candidate: approving the parent approves the task too. Which card to open: `cerne guide "should I open a feature, a task or a bug?"`.

To work one: ask your agent to start it. The agent runs `cerne feature start <id>` and, for work that is not a card (a review, an investigation), `cerne work start "<what>" --ref <id>`. Both end with the index of the notes that inform that task and the command of its package, `cerne context <id>` (what the package holds: [What reaches an agent, and how](../reference/layers-and-roles.md)); the agent opens another body with `cerne show <id>` when it needs it. Starting a task also registers what is in progress, so two agents do not do the same thing:

<!-- quickstart -->
```bash
cerne work start "Add Google sign-in button" --ref F-0001
cerne work list
cerne work done W-0001 --note "button shipped"
```
