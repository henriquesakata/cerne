# Your first week with cerne

[Documentation map](../README.md#where-to-start)

You installed cerne and ran `cerne init` (or imported existing docs). This page is what to do next, in the order you will need it. Commands you type yourself are shown as code; the rest is what your agent runs for you.

The shortest path: let your agent interview you about the project, ask it for a small feature, see its spec approved (by a critic agent or by you), accept the delivery. `cerne next` and the dashboard tick those steps for you until the first accept.

What your agent reads: it starts a session with `cerne next`, and a task with that task's package, `cerne context <id>`. `.docs/CONTEXT.md` stays as the map of what is live, for when it needs the whole picture.

## After init and after an import

Inside your project's repository (skip this if you already ran it):

<!-- quickstart -->
```bash
cerne init --name my-project
```

`init` ends with the steps to take now: the dashboard, the interview, the request to your agent and the approval. `cerne next` then adds the accept step:

```text
Gauntlet is off (light mode). Turn it on in the Settings screen of cerne ui, or run: cerne settings set gates.gauntlet on --scope project — Gauntlet cost: at least two more agents per delivery (a critic and a blind judge), and it grows with the size of the change. This project's own figure shows here after 3 measured features (0 of 3 so far).
Next steps:
  1. Open the dashboard: cerne ui  (http://localhost:7717)
  2. Ask your agent: "Use cerne to interview me about this project: ask what agents must know, show me what you will record and wait for my yes before writing (cerne guide "interview")."
  3. Ask your agent: "Use cerne to plan <a small change you want>: register the feature and write its spec."
  4. Approve the spec on the dashboard, if a critic agent has not approved it yet.
Agents connected: claude. Claude Code is the default: no agent was found in this folder or on PATH (choose with --agents). To connect cursor, codex, gemini, copilot, droid: cerne hook install --provider <name>, then cerne skill install
Commit .cernerc, docs.lock, .gitattributes and .gitignore to your project repository.
First week: https://github.com/henriquesakata/cerne/blob/main/docs/first-week.md
```

The interview is how the project's knowledge gets in on day one: your agent asks you a few questions at a time (what the project is, the decisions in force and why, the traps, the sources everyone reads, the conventions), shows you a table of what it will record and, on your yes, records each answer as a note, a decision or a reference. Stop it whenever you like. `init` asks for it only when it creates the backend; joining an existing one skips it.

`init` connects every agent it finds, by its folder or because its CLI is on your `PATH` (Cursor, Codex, Gemini, Copilot, Droid); `--agents` picks the list yourself, and then an agent found but left out gets a step in that list, `Connect <agent> (found on your PATH)`, with the command that connects it. The output above comes from a machine with none of them. How to connect one later: [Connect your agents](how-to/connect-agents.md).

The first line of that output is about the Gauntlet, an optional quality loop that a new project starts with off: see [The Gauntlet](explanation/the-gauntlet.md).

Commit the four files it names. Having connected Claude Code, `init` also wrote `.claude/`: commit `.claude/settings.json` and `.claude/hooks/` too, so a teammate's Claude Code gets the same hooks. `.claude/skills/` can stay out of git (add it to `.gitignore`), because `cerne skill install` recreates it on each clone. What each file is: [What init writes](reference/what-init-writes.md#what-to-commit). Then ask `cerne next` where you are:

```text
FIRST STEPS (guide: https://github.com/henriquesakata/cerne/blob/main/docs/first-week.md):
  [ ] Ask your agent: "Use cerne to interview me about this project: ask what agents must know, show me what you will record and wait for my yes before writing (cerne guide "interview")."
  [ ] Ask your agent: "Use cerne to plan <a small change you want>: register the feature and write its spec."
  [ ] Approve the spec, if a critic agent has not approved it yet: cerne ui → Kanban, or cerne feature approve <id>
  [ ] Accept the delivery: cerne feature accept <id>
```

Each step is ticked from the project's event log (the interview by the first note, decision or reference recorded). Nothing is stored, and the block disappears after the first accept. The dashboard (`cerne ui`) shows the same block.

If the project already had docs, see [Already have a project?](how-to/existing-project.md).


## Ask for the first feature and approve it

Ask your agent in plain words, for a small change:

> Use cerne to plan a "Sign in with Google" button: register the feature and write its spec.

The agent registers a candidate and fills in the spec. By hand, the same thing is:

<!-- quickstart -->
```bash
cerne feature new "Sign in with Google" --context "Users asked for social login."
cerne brief
```

```text
F-0001 created (candidate) with its context seeded into the spec.
FEATURES (1)
  F-0001  candidate  Sign in with Google
```

Before you approve, read the spec in the dashboard (Kanban, then the card) or in `.docs/current/features/F-0001-…/spec.md` after `cerne pull`. `--check` tells you what still blocks the approval, and changes nothing. Right after `feature new` it refuses (exit 1):

```text
$ cerne feature approve F-0001 --check
Check: F-0001 is not approvable yet — 2 impediment(s) (nothing approved, nothing written):
  - untagged: no tag (facet/component) — classify it with 'cerne feature retag F-0001 --facet <f> --component <c>' ...
  - level-missing: the spec has no valid level line — add `**Level:** light | standard | advanced` ...
Complete the card with the commands above, then check again.
Error: approve check found impediments: F-0001 has 2 (0 hard)
```

What the check looks at is in [What the approve check looks at](explanation/the-approve-check.md).

```bash
cerne feature retag F-0001 --facet code --component auth
cerne pull
```

The level says how capable a model the work needs. Write it in `.docs/current/features/F-0001-…/spec.md`, on a line of its own above `## Problem`: `**Level:** light`. Then send the spec:

```bash
cerne push
```

Now the check passes:

```text
$ cerne feature approve F-0001 --check
Check: F-0001 is approvable (nothing approved, nothing written).
```

You can approve it yourself: click Approve on the card, or run `cerne feature approve F-0001` in your own terminal. You do not have to: by default (`gates.approve = "review"`) a second agent that did not write the spec reads it, and the agent records its answer with `cerne spec review F-0001 --verdict approve --reversible yes --structural no --file <findings.md>`, which approves a card you asked for when nothing is left to change and the second agent answered that the change can be undone and is not structural. Otherwise the card waits for you. Until then, an agent that tries to approve is refused and told what is missing:

```text
Error: human gate: an agent does not approve F-0001 yet — missing:
  - no spec review round on the current text approves it: run a fresh-context spec critic (cerne guide "spec review") and record it with 'cerne spec review F-0001 --verdict approve|request-changes --reversible yes|no --structural yes|no [--why "<reason>"] --file <findings.md>'; if you cannot start another agent, ask a person to run 'cerne feature approve F-0001' — never review your own spec
```

To keep every approval yours: `cerne settings set gates.approve human --scope project`. To park one card: `cerne feature set F-0001 --hold on --reason "after the next release"`.

After the approval the agent writes the plan (`plan.md`; `cerne feature start` refuses without one) when the card needs it, starts the feature and builds it. A plan is short: only the rules, traps and order the builder would not find in the spec or the code. A light feature needs none, nor does a standard one in a project that sets `gates.plan = advanced`. When it is done it writes the result (`result.md`: what the code does not tell, and the evidence for each criterion no marked test proves; `cerne feature complete` refuses without one) and completes the feature (`cerne feature complete F-0001 --file result.md`), which puts the card in Ready. The plan and the result sit on the card next to the spec. You then check the work and run `cerne feature accept F-0001` (or use the dashboard). That is the last of the first steps `cerne next` lists.

## Change your mind and find what went out of force

Plans change. Nothing is deleted; a card that leaves the current state keeps its history. Register a second candidate and reject it, with the reason the next person will read:

<!-- quickstart -->
```bash
cerne feature new "Sign in with GitHub" --context "Same as Google, for developers."
cerne feature reject F-0002 --reason "Google covers our users; revisit if developers ask."
```

```text
F-0002: candidate → rejected
```

Rejected and superseded entities leave `.docs/`, `cerne status` and `cerne brief`, so your agent stops reading them. They stay one search away:

<!-- quickstart -->
```bash
cerne search github
```

```text
Only abandoned results match "github".
1 abandoned result left out: cerne search 'github' --history
```

`cerne search` leaves out what the project abandoned: it says how many of those matched, what replaced them, and the command that lists them. Run it, and `--history` brings the card with its state:

```text
F-0002 [rejected] Sign in with GitHub
```

A feature or a decision replaced by a newer one leaves by being superseded instead: [Gated transitions](reference/gated-transitions.md).

<details>
<summary>Moved sections</summary>

## Connect your agent

See [Connect your agents](how-to/connect-agents.md).

### Codex

See [Codex](how-to/connect-agents.md#codex).

### Cursor

See [Cursor](how-to/connect-agents.md#cursor).

## Search, and when to compile the wiki

See [Search, and when to compile the wiki](how-to/search-and-compile.md).

## Create and work the backlog

See [Create and work the backlog](how-to/work-the-backlog.md).

## The daily routine

See [The daily routine](how-to/daily-routine.md).

</details>
