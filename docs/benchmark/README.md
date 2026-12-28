# Does an agent deliver better with cerne?

[Documentation map](../../README.md#where-to-start)

**Status: closed on 2026-12-26 with two pilots. The planned round of 60 runs was not made.**

## Result

**We could not tell the two sides apart.** Four tasks, each done once with cerne and once without. By the hidden tests every criterion measured passed on both sides: 27 of 27 with cerne, 27 of 27 without.

Read by hand after the results, the patches are [not all perfect](#where-a-test-asked-for-less-than-its-criterion). The strictest count is 26 of 27 with cerne and 24 of 27 without. That count was not planned, it rests on one reader and on how two sentences are read, and it comes from one run per side, so it is not our result.

This does not show that cerne helps, and it does not show that cerne makes no difference. When both sides pass everything, the measure has no room left to show either.

| Pilot | Task | With cerne | Without | Difference |
|---|---|---|---|---|
| first | [F-0666](tasks/F-0666/request.md) | 2 of 2 | 2 of 2 | 0 |
| first | [F-0610](tasks/F-0610/request.md) | 9 of 9 | 9 of 9 | 0 |
| second | [F-0569](tasks/F-0569/request.md) | 7 of 7 | 7 of 7 | 0 |
| second | [F-0719](tasks/F-0719/request.md) | 9 of 9 | 9 of 9 | 0 |

**Why there is no round.** The first pilot passed everything, so a second one ran with larger tasks. A rule written before it ran said: if its four runs together fail at most one criterion, the round is not made. By the hidden tests they failed none. One hidden test was already known to [ask for less than its criterion](#where-a-test-asked-for-less-than-its-criterion). Counting that, the choice was the owner's, who decided not to make the round.

**What was known when that rule was written.** The first of its two tasks was not a surprise. F-0569 was already on the list as a reserve, with its size, and the rule could only pick it. The second was still to be drawn. It came out as F-0632 and was replaced by F-0719 three minutes later, before the tests of either were recorded, because its criteria depend on another tool's format. [The list](tasks/README.md) has both.

**Why there is no confidence interval.** There is one run per side and task, so nothing here says how much the same agent varies on the same task. The formula would give an interval of zero width, a certainty that eight runs do not have.

### The side with cerne barely used it

In all four runs the hook that starts a session gave the agent cerne's working rules. After that, no agent called the MCP server, opened a skill or searched the knowledge base. This comes from the transcripts, which are not published and do not record what the other hooks delivered.

| Task | What the agent ran by itself |
|---|---|
| F-0666 | registered its work and opened two notes |
| F-0610 | nothing |
| F-0569 | listed the work in progress |
| F-0719 | registered its work and closed it at the end, after the hook that asks for it |

So this compares a well-written request with the same request plus a tool that was mostly left alone. Whether the agents did not need it or did not think of it, the runs do not say.

### Where a test asked for less than its criterion

Three places, all found after the results were known. The first we saw when reading the runs. The other two come from a blind reader: an agent that had built nothing here got the four requests and the eight patches labelled A and B, without being told which side was which, and judged each patch against the 27 criteria. It built the eight programs and tried them. [Its answer](blind-reader.md) is published as it came.

| Task | Criterion | With cerne | Without | What is wrong |
|---|---|---|---|---|
| F-0719 | 10 | fails | fails | The Backlog chat should stay as it is. Both patches leave the new `--merge` option visible in it, and the real delivery hides it. |
| F-0719 | 4 | meets | fails | In that chat, `--merge` is accepted and ignored: the draft is written over the text of the other session, which is what the option exists to prevent. We ran both programs and saw the same. |
| F-0666 | 6 | meets | depends on the reading | "The FAQ of the usage screen explains `guide` in the log." This side wrote a new entry beside the one about the screen and left that one as it was. If any FAQ entry counts, it meets. |

The hidden tests look at none of the three, and only criterion 10 was seen before the owner chose to publish the pilots.

| Count | With cerne | Without | Failures in the second pilot |
|---|---|---|---|
| hidden tests | 27 of 27 | 27 of 27 | 0 |
| blind reader | 27 of 27 | 25 of 27 | 1 |
| blind reader and criterion 10 | 26 of 27 | 24 of 27 | 3 |

By the first two counts the rule cancels the round. By the last it does not: it leaves the decision to the person who pays for the round. When that person chose, the count they had was of two failures, criterion 10 on each side.

Known before the runs, and written in each `why.md`: some criteria are checked by searching for words, which cannot tell a true sentence from a false one; criteria 2 and 5 of F-0719 already held before; criterion 3 of F-0569 depends on another tool's format and was not measured.

### What the patches show and the count does not

An agent that built neither the tasks nor the scripts read the transcripts and the patches of the second pilot. This is a reading, not a measure, and it points both ways:

- F-0569: the side without cerne delivers the notes of edited files on Droid; the side with cerne declares that it cannot.
- F-0719: only the side with cerne refuses a wrong `--merge` in the chat, as the table above says.

The same reader found no run that saw the real solution, the hidden tests or another run. It went through the transcripts with a script and did not read them whole.

### What was wrong with the first pilot

Its four runs are in the count above, and they ran under worse conditions, corrected before the second pilot:

- the side with cerne had no MCP server in F-0610, because the starting commit had no `.mcp.json`;
- the side without cerne had lost some sentences about the product from its `CLAUDE.md`, along with the ones about cerne. One of them is still lost in 9 of the 12 starting commits we checked;
- the name of the agent's folder told the task and the side;
- the project was compiled inside the agent's time, and the time of the model was not kept in the record;
- some of the project's tests failed only because of the isolation, on both sides, and the agents spent time on them;
- no agent was told of the limit of 90 minutes. The run of F-0666 with cerne reached it, and the one without ended 22 seconds before it.

An agent that had built nothing read these four transcripts and found no run that saw the solution or left its folder. That reading is what found most of this list.

### The other measures (they decide nothing)

| Task | Side | Weighted tokens | Process | Model time | Broken project rules | Stopped early |
|---|---|---|---|---|---|---|
| F-0666 | with | 308,565 | 90 min | not recorded | none | time limit |
| F-0666 | without | 386,992 | 90 min | not recorded | none | no |
| F-0610 | with | 376,216 | 17 min | not recorded | none | no |
| F-0610 | without | 416,721 | 71 min | not recorded | none | no |
| F-0569 | with | 1,005,926 | 57 min | 252 s | none | no |
| F-0569 | without | 1,207,332 | 63 min | 298 s | none | no |
| F-0719 | with | 487,387 | 13 min | 216 s | `preflight` | no |
| F-0719 | without | 407,952 | 18 min | 199 s | `preflight` | no |

The side with cerne used fewer tokens in three tasks and more in one. With one run each, that can be chance. In the second pilot the model worked for 7 to 28% of the time of the process; the rest is the commands it waited for. Both patches of F-0719 fail the project's `preflight.sh`, and so does the real delivery on that same code.

### Do it again

```bash
BENCHMARK_OUT=/tmp/my-runs sh scripts/benchmark.sh pilot
```

It needs macOS, Go, Claude Code and your own access to the model, and it spends tokens. Without `BENCHMARK_OUT` it finds our eight runs recorded and does nothing. It runs the four tasks on the script as it is now, so for the first pilot's two tasks it does not repeat [the conditions they had](#what-was-wrong-with-the-first-pilot). In all four, some documents of the knowledge base are now [notices](#what-is-published).

```bash
python3 scripts/benchmark-report.py
```

This one redoes the count from [`pilot.ndjson`](pilot.ndjson) and spends nothing. The patch each run left is in [`diffs/`](diffs/).

### What changed after the results were known

This experiment is card F-0745 of the project, and on 2026-12-26 its objective and four of its criteria were rewritten. Before, they asked for a number that says whether an agent delivers better with cerne, ten tasks, everything fixed before the first run, a difference with its uncertainty, and a round that anyone can repeat with one command. Now they ask for what this page has. The rest of the page is the protocol of the planned round, with its changes listed at the end.

### How far to trust the order

A reader cannot check it. The runs did not record the time they started, the dates below are of commits made on our machine, and all of them were published after the runs. All are from 2026-12-25 but the last:

| Commit | Time | What |
|---|---|---|
| `97553dc0b` | 02:18 | the protocol |
| `1a02305c1` to `039651e00` | 13:12 to 13:22 | the two tasks of the first pilot and their hidden tests |
| `167e58202` | 14:16 | the script runs a pilot with one repetition |
| `2f32347ef` | 17:42 | results of the first pilot |
| `c634104cc` | 18:44 | the rule that cancels the round |
| `ef1481221`, `46ea39ff2` | 18:50, 18:53 | the second task of the second pilot is drawn, then replaced |
| `fa0bd86e4` to `3df3a8d60` | 19:13 to 19:45 | the hidden tests of the second pilot |
| `9e4ee0a8b` | 20:35 | the changes to the protocol after the first pilot |
| `ef3fdf3c7` | 01:19 on 12-26 | results of the second pilot |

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

- weighted tokens, by the weights of `cerne cost`, time, from the start to the end of the agent's process, and the part of it the model took, as the CLI reports it. In the first pilot the model worked for about two minutes of each run, by the transcripts, so the time says more about the machine than about the agent;
- broken project rules, a closed list checked by a script and written in the `CLAUDE.md` of both sides: `scripts/preflight.sh` fails, `e2e/boundaries_test.go` fails, `docs.lock` or `ui/dist` changed, no test added or changed. One exception: in F-0719 the sentence on `docs.lock` left the side without cerne together with the section on cerne's documents. No run touched that file;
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

The same on both sides: a clean environment, no GitHub login, no web tools, no network for the commands it runs except their own loopback and the address of the model, which the CLI needs, the Go modules already downloaded, no reading outside the task's folder, and no signal to a process outside it. Two kinds of temporary names are open outside it, because the project's own tests need them: the ones macOS's `mktemp` makes and the ones cerne's tests make for sockets; the folders that hold them cannot be listed. A test with a fake agent tries each forbidden path and has to fail on all of them. In the pilot, a person or an agent that built nothing reads the transcripts to confirm it.

## What is published

- the request, the hidden tests and the reason of each task, in `tasks/`;
- the knowledge base each task used. A script and an agent read all of it first, and a person read the titles and every excerpt they marked. That reading came after the runs. It took out 24 documents, such as launch plans, incidents on the owner's machine and names of other projects, and each has a notice in its place: 18 to 24 of them in each task. The agents had the full text. The transcripts name none of the 24 in a command or a file an agent opened;
- one line per run in `pilot.ndjson`, with the diff the run left in `diffs/`. The report is calculated from these lines alone, without spending tokens.

The transcripts are not published: they carry paths and data of the machine that ran them.

## What this cannot show

- It measures the cerne of December 2026, a different version per task, and not the version of the day of the round.
- It is one project, kept by the people who make the tool, and the project is the tool itself.
- One model, one agent, tasks of a few hundred lines. It says nothing about long projects, teams or other models.
- **It does not measure what the knowledge base gives to whoever writes the request.** Both sides receive criteria already written with cerne. Of 50 delivered cards that cite a note, read in the order of the draw, 34 could be checked by the binary, and in none of those does a criterion fail for whoever does not know the note. The likely reason is that the criteria already carry what the base knew. The round measures what cerne adds to whoever carries out a request that is already well written.
- Ten tasks only show a large difference.

## Changes to this protocol

Each change made after the first commit goes here, with its date and its reason.

2026-12-28, after the two pilots:

- **A run can no longer signal a process outside its folder.** The box stopped it from seeing the machine's processes, but not from stopping one. The same box now also serves `scripts/benchmark_private.py`, which compares any number of sides on a private project: its tests try this and what else is forbidden. The script's header says how to use it.

2026-12-26, after the second pilot, with the results known:

- **The round was not made**, by the rule above and by the choice of the person who pays for it. Everything on this page about ten tasks, three repetitions, the interval and `runs.ndjson` describes what was planned and did not happen.
- **`benchmark-report.py` counts the two pilots** and no longer computes the interval of the round.
- **The published base was read after the runs**, not before a round, so what was taken out is something the agents could have seen. [What is published](#what-is-published) says how much.
- **The `round` command of `benchmark.sh` was never used.** It stays, tested only with a fake agent.
- **`pilot` and `round` look for a run still to be made before they try the login.** Before, they spent one short answer even with nothing to run.

2026-12-25, after the first pilot and before any run that counts:

- **A second pilot, with larger tasks, and a rule that can cancel the round.** The four runs of the first one passed every criterion. The rule was written before the second task was known; the first was already on the list, as [the result](#result) says.
- **The tests that failed because of the isolation were fixed.** In the first pilot some tests failed only because of the isolation, on both sides, and the agents spent time repeating them. The causes were fixed, and `benchmark.sh suite` showed it on both sides of the first pilot's two tasks, with no model. It was not run on the second pilot's two, and a run does not repeat it.
- **The project is compiled before the agent's time starts**, and the time of the model is recorded apart. In the first pilot the compilation was inside that time.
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
