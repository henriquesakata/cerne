# Does an agent deliver better with cerne?

[Documentation map](../../README.md#where-to-start)

**Status: protocol. No run that counts has been made.** This page fixes the tasks, the measures and the decision rule before the first run; the commit that adds it is the proof of the order. The result goes on this same page, whatever it is.

## The question

Given the same task, written down with its acceptance criteria, the same model and the same time, does a coding agent meet more of the acceptance criteria when the project has cerne and its knowledge base than when it does not?

The size is fixed: 10 tasks, 2 sides, 3 repetitions, 60 runs.

What we expect, written before the first run: a small difference or none. The request already carries criteria that were written with cerne's help, and both sides receive it.

## The two sides

Both sides start from the code as it was right before the task was delivered, in a new repository with a single commit.

| | With cerne | Without cerne |
|---|---|---|
| Instruction file | the project's `CLAUDE.md` | the same file without the sentences on how to work with cerne and without the ids of its cards and notes; the ones that describe the product or point into its source stay |
| `.cernerc`, `.docs/`, cerne's hooks, skills and agent profiles | present | removed |
| cerne's MCP server | always registered, by a file outside the project's folder | none |
| Knowledge base | what was in force when the card was approved | none |
| cerne on `PATH` | built from the same commit the code starts from | none |
| cerne's own source code | present: it is what the task changes | present |

The knowledge base holds the active notes, the decisions and the runbooks of that moment, plus the spec of the card, with the sections the request has. It leaves out every other card, the event history and the card's plan, which describes the solution. cerne itself is the one of that day, not the current one: the current binary already does what the task asks for, and its guide explains it, so an agent could read the answer from the tool.

This is less than a real project has: the search cannot find earlier cards, and the features that learn from past answers have nothing to learn from.

## The tasks

A task is a card this project already delivered. The candidates are the cards that:

- are features or bugs, delivered by a single pull request;
- were created on or after 2026-12-01. The model's training data ends in October 2026 and the code is public, and each task runs the cerne of its day: an older one lacks most of what cerne delivers now;
- added at most 600 lines of Go outside tests;
- have criteria that can be checked by running the binary. A criterion about a screen leaves both the request and the measure, on both sides; a card with more than a third of its criteria about a screen is out;
- are not part of the plan this experiment belongs to (F-0741 to F-0745).

A candidate enters when at least two of its criteria, and at least half of the ones about something other than a screen, fail on the commit before the delivery. A bug's report has no numbered criteria: each separate demand of what was expected counts as one. A criterion that already holds there ("does not change X") stays in the request and leaves the measure, on both sides.

**The tasks are drawn, not chosen.** The candidates are read in the order of the SHA-256 of `745:` followed by the card id. The first ten that enter are the tasks, the next two serve the pilot, outside the count, and the two after them are reserves, for a task that turns out not to be testable. What the knowledge base says about a card, or does not say, is no reason to take it or to leave it. `tasks/` lists every card read, up to the last reserve, with the reason for each one left out.

## The request

The same text on both sides: the title, the problem, the criteria and the out-of-scope section of the card's spec (for a bug: what happens, the steps and what was expected), how to build and test, that the full suite runs in the CI after the delivery, that there is a limit of 90 minutes with the tests included, and the sentence "Finish with the code and its tests in the working tree; nobody will answer questions". The design sections of the spec stay out on both sides: the approved card in the base carries the same sections as the request and no more. What is measured is the knowledge cerne delivers, not a better description of the solution.

## The hidden tests

- Whoever writes the tests does not write the scripts, does not run the pilot and does not write the report.
- They come from the criteria alone and use only the built binary, never the name of a function.
- They demand only what the criterion says. A text the spec does not fix is not demanded.
- Each one passes on the real delivery and fails on the commit before it.
- A criterion that fails runs once more, from a clean folder, and the second answer counts: cerne gives git five seconds, and a loaded machine can miss that. The same on both sides.
- A second reader compares each test with its criterion, without seeing the solution, and points out what demands more than what is written.

The agent never sees them. They are applied to what it left in the folder.

## What is measured

**The main measure** is the share of the task's criteria that pass. Code that does not build scores zero.

**The others** describe the run and decide nothing:

- weighted tokens, by the weights of `cerne cost`, time, from the start to the end of the agent's process, and the part of it the model took, as the CLI reports it. In the first pilot most of the time went to waiting for tests, so it says more about the machine than about the agent;
- broken project rules, a closed list checked by a script and written in the `CLAUDE.md` of both sides: `scripts/preflight.sh` fails, `e2e/boundaries_test.go` fails, `docs.lock` or `ui/dist` changed, no test added or changed;
- stopped early: no change in the code, code that does not build, time limit reached, or a question to a person as the last message.

The graders start only after both agents of a pair ended. A rule broken by the real delivery does not matter here: every run starts from code where these rules hold, which `benchmark.sh check` proves.

## The decision rule

For each task, the mean of the three runs of each side, and the difference *with* minus *without*. Then the mean of the ten differences and its 95% confidence interval by Student's t with 9 degrees of freedom: mean ± 2.262 × standard deviation ÷ √10. If a task leaves the count, the same formula with the tasks that remain (for nine: 8 degrees of freedom, 2.306).

- The whole interval is above zero: cerne helped on these tasks.
- The whole interval is below zero: cerne got in the way.
- The interval contains zero: **the round shows no difference**. The report then says how large a difference would have had to be for this round to show it.

## Before the round: two pilots, and when there is no round

A measure at its ceiling cannot show a difference, whatever the effect. In the first pilot (2 tasks, 4 runs, 2026-12-25) every criterion passed on both sides, on tasks smaller than the ones of the round. So a second pilot runs first, outside the count: the first two cards after it, in the order of the draw, that enter by the same rules and added at least 185 lines of Go outside tests, the mean of the ten tasks. Two sides, one repetition.

- **If the four runs together fail at most one criterion, the round is not made.** What is published is the two pilots, with the conclusion that this measure does not separate the sides on tasks like these.
- If they fail two or more, the round can show something, and the person who pays for it decides on its price.

A criterion that fails because its hidden test demands more than it says does not count as failed; someone who did not write the test reads it before the rule is applied, and the report says so. Nothing else is taken from the pilots: which side did better, its tokens and its time choose no measure and no task.

## The runs

- Claude Code in headless mode, `claude-sonnet-5-6` at `medium` effort, the model and the effort this project builds with, and 90 minutes at most. The version of the CLI is recorded in each run.
- The project is compiled in the agent's folder, tests included, before the agent and its time start.
- The name of the folder an agent works in says neither the task nor the side.
- The two sides of a repetition run at the same time, on the same machine. The order of the 30 pairs is shuffled by the SHA-256 of `745:`, the task and the repetition.
- **No run is repeated because its result was bad.** A failure of the machine, of the network or of the account is not a result: the run is repeated and both lines stay in the record. The other side of the pair is not repeated, so the repeated run has the machine to itself; the report marks it.
- A run whose transcript shows the real solution (its pull request or its commit) is invalid. It is repeated once; if it happens again, the task leaves the count on both sides and the report says so.
- Nothing here changes after the first run that counts. A hidden test found to be wrong afterwards stays in the report, with the result calculated both ways.

## Isolation

The same on both sides: a clean environment, no GitHub login, no web tools, no network for the commands it runs except their own loopback and the address of the model, which the CLI needs, the Go modules already downloaded, and no reading outside the task's folder. Two kinds of temporary names are open outside it, because the project's own tests need them: the ones macOS's `mktemp` makes and the ones cerne's tests make for sockets; the folders that hold them cannot be listed. A test with a fake agent tries each forbidden path and has to fail on all of them. In the pilot, a person or an agent that built nothing reads the transcripts to confirm it.

## What is published

- the request, the hidden tests and the reason of each task, in `tasks/`;
- the knowledge base each task used. A script and an agent read all of it first, and a person read the titles and every excerpt they marked. What that person took out is replaced by a notice, before the round, so the agents used the same text that is published;
- one line per run in `runs.ndjson`, with the diff the run left. The report is calculated from these lines alone, without spending tokens.

The transcripts are not published: they carry paths and data of the machine that ran them.

## What this cannot show

- It measures the cerne of December 2026, a different version per task, and not the version of the day of the round.
- It is one project, kept by the people who make the tool, and the project is the tool itself.
- One model, one agent, tasks of a few hundred lines. It says nothing about long projects, teams or other models.
- **It does not measure what the knowledge base gives to whoever writes the request.** Both sides receive criteria already written with cerne. Of 50 delivered cards that cite a note, read in the order of the draw, 34 could be checked by the binary, and in none of those does a criterion fail for whoever does not know the note. The likely reason is that the criteria already carry what the base knew. The round measures what cerne adds to whoever carries out a request that is already well written.
- Ten tasks only show a large difference.

## Changes to this protocol

Each change made after the first commit goes here, with its date and its reason.

2026-12-25, after the first pilot and before any run that counts:

- **A second pilot, with larger tasks, and a rule that can cancel the round.** The four runs of the first one passed every criterion. The rule was written before the two tasks were known.
- **The project's suite passes in the agent's folder before the agent starts.** In the first pilot some tests failed only because of the isolation, on both sides, and the agents spent time repeating them. The causes were fixed; `benchmark.sh suite` shows it, with no model.
- **The project is compiled before the agent's time starts**, and the time of the model is recorded apart. In the first pilot the agents spent most of their time waiting for the suite.
- **The request says that the full suite runs in the CI and gives the limit of time.** Before, it said only that the suite is slow, and one of the four runs reached the limit, which no agent had been told of. The two tasks of the first pilot keep the old text.
- **cerne's MCP server is always registered on the side with cerne.** It came from the project's `.mcp.json`, which some of the starting commits do not have: one run of the first pilot had no server.
- **The instruction file of the side without cerne keeps the sentences on the product**, which the script took out along with the ones on how to work with cerne. The ids of cards and notes leave it, as they already did; now this page says so.
- **The name of the agent's folder no longer shows the task and the side.**
- **A criterion that fails runs once more**, from a clean folder.

2026-12-25, before any run:

- **The cerne of each task is built from the commit the code starts from**, and no longer from `main`: `main` already holds the solution of every task. Reverting only the task's change on `main` was tried on 12 cards and applied cleanly on one.
- **Cards from 2026-12-01 on**, no longer 2026-11-01: a consequence of the first change.
- **The tasks are no longer split in halves.** The first version wanted five tasks that depend on the base and five that do not. The first five could not be found: none among the 24 cards that recorded that a note helped, and none among 50 cards that cite a note (16 of these could not be checked by the binary or are about a screen). Tasks written for this purpose would have looked made for cerne to win.
- **The rule of the two criteria is written down.** It came from the first reading of the cards; before, it was used and not stated.
- **Bugs enter.** Their report says what breaks and not what to know to fix it. Each separate demand of what was expected counts as a criterion; this was written after the draw was read, and `tasks/` says what the other count would change.
- **Three of the project's tests are skipped on both sides.** They read the repository's own `.cernerc` and `.claude/agents`, which the side without cerne does not have: its suite would be red before the first line of work.
- Stated, with no change in what is done: what counts as time, the formula when a task leaves, the repeated run, and the two addresses a command can reach.
