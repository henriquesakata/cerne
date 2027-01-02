# Changelog

All notable changes to cerne are documented in this file.

The format is based on [Keep a Changelog](https://keepachangelog.com/en/1.1.0/),
and this project adheres to [Semantic Versioning](https://semver.org/spec/v2.0.0.html).
While cerne is below 1.0.0, a minor version may change behavior: read the
**Upgrading** section of each release before you update.

## [Unreleased]

### Upgrading

- **The way for notes with no condition is now the short pass, `cerne dream --notes --due`.** The
  `note-unreachable` line of `cerne lint` and the line of `cerne next` point to it. Passes collected
  by an older cerne still count: a whole one answers every note of its collected parts.

- **A test mark in an always skipped test no longer proves a criterion.** For a card started after
  this release, `cerne lint`, `cerne feature complete`, the acceptance by risk and the epic coverage
  treat the criterion (or the bug) as untested and name the file and line of the mark: turn the test
  on, or mark one that runs. Always skipped means declared skipped (`it.skip`, `xit`, `it.todo`,
  `describe.skip` and the like, `pytest.mark.skip`, `unittest.skip`) or skipping as its first
  statement (`test.skip()`, `pytest.skip`, `self.skipTest`, Go's `t.Skip`). A conditional skip and
  every other language count as before, and so does a card started earlier.

### Added

- **Follow the cards from the phone.** `cerne status --person` shows every open card in one group,
  by whose turn it is, and `cerne status --person <id>` one card with the link to its spec or result
  on GitHub, GitLab or Gitea. In Claude Code, a message that is only `cards`, `quadro`, `board` or a
  card's id makes the agent run it. It only reads: approving and accepting are done as before. See
  `cerne guide "approve from my phone"`.
- **Costs shows where each model spent.** A flow chart on the Features tab goes from each model to the
  roles it worked in and to the level of the cards, with the thickness by weighted cost and a list of
  the same numbers under it. A card with a role not split by model stays out whole, and the block
  says how many entered. `GET /api/costs` gains `flow`. See `cerne guide "where does each model spend"`.
- **Activity says what each agent wants to deliver and how far it is.** Each active work of the
  Activity screen is a card with its goal, the cards it delivered, the ones in progress, the ones
  waiting for acceptance and the ones left (an epic counts as its children), the age of the
  session's last signal, the last journal entry and a pending handoff; a summary above adds them up.
  The screen reads the data again every minute while it is visible. The new `--goal "<sentence>"` of
  `cerne work start` and `cerne work link` records the goal, a continuation inherits it, and a work
  that carries two or more cards with none asks for it. An older cerne that writes the same work
  drops its goal. See `cerne guide "give a work a goal"`.
- **The delivery's critic sees where the diff loosened the tests.** `cerne gauntlet artifact` now
  lists, before the diff, the tests gone, the test files left with fewer check lines, the skips and
  focuses added and the checkers silenced (`eslint-disable`, `nolint`, `noqa` and the like), at most
  20. It is a text search over Go, JavaScript, TypeScript and Python: each item is a place to look,
  not a defect, and one the critic reports gets a disposition like any other finding. The project's
  `test_patterns` say which files are tests.
- **Approval by impact.** Under `gates.approve = review` the spec review now approves a feature or
  epic alone only when its critic answers that the change can be undone and does not change the
  architecture or the project's structure: `cerne spec review` gains `--reversible yes|no`,
  `--structural yes|no` and `--why`, and an agent's `approve` without them is refused. Anything else
  waits for a person, and `cerne next` lists, under `WAITING FOR YOU`, every card whose next move is
  a person's (to approve, or to answer a question of its spec). A round recorded before this version
  carries no answers: ask a critic and record it again. The round's file is read strictly. See `cerne guide "approval by impact"`.
  In `cerne ui`, a card that is a person's turn carries a blinking raised hand in its corner, on the
  kanban and on the Backlog; a click says why, and the card page says it beside the approve button,
  with the critic's answers.
- **A note can take a star, and one the agent went looking for can be rated.** `cerne note feedback
  <card> --star N-x,N-y` marks the notes without which the agent would have made a mistake or redone
  work. A star is a help already, is worth 6 in the note's score (a help 5), comes first in edit and
  command reminders, and shows beside the helps on the Dashboard, the Dreaming screen, `cerne note
  show`, `cerne dream pending` and the `--json` of `cerne stats --knowledge`. The question of `cerne
  feature complete` also lists, apart, the notes the card or a subagent read without cerne showing
  them (search, the first three sources of `cerne ask`, by id), up to 10; a help in one counts for
  the dreaming as a note the card missed. A subagent's rules ask it to say in its report which notes
  helped. Repeating `--helped`, `--star` or `--noise` now adds the notes up, where only the last one
  counted before.
  **Upgrading:** run `cerne update` in a Claude Code project whose installed subagent script is old.
  An older cerne on the same machine records a queued star as a plain help.

- **`cerne ask` says which model answered and what it spent, and can have a model of its own.** The
  terminal writes one line on stderr with the model and the input (with cache) and output tokens, and
  the Ask screen shows the same; this machine records them, never the question or the answer, and
  Agent usage charts them by model. The new `ask.model` setting (Settings, group AI; only a person
  changes it) chooses the model `ask` alone requests, and switching the AI mode in Settings clears it.
  On `claude-cli`, a failure now shows the reason the CLI gave in its JSON output.
- **What each model and effort cost in each role.** The Costs screen compares, per role (builder,
  critic, judge, main thread) and within one level, the cards each model and effort did, next to their
  rework, agent time, critic findings and judge defeats; `cerne cost compare --role <role>` gives the
  same numbers. A card's cost page and `cerne cost <id>` list every role, model and effort that worked
  on it. The cost stamp gains `by_role_model_effort`; cards stamped before it show "unknown effort"
  where a model ran at more than one.
  ([#737](https://github.com/henriquesakata/cerne/pull/737))

### Changed

- **The short pass of the dreaming gives a condition to the notes that have none, 15 at a time, and
  goes on where it stopped.** `cerne dream --notes --due` takes the notes in the wrong place first,
  then the notes with no condition, the ones more cards got first: run it again until none is left.
  The request says why each note is there, each card with its title. Both passes may now propose an
  `about:` subject, by the rules an agent already has for one, and the count of the cards a condition
  would have fired on respects it. `--ingest` says the word it left out and the notes the answer said
  nothing of. The whole pass stays for retiring, merging and shortening notes.

- The spec critic and the delivery critic look for the attack path. Every
  `cerne gauntlet artifact` bundle asks for it when the diff takes outside data,
  decides who may act, holds a secret or deletes, and `cerne guide "spec review"`
  gains a seventh point that leads to `cerne guide "security review"`. A
  security finding names who attacks, where they get in and what they gain. For the delivery
  critic, the finding stands even when a criterion of the card asks for what
  causes it.
- **A note that was noise only because it came too early still arrives at its moment.** Noise from
  a card that the file or command reminder did not bring the note to (package, start list, prompt
  reminder, a search) now counts in the note's score only. It no longer stops the reminders, lists a
  rule to change, or puts the note in `cerne dream --notes --due`, whose request separates the two.
  The file reminder records `edit:<file>` for a note that declares the file, and `cerne note show`
  says how much noise came at the moment and how much before it. Noise on a note with no `edit:`
  or `bash:` condition counts as before.
  ([#739](https://github.com/henriquesakata/cerne/pull/739))
- `cerne guide "spec review"` says how to open the spec critic, so it does not
  inherit the session's effort: the project's reviewer if it sets one, else a
  model and effort you pick, from medium. The refusal after a request for
  changes cites the guide too.
  ([#736](https://github.com/henriquesakata/cerne/pull/736))
- **The file reminder sees what an agent writes through the shell.** A command
  that writes a file (`>`, `tee`, `sed -i`, `perl -i`, `gofmt -w`, `cp`, `mv`,
  `git mv`, a python or node script in the command) brings the notes that
  declare it with `edit:`, up to 3 per command besides the command's own notes,
  and the file's caveats. A subagent gets its own: the file reminder keeps one
  shown list per agent, the delivery log records the agent, and
  `cerne note feedback` asks the subagent's own card. A file in another checkout of the project counts by its
  path there, by the edit tool too. `hooks.notes_on_edit` turns it off.
  ([#731](https://github.com/henriquesakata/cerne/pull/731))

### Fixed

- `cerne room read` and `cerne room watch` no longer let the text of one participant read as an
  event of another. Each event starts one line; the other lines of a message start with `  | `,
  control characters are left out, and a nickname that could pass for an event or for another
  nickname is shown in quotes. A message of one line prints as before (B-0207).
- `cerne room pending`, `cerne room list`, the list a refused `cerne room close` prints, the
  minutes and the note made from them no longer let the text of a participant add an item, a room
  or a participant that does not exist. `room pending` and the refused close now name who raised an
  item before its text, as in `I6 (from #6) [proposal: bob] <title> — <body>`; a script that reads
  the author at the end of the line needs the new place (B-0208).
- `cerne ui` no longer draws the clock of a pending handoff on a card while the
  session that recorded the handoff is still working on it: the origin work is
  active and that session wrote in its journal after the handoff, less than 2
  hours ago. The terminal still names the handoff (B-0205).
- **Note reminders come back after a compaction.** The compaction hook now
  clears what the reminders had shown, on Claude Code, Codex, Cursor and
  Copilot, with or without work bound to the session: command, file and
  prompt notes, caveats, hints and the card's opening list show again. A
  subagent that compacts gets its file reminders back, and its summary no
  longer carries the main agent's work. Cursor does not say who compacted, so
  there a subagent's compaction counts as the main agent's.
  ([#738](https://github.com/henriquesakata/cerne/pull/738))
- **A Claude Code subagent that compacts stays a subagent.** It got the main agent's rules and
  board, took the one-time notices (a card that changed state, a new version) and, while a judge
  pack was open, read the work list. It now gets the same text as at its start. Projects get the
  fix when their `.claude` hooks are renewed.
  ([#734](https://github.com/henriquesakata/cerne/pull/734))

## [0.26.1] - 2027-01-01

### Added

- **The card says an agent is checking the bug or reading the spec.** `cerne bug verify <id> --start`
  and `cerne spec review <id> --start` announce it, and the card shows a magnifying glass until the
  answer is recorded. After 1 h with no answer it turns into a question mark, and it leaves after
  4 h. While it runs, `cerne next` says to wait instead of starting another agent. The start is in
  History and does not ring the bell.
  ([#717](https://github.com/henriquesakata/cerne/pull/717))
- `cerne note list --covered` says why a rule with a check still reaches the
  agent: after the covered notes, one line per active note whose
  `cerne:enforces` mark does not count, with the file and the reason (fails only
  in CI, not checked by another agent, a common mistake went through, or the
  file or the note changed since the check). `--json` and a project without
  such a mark print what they did.
  ([#720](https://github.com/henriquesakata/cerne/pull/720))

### Changed

- **Closing a card, checking an edit and sending a document cost less on a large project.** The
  time cerne itself takes, without the wait for `git`, measured on a large project:
  `cerne feature complete` went from 8.8 s to 2.8 s, `cerne gauntlet critic` from 5.2 s to 1.6 s,
  `cerne lint --staged` from 4.8 s to 1.8 s, `cerne push` from 2.5 s to 0.5 s, and a `cerne pull`
  with nothing new from 1.2 s to 0.8 s. A later change cut what was left of `cerne feature complete`
  in half (3.9 s to 1.9 s, on a busier machine) and took `cerne cost <id>` from 1.1 s to 0.7 s.
  `cerne pull` writes only the documents that changed in `.docs/`, and one that cannot read the
  backend leaves the folder as it was.
  ([#719](https://github.com/henriquesakata/cerne/pull/719),
  [#721](https://github.com/henriquesakata/cerne/pull/721),
  [#722](https://github.com/henriquesakata/cerne/pull/722),
  [#723](https://github.com/henriquesakata/cerne/pull/723),
  [#724](https://github.com/henriquesakata/cerne/pull/724),
  [#732](https://github.com/henriquesakata/cerne/pull/732))
- **One table and one score decide whether a note reaches the agent**, at the
  package, the binding lists, the edit and command warnings, the prompt reminder
  and the session block. The score is the average of what the delivered cards
  answered, plus small adjustments; a note arrives above 3.5. Three older
  filters go: the notes left unread or noise for the epic's siblings, the ones
  that waited for their file or command, and the rejected-notes list. A held note
  the agent opened takes an answer in `cerne note feedback`.
  Ask `cerne guide "why did this note reach the agent, or not?"`.
  ([#726](https://github.com/henriquesakata/cerne/pull/726))
- **The score can be checked.** `cerne note show` says a note's average, how
  many ratings formed it and the adjustments no card changes (`--json`:
  `score`). `cerne stats --knowledge` shows how the notes the score decided did,
  by score band, and lists the rules two or more cards called noise that never
  helped, with the `cerne note when` that changes each (`score_bands`,
  `noisy_rules`). The record `cerne feature complete` writes now carries, for
  the notes that came by the package, the start list or the prompt reminder,
  the table row that decided, with a score only for rows 8 and 9 (none for a
  glossary term, which the score does not decide), and the ones held by score;
  records from an older cerne enter no band.
  ([#728](https://github.com/henriquesakata/cerne/pull/728))
- **An approved card that only waits its turn no longer shows the clock.** When a handoff cites two
  or more open cards, its approved ones show the dot, and the text opens with the queue they are in.
  The clock stays on a card on hold, on one in development and on a handoff of a single open card.
  ([#729](https://github.com/henriquesakata/cerne/pull/729))

### Fixed

- Questions sent at once to `cerne ui` or `cerne serve` before the search index
  exists build it once and all answer. Each one rebuilt it, and on a slow machine
  they answered `database is locked` or `could not acquire backend lock`. The same
  holds for `cerne ask` and `cerne search` run side by side, and a long build is no
  longer taken over by another command.
  ([#718](https://github.com/henriquesakata/cerne/pull/718))
- The link the install scripts print at the end opens the README's first run
  section again, and the first-week guide shows both things the approve check asks
  of a card made by hand, the tag and the level, with the steps for each.
  ([#725](https://github.com/henriquesakata/cerne/pull/725))
- The last line of `cerne push` and `cerne sync` is in English in every project:
  `cerne: result=OK` or `cerne: result=FAILED <cause>`.
  ([#727](https://github.com/henriquesakata/cerne/pull/727))
- A document shown in `cerne ui` no longer has its HTML comments in the middle of
  the text, such as the guide lines of a spec not filled in yet. The file and the
  editor keep them.
  ([#727](https://github.com/henriquesakata/cerne/pull/727))
- Two messages named commands that do not exist: `cerne errata` (it is
  `cerne runbook errata`) and `cerne backend bases` (`cerne backend list`).
  ([#720](https://github.com/henriquesakata/cerne/pull/720))

### Upgrading

Everything not listed here needs no action.

- **Update the binary.** Run `cerne update` in a project, or
  `brew upgrade henriquesakata/tap/cerne`, or run the install script again, or
  `go install github.com/henriquesakata/cerne/cmd/cerne@v0.26.1` (details in
  INSTALL.md, *Updating*). `cerne --version` then prints `cerne 0.26.1`. A
  `cerne ui` that is already open offers to restart into the new binary.
- **The authoring guide changed.** It renews on its own at the next agent session
  start, unless your git tracks it or you edited it: then run `cerne update`, and
  commit what changed.
- **Two first calls take longer, once each.** The first command that uses the search index
  builds it again, and the first that counts tokens reads the agents' transcripts again.
- A note with no answer and no word in common with the card now
  stays out of the package; the `Left out` line names it. Cite it `[[N-NNNN]]` to
  bring it, or tag a rule `convention`.
- A script that looks for `cerne: resultado=OK` or `cerne: resultado=FALHA` in the output
  of `cerne push` or `cerne sync` looks for `cerne: result=OK` or `cerne: result=FAILED`.

### Known limitations

- An older cerne on the same project does not show that a check or a spec read is running,
  and lists its start in History by the event's raw name.

**Full changelog:** [v0.26.0...v0.26.1](https://github.com/henriquesakata/cerne/compare/v0.26.0...v0.26.1)

## [0.26.0] - 2027-01-01

### Highlights

- **A feature you asked for no longer waits for your approval.** When a critic agent
  reads the spec and finds nothing to change, the card goes to approved by itself. One
  setting gives every approval back to you: see *Upgrading*.
  ([#698](https://github.com/henriquesakata/cerne/pull/698))
- **A card can wait, and says why.** Put a card on hold with a reason and a date, and it
  shows a clock on the board until you release it.
  ([#698](https://github.com/henriquesakata/cerne/pull/698),
  [#699](https://github.com/henriquesakata/cerne/pull/699))
- **Your agents wait less on cerne.** On a large project, a `cerne pull` with nothing new
  went from 29 s to under 2 s on a busy laptop, and the commands an agent uses to log its
  work answer without waiting for the network.
  ([#686](https://github.com/henriquesakata/cerne/pull/686),
  [#701](https://github.com/henriquesakata/cerne/pull/701))
- **Notes that do not serve a card stay out of it.** A note two cards called noise stops
  being offered, and a note can be tied to a subject.
  ([#704](https://github.com/henriquesakata/cerne/pull/704),
  [#706](https://github.com/henriquesakata/cerne/pull/706))
- **You see where your agents wait.** `cerne stats --calls` and the Agents usage screen
  show the time of each command and hook, where it went, and what got slower than in an
  earlier version.
  ([#686](https://github.com/henriquesakata/cerne/pull/686))

### Added

- `gates.approve` has a new value, `review`, and it is the default: when `cerne spec
  review` records a critic round that approves the current spec, and nothing else is
  missing, the card is approved in the same command. An idea of the agent's own, a card on
  hold and a card whose critic asked for changes three times still wait for a person. The
  first steps, the README and the guide say so.
  ([#698](https://github.com/henriquesakata/cerne/pull/698),
  [#712](https://github.com/henriquesakata/cerne/pull/712))
- Put a card on hold: `--hold` on `cerne feature new`, `cerne epic new` and `cerne idea
  promote`, `cerne feature set <id> --hold on|off`, or the button on the card's page and in
  the Backlog. A candidate on hold stays one until a person releases it. Moving an approved
  card back to the Backlog puts it on hold. `cerne feature list --hold` lists them.
  ([#698](https://github.com/henriquesakata/cerne/pull/698))
- A hold takes a reason and an optional target date (`--reason`, `--until`), on candidate,
  approved and in-development cards and on tasks. A clock in the card's top right corner, on
  the kanban and in the Backlog, opens the reason. A handoff nobody took shows the same
  clock with its next step. `cerne next` lists the cards on hold apart, and brings one back
  when its date passes. After the approval the hold informs and locks nothing.
  ([#699](https://github.com/henriquesakata/cerne/pull/699))
- *Put on hold* in the Backlog asks for the reason before it marks the card. An agent has to
  ask you for the reason when you gave none.
  ([#702](https://github.com/henriquesakata/cerne/pull/702),
  [#699](https://github.com/henriquesakata/cerne/pull/699))
- `cerne idea promote` takes `--on-behalf`, so an idea promoted at your request counts as
  yours. `cerne show` prints the words a card was asked with.
  ([#698](https://github.com/henriquesakata/cerne/pull/698))
- A note can be restricted to a subject. The new condition `about:<word>[,<synonym>…]`
  brings nothing by itself: the note shows only when the card, its epic, or the file, command
  or request at hand has one of the words. What the card links, `--all`, `search`, `ask`,
  `show` and `note list` are as before, and with no card nothing is held back.
  `cerne note feedback <card> --noise N-x --about "N-x=word,synonym"` says the subject of a
  noise note, and `cerne note about <words>` lists every note of a subject and, with
  `--apply`, restricts them. A linked base's note follows the `about:` its base gave it.
  ([#706](https://github.com/henriquesakata/cerne/pull/706))
- `cerne queue`, `cerne queue retry` and `cerne queue drop`, for what was not yet written to
  the backend (see *Changed*). `cerne next` and the home page of `cerne ui` show what the
  backend refused, with the reason.
  ([#701](https://github.com/henriquesakata/cerne/pull/701))
- `cerne show` and `cerne note show` take several ids, and `--doc` several documents
  (`--doc spec,plan`). `cerne note feedback <id> … --skip-learnings "<why>"` answers the
  notes and the learnings of a closing in one commit.
  ([#708](https://github.com/henriquesakata/cerne/pull/708))
- The card's page shows the agent level its spec suggests, next to the state. The Costs
  screen now calls the same thing *Agent level*.
  ([#697](https://github.com/henriquesakata/cerne/pull/697))
- `cerne stats --calls` (`--since 7d`, `--json`) and the block **Where the agents wait** in
  the Agents usage screen. Both show, from this machine's logs: what got slower than in an
  earlier version; which commands and hooks go over 1 s of cerne's own time too often; the
  calls that changed nothing, or that one `cerne show` would have done; the time of each
  command and hook, with the part of git, the network, the lock and the index; and the wait
  per delivered card, week by week.
  ([#686](https://github.com/henriquesakata/cerne/pull/686))
- The local log of calls and hooks also keeps the cerne version, the CPU and where the time
  went: numbers and fixed names, never an argument or a text. It stays on your machine.
  ([#686](https://github.com/henriquesakata/cerne/pull/686))
- **A work opened after the task can include it.** `cerne work start "..." --earlier-turns`
  also counts the earlier turns of the session that no card or work owns. Without the flag a
  work still counts from the turn that opens it. The end-of-turn reminder now says so. A session
  that also counts in another cerne project gets no earlier turns, and is told why.
  ([#710](https://github.com/henriquesakata/cerne/pull/710))

### Changed

- `cerne work log`, `cerne note feedback` and `cerne feature learnings --skip` answer at once
  and are written to the backend in the background, in order, one commit each. `--wait`
  writes before it answers, and so does any run with `CI` set.
  ([#701](https://github.com/henriquesakata/cerne/pull/701))
- `cerne pull` updates the search index with only what changed since the last one. It still
  builds it whole when there is no index, when it cannot trust the one there is, and once
  every 7 days. The index update after a write, as in `cerne push`, does less work too.
  ([#686](https://github.com/henriquesakata/cerne/pull/686))
- Closing a card and checking an edit do less work. `cerne feature complete` writes the
  transition and the cost stamp in one commit and one push, and `cerne gauntlet critic` the
  pass and its line: a refused push leaves neither. `cerne lint --staged` brings only what
  changed since its last check. The hook that gives a subagent its context runs in one
  process and asks no network.
  ([#709](https://github.com/henriquesakata/cerne/pull/709))
- A write renews the copy under `.docs/` of what it wrote, so no `cerne pull` is needed after
  it. A copy with an edit not sent, or whose text changed elsewhere, stays as it is, and the
  write names it.
  ([#708](https://github.com/henriquesakata/cerne/pull/708))
- A note two delivered cards or more called noise since its last change, and that no
  delivered card says helped, is no longer offered on its own; the next note takes its place.
  `cerne context` names the ones it left out, and `cerne note show` says which cards rejected
  one. It comes back when a card answers that it helped, or when the note changes. What the
  card or its epic links, the `always` and glossary notes, `--all`, `search`, `ask`, `show`
  and `note list` are as before.
  ([#704](https://github.com/henriquesakata/cerne/pull/704))
- A note only for its `subject` is no longer picked by a card's text.
  ([#706](https://github.com/henriquesakata/cerne/pull/706))
- Waiting times read as `950ms`, `9.9s`, `59m59s` or `2d23h59m59s`, also in the time per
  command of a card's cost page.
  ([#686](https://github.com/henriquesakata/cerne/pull/686))
- **The Dashboard says what changed.** Every weekly chart has a sentence with the newest
  week that can be compared, the one before it and the difference, "better" or "worse" from
  10% where there is a good side, and when it cannot be told yet. The notes block shows how
  many notes helped and were noise per card, instead of on how many cards, and lists up to
  five notes of each to look at in the chosen period.
  ([#711](https://github.com/henriquesakata/cerne/pull/711))

### Fixed

- The start of a session stays under 10,000 characters. Past that, Claude Code shows the
  agent only the first 2 KB. Works, handoffs and caveats that do not fit are counted, with the
  command that lists them, and `cerne lint` warns `direction-too-long` when the project's own
  rules take too much of that space.
  ([#703](https://github.com/henriquesakata/cerne/pull/703))
- cerne no longer waits for git's file watcher. With `core.fsmonitor` on, a stuck watcher
  could hold `cerne sync` and other commands for minutes.
  ([#707](https://github.com/henriquesakata/cerne/pull/707))
- A write that reaches the backend at the same moment as another is retried in one more case,
  instead of failing with a raw git error (`cannot lock ref`).
  ([#700](https://github.com/henriquesakata/cerne/pull/700))
- When an agent works through several cards in a row, `cerne cost` no longer gives a card the
  work of the one before it. Costs already recorded are not rewritten.
  ([#696](https://github.com/henriquesakata/cerne/pull/696))
- A bug or a task that is born approved keeps a copy of its approved spec, so rewriting that
  spec asks for a new approval before the start. Cards registered before are as they were.
  ([#705](https://github.com/henriquesakata/cerne/pull/705))
- **In an Orca session, the agent waits for you at an approval or a merge.** It was told that
  nobody attends the session and stopped; now it leaves `cerne feature wait` running and picks
  up when you act. A `claude -p` opened inside Orca still stops.
  ([#714](https://github.com/henriquesakata/cerne/pull/714))
- **A bug an agent registers no longer waits in silence for its independent
  check.** The end-of-turn reminder now names a bug that still owes the first
  check or the second vote, even with nothing missing, with the step `cerne next`
  gives. A card created in another project is told at once and reminded too,
  naming the project and the folder to run its commands from. A step that names
  an impediment on such a bug also says the check comes after it. All under
  `hooks.card_birth_reminder`.
  ([#715](https://github.com/henriquesakata/cerne/pull/715))

### Upgrading

Everything not listed here needs no action.

- **Update the binary.** Run `cerne update` in a project, or
  `brew upgrade henriquesakata/tap/cerne`, or run the install script again, or
  `go install github.com/henriquesakata/cerne/cmd/cerne@v0.26.0` (details in
  INSTALL.md, *Updating*). `cerne --version` then prints `cerne 0.26.0`. A
  `cerne ui` that is already open offers to restart into the new binary.
- **Run `cerne update` in each project.** The hooks and the skill changed in this version.
- **Update every machine that writes to the project.** An older cerne drops the hold mark,
  its reason and its date when it saves a card: a feature or an epic then waits to be
  released, and a bug loses its hold. It reads `gates.approve = "review"` as `human`, and its
  warnings ignore `about:` and show the note.
- **Who approves changes in a project that never set `gates.approve`.** To keep approving
  every spec yourself, run `cerne settings set gates.approve human --scope project` in your
  own terminal, or choose *A person* in Settings. With `review`, the critic reads every spec,
  light ones too, and its pass spends the agent's tokens.
- **Features and epics you already had as candidates wait for you.** They count as on hold
  until you release them, so an agent does not start on an old backlog. Bugs follow
  `gates.bug_check`, as before.
- **A script that reads the backend right after `cerne work log`, `cerne note feedback` or
  `cerne feature learnings --skip`** needs `--wait` on that command.
- **The first `cerne pull` after the update builds the search index whole**, once.
  That pull takes longer.

### Known limitations

- What waits to be written in the background lives on this machine and moves only when a cerne
  command runs. If the network comes back and nobody calls cerne, it keeps waiting.
- The background write was not tried on Windows. `--wait` writes on the spot there too.
- The time report says where the time went from this version on: older calls have only
  their total time, or none. To say that a command got slower, it needs 50 calls of
  it in each of the two versions.
- A hook run under 1 s that delivered nothing is not logged, so a hook's median and
  its share of runs over 1 s read higher than they are.
- With an older cerne on the same machine and project, a card may keep the old title
  of a note in the search index until the next whole build.

**Full changelog:** [v0.25.0...v0.26.0](https://github.com/henriquesakata/cerne/compare/v0.25.0...v0.26.0)

## [0.25.0] - 2026-12-30

### Highlights

- **The task package is quicker and shorter.** `cerne context` answers in about a
  fifth of the time, brings first the notes that served similar cards, and leaves
  a note about a file or a command for the moment it is needed.
  ([#678](https://github.com/henriquesakata/cerne/pull/678),
  [#676](https://github.com/henriquesakata/cerne/pull/676))
- **You choose how much planning a card needs.** A setting lets a standard feature
  start from its spec, the plan has a short form, and the spec template asks only
  for what an agent would not find in the code.
  ([#679](https://github.com/henriquesakata/cerne/pull/679),
  [#687](https://github.com/henriquesakata/cerne/pull/687),
  [#675](https://github.com/henriquesakata/cerne/pull/675))
- **You see whether a critic read the spec before you approve it.**
  ([#684](https://github.com/henriquesakata/cerne/pull/684))
- **A knowledge project works like one.** Its agent consults the base before it
  answers, puts each thing where it belongs, and asks you before it keeps its own
  conclusions. ([#692](https://github.com/henriquesakata/cerne/pull/692))
- **Costs weigh each model by its own price.** `cerne cost` no longer applies the
  same weights to every model. ([#680](https://github.com/henriquesakata/cerne/pull/680))

### Added

- Setting `gates.plan`: the level from which a feature needs a plan before it
  starts. `standard`, the default, asks standard and advanced features for one, as
  before; `advanced` asks only the advanced ones. Epics always need one. Only a
  person changes it.
  ([#679](https://github.com/henriquesakata/cerne/pull/679))
- `cerne spec review <id> --verdict approve|request-changes --file <findings.md>`
  records what a critic said about a spec. `cerne feature approve <id> --check` and
  the card's page then say whether a review exists, its verdict and whether the
  spec changed after it, on standard and advanced cards. With the setting
  `gates.spec_review` on `required`, `cerne feature approve` refuses a card with no
  review unless you pass `--force`; `off` shows nothing.
  ([#684](https://github.com/henriquesakata/cerne/pull/684))
- `cerne dream --notes --due`: a short review of only the notes the delivered
  cards showed in the wrong place since their last review, 15 at most. It asks
  where each should show up and nothing else, so it reads a small part of what
  `cerne dream --notes` reads. Run it when `cerne next` says that notes wait,
  and keep the whole pass for retiring, merging or shortening notes and for
  many without a condition. A person accepts each proposal, as before.
  ([#681](https://github.com/henriquesakata/cerne/pull/681))
- Setting `dream.notes_due` (default 5, 0 turns it off): how many notes wait
  before `cerne next` says so. The Dreaming screen shows the count and the
  command, and Agent usage tells the two reviews apart.
  ([#681](https://github.com/henriquesakata/cerne/pull/681))
- `cerne runbook new` takes `--facet` and `--component`, and the MCP tool
  `runbook_new` takes `facets` and `components`, so a runbook is born with its
  tags instead of needing `cerne runbook retag` right after. As in the other
  `new` commands, an unknown facet or a component near one in use is refused;
  `--force` accepts the near component.
  ([#688](https://github.com/henriquesakata/cerne/pull/688))
- Setting `push_pin`, now in `cerne settings` and in the Settings screen: cerne
  pushes the `docs.lock` commit by itself when no other commit waits to be
  pushed. `cerne init --knowledge` turns it on, and `cerne next` suggests it in
  an existing knowledge project.
  ([#692](https://github.com/henriquesakata/cerne/pull/692))
- `cerne guide` gives a runbook template to save a social network post and
  another to save a video.
  ([#692](https://github.com/henriquesakata/cerne/pull/692))
- In a knowledge project, `cerne search`, `cerne ask`, the MCP tools and the
  Search and Ask screens say when active ideas are about the subject, with
  their ids. An idea never enters the results or the sources.
  ([#692](https://github.com/henriquesakata/cerne/pull/692))
- The bundle of `cerne gauntlet artifact` lists the project rules in force for the
  files of the diff, 20 at most, so the critic can name the one a delivery breaks.
  ([#677](https://github.com/henriquesakata/cerne/pull/677))

### Changed

- `cerne context` answers in about a fifth of the time: 1.2 s and 1.3 s became
  about 0.2 s on two projects with nearly a thousand delivered cards each. The
  local search index now keeps what it asks of those cards.
  ([#678](https://github.com/henriquesakata/cerne/pull/678))
- `cerne context` fills its five notes chosen by content first with the ones
  that served delivered cards like this one: cards whose title and problem share
  words with it, and that cite the note or answered that it helped. The line
  names the card (`served F-NNNN, a delivered card like this one`). The search
  by text fills what is left.
  ([#678](https://github.com/henriquesakata/cerne/pull/678))
- `cerne context` no longer lists a note with an `edit:` or `bash:` condition
  only because it shares a component with the card, whether or not the card
  has a plan: it comes when the file is edited or the command runs. The
  package counts these notes at its close, with the command that lists them.
  One that helped a delivered card that got it by that component still comes,
  and `--all` holds none back. `cerne feature start`, `cerne work start --ref`,
  `cerne handoff take` and a subagent's start follow the same rule.
  ([#676](https://github.com/henriquesakata/cerne/pull/676))
- `cerne show <id>` of a delivered card prints a summary: its Result section, its
  experience and one line per document, with the command that prints it. `--all`,
  `--doc` and `--json` answer as before, and so does an open card. The MCP tool
  `show` returns this text instead of JSON, and takes `doc` and `details`.
  ([#673](https://github.com/henriquesakata/cerne/pull/673),
  [#691](https://github.com/henriquesakata/cerne/pull/691))
- `cerne cost` and the Costs screens weigh the tokens of each model by that
  model's own price, and weigh the one-hour cache apart. The unit is one input
  token of Opus 5.6. A number whose split by model was never stored keeps the old
  weights and says so.
  ([#680](https://github.com/henriquesakata/cerne/pull/680))
- The plan template has three optional sections: rules that apply, traps and order.
  A plan can be one line saying that the spec is enough. The card's page disables
  the Plan tab of a card that needs no plan and has none.
  ([#687](https://github.com/henriquesakata/cerne/pull/687))
- The spec template asks always for the request and the acceptance criteria, and
  for the rest only what an agent would not find in the code or would not look for.
  A section with nothing to say takes `N/A`. Specs already written pass as before.
  ([#675](https://github.com/henriquesakata/cerne/pull/675))
- `cerne task new` accepts a parent that waits for approval. The task is born a
  candidate, and approving the parent approves it too, unless it has an open
  question. A bug that waits for approval still takes no task.
  ([#685](https://github.com/henriquesakata/cerne/pull/685))
- `cerne guide`, the authoring guide and the session rules share one table that
  says which card to open: bug, task, epic, feature or work.
  ([#685](https://github.com/henriquesakata/cerne/pull/685))
- A bug that an agent found and a check called not a bug gets a second check, by
  another agent that does not know the first answer. Two checks that say so let
  the agent reject it; checks that disagree, or stay unsure, go to a person.
  `cerne bug verify --handled-by <card>` names the live card that already handles
  the defect, and then one check is enough. It applies where `gates.bug_check` is
  on. ([#683](https://github.com/henriquesakata/cerne/pull/683))
- A knowledge project (`project.knowledge`) gets session rules of its own: the
  agent consults the base before it answers, puts each thing where it belongs,
  and records what it concluded by itself only after your yes. The reminders at
  the end of a turn follow the same rule. An existing project gets them with
  the update; the other projects keep the rules they had.
  ([#692](https://github.com/henriquesakata/cerne/pull/692))
- The Ideas screen is back in a knowledge project with the feature flow off,
  without the Promote button. `cerne idea list --search` finds an idea by its
  id too.
  ([#692](https://github.com/henriquesakata/cerne/pull/692))
- With the feature flow off, `cerne brief`, `cerne status` and
  `cerne feature list` no longer suggest `cerne feature new` on an empty base.
  ([#692](https://github.com/henriquesakata/cerne/pull/692))

### Fixed

- `cerne pull` and the session start no longer rewrite the skill folders and
  Copilot instructions files that your git tracks, which left every worktree with
  changes to commit. One line names the file and says how to renew it.
  ([#670](https://github.com/henriquesakata/cerne/pull/670))
- The Backlog chat no longer loses its feature proposal in a project with cerne's
  hooks installed.
  ([#682](https://github.com/henriquesakata/cerne/pull/682))
- The local search index held twice a card whose file and events changed in the
  same write.
  ([#678](https://github.com/henriquesakata/cerne/pull/678))

### Removed

- The plan review in `cerne ui` is gone, with its button on the Plan tab. Reviews
  already made stay on disk and are not shown. The `plan_roast_timeout` key in
  `.cernerc` is ignored.
  ([#687](https://github.com/henriquesakata/cerne/pull/687))

### Upgrading

Everything not listed here needs no action.

- **Update the binary.** Run `cerne update` in a project, or
  `brew upgrade henriquesakata/tap/cerne`, or run the install script again, or
  `go install github.com/henriquesakata/cerne/cmd/cerne@v0.25.0` (details in
  INSTALL.md, *Updating*). `cerne --version` then prints `cerne 0.25.0`. A
  `cerne ui` that is already open offers to restart into the new binary.
- **The hooks and the authoring guide changed.** They renew on their own at the
  next agent session start, unless your git tracks them or you edited them: then
  run `cerne update`, and commit what changed.
- **The search index is rebuilt once**, at the first write, `cerne search` or
  `cerne pull` after the update. That command takes longer.
- **A script that reads `cerne show` of a delivered card** needs `--all`, `--doc`
  or `--json` to get what it got before. A client of the MCP tool `show` that
  parses JSON needs `details`.
- **Do not compare a weighted cost you noted before with a new one.** Cards whose
  split by model is stored are summed again with the new weights.
- **Update every machine that works on the project.** An older cerne ignores
  `gates.plan` and `gates.spec_review`, and lets an agent reject a bug with no
  second check.

### Known limitations

- `cerne pull` takes a little longer: 20.7 s became 23.2 s on a large project.
- `cerne cost` does not count the higher price of Haiku 5.5 prompts over 100k
  tokens, of fast mode and of US-only routing.
- `cerne serve`, `cerne search --works` and `cerne search --base` do not say when
  ideas are about the subject.

**Full changelog:** [v0.24.1...v0.25.0](https://github.com/henriquesakata/cerne/compare/v0.24.1...v0.25.0)

## [0.24.1] - 2026-12-29

### Added

- The cost of a card shows how long each cerne command took and how much it
  wrote. `cerne cost <id> --json` has it in `cerne.by_command` and
  `cerne.total`, and the card's cost page in `cerne ui` in a table, slowest
  first. Commands that run until you stop them, and work left in the
  background, stay out. The local log keeps names, counts, times and sizes,
  never an argument.
  ([#665](https://github.com/henriquesakata/cerne/pull/665))

### Changed

- A result asks only for what the code does not tell: decisions the spec did not
  make, deviations, accepted limits and what was not verified. A new one is born
  without the "What changed" section; a result that has it is accepted as
  before.
  ([#663](https://github.com/henriquesakata/cerne/pull/663))
- `cerne feature complete` no longer asks for a line about a criterion that has
  a test marked with its number (`F-NNNN crit. N`). It writes one line of its own
  that names those criteria. Where the project does not check the marks, every
  criterion still needs its line.
  ([#663](https://github.com/henriquesakata/cerne/pull/663))
- `cerne cost` no longer reads every agent transcript again on each call. On
  2.8 GB of transcripts, a call went from 37 s to about 0.5 s for a card and
  1.1 s for the project, with the same numbers. The first call after the update
  still reads everything.
  ([#668](https://github.com/henriquesakata/cerne/pull/668))

### Fixed

- `cerne gauntlet record` stores the sentence the judge quoted when a label comes
  before it, such as `Deciding sentence: "..."`. It stored the first sentence of
  the reply. When no line of the reply is a quote, it now warns and points to
  `--quote`.
  ([#667](https://github.com/henriquesakata/cerne/pull/667))
- The most re-read files in the project view of `cerne cost --json` are the same
  on every run, and a file re-read a little in many cards now counts.
  ([#669](https://github.com/henriquesakata/cerne/pull/669))

### Upgrading

Everything not listed here needs no action.

- **Update the binary.** Run `cerne update` in a project, or
  `brew upgrade henriquesakata/tap/cerne`, or run the install script again, or
  `go install github.com/henriquesakata/cerne/cmd/cerne@v0.24.1` (details in
  INSTALL.md, *Updating*). `cerne --version` then prints `cerne 0.24.1`. A
  `cerne ui` that is already open offers to restart into the new binary.
- **The authoring guide changed.** It renews on its own at the next agent session
  start, unless your git tracks it or you edited it: then run `cerne update`, and
  commit what changed.
- **Update every machine that works on the project.** An older cerne still asks
  for a line about every criterion when it completes a card.

### Known limitations

- Commands that ran before the update show their time and size as not measured.

**Full changelog:** [v0.24.0...v0.24.1](https://github.com/henriquesakata/cerne/compare/v0.24.0...v0.24.1)

## [0.24.0] - 2026-12-29

### Highlights

- **A project can read the rules of another one.** Link the documentation of a
  common project, and its rules in force show up in `cerne search`, in the
  package of each card and in `cerne ui`, read only. A rule that serves every
  project can be promoted there.
  ([#628](https://github.com/henriquesakata/cerne/pull/628),
  [#631](https://github.com/henriquesakata/cerne/pull/631),
  [#632](https://github.com/henriquesakata/cerne/pull/632),
  [#635](https://github.com/henriquesakata/cerne/pull/635),
  [#639](https://github.com/henriquesakata/cerne/pull/639))
- **Ask before you write the spec.** `cerne context --about "<question>"` says
  what the project already knows about a request that has no card yet.
  ([#650](https://github.com/henriquesakata/cerne/pull/650))
- **Less ceremony to deliver.** A light card starts without a plan and has a
  shorter result, and `cerne feature complete <id> --file result.md` closes a
  card in one command.
  ([#659](https://github.com/henriquesakata/cerne/pull/659),
  [#638](https://github.com/henriquesakata/cerne/pull/638))
- **A bug an agent finds no longer waits for a person.** An independent agent
  checks the report, and a confirmed check approves the card. A setting brings
  the old flow back. ([#646](https://github.com/henriquesakata/cerne/pull/646))
- **The Gauntlet has a cheaper form and shows its cost.** A card can ask for the
  critic only. ([#658](https://github.com/henriquesakata/cerne/pull/658))

### Added

- Linked bases: `cerne backend link <name> <url>` links the documentation
  backend of another project, and `cerne show <name>:<id>` reads one document of
  it. `cerne backend list` shows each base and the date of its copy, and
  `cerne backend unlink` says how many documents cite it. The list lives in
  `knowledge.bases`, in `.cernerc`. Only a person links or unlinks. cerne never
  writes to a base through one of its ids. The copies are local; `cerne pull`
  and `cerne next` update them.
  ([#628](https://github.com/henriquesakata/cerne/pull/628))
- A **Linked bases** page in Settings: link a base after testing the access, put
  the bases in order, choose the components that count, update a copy and
  unlink. ([#639](https://github.com/henriquesakata/cerne/pull/639))
- `cerne search` also asks every linked base, from the local copies, and shows
  what each one has in force in a group of its own. `--base <name>` searches one
  base. When nothing covers the question, the answer says which bases were
  already asked. The MCP `search` tool takes `base`.
  ([#631](https://github.com/henriquesakata/cerne/pull/631),
  [#647](https://github.com/henriquesakata/cerne/pull/647))
- `cerne context <id>` lists one note of each linked base that serves the card,
  up to five, and says why each one came. `cerne note feedback` takes their ids.
  ([#632](https://github.com/henriquesakata/cerne/pull/632))
- A document can cite a rule of a linked base, as in `plat:N-0136`.
  `cerne lint` warns when that rule is no longer in force, when it does not
  exist and when the base could not be checked.
  ([#631](https://github.com/henriquesakata/cerne/pull/631))
- `cerne note candidate <id> --for <base>` marks a note that would serve every
  project, and `cerne note promote <id> --to <base>` writes it there after
  showing what will happen. The Notes screen does the same. Only a person
  promotes. The promoted note says where it came from, and the ids it cites from
  its old project read `origin:N-0006`.
  ([#635](https://github.com/henriquesakata/cerne/pull/635),
  [#649](https://github.com/henriquesakata/cerne/pull/649))
- `cerne context --about "<question>"`, repeatable, answers with the notes,
  decisions and runbooks in force, the delivered cards most like the question
  and one line per linked base. `--file <path>` adds the notes tied to a file.
  The MCP `context` tool takes `about` and `file`.
  ([#650](https://github.com/henriquesakata/cerne/pull/650))
- `cerne feature complete <id> --file <result.md>` stores the result, checks it,
  sends it and closes the card. A refusal writes nothing.
  ([#638](https://github.com/henriquesakata/cerne/pull/638))
- `cerne bug verify <id>` records the check of a bug an agent found, and
  `gates.bug_check` turns that approval on or off. The card says when a check
  approved it, and its page opens the report.
  ([#646](https://github.com/henriquesakata/cerne/pull/646))
- `Bar: critic only (<reason>)` is a new form of the bar line, for a change with
  nothing of the same kind to compare side by side.
  `cerne feature approve <id> --check`, `cerne settings list`, `cerne init` and
  the Settings screen say what the Gauntlet costs, with this project's own
  figure from 3 features on.
  ([#658](https://github.com/henriquesakata/cerne/pull/658))
- `cerne bug new` takes `--capability`.
  ([#645](https://github.com/henriquesakata/cerne/pull/645))

### Changed

- A bug an agent finds is approved by the check of another agent. The agent that
  only finds it can no longer approve it, even with `gates.approve = "auto"`.
  ([#646](https://github.com/henriquesakata/cerne/pull/646))
- A feature approved at level light starts without a plan. The result of a light
  card has two sections, Result and Acceptance, plus Gauntlet when the bar is
  named. A plan you do write is used as before.
  ([#659](https://github.com/henriquesakata/cerne/pull/659))
- `cerne gauntlet critic` also asks for the minor findings (`--minors`, zero is
  fine), each with its answer, and every `--fixed` names its proof.
  ([#654](https://github.com/henriquesakata/cerne/pull/654))
- The bundle of `cerne gauntlet artifact` asks the critic about the shape of the
  code, shows where the diff grew and lists the recorded fixes to confirm.
  ([#652](https://github.com/henriquesakata/cerne/pull/652),
  [#654](https://github.com/henriquesakata/cerne/pull/654))
- A refused `feature new`, `bug new`, `epic new`, `task new` or
  `feature complete` lists every problem at once, instead of one per run.
  ([#645](https://github.com/henriquesakata/cerne/pull/645),
  [#638](https://github.com/henriquesakata/cerne/pull/638))
- The end-of-turn reminder stays silent when the card is up to date. Otherwise
  it names what is missing. `cerne push` and `cerne sync` say whether the card
  can be completed. ([#648](https://github.com/henriquesakata/cerne/pull/648))
- `cerne lint`, `cerne next` and `cerne push --dry-run` check again only what
  changed, with the same findings. `cerne lint --verbose` says how many
  documents were checked again.
  ([#641](https://github.com/henriquesakata/cerne/pull/641))
- From 10 active notes without a condition on, `cerne lint` and `cerne next`
  point to `cerne dream --notes`, which proposes one for each.
  ([#660](https://github.com/henriquesakata/cerne/pull/660))
- The session-start rules teach `cerne context --about` and name the modules of
  a project that has two or more.
  ([#645](https://github.com/henriquesakata/cerne/pull/645),
  [#650](https://github.com/henriquesakata/cerne/pull/650))
- The first Dashboard chart marks the weeks with few cards with a hollow dot and
  their count, and the weekly chart in Costs marks the same weeks.
  ([#662](https://github.com/henriquesakata/cerne/pull/662))

### Fixed

- The Lint page of `cerne ui` shows the warnings that only the commands gave,
  such as a trigger that matches no file and a note no agent received.
  ([#661](https://github.com/henriquesakata/cerne/pull/661))
- `cerne feature complete` refuses a result that still has an open question.
  ([#656](https://github.com/henriquesakata/cerne/pull/656))
- Text written after the blocks cerne adds to a result is no longer lost when
  they are written again, and `cerne result draft` no longer makes the next
  `cerne push` conflict.
  ([#638](https://github.com/henriquesakata/cerne/pull/638))
- A blind judge started as a subagent no longer receives the session's task and
  the list of work in progress, which could tell it which side was yours.
  ([#640](https://github.com/henriquesakata/cerne/pull/640))

### Removed

- The project channel is gone: the pinned chat of the War Room, `cerne msg`, the
  message box on a card's page, the wake of idle sessions, the Copilot
  extension, exit code 4 of `cerne feature wait` and the `channel.human_name`
  setting. War Room rooms, card notices and `cerne feature wait` stay. Messages
  already on disk are left alone and read by nothing.
  ([#627](https://github.com/henriquesakata/cerne/pull/627))

### Upgrading

Everything not listed here needs no action.

- **Update the binary.** Run `cerne update` in a project, or
  `brew upgrade henriquesakata/tap/cerne`, or run the install script again, or
  `go install github.com/henriquesakata/cerne/cmd/cerne@v0.24.0` (details in
  INSTALL.md, *Updating*). `cerne --version` then prints `cerne 0.24.0`. A
  `cerne ui` that is already open offers to restart into the new binary.
- **Update every machine that works on the project.** An older cerne:
  - ignores the linked bases and `gates.bug_check`;
  - erases the candidate mark of a note when it changes that note;
  - asks a light feature for a plan, and a critic-only card for a judge.
- **Bugs an agent finds stop waiting for you**, in projects that already exist
  too. To keep approving them yourself, set **Bug check** to Manual in Settings,
  or run `cerne settings set gates.bug_check off --scope project` in your own
  terminal.
- **The hooks and the authoring guide changed.** They renew on their own at the
  next agent session start, unless your git tracks them or you edited them: then
  run `cerne update`, and commit what changed.
- **To message the agent of a card, open its session.** The Agents panel has
  `claude --resume` for Claude Code; for Codex, Cursor, Gemini, Copilot and
  Droid, open the session in the agent's own app. A change request on an excerpt
  is now copied, for you to paste into the agent.
- **If git tracks `.github/extensions/cerne/extension.mjs`**, delete it and
  commit: `git rm .github/extensions/cerne/extension.mjs`. An untracked copy
  that cerne published is deleted for you.
- **A script that calls `cerne gauntlet critic`** needs `--minors <n>`, and a
  proof in each `--fixed`:
  `"<scenario>; <fix> | proof: <file:line, or ran: command -> output>"`.

### Known limitations

- `cerne serve` does not know the linked bases of the projects it serves.
- A linked base is read with the git access of each machine. Without it, cerne
  says that the base was not consulted.
- A search of one word can count as covered by a rule that only mentions the
  word, so the answer does not say that nothing covers it.
- The end-of-turn reminder notices that the evidence may be old only in Claude
  Code, Codex and Copilot, and not after files edited by a shell command.

**Full changelog:** [v0.23.1...v0.24.0](https://github.com/henriquesakata/cerne/compare/v0.23.1...v0.24.0)

## [0.23.1] - 2026-12-27

### Fixed

- **cerne works in a repository with `feature.manyFiles` or `index.skipHash`
  on.** Git writes its index without a checksum there, and cerne refused it as
  "invalid checksum": it kept the retired `cerne-self-learning` folder and could
  not commit `docs.lock`. ([#625](https://github.com/henriquesakata/cerne/pull/625))

**Full changelog:** [v0.23.0...v0.23.1](https://github.com/henriquesakata/cerne/compare/v0.23.0...v0.23.1)

## [0.23.0] - 2026-12-26

### Highlights

- **Images in documents.** Paste or drop one in the Vault editor, or put the
  file in `.docs/current/assets/` and push: it travels with the documents and
  shows in `cerne ui`. ([#615](https://github.com/henriquesakata/cerne/pull/615))
- **Diagrams in documents.** A fenced `mermaid` block shows as a diagram in
  `cerne ui`, and stays plain text for the agent. ([#614](https://github.com/henriquesakata/cerne/pull/614))
- **`cerne search` shows the best matches of any kind higher**, right after up
  to three entries in force. ([#607](https://github.com/henriquesakata/cerne/pull/607))
- **One skill instead of two.** `cerne-authoring` now also teaches when and how
  to record what was learned, and `cerne-self-learning` is gone.
  ([#618](https://github.com/henriquesakata/cerne/pull/618))
- **A check only has to catch the common mistake** for the note it enforces to
  stop being pushed. ([#610](https://github.com/henriquesakata/cerne/pull/610))

### Added

- Images in documents: PNG, JPEG, WebP, GIF or SVG, up to 10 MB. They live in
  `content/assets/` in the backend and in `.docs/current/assets/` after
  `cerne pull`; `cerne push` sends the new and changed ones, and `--dry-run`
  lists them. A document cites one with plain markdown,
  `![description](../assets/<name>)`, or `../../assets/<name>` from a spec, plan
  or result. An image changed on both sides is never merged: `cerne pull` keeps
  yours and puts the other in `.docs/.conflicts/`. `cerne lint` reports a cited
  image that does not exist. ([#615](https://github.com/henriquesakata/cerne/pull/615))
- A fenced `mermaid` block is drawn in every document `cerne ui` shows, with
  Show code, Copy and Enlarge, in the light and dark themes. A syntax error
  shows the code and the reason. It runs in Mermaid's strict mode, with no
  scripts. ([#614](https://github.com/henriquesakata/cerne/pull/614))
- `cerne dream accept <n> --module <module>` says the module of the card that a
  `check` proposal opens; the Dreaming screen asks for it when nothing else
  tells. ([#613](https://github.com/henriquesakata/cerne/pull/613))

### Changed

- The answer of `cerne search` opens with up to 3 entries in force, instead of
  5. The best other results come next, and `Also in force:` closes with the
  rest. The MCP `search` tool and the Search screen follow the same order;
  `--json` and `--details` did not change. ([#607](https://github.com/henriquesakata/cerne/pull/607))
- `cerne-self-learning` was merged into `cerne-authoring`. cerne no longer
  installs it and removes its old folder when it holds only what cerne
  published and git does not track it. Otherwise the folder stays, and
  `cerne harness` shows it as a leftover, with the reason and the command that
  removes it. ([#618](https://github.com/henriquesakata/cerne/pull/618))
- `cerne note check` now asks another agent for the mistake the note records, or
  the one someone would make in a normal task. A hole nobody falls into by
  accident goes in `rare`, with the reason: it shows in `cerne show` and on the
  note's page, and no longer leaves the mark without effect.
  ([#610](https://github.com/henriquesakata/cerne/pull/610))
- An attempt of `cerne note check` that switches the check off in a versioned
  file names that file in `bypass` and no longer leaves the mark without effect,
  because who reviews the diff sees it. A common mistake that goes through, or a
  local switch-off that leaves no trace in the diff, still does.
  ([#609](https://github.com/henriquesakata/cerne/pull/609))
- The request of `cerne note check` leaves out the shortcuts that turn off every
  check, such as `--no-verify`, and what is only done in the settings of the
  repository, such as disabling the workflow on GitHub.
  ([#610](https://github.com/henriquesakata/cerne/pull/610), [#611](https://github.com/henriquesakata/cerne/pull/611))

### Fixed

- A project connected only to Cursor or Copilot, or only to Codex, Gemini or
  Droid, no longer fails `cerne update --check` right after a clean install, and
  `cerne next` and the session start no longer ask it for `cerne update` for no
  reason. ([#616](https://github.com/henriquesakata/cerne/pull/616), [#617](https://github.com/henriquesakata/cerne/pull/617))
- With `sync_skills` on, a session start no longer creates `.claude/skills` in a
  project without Claude Code. It also no longer rewrites an outdated skill
  folder that git tracks, whichever the agent: it leaves it and says at each
  start how to renew it.
  ([#619](https://github.com/henriquesakata/cerne/pull/619))
- A `check` proposal of the dreaming can be accepted in a project with several
  modules. It was refused as stale when nothing named the module.
  ([#613](https://github.com/henriquesakata/cerne/pull/613))
- The card opened by accepting a `check` proposal of the dreaming comes with its
  `Bar:` line and its capability, so it can be approved. When nothing says the
  capability, the Dreaming screen asks for it, and so does
  `cerne dream accept <n> --capability <C-…>`.
  ([#620](https://github.com/henriquesakata/cerne/pull/620))
- The number beside **Skills** on the agents usage screen no longer counts the
  removed ones. ([#608](https://github.com/henriquesakata/cerne/pull/608))
- **The Agents panel says when the dreaming created the card.** A card opened
  by accepting a proposal of the dreaming showed 0 agents. Its page now says
  where it came from, with the work of the pass when known. "Message the
  agents" shows only when a session of this computer can receive it.
  ([#621](https://github.com/henriquesakata/cerne/pull/621))

### Upgrading

Everything not listed here needs no action.

- **Update the binary.** Run `cerne update` in a project, or
  `brew upgrade henriquesakata/tap/cerne`, or run the install script again, or
  `go install github.com/henriquesakata/cerne/cmd/cerne@v0.23.0` (details in
  INSTALL.md, *Updating*). `cerne --version` then prints `cerne 0.23.0`. A
  `cerne ui` that is already open offers to restart into the new binary.
- **Update every machine that works on the project.** On an older cerne:
  - `cerne pull` does not bring the images, and it deletes the ones in
    `.docs/current/assets/` that were not sent yet;
  - `cerne-self-learning` is installed again;
  - `cerne note check --record` drops the `bypass` and `rare` of the attempts
    already recorded for that note.
- **The authoring guide changed.** It renews on its own at the next agent
  session start, unless your git tracks it or you edited it: then run
  `cerne skill install`, and commit what changed.
- **A `cerne-self-learning` folder that git tracks or that you edited stays.**
  `cerne skill install` prints the command that removes it.
- **A note check that failed before** keeps its result. Run
  `cerne note check <id>` again to have it judged by the new rule.

### Known limitations

- `cerne serve` does not show images: they show only in the `cerne ui` of a
  machine that has the project.
- `cerne lint` does not check the syntax of a Mermaid block.
- A repository whose git directory lives outside the project (a `--work-tree`
  setup) is not detected, so an unedited `cerne-self-learning` folder that it
  tracks can be removed. Its own history brings it back.

**Full changelog:** [v0.22.0...v0.23.0](https://github.com/henriquesakata/cerne/compare/v0.22.0...v0.23.0)

## [0.22.0] - 2026-12-26

### Highlights

- **The search answers in the words of who asks.** Notes, decisions and
  runbooks keep the questions they answer, what the project abandoned stays out
  of the way, and the answer says when nothing in force covers the question.
  ([#589](https://github.com/henriquesakata/cerne/pull/589),
  [#602](https://github.com/henriquesakata/cerne/pull/602),
  [#604](https://github.com/henriquesakata/cerne/pull/604))
- **Every session starts knowing the project**: its direction, the decisions in
  force and the rules that always hold.
  ([#598](https://github.com/henriquesakata/cerne/pull/598))
- **Fewer notes that do not help.** Each note says when it holds, one that was
  noise stops coming, and one whose rule a tested check enforces is no longer
  pushed.
  ([#590](https://github.com/henriquesakata/cerne/pull/590),
  [#593](https://github.com/henriquesakata/cerne/pull/593),
  [#594](https://github.com/henriquesakata/cerne/pull/594),
  [#597](https://github.com/henriquesakata/cerne/pull/597))
- **A lessons page for each part of the project**, written from its delivered
  cards and in force once a person accepts it.
  ([#600](https://github.com/henriquesakata/cerne/pull/600))
- **`cerne brief` and `cerne status` stop growing**: they show what is live and
  count what is finished.
  ([#588](https://github.com/henriquesakata/cerne/pull/588))

### Added

- Every session starts knowing the project: its direction, the decisions in
  force, the notes that hold `always` and how much was abandoned, in at most 40
  lines and 4,000 characters, for Claude Code, Codex, Cursor, Gemini, Copilot
  and Droid. The direction is the active decision with the component
  `direction`; there is one at a time, and superseding it makes the new
  decision the direction. It shows as a draft until a person runs
  `cerne decision keep`. `cerne next` says when none is written, and
  `cerne lint` warns `direction-behind` when a decision came after its check.
  ([#598](https://github.com/henriquesakata/cerne/pull/598))
- The lessons page of a component: `cerne dream --lessons <component>` proposes
  one page, in at most 4,000 characters, with what tends to go wrong, what
  worked, what was tried and abandoned and what is not known yet, from the
  experience of its delivered cards (at least 20) and the reasons of its
  rejected ones. Each line cites its cards. The page holds once a person
  accepts it; then `cerne search`, `cerne ask`, `cerne show
  wiki:lessons/<component>` and the Experiences screen bring it, and `cerne
  dream pending` says when 10 cards were delivered since.
  ([#600](https://github.com/henriquesakata/cerne/pull/600))
- A note can say it holds `always` or only for who looks for its `subject`,
  besides `edit:` and `bash:`. Only a person gives `always`. `cerne dream
  --notes` proposes a condition, with a one-line gist when the note has none,
  for a note that was never noise but has no condition, was missed on a card
  or was learned again. `cerne dream pending` and the Dreaming screen group
  those proposals by condition, with the evidence and in how many past cards
  each would have fired.
  ([#593](https://github.com/henriquesakata/cerne/pull/593))
- `cerne note list --when <condition>` lists the notes that hold then: `always`,
  `subject`, `edit`, `bash`, `edit:<path>` or `'bash:<command>'`.
  ([#594](https://github.com/henriquesakata/cerne/pull/594))
- A comment `cerne:enforces N-NNNN` next to a test, lint rule, hook or CI job
  says it confirms the rule of that note; `(ci)` says it only fails after the
  push. `cerne note check N-NNNN` prints a request for another agent to try to
  break the rule, and `--record` keeps what it tried; whoever wrote the mark is
  refused, or the author shows as unknown when the hooks did not see the mark
  written. `cerne show`, `cerne note list`, `cerne feature complete` and the
  note page show the check, when it fails and who checked it. `cerne lint`
  warns about a mark that cites a note not in force, and once when a note loses
  its check.
  ([#596](https://github.com/henriquesakata/cerne/pull/596))
- The `check` proposals of the dreaming come with the notes that helped most
  first, and the card each opens asks for the mark.
  ([#596](https://github.com/henriquesakata/cerne/pull/596))
- A note keeps the questions it answers, up to 5: `cerne note new --question`,
  `cerne note questions <id> "<question>"...` and, for many notes in one commit,
  `cerne note questions --file <table>`. `cerne search` finds the note by them.
  ([#589](https://github.com/henriquesakata/cerne/pull/589))
- Decisions and runbooks keep questions too: `cerne decision questions` and
  `cerne runbook questions`, with the same `--file` table. The one that
  replaces another inherits its questions.
  ([#604](https://github.com/henriquesakata/cerne/pull/604))
- `cerne search` says `Nothing in force covers this search.` when no note,
  decision, runbook, reference or research in force covers enough of the
  question; `--json`, MCP and the Search screen say it too.
  ([#589](https://github.com/henriquesakata/cerne/pull/589))
- `cerne research errata Q-NNNN "<text>"` corrects a mistake in a recorded
  research with a dated erratum, and its text stays as it was. `cerne show`,
  `cerne search` and the research page show it, and `cerne research list` marks
  the research with `has errata`.
  ([#601](https://github.com/henriquesakata/cerne/pull/601))
- `cerne feature learnings --skip F-NNNN --covered-by N-x` records that a note
  older than the card already said what it learned. The command checks that
  the note exists and is older than the start of the card.
  ([#592](https://github.com/henriquesakata/cerne/pull/592))
- The Dreaming screen has a **Select all** box that marks every proposal that
  can be accepted together, lessons pages included.
  ([#603](https://github.com/henriquesakata/cerne/pull/603))
- The first experiment on whether an agent delivers better with cerne, in
  [`docs/benchmark`](docs/benchmark/README.md): four tasks, each done with and
  without it. Every criterion measured by the hidden tests passed on both
  sides, so it could not tell them apart. The page has the tasks, the tests,
  the patches, the knowledge bases and what the tests did not look at.
  ([#599](https://github.com/henriquesakata/cerne/pull/599))
- Arch Linux: the `cerne-bin` package on the AUR, with the release binary
  checked against `SHA256SUMS`, updated by each stable release. `cerne update`
  leaves a binary in `/usr/bin` to the system package manager and prints
  `yay -Syu cerne-bin`. The publishing job is in place but stays off until
  the AUR reopens account registration.
  ([#201](https://github.com/henriquesakata/cerne/pull/201))

### Changed

- `cerne search` leaves out what the project abandoned (superseded, rejected,
  obsolete or retired), and its place goes to what still holds. A last line
  says how many matched, what replaced them and the command that lists them,
  `--history`. Searching an id finds the entity in any state. `--json` gains
  `abandoned`, and the MCP tool `search` takes `history`. The Search screen
  still shows everything.
  ([#602](https://github.com/henriquesakata/cerne/pull/602))
- When nothing in force covers most of the question, `cerne search` says
  `Nothing in force covers most of this search.`, shows the other results
  first and the group in force after them. `--json` (`weak_in_force`), MCP and
  the Search screen follow the same order.
  ([#604](https://github.com/henriquesakata/cerne/pull/604))
- The group in force of `cerne search` leaves out auxiliary verbs, pronouns
  and negation, weighs each word by how rare it is, and lists references after
  the other knowledge. The weights of `cerne ask`, `cerne guide` and
  `cerne context` do not change.
  ([#589](https://github.com/henriquesakata/cerne/pull/589))
- `cerne context` follows the condition of each note. The `always` notes come
  in every package, up to ten, and the budget never cuts them. A `subject` note
  is counted, not listed, and so is an `edit:` one once the card has a plan:
  the hook brings it when the file is edited. A linked note always comes.
  ([#594](https://github.com/henriquesakata/cerne/pull/594))
- A note whose rule a check enforces before the push, once another agent tried
  to break it, is no longer pushed to the agent: not by component, command,
  file, `always`, prompt or the index hits of the package. A link and
  `cerne search` still bring it, `cerne context` counts the covered notes and
  `cerne note list --covered` lists them. When the check or the note changes,
  or the mark goes away, the note comes back at the next reading.
  ([#597](https://github.com/henriquesakata/cerne/pull/597))
- `cerne context` leaves out of the package the notes that delivered cards
  answered `noise` for, when only a cited file or a shared component brought
  them. It names them in a `Left out` line (`left_out` in `--json`), and
  `--all` (`all` in the MCP tool) lists every note. A linked note always
  stays. Among the notes of a shared component, the ones that already helped
  come first and the unread ones last.
  ([#590](https://github.com/henriquesakata/cerne/pull/590))
- The notes shown on a command or an edit put first the ones that helped a
  card there. A command's notice now says how many it left out and how to list
  them.
  ([#594](https://github.com/henriquesakata/cerne/pull/594))
- A `bash:` trigger now matches the command that runs, at its start (after
  `sudo`, `env`, `rtk` and the like), and no longer words inside a quoted
  argument, a heredoc or the middle of another command.
  ([#593](https://github.com/henriquesakata/cerne/pull/593))
- `cerne brief` and `cerne status` show what is live and count what is
  finished, so their size no longer grows with every card delivered. `brief`
  counts done features, references and research instead of listing them;
  `status` counts done features and finished epics, and leaves the done
  children out of the open ones. Each count names the command that lists it,
  and `--all` lists everything. `brief --json` follows the same cut and adds
  `counts`. The MCP tools `brief` and `status` answer the same, and both take
  `all`. `status` with `active` in MCP used to return every card; it now
  returns the active ones. `status --active` says how many implemented and
  done cards it leaves out, a project with only history says so, and `brief`
  calls its closing number "Total listed above" when something is not listed.
  ([#588](https://github.com/henriquesakata/cerne/pull/588))

### Fixed

- `cerne context` shows the errata of the card right after its document, and
  the errata of the linked notes and decisions under their body. It used to
  leave both out without saying so.
  ([#591](https://github.com/henriquesakata/cerne/pull/591))
- The punctuation of a plain sentence no longer changes what `cerne search`
  finds. Quotes, `AND`, `OR`, `NOT`, `NEAR`, a prefix `*` and a colon after an
  index column still work as query syntax.
  ([#604](https://github.com/henriquesakata/cerne/pull/604))

### Upgrading

Everything not listed here needs no action.

- **Update the binary.** Run `cerne update` in a project, or
  `brew upgrade henriquesakata/tap/cerne`, or run the install script again, or
  `go install github.com/henriquesakata/cerne/cmd/cerne@v0.22.0` (details in
  INSTALL.md, *Updating*). `cerne --version` then prints `cerne 0.22.0`. A
  `cerne ui` that is already open offers to restart into the new binary.
- **Update every machine that writes to the project** before you add questions
  or accept a lessons page. An older cerne that saves a note, a decision or a
  runbook again drops its questions, its `supersede` and `merge` do not pass
  them on, and it drops what the new kinds of proposal carry when it writes the
  dreaming queue.
- **A script or an agent that looks for superseded or rejected entities** with
  `cerne search` must ask for them: `cerne search <words> --history`, or
  `history: true` on the MCP tool.
- **A script that reads `cerne search --json`** finds `results` before
  `current` when `weak_in_force` is true. Read them by name, not by position.
- **Anything that read done features, references or research** from
  `cerne brief --json` or from the MCP `brief` and `status` tools must ask for
  everything: `cerne brief --all --json`, or `all: true` on the tool.
  `cerne status --json` on the command line is unchanged.
- **`cerne context` may list fewer notes than before.** `cerne context <id>
  --all` lists every one, and the `Left out` line of `feature start`, `work
  start` and `handoff take` names that command. A note left out comes back when
  you cite it in the spec or plan. Reading it, or `cerne note feedback <card>
  --helped`, counts only after `cerne context <card> --all` showed it on that
  card.
- **The search index is rebuilt once**, by the first search after the update.
  An older `cerne` left open on the same machine (an MCP server or `cerne ui`)
  still writes to it, and each change it makes costs one more rebuild until you
  restart it.
- **The authoring guide and the session-start hook changed.** They renew on
  their own at the next agent session start, unless your git tracks them or you
  edited them: then run `cerne hook install` and `cerne skill install`, and
  commit what changed.

### Known limitations

- A card is harder to find than a rule when both match: the group in force
  opens the answer and the card comes below it.
- A lessons page reaches people, `cerne search` and `cerne ask`, not the package
  of `cerne context`: in our test with six cards, plans written with the page
  did not avoid more problems than plans written without it.
- Asking for two lessons pages at the same time makes the second request
  overwrite the first. Finish one before you ask for the next.

**Full changelog:** [v0.21.3...v0.22.0](https://github.com/henriquesakata/cerne/compare/v0.21.3...v0.22.0)

## [0.21.3] - 2026-12-24

### Added

- `cerne dream --notes` points out texts that contradict each other: two notes,
  or a note against an active decision or an instruction file such as
  `CLAUDE.md`. It quotes both sides, says what follows from each choice and
  recommends none. A person picks the side with
  `cerne dream accept <n> --keep <id or file>` or on the Dreaming screen. When
  each text is right in its own case and the proposal says which, `--keep both`
  rewrites both notes, each with its case. cerne never changes a decision or an
  instruction file: it says what to edit or record there.
  ([#579](https://github.com/henriquesakata/cerne/pull/579),
  [#583](https://github.com/henriquesakata/cerne/pull/583))
- `cerne dream` and `cerne dream --notes` can turn a procedure into a runbook.
  Accepting creates the runbook and retires or shortens the note it came from,
  in one step. When an active runbook already covers the case, the proposal is
  an erratum to it.
  ([#578](https://github.com/henriquesakata/cerne/pull/578))
- `cerne dream --notes` can propose where a note should show up: new triggers,
  components or both, for a note that was noise on a card. The text, the id and
  the history of the note stay.
  ([#577](https://github.com/henriquesakata/cerne/pull/577))
- `cerne dream --notes` points at a note whose rule a test, a lint rule or a
  hook could confirm. Accepting opens a candidate card for the check, linked to
  the note, which stays active. cerne does not write the check.
  ([#580](https://github.com/henriquesakata/cerne/pull/580))
- What each dreaming pass cost and changed. `cerne ui` marks and filters the
  passes on Costs, lists each one with its decisions on Agent usage, and adds a
  Dashboard card with what the accepted proposals did to the notes. A pass from
  before this version shows its cost as not measured.
  ([#575](https://github.com/henriquesakata/cerne/pull/575))
- `cerne ui`: the Dreaming screen counts the pending, accepted and rejected
  proposals and keeps the decided ones, with who decided, when, and what the
  accept changed.
  ([#581](https://github.com/henriquesakata/cerne/pull/581))
- `cerne ui`: the Dashboard shows the notes week by week: how many are active,
  the size of their text, and on how many cards they helped or were noise, with
  the dreaming passes marked.
  ([#576](https://github.com/henriquesakata/cerne/pull/576))

### Changed

- `cerne ui`: a dreaming proposal opens with its reason, then what changes, what
  is lost and the text, which you can read as proposed, current or side by side.
  The proof and the citations are folded, with their count.
  ([#582](https://github.com/henriquesakata/cerne/pull/582))

### Fixed

- A `cerne dream` proposal about a note that already left is marked stale and
  no longer counts as waiting for you. Accepting it used to fail with
  `invalid transition: cannot supersede from superseded`.
  ([#574](https://github.com/henriquesakata/cerne/pull/574))
- The `cerne settings set` commands that cerne prints, in refusals, help, the
  guide and the docs, carry the required `--scope`. Copying one used to end in
  `required flag(s) "scope" not set`.
  ([#572](https://github.com/henriquesakata/cerne/pull/572))

### Upgrading

Everything not listed here needs no action.

- **Update the binary.** Run `cerne update` in a project, or
  `brew upgrade henriquesakata/tap/cerne`, or run the install script again, or
  `go install github.com/henriquesakata/cerne/cmd/cerne@v0.21.3` (details in
  INSTALL.md, *Updating*). `cerne --version` then prints `cerne 0.21.3`. A
  `cerne ui` that is already open offers to restart into the new binary.
- **If your team uses `cerne dream`, update every machine.** An older cerne that
  writes the queue of proposals erases what the new kinds carry. Such a proposal
  can then only be rejected, and the pass run again.
- **A dreaming pass run by an agent with no open work now opens one**, to record
  its cost, and the `--ingest` that concludes the pass closes it.
- **The authoring guide changed.** It renews on its own at the next agent
  session start, unless your git tracks it or you edited it: then run
  `cerne skill install` and commit what changed. The hooks did not change.

### Known limitations

- When a decision or an instruction file is the side to correct, accepting
  closes the proposal, and cerne does not remind you if nobody makes the edit.
- The cost of a dreaming pass is not measured when the agent redirects the
  output of `cerne dream` to a file.

**Full changelog:** [v0.21.2...v0.21.3](https://github.com/henriquesakata/cerne/compare/v0.21.2...v0.21.3)

## [0.21.2] - 2026-12-23

### Added

- `cerne dream --notes` reviews the project's notes instead of the sessions.
  Your agent reads every active note, with its use and the files that cite it,
  and proposes to retire, merge or shorten some. Only proposals whose proof
  cerne finds are queued, and nothing changes until a person accepts.
  `cerne dream pending` and the screen show the proof, what leaves the text,
  who still cites the note and how many cards said it helped or was noise.
  `cerne dream accept` takes several numbers. It needs `dream.enabled`.
  ([#560](https://github.com/henriquesakata/cerne/pull/560),
  [#564](https://github.com/henriquesakata/cerne/pull/564))
- `cerne ui`: a Dreaming screen for the proposals that wait for you, one per
  line with its details beside. The menu, the Dashboard, the Notes page and the
  bell say when there are some, and so does `cerne next`. With `dream.enabled`
  off, only the bell's record of a past pass shows.
  ([#555](https://github.com/henriquesakata/cerne/pull/555))
- `cerne ui`: the Lint screen asks you, up to five at a time, the questions
  only a person can answer (retire a note, approve a changed spec again, drop a
  pending), and writes the answer. Later hides one from the top for 30 days on
  this computer.
  ([#566](https://github.com/henriquesakata/cerne/pull/566))
- `cerne note retire`, `supersede` and `merge` list who still cites the note
  that leaves: the versioned files, with path and line, and the live documents.
  `--dry-run` shows the list and writes nothing. No citation is changed.
  ([#563](https://github.com/henriquesakata/cerne/pull/563))
- `cerne lint` warns `dead-trigger` when the `edit:` trigger of an active note
  or caveat matches no file of the project, for example after a folder moved.
  It is a warning: the exit code does not change.
  ([#562](https://github.com/henriquesakata/cerne/pull/562))
- `cerne stats --knowledge` sets the notes, searches and documents each
  delivered card used beside how its delivery went. `cerne feature complete`
  now writes that record in your own backend: ids, counts and project paths, no
  text of a search, prompt or command, no session id and no person's name.
  ([#558](https://github.com/henriquesakata/cerne/pull/558))
- `cerne ui`: with `mirror.enabled` on, new issues from the tracker arrive as
  ideas by themselves while it is open. The menu counts the ones you have not
  seen, and the Ideas screen has a Sync button and says when a tracker failed.
  ([#554](https://github.com/henriquesakata/cerne/pull/554))
- An opt-in notice of a new release. With
  `cerne settings set update.notify true --scope host`, Claude Code's session
  start checks about once every 24 hours and tells one agent per machine, once
  per version, to ask you to run `cerne update`.
  ([#553](https://github.com/henriquesakata/cerne/pull/553))
- cerne says when a setting has another value in another worktree of the
  repository: in `cerne settings get`, in the Settings screen and when a
  command is refused because its setting is off here. The other value never
  takes effect.
  ([#565](https://github.com/henriquesakata/cerne/pull/565))
- `cerne show <id> --doc experience` prints what a delivered card taught, now
  with the learnings of its result.
  ([#552](https://github.com/henriquesakata/cerne/pull/552))
- `cerne guide "first setup"` says what to keep in `CLAUDE.md` or `AGENTS.md`
  and where the rest goes, and `cerne init` on a new backend asks the agent to
  slim an instruction file over 6 KB.
  ([#557](https://github.com/henriquesakata/cerne/pull/557))

### Changed

- `cerne search` answers with a short summary: up to 5 entries of the knowledge
  in force first, then 5 other results, one line each, and the active works.
  `cerne show <id>` opens one, and `--details` prints the previous output below
  the knowledge in force. The MCP `search` tool does the same, with
  `details: true`, `--json` gains `current`, and the Search screen shows the
  knowledge in force on top.
  ([#552](https://github.com/henriquesakata/cerne/pull/552))
- `cerne next` shows three lint findings the agent can clear, each with the
  command or edit that solves it, and one line with the totals for the agent
  and for a person. `--all` and `--json` still list everything.
  ([#566](https://github.com/henriquesakata/cerne/pull/566))
- The first download of the backend uses the installed `git` and shows its
  progress. On a backend of 13,723 commits, the first `cerne pull` went from
  236 to 31 seconds. A clone that fails or is interrupted is never left in
  place half done.
  ([#569](https://github.com/henriquesakata/cerne/pull/569))
- The block cerne keeps in `AGENTS.md` and `GEMINI.md` says how to use cerne in
  a few lines, instead of only pointing to the guide.
  ([#557](https://github.com/henriquesakata/cerne/pull/557))

### Fixed

- A command that writes finishes when nobody reads its output.
  `cerne push 2>&1 | head -1` used to save nothing and still exit 0.
  ([#567](https://github.com/henriquesakata/cerne/pull/567))
- An unattended Claude Code session (`claude -p`, a scheduled or CI run) is no
  longer told to leave `cerne feature wait` running, which kept its process
  alive for up to 24 hours.
  ([#568](https://github.com/henriquesakata/cerne/pull/568))
- A document written by the main session is no longer stamped with the model of
  a subagent working beside it. When cerne cannot tell, the author is unknown.
  ([#559](https://github.com/henriquesakata/cerne/pull/559))
- An approved card an agent will implement keeps its mark on the board: the end
  of the turn no longer asks to close the work that holds it, and
  `cerne work done` warns when the card shows as free again.
  ([#556](https://github.com/henriquesakata/cerne/pull/556))
- `cerne ui`: Settings › AI lists all its keys. Ten of them, `dream.*`,
  `ask.*` and `links.suggest`, showed up only through the search. Turning on a
  key that only a person may change no longer shows the issue mirror's text.
  ([#548](https://github.com/henriquesakata/cerne/pull/548))
- The Backlog chat no longer recommends `cerne prompt compose`, a command that
  does not exist. It points to `cerne context <id>`.
  ([#550](https://github.com/henriquesakata/cerne/pull/550))

### Upgrading

Everything not listed here needs no action.

- **Update the binary.** Run `cerne update` in a project, or
  `brew upgrade henriquesakata/tap/cerne`, or run the install script again, or
  `go install github.com/henriquesakata/cerne/cmd/cerne@v0.21.2` (details in
  INSTALL.md, *Updating*). `cerne --version` then prints `cerne 0.21.2`. A
  `cerne ui` that is already open offers to restart into the new binary.
- **A script that reads the text of `cerne search`** needs `--details` or
  `--json`, and so does an MCP client that needs the whole answer:
  `details: true`.
- **With the issue mirror on, an open `cerne ui` now syncs by itself**, in full
  every 5 minutes. Under `[gates] approve = "tracker"` it also creates,
  promotes and approves cards from the state of the issues, which until now
  took someone running `cerne mirror sync`.
- **The record of what a card used is on by default** and goes only to your
  backend. A person turns it off with
  `cerne settings set usage.card_record false --scope project`.
- **A command cut short by `| head`** now runs to the end and returns its own
  exit code instead of 141. The ones that run until stopped, such as
  `cerne ui` and `cerne feature wait`, still end with their reader.
- **The search index is rebuilt once** after the update.
- **The session start hook, the authoring guide and the `AGENTS.md` and
  `GEMINI.md` block changed.** They renew on their own at the next agent
  session start, unless your git tracks them or you edited them: then run
  `cerne hook install` and `cerne skill install`, and commit what changed. In
  the block, only the text between cerne's markers changes.

### Known limitations

- With `CERNE_GIT_TOKEN` or `CERNE_SSH_DIR` set, the first download of the
  backend still uses the slower built-in client. The new one was not run on
  Windows.
- An older cerne shows and accepts the proposals of `cerne dream --notes`
  without their proof, and without checking that the note changed since.
- `cerne stats --knowledge` holds what the machine that completed the card saw.
  It does not prove that a note helped.
- `dead-trigger` is not on the Lint screen of `cerne ui`.

**Full changelog:** [v0.21.1...v0.21.2](https://github.com/henriquesakata/cerne/compare/v0.21.1...v0.21.2)

## [0.21.1] - 2026-12-23

### Added

- Say which notes helped a card and which were noise. `cerne feature complete`
  lists up to 10 notes shown to the card's sessions on this machine, and
  `cerne note feedback <card> --helped N-… --noise N-…` records the answer in
  the backend. It is optional and never blocks. `cerne note show` counts the
  answers per context, also in `--json` (`feedback`).
  ([#533](https://github.com/henriquesakata/cerne/pull/533))
- `--merge <current version>` on `cerne feature amend` and
  `cerne feature spec`. When your draft is old and the other session edited a
  different part of the document, the refusal (see Changed) offers it: one
  write stores both edits and lists every line it added to or removed from your
  draft. If the edits touch the same or neighbouring lines, nothing is stored.
  ([#546](https://github.com/henriquesakata/cerne/pull/546))
- `cerne ui`: drag an Approved card back to the Backlog. A dialog offers
  ready-made reasons (postpone, revisit the spec, a missing decision, a
  dependency, approved by mistake) or your own text, and Revert on the card's
  page offers the same ones. The other backward drags use the dialog too, so
  they also work in embedded browsers that block `prompt()`.
  ([#535](https://github.com/henriquesakata/cerne/pull/535))
- The research that tested an idea reaches who builds it. `cerne show I-NNNN`
  and the Ideas panel list the research that informs the idea, and
  `cerne context <id>` lists, by id and title, the research linked to the card,
  its epic or the idea it came from. The research template now asks which
  strategies were not tested.
  ([#541](https://github.com/henriquesakata/cerne/pull/541))

### Changed

- `cerne feature amend`, `cerne feature spec` and `cerne push` refuse a draft
  that started from an old version of the document and would erase what another
  person or session wrote since. They write nothing and show the lines, who
  wrote them and when. `cerne show <id> --doc spec|plan|result` marks the
  version a draft starts from in a `cerne_base` line, which is never stored;
  `cerne push` checks the `.docs/` files that carry that line, and sends the
  others as before. To replace the text on purpose, pass `--base <current version>`, or,
  for `cerne push`, which has no such flag, put that version in the
  `cerne_base` line. `--force` does not skip the check in `amend`.
  ([#540](https://github.com/henriquesakata/cerne/pull/540),
  [#545](https://github.com/henriquesakata/cerne/pull/545))
- `cerne feature reject` ends a card from any state before done, not only a
  candidate, and so does the Reject button of the card's page. It is final. The
  documents and delivery links stay, the card's works close, and its pendings
  and ideas reopen. Past candidate, the command refuses while another session
  works on the card, unless you pass `--force`.
  ([#534](https://github.com/henriquesakata/cerne/pull/534))
- An agent may send an approved card back to candidate with
  `cerne feature revert`, with no human gate: the card moves again only after a
  new human approval. Approving a card and undoing an acceptance are still
  human acts.
  ([#536](https://github.com/henriquesakata/cerne/pull/536))
- A note that did not serve the delivered cards of an epic, or those that got
  it through the same file or component in the last 30 days, is no longer
  suggested when the next such card starts, and the next note takes its place.
  It counts as not serving when the newest answer about it says noise or, with
  no answer, when the last two cards that got it did not open it. A
  `Left out` line names the notes and the reason. `cerne context <id>` and the
  searches still show them, a note the card links itself always stays, and
  opening the note on one of those cards, or answering `--helped`, brings it
  back.
  ([#539](https://github.com/henriquesakata/cerne/pull/539))
- The wiki pages count accepted features. `cerne compile` used to leave them
  out, so a page could describe a small part of the system. Each delivered
  feature enters by its result, the newest first, up to 100,000 characters per
  page, and the page says how many were left out. A page with no source left is
  removed by the next `cerne compile`, which names it.
  ([#538](https://github.com/henriquesakata/cerne/pull/538))
- `cerne ui`: the Dashboard shows the project rhythm (the activity heatmap) at
  the top again, right below "Waiting on you" and before the numbers. On a
  narrow screen it opens on the latest weeks.
  ([#532](https://github.com/henriquesakata/cerne/pull/532))

### Fixed

- `cerne ask` labels an accepted feature as a historical record and ranks it
  below the live ones, as it already did for one waiting for acceptance. It
  used to present accepted features as if they described the present.
  ([#537](https://github.com/henriquesakata/cerne/pull/537))
- An approved card that is superseded no longer leaves open the work that the
  push of its plan had started.
  ([#534](https://github.com/henriquesakata/cerne/pull/534))
- A research file that cannot be read no longer makes `cerne context` fail: it
  is left out of the package.
  ([#541](https://github.com/henriquesakata/cerne/pull/541))

### Upgrading

Everything not listed here needs no action.

- **Update the binary.** Run `cerne update` in a project, or
  `brew upgrade henriquesakata/tap/cerne`, or run the install script again, or
  `go install github.com/henriquesakata/cerne/cmd/cerne@v0.21.1` (details in
  INSTALL.md, *Updating*). `cerne --version` then prints `cerne 0.21.1`. A
  `cerne ui` that is already open offers to restart into the new binary.
- **The first `cerne compile` after the update rewrites the module and project
  pages once**, and a page of a large project costs more to write: on cerne's
  own backend, one went from about 5 to 46 thousand input tokens. With
  `compile_on_push` on, this happens at the next push.
- **A script that amends a document with a text written from scratch** can now
  be refused. Start from `cerne show <id> --doc <doc>`, or pass `--base` with
  the version the refusal prints.
- **A script that reads `cerne show <id> --doc …`** finds one more frontmatter
  line, `cerne_base`.
- **`[gates] revert` now covers only undoing an acceptance.** No setting keeps
  an agent from sending an approved card back to candidate.
- **The authoring guide changed** (note feedback, drafts of an old version,
  reject and revert, research on ideas). It renews on its own at the next agent
  session start, unless your git tracks it or you edited it: then run
  `cerne skill install` and commit what changed. The hooks did not change.

### Known limitations

- `cerne push` has no `--merge`, and `cerne push --dry-run` does not report a
  draft of an old version.
- Which notes a card's sessions were shown and opened is read from the log of
  the machine you are on, so sessions on other machines do not count.

**Full changelog:** [v0.21.0...v0.21.1](https://github.com/henriquesakata/cerne/compare/v0.21.0...v0.21.1)

## [0.21.0] - 2026-12-22

### Highlights

- **Codex sessions get most of what Claude Code sessions get.** `cerne cost`
  reads their tokens, a subagent starts knowing the work, the handoff survives
  a compaction, and the end-of-turn reminders reach the agent.
  ([#509](https://github.com/henriquesakata/cerne/pull/509),
  [#515](https://github.com/henriquesakata/cerne/pull/515),
  [#511](https://github.com/henriquesakata/cerne/pull/511),
  [#529](https://github.com/henriquesakata/cerne/pull/529))
- **Caveats: a dated warning that reaches every agent**, at session start and
  right at the command or edit it is about.
  ([#510](https://github.com/henriquesakata/cerne/pull/510))
- **`cerne ui` answers with numbers and charts first.** The Dashboard opens
  with what changed, and the usage and costs screens fold their tables below.
  ([#530](https://github.com/henriquesakata/cerne/pull/530),
  [#517](https://github.com/henriquesakata/cerne/pull/517),
  [#521](https://github.com/henriquesakata/cerne/pull/521),
  [#524](https://github.com/henriquesakata/cerne/pull/524),
  [#528](https://github.com/henriquesakata/cerne/pull/528))
- **Fewer notes per suggestion, each with its reason**: three by default, the
  ones agents really read first.
  ([#512](https://github.com/henriquesakata/cerne/pull/512))
- **The Harness says why an agent is not fully connected**, and gives the
  steps that fix it.
  ([#518](https://github.com/henriquesakata/cerne/pull/518))

### Added

- Caveats, for a warning with an end date (production ahead of `main` until a
  merge, for example): `cerne caveat new "<title>" --gist "<what to do or
  avoid>" --until <date> [--when bash:<words>] [--when edit:<path>]`, up to 30
  days away. Every agent of the project gets it at session start, in subagents
  and in `CONTEXT.md`, and at a matching command or edit, above the notes
  (after the tool on Cursor, Gemini, Copilot and Droid). It never blocks and
  never expires by itself: `cerne caveat done`, `drop` or `extend` closes or
  renews it, and past the date `cerne next` and `cerne lint` point at it.
  ([#510](https://github.com/henriquesakata/cerne/pull/510))
- Codex: `cerne cost`, the cost recorded on a card and the cost of a closed
  work read the Codex sessions bound to them, subagents included. Tokens only:
  Codex reports no price and cerne infers none. Only counters and ids are
  decoded, never the conversation.
  ([#509](https://github.com/henriquesakata/cerne/pull/509))
- Codex: the three end-of-turn reminders. The Stop hook now asks a Codex
  session to open a work, to record a web research and to log the findings of a
  W-, with the text, thresholds and settings of Claude Code, reading the turn
  from the session's rollout, subagents included. Each reminder costs one more
  model step in the same turn.
  ([#529](https://github.com/henriquesakata/cerne/pull/529))
- Codex: a subagent starts knowing the work. `cerne hook install --provider codex`
  wires `SubagentStart`, and the subagent gets the cerne rules, the work or card
  its parent session is bound to with `cerne context <id>`, the caveats and the
  pending channel messages as the parent sees them, and no list of other
  sessions' work. A work with no card now also gets a `THIS SESSION'S WORK` line
  in a Claude Code and Copilot subagent's block.
  ([#515](https://github.com/henriquesakata/cerne/pull/515))
- Codex: the handoff survives a compaction. `cerne hook install --provider codex`
  wires `PreCompact` (it only records), and the session-start block after a
  compaction now names the work or card, its task, up to three out-of-scope
  items of its spec, the last handoff and `cerne context <id>`; the same text
  reaches Claude Code, Cursor and Copilot.
  ([#511](https://github.com/henriquesakata/cerne/pull/511))
- Codex: "Codex by surface" in `docs/provider-parity.md` shows what Codex
  0.169.0 loads on `codex exec` and the app-server, measured by a repeatable
  probe that calls no model, with each run's version and date.
  ([#508](https://github.com/henriquesakata/cerne/pull/508))
- Harness: each agent's coverage says why. A state (`not detected in project`,
  with the paths looked for, `detected but incomplete` or `configured`), three
  counts that are never added up (installable, unsupported, from other
  surfaces), the agent's files with their real state and the steps to set it up,
  in `cerne harness`, `--json` and the Harness screen. Codex lists its hook file,
  shell environment, skill, `AGENTS.md` pointer and sandbox profile; Gemini
  gains its four rows. An agent that is not detected no longer lists every
  matrix row as a gap, and Claude Code is detected by `.claude/`. A command is
  only offered where it repairs: for a file the install would leave alone, a
  manual step names the file and what is wrong.
  ([#518](https://github.com/henriquesakata/cerne/pull/518))
- `cerne ui`: the Dashboard opens with what changed. A period of 7, 28 or 90
  days, five numbers each compared with the period before, the history of the
  median cost per card with every process change and its measured effect,
  deliveries and spend by week, what is in progress and four footer numbers.
  With the feature flow off it shows whether the knowledge base grows, is read
  and what the agents spend. New route
  `GET /api/projects/<pid>/dashboard?days=7|28|90`, local panel only.
  ([#530](https://github.com/henriquesakata/cerne/pull/530))
- `cerne ui`: Health > Agents usage opens with four numbers, what to do now and
  eight charts (calls and error rate per day, the commands that fail most, what
  each search led to, and more); every table is still there, folded below.
  ([#517](https://github.com/henriquesakata/cerne/pull/517))
- `cerne ui`: the Features tab of Health > Costs adds four numbers, where to
  look (cards far above the median of their level, deliveries with no recorded
  cost) and charts of the spend by card, week, level and model. Its tables are
  folded below. `GET /api/costs` adds `unstamped`.
  ([#521](https://github.com/henriquesakata/cerne/pull/521))
- `cerne ui`: the Works tab of Health > Costs opens with four numbers (weighted
  tokens, median per work, share of the costliest work, active time), the spend
  by week of close and model, the five most expensive works and the spend by
  model. The table is folded below. `GET /api/costs/work` adds
  `weighted_by_model` to each work, and `models`.
  ([#528](https://github.com/henriquesakata/cerne/pull/528))
- `cerne ui`: a card's cost page opens with whether it was expensive for its
  level, where the cost went and how the review ran, its tables folded below.
  It also says what stayed out: the tokens the card's sessions spent bound to
  no card or work, never added to its cost.
  ([#524](https://github.com/henriquesakata/cerne/pull/524),
  [#525](https://github.com/henriquesakata/cerne/pull/525))

### Changed

- `cerne feature start`, `cerne work start --ref`, `cerne handoff take`, a
  subagent's start and the prompt reminder list at most three notes and close
  with `and N more: cerne context <id>`. Each line ends with why it appeared,
  notes that were read after delivery come first, and repeating the command for
  the same task in a session prints one line instead of the list.
  `cerne settings set notes.suggest_max <n>`, or Settings in `cerne ui`,
  changes the number.
  ([#512](https://github.com/henriquesakata/cerne/pull/512))
- `cerne dream` reads the agent's last reply of each turn (redacted, up to 400
  characters), so a problem the agent only told you about counts as a pattern.
  A proposal shows an excerpt for each session it counts, and
  `cerne dream --ingest` lists what the pass saw and left out, with the reason.
  ([#513](https://github.com/henriquesakata/cerne/pull/513),
  [#514](https://github.com/henriquesakata/cerne/pull/514))
- `cerne ui`: the process series, the before and after of each process change
  and the rework tables moved from the Dashboard to Health > Costs, Features
  tab. The stacked cost colours changed so that neighbours read apart.
  ([#530](https://github.com/henriquesakata/cerne/pull/530))
- Guide searches (`cerne guide`) no longer count as searches of the base.
  ([#530](https://github.com/henriquesakata/cerne/pull/530))
- The agents usage report covers N calendar days in the machine's time zone,
  today included, instead of the last N×24 hours.
  ([#517](https://github.com/henriquesakata/cerne/pull/517))
- `cerne harness`: a capability an agent has reads `supported`, not
  `configured`.
  ([#518](https://github.com/henriquesakata/cerne/pull/518))

### Fixed

- Codex: cerne now knows which session a command runs in, a subagent's counting
  as its parent's. `cerne msg send` no longer fails with `no session`, and
  handoffs, the parallel-work guard and document writes record it.
  ([#527](https://github.com/henriquesakata/cerne/pull/527))
- Codex: the end-of-turn reminders reach the agent. Codex refused the output of
  the Stop hook ("hook returned invalid stop hook JSON output") and dropped it;
  `cerne hook stop-check --format codex` now answers with Codex's own envelope,
  which continues the turn once.
  ([#523](https://github.com/henriquesakata/cerne/pull/523))
- `cerne hook install` no longer panics on an agent hook file or a Claude
  `settings.json` holding `null`: it leaves the file and says so. The Codex
  install also leaves alone a `config.toml` whose `permissions` is an inline
  table or uses dotted keys: its profile there would make the file invalid.
  ([#518](https://github.com/henriquesakata/cerne/pull/518))
- `cerne hook install` and `cerne init` write the git hooks (commit trailer,
  commit guard, skill sync) for every agent, not only Claude Code. In a project
  without it, `cerne harness` named that command as the fix for the missing
  hooks and it did not install them.
  ([#516](https://github.com/henriquesakata/cerne/pull/516))
- Harness: what an agent does not get now reads as unsupported, with its reason,
  and is counted: the work, research and findings reminders in Cursor and
  Gemini, the MCP server in Codex and Gemini (cerne writes no entry there; the
  reason says how to add it by hand) and the plugin where cerne ships none. A
  capability that does not exist for an agent is no longer listed as supported.
  No agent's setup state changes.
  ([#526](https://github.com/henriquesakata/cerne/pull/526))
- A project-channel message no longer disappears for a session when one of its
  subagents runs a command or edits a file first: on Claude Code, Codex and
  Copilot those hooks now leave the channel alone inside a subagent, so the
  session gets the message at its own next tool call or prompt. The subagent
  still gets its copy when it starts, and a Copilot subagent gets it from
  Copilot's own hook again.
  ([#519](https://github.com/henriquesakata/cerne/pull/519))
- A subagent's context compaction no longer counts as its session's: the
  end-of-turn reminder claimed "This session compacted" and asked for a handoff.
  On Copilot, a subagent's tool call also no longer takes the resume text that
  answers its session's own compaction.
  ([#520](https://github.com/henriquesakata/cerne/pull/520))
- `cerne feature wait` and `cerne feature accept --merged` no longer say an
  acceptance was reverted when another cerne process recorded it while they
  waited for the forge.
  ([#522](https://github.com/henriquesakata/cerne/pull/522))

### Upgrading

Everything not listed here needs no action.

- **Update the binary.** Run `cerne update` in a project, or
  `brew upgrade henriquesakata/tap/cerne`, or run the install script again, or
  `go install github.com/henriquesakata/cerne/cmd/cerne@v0.21.0` (details in
  INSTALL.md, *Updating*). `cerne --version` then prints `cerne 0.21.0`. A
  `cerne ui` that is already open offers to restart into the new binary.
- **Codex: renew the hooks, then review them.** Run `cerne hook install
  --provider codex` (`cerne update` does it too) and commit
  `.codex/hooks.json` if your git tracks it. Codex runs a new or changed hook
  only after you review it with `/hooks`. A Stop line you edited by hand is
  kept and runs beside the new one: remove it, or it can mark a reminder as
  sent that Codex then rejects.
- **Codex: the end-of-turn reminders are on by default**, and each costs one
  more model step. `cerne settings set hooks.work_reminder false --scope
  project` turns off the ones about opening a work and logging its findings,
  and `hooks.research_reminder` the one about a web research.
- **Codex sessions bound before this release stay out of `cerne cost`** and
  are named there: they were recorded as `other`.
- **A project without Claude Code** gets the git hooks at the next
  `cerne hook install`; `cerne update` and the automatic renewal do not add
  them.
- **A script that reads `cerne harness --json`** finds `supported` where a
  capability row said `configured`.
- **The search index is rebuilt once** after the update, to add the caveats.
- **The authoring guide changed** (caveats, and what a subagent leaves in the
  channel). It renews on its own at the next agent session start, unless your
  git tracks it or you edited it: then run `cerne skill install` and commit
  what changed. Only the Codex hooks changed.

### Known limitations

- The Codex hooks were measured on codex-cli 0.169.0, `codex exec` and the
  app-server, mostly against a scripted endpoint with no model. The interactive
  TUI and the Codex Desktop app are not measured.
- `cerne cost` does not time Codex sessions, and was not checked against a
  live Codex model.
- `configured` in the Harness means the files are in place. cerne does not
  check that Codex trusts the project or that you reviewed its hooks.
- In a subagent, a `cerne next`, `cerne status --active` or `cerne msg read`
  that it runs itself still consumes the session's channel message.

**Full changelog:** [v0.20.6...v0.21.0](https://github.com/henriquesakata/cerne/compare/v0.20.6...v0.21.0)

## [0.20.6] - 2026-12-21

### Added

- Precedents in the task package: `cerne context <id>` ends with up to three
  delivered cards that share a cited file or a component with the card, those
  with a lesson (a critic major, a lost Gauntlet round, rework) first. Each
  shows why it was picked, its rework, the critic's findings, the judge's
  sentence on each lost round, the cerne commands that failed and the notes
  kept from it. `feature start`, `work start --ref` and `handoff take` print
  one line per precedent, and `cerne context --json` has them under
  `precedents`. Read from the backend only, never from a transcript.
  ([#500](https://github.com/henriquesakata/cerne/pull/500))
- Experiences of past deliveries: `cerne search` and `cerne ask` also find an
  experience document of every delivered card (rework, critic passes, Gauntlet
  rounds, cerne failures, kept notes), shown as `F-NNNN — experience`. In
  `cerne ui`, Knowledge > Experiences lists them newest first, with text and
  component filters, the whole text and a link to the card's cost page. It
  lives only in the search index; nothing new is stored.
  ([#505](https://github.com/henriquesakata/cerne/pull/505))
- `cerne dream` can read the cards delivered in its window as sources, so a
  pattern across several results becomes a note. A person turns it on with
  `cerne settings set dream.delivered_cards true` (off by default; an agent
  cannot change it, since it spends tokens), and `--cards-since DATE` sets the
  window. The pass prints how many cards it read before the token estimate.
  Accepting a proposal links the note to those cards, which then leave
  `cerne feature learnings`.
  ([#501](https://github.com/henriquesakata/cerne/pull/501))
- Whether agents use the notes they receive: a note counts as used when the
  session it was delivered to reads it with `cerne show` or `cerne note show`.
  `cerne note show` prints `used after delivery: M of N` and the count per
  channel, `cerne note list --json` adds `used`, `used_by_channel` and
  `spontaneous_reads`, the Agents usage screen has a Used column, and the
  card's cerne friction block counts the notes delivered and used. Only the
  note id, session, channel and time are logged.
  ([#498](https://github.com/henriquesakata/cerne/pull/498))
- `cerne spec check --parent E-NNNN` says, before any id is spent, when the
  parent is already past candidate and the card should be a
  `cerne task new` (born approved). An unknown parent is an error, and `--json`
  carries the hint as `parent_hint`.
  ([#499](https://github.com/henriquesakata/cerne/pull/499))

### Changed

- `cerne gauntlet critic` pulls the backend before recording a pass and sends
  only that feature's result after, like `cerne gauntlet record`. A pull
  conflict stops it with `nothing recorded`; `--no-push` keeps the old
  behavior.
  ([#497](https://github.com/henriquesakata/cerne/pull/497))
- An epic criterion that cites no child: the refusal of `cerne feature
  complete` and the warning of `cerne feature approve --check` now list the
  epic's implemented and done children to cite, and
  `(manual verification: <reason>)` exempts the criterion like the bare
  `(manual verification)`.
  ([#496](https://github.com/henriquesakata/cerne/pull/496))

### Fixed

- `cerne gauntlet artifact --out <dir>/<file>` creates `<dir>` when it does not
  exist, instead of failing with `no such file or directory`.
  ([#495](https://github.com/henriquesakata/cerne/pull/495))
- Completing the last child of an epic no longer prints `ready to close`, and
  `cerne next` no longer lists the epic under EPICS READY TO CLOSE, while a
  criterion of the epic is still open: the epic's own complete would refuse.
  The complete now says how many criteria are open and points at
  `cerne epic coverage E-NNNN`.
  ([#503](https://github.com/henriquesakata/cerne/pull/503))

### Upgrading

Everything not listed here needs no action.

- **Update the binary.** Run `cerne update` in a project, or
  `brew upgrade henriquesakata/tap/cerne`, or run the install script again, or
  `go install github.com/henriquesakata/cerne/cmd/cerne@v0.20.6` (details in
  INSTALL.md, *Updating*). `cerne --version` then prints `cerne 0.20.6`. A
  `cerne ui` that is already open offers to restart into the new binary.
- **The first `cerne search` or `cerne ask` after the update rebuilds the
  search index once**, to add the experience documents.
- **Note use is counted from this release on.** Deliveries logged before the
  first recorded read show "not measured", never zero.
- **A script that ran `cerne push` after `cerne gauntlet critic`** can drop it,
  or pass `--no-push` to keep pulling and pushing itself.
- **The authoring guide changed** (it covers `cerne spec check --parent`, the
  critic's pull and send, and when an epic is ready to close). It renews on
  its own at the next agent session start, unless your git tracks it or you
  edited it: then run `cerne skill install` and commit what changed. The hooks
  did not change.

**Full changelog:** [v0.20.5...v0.20.6](https://github.com/henriquesakata/cerne/compare/v0.20.5...v0.20.6)

## [0.20.5] - 2026-12-20

### Added

- A card's cost (`cerne cost <id> --json`, its cost page in `cerne ui` and the
  `cerne:cost v1` anchor the stamp writes) counts its tool calls per role and
  tool, their failures, the text they returned to the context (images apart)
  and the subagents it opened per type. The costs list shows the period's 10
  most called tools. Only tool names, counts and sizes are kept.
  ([#487](https://github.com/henriquesakata/cerne/pull/487))
- The cache read rate: how much of what went into a card's context came from
  the prompt cache, on the costs list (with the median of the filtered cards)
  and on the card's cost page, in total, per model and per role. It is
  computed from the counters already stamped, so older cards have it too.
  ([#488](https://github.com/henriquesakata/cerne/pull/488))
- Session friction per card: the messages a person typed, the interruptions,
  the context compactions, and the files read and read again (at most 5
  paths, relative to the project). The cost page has a Session friction block
  and the costs list an Interventions column. Counts and paths only, never the
  text of a message or a file.
  ([#489](https://github.com/henriquesakata/cerne/pull/489))
- The critic's findings recorded with `cerne gauntlet critic`: a Critic
  findings column on the costs list, each pass with its fixed, refuted and
  accepted findings on the card's cost page, and the majors per level and per
  component with their sum and median. A card with no recorded pass reads
  "no record", never 0.
  ([#490](https://github.com/henriquesakata/cerne/pull/490))
- Cerne friction per card: the cerne commands that failed on it, by class and
  by command, and the bytes each cerne hook injected into its sessions, read
  from the call and hook logs of the machine that stamps the cost. A
  `feature start` or `work start` counts on the card it opened, even when it
  failed. The anchor says how many of the card's sessions have no line in
  those logs.
  ([#491](https://github.com/henriquesakata/cerne/pull/491),
  [#492](https://github.com/henriquesakata/cerne/pull/492))
- The Process screen (Health > Process) counts each delivery's cycle rework
  (amendments, reverts and renewed approvals): the weekly median and share,
  cuts by level and facet, and the top 10 of the last 8 weeks. A cost stamp is
  not an amendment.
  ([#486](https://github.com/henriquesakata/cerne/pull/486))
- A card's cost page shows its cycle rework after the critic's passes, and
  says what its failure counts and its unattributed tokens cover.
  ([#493](https://github.com/henriquesakata/cerne/pull/493))

### Upgrading

Everything not listed here needs no action.

- **Update the binary.** Run `cerne update` in a project, or
  `brew upgrade henriquesakata/tap/cerne`, or run the install script again, or
  `go install github.com/henriquesakata/cerne/cmd/cerne@v0.20.5` (details in
  INSTALL.md, *Updating*). `cerne --version` then prints `cerne 0.20.5`. A
  `cerne ui` that is already open offers to restart into the new binary.
- **Cards stamped before this release read "not measured"** in the Tools,
  Session friction and Cerne friction blocks: those are taken when the cost is
  stamped, and there is no rebuild. The cache rate, the critic's findings and
  the cycle rework read what is already recorded, so they cover older cards.
- **The authoring guide and the hooks did not change.**

**Full changelog:** [v0.20.4...v0.20.5](https://github.com/henriquesakata/cerne/compare/v0.20.4...v0.20.5)

## [0.20.4] - 2026-12-20

### Added

- The usage screen of `cerne ui` (`#/usage`) gains a **Tools** block: for each
  agent (`main` or the subagent type), the tool calls of the period, the
  failures, the sessions and its 10 most called tools, the rest summed. The
  Stop hook counts them in the turn scan it already does, so no cerne process
  runs per tool call. Only the tool name is kept, in `toollog.ndjson` in the
  project cache (mode 0600, never in the backend), and the block says since
  when this machine counts.
  ([#484](https://github.com/henriquesakata/cerne/pull/484))
- `cerne gauntlet usage <path>...` prints the token cost of agent sessions (a
  `claude -p` result, a session JSONL or a folder) with the `cerne cost`
  formula. `cerne gauntlet judge-pack --ours-usage … --bar-usage …` puts those
  numbers, never the transcripts, in the judge's file, labelled with the draw
  so it stays hidden.
  ([#483](https://github.com/henriquesakata/cerne/pull/483))

### Changed

- The Skills block of the usage screen folds the skills missing from the
  latest listing into a closed "removed" group and leaves them out of the
  unused count and bytes. Every column header of both tables sorts them.
  ([#481](https://github.com/henriquesakata/cerne/pull/481))

### Removed

- The `## files` block of `cerne context` (and `files`/`omitted_files` in
  `--json`) is gone: a blind Gauntlet measured no gain from it.
  `cerne guide "where do I start reading the code for a task?"` says what to
  use instead.
  ([#482](https://github.com/henriquesakata/cerne/pull/482))

### Fixed

- In a Claude Code desktop worktree session, the session start checks the
  folder Claude Code takes its hooks and skills from (`$CLAUDE_PROJECT_DIR`,
  the main checkout), not the worktree. A stale hook there, which dropped every
  skill call from the usage count without a word, is now flagged with its
  folder.
  ([#479](https://github.com/henriquesakata/cerne/pull/479))

### Upgrading

Everything not listed here needs no action.

- **Update the binary.** Run `cerne update` in a project, or
  `brew upgrade henriquesakata/tap/cerne`, or run the install script again, or
  `go install github.com/henriquesakata/cerne/cmd/cerne@v0.20.4` (details in
  INSTALL.md, *Updating*). `cerne --version` then prints `cerne 0.20.4`. A
  `cerne ui` that is already open offers to restart into the new binary.
- **`cerne context --json` no longer has `files` or `omitted_files`.** A
  script that reads them gets neither.
- **The authoring guide changed** (it names `cerne gauntlet usage`). It renews
  on its own at the next agent session start, unless your git tracks it or you
  edited it: then run `cerne skill install` and commit what changed. The hooks
  did not change.

**Full changelog:** [v0.20.3...v0.20.4](https://github.com/henriquesakata/cerne/compare/v0.20.3...v0.20.4)

## [0.20.3] - 2026-12-20

### Added

- A pending handoff can be edited without handing off again.
  `cerne handoff link HO-… --ref F-…` (`--unlink` to drop) changes the cards of
  the handoff and of its origin work in one commit, and `cerne work link W-…`
  does the same from the work. `cerne handoff amend HO-… [--next "…"]
  [--file brief.md] [--if "…"]` changes only the fields given and keeps the
  code, so `cerne handoff take` opens the work with the text as it is now. A
  handoff already taken, superseded or cancelled is refused.
  ([#476](https://github.com/henriquesakata/cerne/pull/476))
- `cerne work handoff` warns when the brief or the next step names a live card
  missing from its refs, and prints the `cerne handoff link` command that adds
  it. The handoff is still created.
  ([#476](https://github.com/henriquesakata/cerne/pull/476))
- A handoff keeps its history: `cerne show HO-…` ends with a `## history`
  block (created, linked, unlinked, amended, superseded, taken, cancelled,
  with who and when), also in `--json`. Each `cerne handoff amend` keeps the
  text it replaced, and `cerne show HO-… --rev N` prints it. In `cerne ui`, the
  Handoffs screen gains a History section that opens the text before each
  edit.
  ([#477](https://github.com/henriquesakata/cerne/pull/477))

### Fixed

- A card whose work was handed off and not yet taken no longer looks like a
  card an agent is holding. On the `cerne ui` kanban its filled dot becomes a
  ring labelled "Waiting for an agent", and its page names the handoff, who
  passed it and its next step. `cerne next`, `cerne show` and the
  `cerne feature start` refusal end the held-by line with
  `handoff HO-… pending: cerne handoff take HO-…`.
  ([#475](https://github.com/henriquesakata/cerne/pull/475))
- The Automatic date format in `cerne ui` follows the computer's region when
  the browser language has no format of its own: a browser in `en-BR` shows
  dates as `pt-BR`, one in `en-MX` as `es-MX`. A format chosen in Settings
  still wins.
  ([#474](https://github.com/henriquesakata/cerne/pull/474))
- The hook that binds a session to its work now sees `cerne` run inside a
  command substitution, such as `W=$(cerne work start "…")` or backticks. The
  session is bound and the work's cost is measured; before, the work closed
  with `cost not measured: no session bound`.
  ([#473](https://github.com/henriquesakata/cerne/pull/473))

### Upgrading

Everything not listed here needs no action.

- **Update the binary.** Run `cerne update` in a project, or
  `brew upgrade henriquesakata/tap/cerne`, or run the install script again, or
  `go install github.com/henriquesakata/cerne/cmd/cerne@v0.20.3` (details in
  INSTALL.md, *Updating*). `cerne --version` then prints `cerne 0.20.3`. A
  `cerne ui` that is already open offers to restart into the new binary.
- **The authoring guide changed** (it names the handoff edit commands). It
  renews on its own at the next agent session start, unless your git tracks it
  or you edited it: then run `cerne skill install` and commit what changed.
  The hooks did not change.

**Full changelog:** [v0.20.2...v0.20.3](https://github.com/henriquesakata/cerne/compare/v0.20.2...v0.20.3)

## [0.20.2] - 2026-12-19

### Added

- `cerne skill promote <id> --name "<what it does>"` turns an active note or
  runbook into the agent skill `learned-<name>`, and `cerne skill demote <id>`
  undoes it. Only a person promotes: an agent is refused and gets the command
  to hand over. `cerne show` prints the skill's name. The project setting
  `skills.learned` (also under Integrations in `cerne ui` Settings) turns the
  learned skills off and deletes their folders.
  ([#456](https://github.com/henriquesakata/cerne/pull/456))
- `cerne context <id>` ends with a `## files` block: up to 8 files that
  delivered features of the same component changed, each with up to 3 of those
  features, so an agent knows where to start reading. `--json` carries
  `files`.
  ([#460](https://github.com/henriquesakata/cerne/pull/460))
- Creating a card lists up to 3 items that earlier features left out of
  scope on purpose, closest by words, each with the `cerne show F-… --doc spec`
  that reads the reason.
  ([#457](https://github.com/henriquesakata/cerne/pull/457))
- `cerne spec check --file <spec> --title "<title>"` shows, before the card
  exists, what `feature new` would refuse as a duplicate and the closest ideas,
  pendings, researches and out-of-scope items. It writes nothing, spends no id,
  and its exit code still depends only on the format. The block of candidates
  shown when a card is born now includes researches too.
  ([#465](https://github.com/henriquesakata/cerne/pull/465))
- A research (`Q-`) records the model and effort that made it: `cerne show`
  prints `written by <model> (effort <level>) on <date>`, and the Research
  screen of `cerne ui` shows the same line. `cerne research retag` changes its
  tags, and `cerne context` counts the research that shares a component with
  the task.
  ([#466](https://github.com/henriquesakata/cerne/pull/466))
- Health > Agents usage in `cerne ui` gains four blocks, each read from a
  private log in the project cache (0600, per machine, never in the backend)
  that starts with this release:
  - **What cerne puts in the prompt:** how many bytes each hook hands the
    agent per session, with the session start split by part.
    ([#462](https://github.com/henriquesakata/cerne/pull/462))
  - **Skills:** each skill with the sessions that listed it, its calls and the
    bytes of its listing; the ones never called come first.
    ([#458](https://github.com/henriquesakata/cerne/pull/458))
  - **Where the agents go wrong**, per session: a command repeated with the
    same error, what the agent did after a gate refusal, and how sessions
    start.
    ([#455](https://github.com/henriquesakata/cerne/pull/455))
  - **Questions to cerne guide:** the guide questions that found no section
    and the answers followed by a failed command. What to do now lists those
    answers first, with the `cerne guide` to copy.
    ([#463](https://github.com/henriquesakata/cerne/pull/463),
    [#469](https://github.com/henriquesakata/cerne/pull/469))
- An approved card already planned shows the session that planned it: `cerne
  next` and `cerne show` print `held by W-… session …` (`holders` in
  `--json`), and `cerne ui` marks the card on the kanban and on its page.
  ([#464](https://github.com/henriquesakata/cerne/pull/464))

### Changed

- The `golden-path` component no longer creates a skill: a note or runbook
  becomes one only through `cerne skill promote`. `cerne skill sync` and
  `cerne pull` remove the other `learned-*` folders and say how many.
  ([#456](https://github.com/henriquesakata/cerne/pull/456))
- `cerne feature start` refuses an approved card that another session
  planned, naming the work, the session and its last signal. The planning
  session hands it over with `cerne work handoff`, or `--force` takes it and
  is recorded.
  ([#464](https://github.com/henriquesakata/cerne/pull/464))
- A command that exits 1 because it found problems (`cerne lint`,
  `feature approve --check`, `push --dry-run`, `spec check`) no longer counts as
  an agent error: the Dashboard's error rate leaves it out and Agents usage
  counts it apart. Failures are also classed as `duplicate`, `conflict`,
  `not-found` and `stale-approval`, each with a suggested action. Exit codes
  and messages are unchanged.
  ([#461](https://github.com/henriquesakata/cerne/pull/461))
- The author line of every document (spec, plan, result, notes, runbooks,
  decisions) shows the effort next to the model when it was written in
  Claude Code.
  ([#466](https://github.com/henriquesakata/cerne/pull/466))
- The authoring guide every agent loads each session (`cerne-authoring`'s
  SKILL.md) shrinks from 30.7 KB to 27 KB: detail that is not a rule moved to
  its `reference/` files, and each section names where it went.
  ([#468](https://github.com/henriquesakata/cerne/pull/468),
  [#470](https://github.com/henriquesakata/cerne/pull/470))

### Upgrading

Everything not listed here needs no action.

- **Update the binary.** Run `cerne update` in a project, or
  `brew upgrade henriquesakata/tap/cerne`, or run the install script again, or
  `go install github.com/henriquesakata/cerne/cmd/cerne@v0.20.2` (details in
  INSTALL.md, *Updating*). `cerne --version` then prints `cerne 0.20.2`. A
  `cerne ui` that is already open offers to restart into the new binary.
- **The hooks and the authoring guide changed.** They renew on their own at
  the next agent session start, unless your git tracks them or you edited
  them: then run `cerne hook install` (with `--provider copilot` for Copilot)
  and `cerne skill install`, and commit what changed. The Skills block counts
  calls only once the after-tool hook matches `Skill`, which `cerne update` or
  `cerne hook install` adds.
- **Learned skills that no person promoted go away.** The next `cerne pull`
  or `cerne skill sync` deletes the `learned-*` folders generated from
  `golden-path` notes and says how many. To keep one, a person runs
  `cerne skill promote <id> --name "<what it does>"`; the note itself stays and
  still reaches agents through `cerne context`.
- **`cerne feature start` may refuse** an approved card another session
  planned. Pass `--force` when you are taking it over.

### Known limitations

- The Skills block counts only Claude Code's Skill tool calls: a skill run by
  hand with a slash command, plugin skills and other agents are not counted.

**Full changelog:** [v0.20.1...v0.20.2](https://github.com/henriquesakata/cerne/compare/v0.20.1...v0.20.2)

## [0.20.1] - 2026-12-18

### Added

- `cerne next` and `cerne show` say who holds a card in development: under a
  card that another session or person is working on, a `held by W-… actor …
  session …` line (`holders` in `--json`). `cerne work start --ref` on such a
  card warns, and `cerne feature complete` refuses unless `--force`, which is
  recorded. `cerne next` also flags a merged pull request whose branch cites
  the card.
  ([#446](https://github.com/henriquesakata/cerne/pull/446))
- `cerne next` and the Dashboard of `cerne ui` warn when the backend is a
  local folder with no remote, so the documentation exists only on this
  machine. `cerne backend move <url>` moves it to an empty remote repository
  and switches the project to it. When local is intended,
  `cerne settings set git.local_backend_ok true --scope project` silences the
  warning.
  ([#429](https://github.com/henriquesakata/cerne/pull/429))
- Creating a card (`feature`, `epic`, `task` and `bug new`, `idea promote`,
  `pending promote`) lists the five open ideas and pendings closest to it by
  words, each with the command that links it. `--link I-…,P-…` links them in
  the creation commit.
  ([#424](https://github.com/henriquesakata/cerne/pull/424))
- `cerne gauntlet judge-pack --pair <label>` opens one judge pack per pair at
  the same time, each with its own A/B draw, and
  `cerne gauntlet record --pair <label>` closes only that pack. Without
  `--pair`, `judge-pack` works as before, and `record` refuses when several
  packs are open, listing their labels.
  ([#452](https://github.com/henriquesakata/cerne/pull/452))
- `cerne feature learnings --skip` takes several cards in one commit, and a
  note errata, or a note linked to the card after it closed, takes the card
  off the list.
  ([#450](https://github.com/henriquesakata/cerne/pull/450))
- GitHub Copilot: the end-of-turn reminders to open a work, record a research
  and log an investigation's findings now reach Copilot, verified live on the
  Copilot CLI and the Copilot app. Each one costs a premium request.
  ([#433](https://github.com/henriquesakata/cerne/pull/433),
  [#440](https://github.com/henriquesakata/cerne/pull/440))
- GitHub Copilot: `docs/provider-parity.md` gains a "Copilot by surface"
  table, the state of each capability as measured live on the Copilot CLI
  (1.0.128), VS Code (1.151.0), the Copilot app (1.8.0) and the cloud agent,
  each column headed by the version and date of its run, and each cell by the
  version of the run that proved it. The Copilot pages cite the same versions
  and dates, and `cerne guide` explains how to read the table and re-run the
  measurement, whole or in part. In VS Code, the measured surface is the
  default chat, which runs the Copilot harness: documents name their author
  and `cerne cost` reads the sessions. VS Code's earlier Local harness, used
  when `chat.defaultToCopilotHarness` is off, is not covered.
  ([#430](https://github.com/henriquesakata/cerne/pull/430),
  [#448](https://github.com/henriquesakata/cerne/pull/448))

### Changed

- `cerne feature complete` run from a checkout that is not on the card's
  branch finds the card's only branch by itself (local or `origin/`, no
  fetch). With several branches it refuses and asks for `--ref`.
  ([#449](https://github.com/henriquesakata/cerne/pull/449))
- `cerne work start` repeated from the same session adopts that session's
  work entry left unbound, instead of opening a second one. In Claude Code the
  binding hook also runs when the tool call failed.
  ([#423](https://github.com/henriquesakata/cerne/pull/423))
- The `docs.lock` pin moves only when a document changed: work, handoff,
  idea, pending and event writes no longer leave a new pin to commit.
  ([#422](https://github.com/henriquesakata/cerne/pull/422))
- The session board in `.docs/CONTEXT.md` folds works idle for over 3 days
  instead of 14.
  ([#421](https://github.com/henriquesakata/cerne/pull/421))
- `cerne pull` completes the git integration (`.gitignore`, `.gitattributes`,
  merge driver) of a project that became a git repository after `cerne init`,
  and says what it wrote; `cerne next` names what is missing.
  ([#425](https://github.com/henriquesakata/cerne/pull/425))
- The end-of-turn work reminder stays silent after a quick lookup (one or two
  tool calls, subagents included, no edit).
  ([#426](https://github.com/henriquesakata/cerne/pull/426))
- The reminder to register an external source after `cerne feature complete`
  and `cerne decision new|supersede` shows only when the session used the web.
  ([#451](https://github.com/henriquesakata/cerne/pull/451))
- The end-of-turn closeout reminder waits while a background subagent is
  still running, and no longer asks a bug card for a `plan.md`.
  ([#442](https://github.com/henriquesakata/cerne/pull/442))

### Fixed

- A project in a subfolder of a git repository gets the `docs.lock` merge
  integration: the `.gitattributes` line at the top of the repository, the
  merge driver registered and the pin branch in effect. `cerne next` checks
  the repository the project lives in.
  ([#434](https://github.com/henriquesakata/cerne/pull/434))
- In the Claude Code desktop app, a typed prompt opens a turn again, so the
  end-of-turn reminders and the work cost count that turn and not the whole
  session.
  ([#428](https://github.com/henriquesakata/cerne/pull/428))
- `cerne gauntlet record` numbers a new round only from rounds that have a
  verdict: a preparation note that starts with the round's title no longer
  skips a number.
  ([#441](https://github.com/henriquesakata/cerne/pull/441))
- `cerne gauntlet judge-pack --mask` counts the project id as revealing only
  where one side has it and the other does not, and never in `request.md`, so
  a round comparing two integrations of the same project is no longer refused.
  ([#432](https://github.com/henriquesakata/cerne/pull/432))
- `cerne guide "what can cerne do"` finds the catalog again.
  ([#443](https://github.com/henriquesakata/cerne/pull/443))
- In `cerne ui`, Esc closes the change-request box right after a send
  returns.
  ([#435](https://github.com/henriquesakata/cerne/pull/435))

### Upgrading

Everything not listed here needs no action.

- **Update the binary.** Run `cerne update` in a project, or
  `brew upgrade henriquesakata/tap/cerne`, or run the install script again, or
  `go install github.com/henriquesakata/cerne/cmd/cerne@v0.20.1` (details in
  INSTALL.md, *Updating*). `cerne --version` then prints `cerne 0.20.1`. A
  `cerne ui` that is already open offers to restart into the new binary.
- **The hooks and the authoring guide changed.** They renew on their own at
  the next agent session start, unless your git tracks them or you edited
  them: then run `cerne hook install` (with `--provider copilot` for Copilot)
  and `cerne skill install`, and commit what changed.
- **`cerne feature complete` may refuse** a card on which another session or
  person holds an active work. Pass `--force` when you are taking it over.
- **A project in a subfolder of a git repository:** run `cerne pull` once to
  write the merge integration; `cerne next` names anything still missing.
- **The session board shows 3 days of recent work.** To keep 14, add
  `recent_work_days = 14` at the top of `.cernerc`.

### Known limitations

- A new session of the same person, after `/clear`, counts as another
  session: `cerne next` shows the card as held, and `cerne feature complete`
  needs `--force`.
- The end-of-turn reminders in Copilot were verified on the CLI and the app;
  VS Code and the cloud agent are not measured yet.

**Full changelog:** [v0.20.0...v0.20.1](https://github.com/henriquesakata/cerne/compare/v0.20.0...v0.20.1)

## [0.20.0] - 2026-12-17

### Highlights

- **GitHub Copilot sessions record their author and their cost.** A note,
  spec, plan or result an agent writes from Copilot's shell names the model
  and the session, and `cerne cost` reads Copilot CLI sessions, with premium
  requests counted apart from the tokens.
  ([#409](https://github.com/henriquesakata/cerne/pull/409),
  [#413](https://github.com/henriquesakata/cerne/pull/413))
- **A channel message wakes an idle Copilot session**, through an extension
  that `cerne hook install --provider copilot` writes. And when Copilot skips
  the project's hooks because it does not trust the folder, cerne now says so
  and names the fix.
  ([#411](https://github.com/henriquesakata/cerne/pull/411),
  [#414](https://github.com/henriquesakata/cerne/pull/414))
- **cerne as a Copilot plugin, and in the Copilot cloud agent.**
  `copilot plugin install cerne@cerne` brings the hooks, the skills and the
  MCP server with nothing installed in the project, and `cerne hook install
  --provider copilot --cloud` gives the cloud agent the cerne binary and the
  project docs.
  ([#412](https://github.com/henriquesakata/cerne/pull/412),
  [#415](https://github.com/henriquesakata/cerne/pull/415))
- **Copilot code review checks a pull request against its card's acceptance
  criteria**, and no longer receives cerne's rules about registering cards
  and work.
  ([#417](https://github.com/henriquesakata/cerne/pull/417))
- **`cerne init` connects the agents you use**: every agent it finds by its
  folder in the project or its executable on the PATH, or exactly the ones
  `--agents` names.
  ([#416](https://github.com/henriquesakata/cerne/pull/416))

### Added

- GitHub Copilot: a note, spec, plan or result written from Copilot's agent
  shell records provider `copilot`, the model of the call that ran the cerne
  command and the session. cerne reads the model from the session's
  `events.jsonl`, never the conversation. A subagent's write records its own
  model, and its `cerne work start` binds as `<session>.<agent>`. Before,
  these writes came out as `unknown`; `cerne show <id> --json` lists every
  write.
  ([#409](https://github.com/henriquesakata/cerne/pull/409))
- `cerne cost` reads GitHub Copilot CLI sessions: tokens per model and per
  role (main agent and subagent), attributed as for Claude Code, so `cerne
  cost <id> --stamp`, `cerne next`, `cerne feature complete` and `cerne work
  done` measure a card worked in Copilot too. Premium requests come in a
  separate block (and the `copilot` JSON key), never added to the tokens.
  Copilot time is not measured, and sessions bound before this release,
  recorded as `other`, stay out and are named.
  ([#413](https://github.com/henriquesakata/cerne/pull/413))
- A channel message addressed to an idle Copilot session wakes it. `cerne
  hook install --provider copilot` writes
  `.github/extensions/cerne/extension.mjs`, which opens a turn with the
  message, and the automatic renewal keeps it current. Each wake costs one
  premium request. The Copilot CLI loads the extension only with
  `--experimental`; the app loads it without. Both need a trusted folder and
  "Yes, and always allow" on the extension's launch prompt. When no
  extension runs in the session, the channel says so and the message waits
  for its next contact point.
  ([#414](https://github.com/henriquesakata/cerne/pull/414))
- cerne says when GitHub Copilot does not trust the project folder, the case
  where Copilot skips the project's hooks without a word. It reads Copilot's
  `trustedFolders` and never writes Copilot's config. `cerne hook install
  --provider copilot` prints a `copilot: folder trust` line, `cerne harness`
  and the Harness screen show a `copilot folder trust` item, and a cerne
  command the agent runs in a Copilot shell prints a three-line notice on
  stderr when the session's hooks did not run. The fix: "Always trust" for
  the folder in the Copilot app, or the trust prompt option that remembers
  the folder in the Copilot CLI.
  ([#411](https://github.com/henriquesakata/cerne/pull/411))
- GitHub Copilot plugin: `copilot plugin marketplace add henriquesakata/cerne`,
  then `copilot plugin install cerne@cerne`, gives the agent cerne's hooks,
  the `cerne-authoring` and `cerne-self-learning` skills and the cerne MCP
  server, with nothing installed in the project. Install the cerne binary
  first, this release or newer. The hooks act only in a cerne project and
  step aside where the project has its own `.github/hooks/cerne.json`, so
  each hook runs once. The MCP server serves the project of the Copilot
  session's folder.
  ([#412](https://github.com/henriquesakata/cerne/pull/412))
- `cerne hook install --provider copilot --cloud` prepares the Copilot cloud
  agent. It writes `.github/workflows/copilot-setup-steps.yml`, which, before
  each session, installs the cerne release that wrote it, mounts the backend
  credential and runs `cerne pull` and `cerne skill install` (the guide stays
  out of the agent's commits). It then prints what the repository settings
  need: the `CERNE_DOCS_DEPLOY_KEY` secret (or `CERNE_GIT_TOKEN` and
  `COPILOT_MCP_CERNE_GIT_TOKEN` for an https backend), the MCP block to paste
  and the backend host for the firewall allowlist. It needs a remote backend,
  and the setup steps run only in sessions started on GitHub Actions. After
  a cerne upgrade, run it again to pin the new release.
  ([#415](https://github.com/henriquesakata/cerne/pull/415))
- Copilot code review: `cerne skill install` writes
  `.github/instructions/cerne-review.instructions.md`, which only code review
  reads. It tells the review to find the pull request's card (title, then
  branch, then description), read its numbered criteria through the cerne
  MCP `show` tool or the description's `Acceptance criteria` section, and
  comment on each criterion the diff fails as "criterion N", never on cards,
  specs, `.docs/` or `docs.lock`. The authoring guide tells whoever opens a
  card's pull request to put the card id in the title and that section in
  the body.
  ([#417](https://github.com/henriquesakata/cerne/pull/417))
- `cerne init --agents claude,copilot` connects exactly the agents named
  (`claude`, `cursor`, `codex`, `gemini`, `copilot`, `droid`). An unknown
  name is refused before anything is written, and without `claude` nothing
  goes under `.claude/`.
  ([#416](https://github.com/henriquesakata/cerne/pull/416))
- A card an agent creates without its spec, tags or capability is flagged
  right after the command and again at the end of the turn, which is held
  once and names the cards, in Claude Code, Cursor and Copilot. An open
  clarification does not count. `cerne settings set hooks.card_birth_reminder
  false --scope project`, or Settings, Integrations, in `cerne ui`, turns
  both off.
  ([#410](https://github.com/henriquesakata/cerne/pull/410))
- For an investigation recorded as a work: `cerne research new --informs W-…`
  records the research that concludes it, and `cerne show W-…` lists that
  research. `cerne work done` on a work with no note, no log entry and no
  research still closes it, then prints a warning on stderr. In Claude Code,
  a turn of five or more tool calls on a bound work whose log is empty gets
  one reminder to log the findings with `cerne work log`, under
  `hooks.work_reminder`.
  ([#418](https://github.com/henriquesakata/cerne/pull/418))

### Changed

- `cerne init` without `--agents` connects every agent it finds, by its
  folder in the project or its executable on the PATH, each with its hooks
  and the authoring guide; finding none, it connects Claude Code and says
  that was the default. Before, it connected Claude Code and only delivered
  the guide to the others.
  ([#416](https://github.com/henriquesakata/cerne/pull/416))
- `cerne hook install`, `cerne skill install`, `cerne pull` and `cerne update`
  include Claude Code by default only when the project has `.claude/`,
  `claude` is on the PATH, or no other agent is found. A project that never
  had Claude Code no longer gets `.claude/`.
  ([#416](https://github.com/henriquesakata/cerne/pull/416))
- GitHub Copilot gets the whole skill set, `cerne-self-learning` and the
  learned and optional skills included, in one folder: `.claude/skills` when
  Claude Code is connected, else `.github/skills`. Copilot loads skills from
  both folders, so `cerne skill install` and `cerne update` remove cerne's
  own copies from `.github/skills` when the guide is in `.claude/skills`;
  they never touch a folder your git tracks, a link or another skill.
  ([#416](https://github.com/henriquesakata/cerne/pull/416))
- `.github/instructions/cerne.instructions.md` carries `excludeAgent:
  "code-review"`, so Copilot code review no longer gets the rules about cards
  and work.
  ([#417](https://github.com/henriquesakata/cerne/pull/417))
- The session rules and the authoring guide lead with `cerne feature new
  "<title>" --file spec.md …`, a card registered complete in one act, and
  tell an investigation to log each finding with `cerne work log W-…
  "<finding>"` and close with its conclusion.
  ([#410](https://github.com/henriquesakata/cerne/pull/410),
  [#418](https://github.com/henriquesakata/cerne/pull/418))
- `cerne hook install --provider copilot` no longer lists the document author
  and the wake as skipped.
  ([#409](https://github.com/henriquesakata/cerne/pull/409),
  [#414](https://github.com/henriquesakata/cerne/pull/414))

### Fixed

- A new `git worktree` starts without the gitignored skill folders, so an
  agent there could register a card without having read the authoring guide.
  At session start, cerne now installs the guide where that agent reads it
  and gives the path in the session context, for every agent. Under the
  Claude Code or Copilot plugin, which deliver the guide, it installs
  nothing.
  ([#416](https://github.com/henriquesakata/cerne/pull/416))

### Upgrading

Everything not listed here needs no action.

- **Update the binary.** Run `cerne update` in a project, or
  `brew upgrade henriquesakata/tap/cerne`, or run the install script again, or
  `go install github.com/henriquesakata/cerne/cmd/cerne@v0.20.0` (details in
  INSTALL.md, *Updating*). `cerne --version` then prints `cerne 0.20.0`. A
  `cerne ui` that is already open offers to restart into the new binary.
- **Copilot: write the new files and commit them.** `cerne update` in a
  project writes them; after `brew upgrade` or the install script, run
  `cerne hook install --provider copilot` and `cerne skill install`. Commit
  and push `.github/extensions/cerne/` (the wake extension) and
  `.github/instructions/` (the review instructions, and the rules now kept
  from code review): the Copilot app and code review read them from the
  repository, and the automatic renewal leaves files your git tracks as they
  are. In a project that also has Claude Code, a copy of cerne's skills in
  `.github/skills` that your git tracks stays until you remove it.
- **The authoring guide changed.** It renews on its own at the next agent
  session start when nobody edited it; if you did, run `cerne skill install`.
- **Two reminders are on by default.** An agent that creates a card without
  its spec, tags or capability is told so after the command and once at the
  end of the turn; in Claude Code, a long turn on a work with an empty log
  gets one reminder to log its findings. Each end-of-turn reminder continues
  the turn once. To turn them off: `cerne settings set
  hooks.card_birth_reminder false --scope project`, and the same for
  `hooks.work_reminder`.

### Known limitations

- The Copilot plugin, document authors and `cerne cost` were measured live on
  Copilot CLI 1.0.128 only; the Copilot app, VS Code and the cloud agent are
  not measured yet.
- In VS Code, the default chat session runs the Copilot harness, which cerne
  covers as it covers the Copilot CLI (measured on VS Code 1.151.0 after this
  release). The earlier Local harness, which VS Code uses when
  `chat.defaultToCopilotHarness` is off, gives cerne no session id: a document
  it writes is recorded as `unknown`, and `cerne cost` does not read its
  sessions.
- That `cerne.instructions.md` stays out of Copilot code review is not yet
  proven on a live review; the review instructions themselves were.
- Waking a Copilot session needs `--experimental` on the CLI. A session in
  allow-all (`--yolo`; the app turns it on at the first message) gets the
  message at its next contact point, and there is no wake on Windows, in the
  cloud agent or in `copilot -p`. cerne looks for the extension under its own
  `COPILOT_HOME` (else `~/.copilot`), so a Copilot started with another one
  shows as having no extension.
- The Copilot app builds each session from the repository's `origin/main`:
  cerne files committed but not pushed do not reach it, and nothing says so.
- The cloud agent setup was proven live with an SSH backend on github.com;
  an https backend (`CERNE_GIT_TOKEN`) is covered by tests only.
- The reminder to log an investigation's findings runs in Claude Code only.
- With the Claude Code plugin and `cerne skill install` in the same project,
  Claude Code lists each cerne skill twice: the plugin's hooks step aside,
  its skills do not.
- `cerne dream` reads Claude Code sessions only.

**Full changelog:** [v0.19.0...v0.20.0](https://github.com/henriquesakata/cerne/compare/v0.19.0...v0.20.0)

## [0.19.0] - 2026-12-16

### Highlights

- **cerne learns from what repeats.** `cerne dream` reads your agent sessions,
  finds the same failure or the same correction in three or more of them, and
  proposes a note, an erratum or an instruction-file fix for a person to
  accept or reject. It can also count the review comments of merged PRs and
  the sessions of your other machines.
  ([#394](https://github.com/henriquesakata/cerne/pull/394),
  [#396](https://github.com/henriquesakata/cerne/pull/396),
  [#397](https://github.com/henriquesakata/cerne/pull/397),
  [#398](https://github.com/henriquesakata/cerne/pull/398))
- **GitHub Copilot gets the end-of-turn reminder, subagent context and the
  resume after compaction.** cerne's Copilot hooks now use the events Copilot
  documents, measured live on Copilot CLI 1.0.128, and `cerne harness` counts
  every file Copilot reads.
  ([#403](https://github.com/henriquesakata/cerne/pull/403),
  [#406](https://github.com/henriquesakata/cerne/pull/406))
- **Knowledge an agent wrote is marked until a person reviews it.** A note an
  agent wrote reaches other agents as `(not reviewed)`, every note, runbook and
  decision records the model and session that wrote it, and the archive text
  cerne puts in a prompt is quoted as data, never as orders.
  ([#390](https://github.com/henriquesakata/cerne/pull/390),
  [#392](https://github.com/henriquesakata/cerne/pull/392),
  [#393](https://github.com/henriquesakata/cerne/pull/393))
- **A card started by mistake goes back to Approved**, by dragging it on the
  kanban or with `cerne feature revert`.
  ([#388](https://github.com/henriquesakata/cerne/pull/388))

### Added

- `cerne dream [--days N]`: a pass over this project's Claude Code sessions
  (the main checkout's and its worktrees') that writes a redacted digest of
  each and proposes changes to the notes: a new note, an erratum, a
  replacement, a merge, a retirement, or an instruction-file line the
  sessions contradict. A proposal needs a pattern in at least 3 sessions,
  with excerpts found literally in the digests. `cerne dream pending` lists
  them with their excerpts, and a person runs `cerne dream accept <n>` or
  `cerne dream reject <n>`; nothing changes before that. A personal
  preference stays on this machine. The Notes tab shows the proposals, and
  `cerne next` reminds you when sessions piled up. Off by default:
  `cerne settings set dream.enabled true`.
  ([#394](https://github.com/henriquesakata/cerne/pull/394),
  [#398](https://github.com/henriquesakata/cerne/pull/398))
- With `dream.review_feedback` on, `cerne dream` also reads the review
  comments of the PRs merged in its window, through the forge of
  `[delivery]` and the credentials it already uses. Each PR counts as one
  source, and its excerpt links the comment. A forge that does not answer
  never stops the pass.
  ([#396](https://github.com/henriquesakata/cerne/pull/396))
- With `dream.share_digests` on (project owner only), each pass sends the
  redacted digest of every session to the backend, never the transcript.
  Every pass counts the digests other machines shared, so 2 sessions here and
  1 there make 3, and the excerpt names the machine. `cerne dream forget
  [--session <id>]` removes this machine's digests from the current state.
  ([#397](https://github.com/henriquesakata/cerne/pull/397))
- GitHub Copilot: `cerne hook install --provider copilot` now wires
  `subagentStart`, `agentStop`, `preCompact` and `userPromptSubmitted`, on
  top of `sessionStart`, `preToolUse` and `postToolUse`:
  - the end-of-turn reminder blocks the turn once and comes back as the next
    prompt, and stays silent for a subagent's stop;
  - a subagent starts with the rules and the active work;
  - after a compaction, the first shell command or edit carries the bound
    work again;
  - a prompt gets the channel and the notes that match it.

  When Copilot also runs the project's `.claude/settings.json` hooks, those
  step aside, so nothing runs twice.
  ([#406](https://github.com/henriquesakata/cerne/pull/406))
- `cerne harness` and the Harness screen count for Copilot what it reads:
  `CLAUDE.md`, `.claude/skills`, `.claude/agents` and the `.claude` hooks, the
  `.github/` skills, agents, hooks, MCP servers and instructions, and the
  `$COPILOT_HOME` (or `~/.copilot`) user layer with its installed plugins.
  Copilot's `config.json` is never read. A new Agents class lists agent
  profiles for every provider.
  ([#403](https://github.com/henriquesakata/cerne/pull/403))
- `cerne show <id>` on a note, runbook or decision prints `written by
  <provider/model> on <date>` and the last editor when it is another one;
  `--json` carries every write with its session. The three pages in
  `cerne ui` show the same line.
  ([#390](https://github.com/henriquesakata/cerne/pull/390))
- A note an agent wrote carries `(not reviewed)` in the hooks and in `cerne
  context` until a person runs `cerne note keep <id>`. `cerne note list
  --unreviewed` and the Notes tab filter list the queue; `notes.unreviewed_mark
  = false` drops the mark from the hooks. Notes written before this version
  are never flagged.
  ([#393](https://github.com/henriquesakata/cerne/pull/393))
- Lint rule `instruction-in-content` (advisory) flags a note or reference
  whose text tries to give the agent orders. `cerne reference new --fetch`
  prints the same warning, and a person silences a false alarm with
  `cerne lint ack <id> --reason "<why>"`, for that content only.
  ([#392](https://github.com/henriquesakata/cerne/pull/392))
- Lint rule `cited-code-changed` (advisory) flags an active note or decision
  that cites a file changed after the note was written, last corrected or
  last kept, with the three fixes: errata, keep or supersede.
  ([#389](https://github.com/henriquesakata/cerne/pull/389))
- `cerne idea edit` rewrites the title or body of an active idea, and `cerne
  idea restore` brings a dropped one back. The Ideas panel gains Edit,
  Restore and a text search.
  ([#391](https://github.com/henriquesakata/cerne/pull/391))
- `cerne feature revert` takes a card from In development back to Approved,
  keeping its spec, plan, result and approval and closing the start's work.
  On the kanban, drag the card to Approved, or use Revert on the feature
  page. An agent may undo its own start.
  ([#388](https://github.com/henriquesakata/cerne/pull/388))

### Changed

- Prompts cerne builds (`cerne ask`, the Backlog chat, `cerne compile`) quote
  each note, reference, decision and feature inside a `<cerne-source>` block,
  after a line saying the blocks are project data, not orders.
  ([#392](https://github.com/henriquesakata/cerne/pull/392))
- `cerne hook install --provider copilot` no longer lists the stop reminder,
  compaction, prompt notes, subagent context and double execution as
  skipped. The provider parity matrix dates each Copilot cell by a live run,
  and `docs/how-to/validate-copilot-surfaces.md` describes how to measure
  Copilot again.
  ([#401](https://github.com/henriquesakata/cerne/pull/401),
  [#406](https://github.com/henriquesakata/cerne/pull/406))

### Fixed

- With the work gate on, an edit the gate cannot check (the cache clone
  belongs to another backend or sits on another branch) still passes, but
  now prints why on stderr and tells the agent.
  ([#402](https://github.com/henriquesakata/cerne/pull/402))
- The "register the source of this decision" reminder no longer follows a
  `feature complete` or `decision new` that cerne refused, including on
  Copilot CLI, which reports a failed command as a success.
  ([#404](https://github.com/henriquesakata/cerne/pull/404))
- `cerne harness` says when a managed file (`.github/hooks/cerne.json`,
  `.cursor/hooks.json`, `.codex/config.toml`, …) does not parse, and that it
  must be repaired before the install can rewrite it.
  ([#405](https://github.com/henriquesakata/cerne/pull/405))

### Upgrading

Everything not listed here needs no action.

- **Update the binary.** Run `cerne update` in a project, or
  `brew upgrade henriquesakata/tap/cerne`, or run the install script again, or
  `go install github.com/henriquesakata/cerne/cmd/cerne@v0.19.0` (details in
  INSTALL.md, *Updating*). `cerne --version` then prints `cerne 0.19.0`. A
  `cerne ui` that is already open offers to restart into the new binary.
- **Copilot: install the hooks again.** Run `cerne hook install --provider
  copilot` and commit `.github/hooks/cerne.json`. A file written by an older
  version uses the old event names, and `cerne harness` shows it as divergent
  until you do.
- **The authoring guide changed.** It renews on its own at the next agent
  session start when nobody edited it; if you did, run `cerne skill install`.
- **`cerne dream` is off.** Nothing reads your sessions until a person runs
  `cerne settings set dream.enabled true`; the PR and other-machine sources
  are two more settings, also off.

### Known limitations

- The new Copilot hooks were measured live on Copilot CLI 1.0.128. The
  GitHub Copilot app runs a project's hooks only after "Always trust" on the
  folder; with trust for one session only, cerne's hooks do not run there,
  and nothing says so yet.
- On Copilot, the author of a document an agent writes is not recorded yet,
  and an idle session is not woken by a channel message.
- `cerne dream` reads Claude Code sessions only.

**Full changelog:** [v0.18.2...v0.19.0](https://github.com/henriquesakata/cerne/compare/v0.18.2...v0.19.0)

## [0.18.2] - 2026-12-14

### Added

- Both tables of the costs screen in `cerne ui` sort by any column, newest
  first by default with rows that have no value last, show 100 rows per
  page, and keep the sort and the page in the URL, so a reload or a shared
  link opens the same view. The Features table gets a Delivered column.
  ([#385](https://github.com/henriquesakata/cerne/pull/385))
- `cerne work done` and `cerne work abandon` record the measured cost of a
  work entry outside a feature (tokens, weighted total, per model, active
  time), or say why it was not measured, and print one line. The costs
  screen gets a Works tab (`#/costs?view=work`), the only tab when the
  feature flow is off. A Stop reminder (`hooks.work_reminder`, on by
  default) asks agents to register research, troubleshooting and questions
  answered with tools.
  ([#382](https://github.com/henriquesakata/cerne/pull/382))
- On a card's page in `cerne ui`, selecting text in the Spec, Plan or Result
  tab opens a box that sends a change request about that excerpt to the
  card's latest agent session. With no agent session on this machine, the
  button copies the message instead.
  ([#381](https://github.com/henriquesakata/cerne/pull/381))
- Until a human accepts a delivery, a change request sends the same card back
  to development, as many times as it takes. `cerne feature amend --doc
  spec|plan` on a Ready card keeps the delivered text as a revision and
  returns the card in one commit, and an agent may `cerne feature revert` a
  Ready card. `cerne ui` asks for the reason when a Ready card's spec or plan
  is saved and shows the return reason and the spec delta between
  deliveries; `cerne show` prints the delta.
  ([#380](https://github.com/henriquesakata/cerne/pull/380))
- `cerne gauntlet judge-pack --mask <file>` replaces `from==>to` terms on
  both sides and in the question, and refuses the pack, naming the file and
  line, when a masked term, the project id or a side label is left.
  ([#374](https://github.com/henriquesakata/cerne/pull/374))
- Agent sessions get a `DISCOVER` rule that points to `cerne guide`, and a
  once-per-session hint when an agent takes the long way around
  `cerne feature deliver --mr` or `cerne feature accept <id> --merged`.
  ([#375](https://github.com/henriquesakata/cerne/pull/375))

### Changed

- Every new card carries a level. `cerne bug new` needs
  `--level light|standard|advanced` (or a level line in `--file`) and writes
  no card without it. `cerne feature approve --check` lists a card with no
  level, and the CLI approve refuses it unless `--force`. The Report a fix
  form of `cerne ui` gets a Level field.
  ([#379](https://github.com/henriquesakata/cerne/pull/379))
- `cerne init --knowledge` writes the Gauntlet off, the criterion-test lint
  off and the work gate on, and prints how to undo each.
  ([#384](https://github.com/henriquesakata/cerne/pull/384))
- `cerne gauntlet record` pulls the backend before writing the round and
  pushes only the result after. A pull conflict stops it with nothing
  recorded; `--no-push` keeps the old behavior.
  ([#378](https://github.com/henriquesakata/cerne/pull/378))
- Under the merge gate, `cerne feature complete` and `cerne next <id>` tell
  the agent to leave `cerne feature wait --for done` running in the
  background, and `complete` reminds it of `--mr`.
  ([#377](https://github.com/henriquesakata/cerne/pull/377))

### Fixed

- The time column of the costs screen, now **Agent time**, adds the
  subagents' active time to the main thread's, the same base as the weighted
  cost on that row. A feature built by a subagent no longer shows 0s; the
  cell's tooltip splits the two.
  ([#376](https://github.com/henriquesakata/cerne/pull/376))

### Upgrading

Everything not listed here needs no action.

- **Update the binary.** Run `cerne update` in a project, or
  `brew upgrade henriquesakata/tap/cerne`, or run the install script again, or
  `go install github.com/henriquesakata/cerne/cmd/cerne@v0.18.2` (details in
  INSTALL.md, *Updating*). `cerne --version` then prints `cerne 0.18.2`. A
  `cerne ui` that is already open offers to restart into the new binary.
- **The session-start hook and the authoring guide changed.** They renew on
  their own at the next agent session start, unless your git tracks them or
  you edited them: then run `cerne hook install` and `cerne skill install`.
- **`cerne bug new` needs `--level`.** A script that calls it without the
  flag, and without a level line in `--file`, now gets a refusal and no card.
- **A knowledge project made before this version keeps its settings.** To
  match a new one, run `cerne settings set gates.gauntlet off --scope project`
  and `cerne settings set lint.criterion_tests false --scope project`, and add
  `work_gate = "on"` under `[gates]` in `.cernerc`.

**Full changelog:** [v0.18.1...v0.18.2](https://github.com/henriquesakata/cerne/compare/v0.18.1...v0.18.2)

## [0.18.1] - 2026-12-13

### Fixed

- `cerne hook install --provider copilot` now updates the `cerne` entry of
  `.mcp.json` that an older release wrote, so Copilot gets the `gaps` tool,
  and every tool added later. An entry started with `--read-only`, or one
  that names a tool cerne never served, is still left as it is.
  ([#371](https://github.com/henriquesakata/cerne/pull/371))

### Upgrading

Everything not listed here needs no action.

- **Update the binary.** Run `cerne update` in a project, or
  `brew upgrade henriquesakata/tap/cerne`, or run the install script again, or
  `go install github.com/henriquesakata/cerne/cmd/cerne@v0.18.1` (details in
  INSTALL.md, *Updating*). `cerne --version` then prints `cerne 0.18.1`.
- **Copilot:** run `cerne hook install --provider copilot` once to add `gaps`
  to `.mcp.json`. If you already added it by hand, the entry is up to date.

**Full changelog:** [v0.18.0...v0.18.1](https://github.com/henriquesakata/cerne/compare/v0.18.0...v0.18.1)

## [0.18.0] - 2026-12-13

### Highlights

- **See how your agents use the knowledge base.** A new Agents usage screen
  in `cerne ui` shows what the agents searched, what found nothing, what they
  found but never opened, and which commands they got wrong, with the note or
  command that fixes each one. `cerne gaps` lists the searches that found
  nothing, and search now also tries the term a glossary note prefers.
  ([#351](https://github.com/henriquesakata/cerne/pull/351),
  [#355](https://github.com/henriquesakata/cerne/pull/355),
  [#358](https://github.com/henriquesakata/cerne/pull/358),
  [#359](https://github.com/henriquesakata/cerne/pull/359),
  [#365](https://github.com/henriquesakata/cerne/pull/365))
- **A knowledge base without the kanban.** The feature flow can be turned
  off per project: the card screens and the commands that create cards go
  away, and nothing is deleted.
  ([#348](https://github.com/henriquesakata/cerne/pull/348))
- **Epics close on their proof.** `cerne epic coverage` shows each criterion
  of an epic against the children and tests that prove it, an epic no longer
  waits for a delivery PR of its own, and `cerne next` warns when two
  children of one epic change the same file.
  ([#363](https://github.com/henriquesakata/cerne/pull/363),
  [#366](https://github.com/henriquesakata/cerne/pull/366),
  [#367](https://github.com/henriquesakata/cerne/pull/367))
- **`cerne next` shows the state of each open PR**: CI, mergeability and how
  far behind its base it is, read from GitHub, GitLab or Gitea.
  ([#356](https://github.com/henriquesakata/cerne/pull/356))

### Added

- The feature flow can be turned off: `cerne settings set features.enabled
  false --scope project`, or the Settings screen of `cerne ui`. Only a person
  can change it. With it off, the menu drops Kanban, Brainstorming, Pendings,
  Ideas, Mirror and Manage, the Dashboard drops the gates strip and the
  feature cards, the session rules are the knowledge project's, and
  `cerne feature new`, `epic new`, `task new` and `bug new` refuse and write
  nothing. `cerne search`, `ask` and `show` still find every feature, and
  turning it back on brings every screen back with the cards you had.
  ([#348](https://github.com/henriquesakata/cerne/pull/348))
- Agents usage screen (`#/usage`, under Health) and a Dashboard card with
  its 7-day counts. It shows the latest queries live, the knowledge created
  and corrected, the most repeated queries and those with no answer, the
  notes delivered most and the active notes that never reached an agent, and
  a "What to do now" list with the command to copy for each gap. The same
  report is served at `GET /api/usage?days=N`.
  ([#351](https://github.com/henriquesakata/cerne/pull/351))
- "Where the agents go wrong" on the usage screen: every cerne command, from
  the terminal or an MCP tool, is logged with its channel, actor, flag names
  and, when it failed, the error class (unknown command, unknown flag, bad
  arguments, human gate, missing gate document). Flag values and arguments
  are never recorded. The Dashboard card shows the 7-day agent error rate.
  ([#355](https://github.com/henriquesakata/cerne/pull/355))
- "Found, but did not help" on the usage screen: searches that returned
  results the same agent session did not open within 10 minutes, with the
  ids they returned and, for one left unread twice or more, the
  `cerne note gist` command to make the note easier to recognize.
  ([#359](https://github.com/henriquesakata/cerne/pull/359),
  [#361](https://github.com/henriquesakata/cerne/pull/361))
- `cerne gaps [--days N] [--json]` and the MCP `gaps` tool (served by
  `--read-only` too) list the searches and asks that found nothing, grouped
  by text, leaving out a query that found results later.
  ([#358](https://github.com/henriquesakata/cerne/pull/358))
- Glossary synonyms in search. When a word in the query is one an active
  glossary note forbids, `cerne search`, the MCP `search` tool and the Search
  screen also search with the note's term and say so in one line
  (`swaps` in `--json` and the API). The usage screen suggests a new synonym
  when a search with no result is followed, in the same session, by one whose
  result was read, with the `cerne note forbid` command to record it.
  Accents no longer split the same query in the usage counts.
  ([#365](https://github.com/henriquesakata/cerne/pull/365))
- `cerne next` shows, under each card with an open delivery PR, one line with
  its CI, whether it can merge and how many commits it is behind its base, on
  GitHub, GitLab and Gitea. The reads run in parallel within 5 seconds; a
  failed read prints one line on stderr and never changes the exit code.
  `--json` carries `prs` on the card.
  ([#356](https://github.com/henriquesakata/cerne/pull/356))
- `cerne next` warns in a `COLLISIONS` block when children of one epic,
  still unmerged, change the same file on their branches, and suggests the
  order to merge them. It reads local branches only and never fetches.
  ([#367](https://github.com/henriquesakata/cerne/pull/367))
- `cerne next` notes under a feature in development when the critic has
  converged: the judge's last round is a win or a tie and the last three
  critic passes found at most one major each. It only informs.
  ([#364](https://github.com/henriquesakata/cerne/pull/364))
- `cerne epic coverage <id> [--json]` prints each numbered criterion of an
  epic with the verdict `cerne lint` gives it (covered or open, and why), the
  children it cites with their state, delivery PRs, Gauntlet rounds and test
  marks, and the children no criterion cites. It works offline.
  `cerne result draft` on an epic writes the Acceptance from this coverage.
  ([#363](https://github.com/henriquesakata/cerne/pull/363),
  [#366](https://github.com/henriquesakata/cerne/pull/366))
- Gauntlet:
  - `cerne gauntlet critic <id> --pass N --majors M` records a critic pass,
    with what happened to each major (`--fixed`, `--refuted` with the
    `file:line`, or `--limit`), and rewrites the critic line of the result.
    ([#353](https://github.com/henriquesakata/cerne/pull/353))
  - `cerne gauntlet judge-pack <id>` builds the blind judge's folder: it
    draws which side holds the delivery, copies the files and writes the
    question from the spec. The draw is kept in the backend, so
    `gauntlet record` reads it.
    ([#353](https://github.com/henriquesakata/cerne/pull/353))
  - `cerne gauntlet pass` records each critic pass with its notes and the
    commit it saw; `gauntlet artifact` then carries every pass's notes and a
    DELTA of what changed since the pass before, and `cerne gauntlet log`
    lists the passes and the judge's rounds.
    ([#357](https://github.com/henriquesakata/cerne/pull/357))
  - `cerne gauntlet artifact --ref <ref>` and `cerne feature complete --ref
    <ref>` read the diff, test marks and risk measurements of a branch with
    no checkout.
    ([#347](https://github.com/henriquesakata/cerne/pull/347))
- Lint rule `epic-mark-other-child` (advisory): a test of one child marked
  `E-N crit. K` for an epic criterion that does not cite that child.
  ([#354](https://github.com/henriquesakata/cerne/pull/354))

### Changed

- `cerne init --knowledge` now also turns the feature flow off.
  ([#348](https://github.com/henriquesakata/cerne/pull/348))
- An implemented epic owes no delivery PR: its next step no longer asks for
  one, and under `accept = "merge"` or `"risk"` it waits in WAITING FOR HUMAN
  ACCEPT. An epic's learnings go through the same triage as a feature's.
  ([#363](https://github.com/henriquesakata/cerne/pull/363))
- The `Agent:` line of the result template and of `cerne result draft` asks
  only for the model id; the effort comes from `cerne cost --stamp`.
  ([#350](https://github.com/henriquesakata/cerne/pull/350))
- A `cerne feature complete` refused because the checkout's commits do not
  cite the card now says so first.
  ([#347](https://github.com/henriquesakata/cerne/pull/347))

### Fixed

- `cerne cost` counts a subagent that runs `git commit` as the builder, so
  its tokens no longer land under "other".
  ([#350](https://github.com/henriquesakata/cerne/pull/350))
- `cerne feature accept --merged` accepts a card when one delivery PR was
  merged outside the default branch and another was merged into it.
  ([#360](https://github.com/henriquesakata/cerne/pull/360))
- The `context` tool of `cerne mcp --read-only` no longer records note
  deliveries.
  ([#362](https://github.com/henriquesakata/cerne/pull/362))
- `cerne gauntlet record` no longer takes a list marker such as `1.` as the
  judge's quote when the judge numbers its lines.
  ([#368](https://github.com/henriquesakata/cerne/pull/368))
- A test mark that repeats the label, `crit. 1, crit. 8`, now covers both
  criteria, like `crit. 1, 8`.
  ([#369](https://github.com/henriquesakata/cerne/pull/369))

### Upgrading

Everything not listed here needs no action.

- **Update the binary.** Run `cerne update` in a project, or
  `brew upgrade henriquesakata/tap/cerne`, or run the install script again, or
  `go install github.com/henriquesakata/cerne/cmd/cerne@v0.18.0` (details in
  INSTALL.md, *Updating*). `cerne --version` then prints `cerne 0.18.0`. A
  `cerne ui` that is already open offers to restart into the new binary.
- **The authoring guide changed.** It renews on its own at the next agent
  session start when nobody edited it; if you did, run `cerne skill install`.
- **A knowledge project made before this version keeps the kanban.** To hide
  it, run `cerne settings set features.enabled false --scope project`.
- **New local logs.** Searches, asks, entity reads and command calls are
  appended to `querylog.ndjson`, `readlog.ndjson` and `calllog.ndjson` in
  this machine's cerne cache, readable only by you and never sent to the
  backend. Delete them to start the usage screen over.
- **Copilot: the `gaps` tool is not added on its own.** `cerne hook install`
  leaves the `cerne` entry an older version wrote in `.mcp.json` as it is.
  Add `"gaps"` to its `tools` list by hand.

### Known limitations

- The usage screen and `cerne gaps` see only this machine's logs; the remote
  `cerne serve` records nothing.
- The collision map in `cerne next` reads local branches only; fetch first
  to see a teammate's.

**Full changelog:** [v0.17.6...v0.18.0](https://github.com/henriquesakata/cerne/compare/v0.17.6...v0.18.0)

## [0.17.6] - 2026-12-07

### Added

- A Claude Code agent shell with no `CERNE_SESSION` gets one line on stderr
  from `cerne next` and from each document write, once per command. It says
  the project's SessionStart hook did not run cerne (no hook installed, or an
  old committed `.claude/hooks/cerne-register-reminder.sh` that exits when the
  Claude desktop app runs it with a minimal PATH), whether the session was
  recovered or document authors stay `unknown`, and the fix. `cerne ui`
  prints nothing. `cerne guide "Written by unknown"` explains it.
  ([#344](https://github.com/henriquesakata/cerne/pull/344))

### Changed

- The README shows the product again before the documentation map: the
  problem with and without cerne, the feature lifecycle with its two human
  gates, a short first-feature conversation, and a Quickstart with the
  Homebrew, install script and PowerShell commands and how to update
  (`cerne update`; outside a project it updates the binary alone).
  ([#341](https://github.com/henriquesakata/cerne/pull/341),
  [#342](https://github.com/henriquesakata/cerne/pull/342),
  [#343](https://github.com/henriquesakata/cerne/pull/343))

### Fixed

- A spec, plan or result an agent writes in a Claude Code shell whose
  SessionStart hook never exported `CERNE_SESSION` records its model again,
  instead of `source: unknown`. cerne falls back to `CLAUDE_CODE_SESSION_ID`,
  which Claude Code exports in its own shell, subagents included; work
  entries, `cerne cost`, `cerne msg` and handoffs use the same session.
  `CERNE_SESSION` still wins when it is set.
  ([#344](https://github.com/henriquesakata/cerne/pull/344))

### Upgrading

Everything not listed here needs no action.

- **Update the binary.** Run `cerne update` in a project, or
  `brew upgrade henriquesakata/tap/cerne`, or run the install script again, or
  `go install github.com/henriquesakata/cerne/cmd/cerne@v0.17.6` (details in
  INSTALL.md, *Updating*). `cerne --version` then prints `cerne 0.17.6`. A
  `cerne ui` that is already open offers to restart into the new binary.
- **If an agent now prints `cerne: no CERNE_SESSION in this Claude Code
  shell`**, the project's session-start hook is missing or out of date: run
  `cerne hook install` on the default branch, commit `.claude/`, and start a
  new session. Documents already recorded as `unknown` stay so.

**Full changelog:** [v0.17.5...v0.17.6](https://github.com/henriquesakata/cerne/compare/v0.17.5...v0.17.6)

## [0.17.5] - 2026-12-07

### Fixed

- The rules an agent receives at session start now route a bug the human
  reports to `cerne bug new`, then to `cerne feature start` with no plan and
  a regression test that fails first. Before, the only route that fit a
  defect was the one for a non-feature task, so agents opened a work entry or
  a feature instead of a bug card.
  ([#339](https://github.com/henriquesakata/cerne/pull/339))

### Upgrading

Everything not listed here needs no action.

- **Update the binary.** Run `cerne update` in a project, or
  `brew upgrade henriquesakata/tap/cerne`, or run the install script again, or
  `go install github.com/henriquesakata/cerne/cmd/cerne@v0.17.5` (details in
  INSTALL.md, *Updating*). `cerne --version` then prints `cerne 0.17.5`. A
  `cerne ui` that is already open offers to restart into the new binary.
- **The session-start hook changed.** It renews on its own at the next agent
  session start, unless your git tracks it or you edited it: then run
  `cerne hook install`.

**Full changelog:** [v0.17.4...v0.17.5](https://github.com/henriquesakata/cerne/compare/v0.17.4...v0.17.5)

## [0.17.4] - 2026-12-07

### Added

- `cerne note harvest` brings the agent's local Claude Code memory into the
  project as notes, one item at a time. It lists each memory item with a
  proposal: `propose` for project and reference items, `stays local` for user
  and feedback ones, `machine-specific` when it cites a path of this machine,
  and `may contain a secret` (shown masked) on a credential-like line, and it
  names a similar active note when there is one. `--take <file>` registers one
  item as an active note, with the `note new` flags and its duplicate guard;
  `--leave <file>` remembers that the item stays local; `--from <folder>`
  reads another folder. From a worktree it reads the main checkout's memory.
  The memory folder is never changed, and no LLM is called. The Notes tab of
  `cerne ui` has the same flow.
  ([#324](https://github.com/henriquesakata/cerne/pull/324))
- `cerne note merge <id> <id> [...] --file body.md --reason "…"` replaces
  several active notes by one note you write, in one commit. The new note
  inherits the union of their tags, links, triggers and forbidden words, and
  the references and decisions that informed any old note now inform it. Each
  old note becomes superseded history pointing at it. The Notes tab of
  `cerne ui` has a merge flow.
  ([#320](https://github.com/henriquesakata/cerne/pull/320))
- `cerne note new --from-idea I-…` turns an active idea into a note in one
  commit: title, body and tags carry over (what you pass replaces them), the
  idea resolves pointing at the note, and its sources follow. The ideas panel
  of `cerne ui` has the same action.
  ([#316](https://github.com/henriquesakata/cerne/pull/316))
- Note deliveries are recorded. Every note handed to an agent (edit hook,
  shell hook, prompt reminder, `cerne context`) is appended to a log in the
  project cache, readable only by you. `cerne note list` and `cerne note show`
  (and their `--json`) print the count and the last delivery; `note show` and
  the note page in `cerne ui` also list deliveries per channel and the five
  most recent, with date, channel and target. A shell delivery records the
  note's own trigger, never the command line.
  ([#314](https://github.com/henriquesakata/cerne/pull/314),
  [#329](https://github.com/henriquesakata/cerne/pull/329),
  [#333](https://github.com/henriquesakata/cerne/pull/333))
- `cerne lint` warns `note-undelivered` about an active note, not marked
  durable, older than 30 days that no agent received in the last 30 days. The
  Notes tab of `cerne ui` filters the same set. Nothing changes state.
  ([#321](https://github.com/henriquesakata/cerne/pull/321))
- Review stamp on notes, runbooks and decisions: `keep` records the date and
  who reviewed (person or agent). `cerne runbook keep` is new, and
  `cerne note keep` renews the stamp on every call. `cerne show` prints
  `reviewed: <date> by person|agent (<actor>)` or `reviewed: never`, and
  `--json` carries `review`. The note, runbook and decision pages of
  `cerne ui` show the line with a review button. The new advisory lint rule
  `review-due` warns about an active note or runbook not reviewed in 180
  days, and about any note, runbook or decision whose content changed after
  its last review.
  ([#332](https://github.com/henriquesakata/cerne/pull/332))
- Initial interview. On a backend it creates, `cerne init` prints a first
  request for the agent, before the first feature: interview the human and
  record what agents must know as notes, decisions and references. The agent
  shows a table of what it will record and waits for the human's yes before
  writing. The interview opens the first steps of `cerne next` and the
  Dashboard, and the first note, decision or reference ticks it.
  `cerne guide "interview"` returns the protocol.
  ([#323](https://github.com/henriquesakata/cerne/pull/323),
  [#325](https://github.com/henriquesakata/cerne/pull/325))

### Changed

- An agent's session start fetches the backend in the background, and the
  search index now follows the clone after every refresh (a command's,
  `cerne ui`'s or the session start's). A note a teammate registered on
  another machine reaches the agent on its first prompt, in `cerne search`,
  `cerne ask` and the note hooks, with no `cerne pull` and no slower start.
  Before, the index moved only after a local write or `cerne pull`. The
  background fetch writes to `repo.refresh.log` in the project cache.
  ([#315](https://github.com/henriquesakata/cerne/pull/315))
- `cerne guide` ranks by how rare each term of the question is and by section
  length, instead of a raw term count, so a reworded question finds its entry.
  Every command now has its how, when and why in the guide, and no entry runs
  past the 1200-character cut.
  ([#336](https://github.com/henriquesakata/cerne/pull/336),
  [#337](https://github.com/henriquesakata/cerne/pull/337))
- The README is now an entry map (Learn, Do, Look up, Understand). Its long
  sections moved to `docs/tutorials/`, `docs/how-to/`, `docs/reference/` and
  `docs/explanation/`, one kind of page each; every moved heading stays in the
  README as a one-line link, so outside links keep working. Where each install
  method puts the binary and what `cerne update` does per method are in
  `docs/reference/install-methods.md`.
  ([#322](https://github.com/henriquesakata/cerne/pull/322),
  [#327](https://github.com/henriquesakata/cerne/pull/327),
  [#330](https://github.com/henriquesakata/cerne/pull/330))

### Fixed

- Every build and refresh of the search index runs under the backend lock and
  indexes up to the HEAD it reads. A refresh racing another process could
  stamp the index at a head whose changes it never indexed, and a teammate's
  entity stayed out of `cerne search` until the next `cerne pull`.
  ([#317](https://github.com/henriquesakata/cerne/pull/317),
  [#318](https://github.com/henriquesakata/cerne/pull/318))
- Promoting an idea, and the card made from an approved tracker issue, keep
  the whole title instead of cutting it at 80 characters.
  ([#326](https://github.com/henriquesakata/cerne/pull/326))
- The back link of the feature page in `cerne ui` returns to the page you came
  from and names it (`← Kanban`, `← Dashboard`, `← F-…`), instead of choosing
  by the card's state.
  ([#313](https://github.com/henriquesakata/cerne/pull/313))
- `cerne lint` and `cerne feature complete` agree on a result: a
  `(manual verification)` mark at the end of a multi-line criterion counts,
  and lint reports a missing `Bar:` line in the Gauntlet record of a feature
  still in development, as complete does. An epic criterion's children count
  when cited on any line of the criterion, in lint, `complete` and
  `approve --check`.
  ([#334](https://github.com/henriquesakata/cerne/pull/334),
  [#335](https://github.com/henriquesakata/cerne/pull/335))
- The help of `cerne reference new`, `link` and `list` lists research (`Q-`)
  among the `--informs` targets.
  ([#319](https://github.com/henriquesakata/cerne/pull/319))

### Known limitations

- `cerne note keep` also marks the note durable, so a reviewed note is out of
  the age warning of `review-due`; only the content-changed warning applies
  to it.
- `note-undelivered` stays silent until this machine's delivery log covers
  30 days, and the log starts with this release; `cerne lint` prints the days
  left.
- A whole build of the search index holds the backend lock while it runs
  (seconds on a large backend), so the project's other cerne commands wait
  during the first `cerne search` or `cerne ask` and during `cerne pull`.

### Upgrading

Everything not listed here needs no action.

- **Update the binary.** Run `cerne update` in a project, or
  `brew upgrade henriquesakata/tap/cerne`, or run the install script again, or
  `go install github.com/henriquesakata/cerne/cmd/cerne@v0.17.4` (details in
  INSTALL.md, *Updating*). `cerne --version` then prints `cerne 0.17.4`. A
  `cerne ui` that is already open offers to restart into the new binary.
- **No flood of `review-due` warnings.** A note or runbook never reviewed
  counts its 180 days from 2026-12-05, so existing content is not flagged by
  age right after the update.
- **The authoring guide changed.** It renews on its own at the next agent
  session start, unless your git tracks it or you edited it: then run
  `cerne skill install`.

**Full changelog:** [v0.17.3...v0.17.4](https://github.com/henriquesakata/cerne/compare/v0.17.3...v0.17.4)

## [0.17.3] - 2026-12-05

### Added

- Jira can approve specs. With `gates.approve = "tracker"` (project scope,
  set by a person) and `approved_statuses` on a `jira` record of
  `mirror.trackers` (status names, comma-separated, case ignored),
  `cerne mirror sync` approves a linked candidate whose issue reached one of
  those statuses. The approval is recorded as a human act, with the issue key,
  the status and who ran the sync. A card with an `approve --check`
  impediment stays a candidate, and the sync names the impediment. An issue
  already in an approval status arrives as a card, not an idea, and the
  mirror no longer moves such an issue back to the new category.
  `cerne show` prints `approved: in Jira (<key>, <status>)`, `cerne next`
  names the issue to move, and in `cerne ui` the Settings screen has the
  "By the tracker" value while the kanban card and the feature page show an
  "Approved in Jira" badge. An agent typing `cerne feature approve` is still
  refused. `cerne guide` covers the setup.
  ([#308](https://github.com/henriquesakata/cerne/pull/308))
- Under the same gate, an idea whose issue is later moved to an approval
  status in Jira becomes a card at the next `cerne mirror sync`
  (`promoted I-… to F-… from <url>`), which also tries to approve it. A title
  already taken by a live card leaves the idea active and names
  `cerne idea promote <id> --title "…"`. An idea a person handed back
  (unpromote, unlink, or rejecting the card) is promoted again only after its
  issue leaves the approval statuses and comes back.
  ([#309](https://github.com/henriquesakata/cerne/pull/309))
- Droid (Factory's agent CLI) as a project agent, like Cursor, Codex, Gemini
  and Copilot. `cerne hook install --provider droid` writes its hooks into
  `.factory/settings.json`, keeping the team's keys and hooks, and the cerne
  MCP server into `.factory/mcp.json`; `cerne skill install --provider droid`
  uses the `.agents/skills` copy Codex already reads, plus the `AGENTS.md`
  pointer. A `.factory/` folder marks a Droid project, and `cerne init` offers
  it when `droid` is on PATH. A Droid session runs as an agent, so the human
  gates refuse from it, and the work gate covers `Edit`, `Create` and
  `ApplyPatch`. A team `.factory/hooks.json` is left alone, with a note.
  `cerne harness` and the Harness screen list Droid's items with their fix
  commands, and `docs/provider-parity.md` has a Droid column.
  ([#310](https://github.com/henriquesakata/cerne/pull/310))
- `cerne harness`, its `--json` and the Harness screen list
  `codex: sandbox profile` for a project with Codex: `ok`, `divergent` or
  `missing`, with `cerne hook install --provider codex` as the fix. That
  install now adds the missing folders to an existing `cerne` profile and
  keeps the rest of the file; a folder already listed with another mode is
  named for a manual edit, never rewritten.
  ([#305](https://github.com/henriquesakata/cerne/pull/305))
- `cerne context <id>` closes the stage document with the line `cerne show`
  already prints for the card's other documents
  (`other documents: spec (61 lines) — cerne show F-… --doc <doc> | --all`),
  and `--json` carries `other_docs` (names and line counts, no bodies).
  ([#304](https://github.com/henriquesakata/cerne/pull/304))

### Fixed

- The session-start renewal, `cerne next` and `cerne update` no longer write
  the Codex sandbox block in `.codex/config.toml`. The agent can edit
  `.cernerc` from inside its sandbox, and a renewal would have opened
  whatever local repository it named. Only an explicit `cerne hook install`
  writes the block, as for Cursor.
  ([#301](https://github.com/henriquesakata/cerne/pull/301))
- The work binding after a shell command (cost ledger and card openers)
  counts only what the backend confirms happened: a `cerne work start` or
  `cerne feature new` inside a heredoc no longer binds, a refused
  `cerne feature start` no longer binds, and a run in another project (by
  `cd` or `--dir`) is refused. A truncated output (`| tail -1`) still binds.
  ([#306](https://github.com/henriquesakata/cerne/pull/306))
- `cerne cost --stamp` no longer erases prose from a `result.md` that quotes
  a nested code block holding a `## Custo` heading: code fences follow the
  CommonMark rule, the one the `## Entrega` stamp already used.
  ([#299](https://github.com/henriquesakata/cerne/pull/299))
- `cerne ui` sends `Cache-Control` (`no-cache` on the page, `immutable` on
  the hashed assets), so after an update the browser shows the new UI without
  a forced reload.
  ([#300](https://github.com/henriquesakata/cerne/pull/300))
- The `cursor: sandbox file` item of `cerne harness` no longer disappears
  when the user's `~/.cursor/sandbox.json` opens every folder the project
  needs; it shows `ok`.
  ([#307](https://github.com/henriquesakata/cerne/pull/307))
- The provider filter of the Harness screen is built from the inventory, so
  Copilot gets its chip.
  ([#310](https://github.com/henriquesakata/cerne/pull/310))
- An id too long for a file name is a 404 in the local API of `cerne ui`,
  not a 500 that showed the clone's path.
  ([#303](https://github.com/henriquesakata/cerne/pull/303))
- English output says "an erratum" for one correction; command and event
  names are unchanged. The plan and result guides link the spec as
  `./spec.md`, which resolves both in `.docs/` and in the backend.
  ([#302](https://github.com/henriquesakata/cerne/pull/302))

### Known limitations

- Droid support follows Factory's documentation and the tests, and has not
  yet been checked against a live Droid session: that a real session loads
  the hooks, and that `ApplyPatch` carries its patch where the work gate reads
  it. `docs/provider-parity.md` lists what Droid does in a degraded way
  (subagent start, compaction handoff, document author, wake).
- Approval by Jira is tested against a fake Jira; the check against a live
  Jira Cloud project is still pending.

### Upgrading

Everything not listed here needs no action.

- **Update the binary.** Run `cerne update` in a project, or
  `brew upgrade henriquesakata/tap/cerne`, or run the install script again, or
  `go install github.com/henriquesakata/cerne/cmd/cerne@v0.17.3` (details in
  INSTALL.md, *Updating*). `cerne --version` then prints `cerne 0.17.3`. A
  `cerne ui` that is already open offers to restart into the new binary; if
  its tab still shows the old screens, reload it once without cache (later
  updates no longer need that).
- **Update every clone before you turn on approval by Jira.** A cerne older
  than 0.17.3 reads `gates.approve = "tracker"` as `human`, and treats a
  `mirror.trackers` list with `approved_statuses` as unset, so its mirror
  stops for every tracker of the project.
- **Codex projects.** A renewal no longer writes the sandbox block. If
  `cerne harness` shows `codex: sandbox profile` as `missing` or
  `divergent`, run `cerne hook install --provider codex`.
- **The authoring guide changed.** It renews on its own at the next agent
  session start, unless your git tracks it or you edited it: then run
  `cerne skill install`.

**Full changelog:** [v0.17.2...v0.17.3](https://github.com/henriquesakata/cerne/compare/v0.17.2...v0.17.3)

## [0.17.2] - 2026-12-03

### Added

- Research as its own record (`Q-`). `cerne research new "<question>"`
  records what an agent looked up, in one commit: the body needs the Method,
  Findings and Gaps sections and is refused without them, showing the model.
  `--sources R-…` links the references that moved the conclusion (each gains
  the research in its `informs`), and `--follows Q-…:complements|confirms|contradicts`
  ties it to an earlier research, which stays untouched. A similar earlier
  question is only a warning. `cerne research list` and `cerne show Q-…` read
  them; search, `ask`, `brief`, the graph and `[[Q-…]]` links know them; MCP
  clients get a `research_new` tool; and the stop-check reminds an agent that
  searched the web to record what it found.
  ([#285](https://github.com/henriquesakata/cerne/pull/285))
- A Research screen in `cerne ui`, under Knowledge: the list, each research
  with its sources, and the chain between research.
  ([#287](https://github.com/henriquesakata/cerne/pull/287))
- Glossary terms. A note with the `glossary` component is a term of the
  project's language: `--gist` is its definition and `--forbid` the words the
  project does not use for it (`cerne note new … --forbid`,
  `cerne note forbid N-… [--clear]`, or the editor on the note page of
  `cerne ui`). The advisory `forbidden-term` lint rule names a live document
  that uses a forbidden word outside code, with the right term and its note;
  `cerne context` brings the glossary terms of a task.
  ([#286](https://github.com/henriquesakata/cerne/pull/286))
- A backend on a host that requires signed commits or forbids pushing to
  `main` (GitHub rulesets, GH013). `git.commit_as = "user"` makes cerne commit
  as your git `user.name`/`user.email` and sign the way your git config says;
  `git.backend_branch` picks the branch cerne clones and pushes. Both are in
  `cerne settings` and the Settings screen, and `cerne init --commit-as user
  --backend-branch <branch>` sets them on a new project. The default is
  unchanged. `cerne guide "signed commits"` explains the setup and how to
  re-sign an existing backend.
  ([#294](https://github.com/henriquesakata/cerne/pull/294))
- A backend push refused by a repository rule of the host (GitHub, GitLab,
  Gitea/Forgejo) now ends with a hint naming `cerne guide "signed commits"` and
  the `git.commit_as` / `git.backend_branch` settings. The guide has one entry
  per kind of refusal: a signature or committer-email refusal needs only
  `git.commit_as`; a refusal to push or create the branch also needs
  `git.backend_branch`.
  ([#296](https://github.com/henriquesakata/cerne/pull/296),
  [#297](https://github.com/henriquesakata/cerne/pull/297))
- The result of an implemented feature can be fixed in place: `cerne pull`
  writes its `result.md` into `.docs/` (spec and plan stay out), and
  `cerne push --reason "<why>"` records the edit as an amend.
  ([#291](https://github.com/henriquesakata/cerne/pull/291))

### Changed

- A delivery in more than one PR keeps every PR. `cerne feature deliver`
  (and `complete --commit/--mr`) adds the link instead of replacing it;
  `--replace` swaps it. `show`, the result's delivery block, `CONTEXT.md` and
  the feature page list all of them, and accept on merge waits until every
  recorded PR is merged.
  ([#295](https://github.com/henriquesakata/cerne/pull/295))
- `cerne init` in a git repository pins `docs.lock` to the default branch
  (`pin_branch` plus `autocommit_lock = true`), so parallel worktrees no longer
  conflict on it. `pin_branch` is a setting now
  (`cerne settings set pin_branch <branch> --scope project`, or the Settings
  screen), and `cerne next` suggests it to every unpinned project with a
  remote.
  ([#281](https://github.com/henriquesakata/cerne/pull/281),
  [#292](https://github.com/henriquesakata/cerne/pull/292))
- Answering an open clarification of an approved spec with one of the options
  the marker listed keeps the approval. Any other answer or edit still makes it
  stale. The feature page of `cerne ui` answers through the same path and shows
  whether the approval was kept.
  ([#293](https://github.com/henriquesakata/cerne/pull/293))
- A line of the result's Acceptance that cites one criterion and carries
  `(manual verification)` (`(verificação manual)` in pt-BR) dispenses that
  criterion from `criterion-without-test`, like the same mark in the spec.
  ([#289](https://github.com/henriquesakata/cerne/pull/289))
- In a knowledge project, the session-start rules leave out the feature,
  approval and Gauntlet items and point to notes and references instead.
  ([#280](https://github.com/henriquesakata/cerne/pull/280),
  [#282](https://github.com/henriquesakata/cerne/pull/282))

### Fixed

- The session-start renewal no longer rewrites a managed hook or skill that
  the project's git tracks: the notice names it, with `cerne hook install` or
  `cerne skill install` to renew it on purpose.
  ([#279](https://github.com/henriquesakata/cerne/pull/279))
- `ref-to-superseded` and `stale-decision` match names on Unicode word
  boundaries: a superseded title that starts or ends in an accented letter
  ("Área") is found, "você" no longer matches inside "vocês", and a title
  ending in a symbol ("C++") is found before a space or a period.
  ([#288](https://github.com/henriquesakata/cerne/pull/288))
- A note that records a learning of a concluded feature (written after it
  closed, or cited in its result's learnings) is no longer a `stale-note`, and
  `cerne feature learnings` counts a cited note as triaged.
  ([#290](https://github.com/henriquesakata/cerne/pull/290))
- The session-start rule says `--on-behalf` / `--origin agent` apply only to
  card creations (`feature`, `bug`, `epic`, `task new`); `work start` and
  `work handoff` take neither.
  ([#278](https://github.com/henriquesakata/cerne/pull/278))

### Upgrading

Everything not listed here needs no action.

- **Update the binary.** Run `cerne update` in a project, or
  `brew upgrade henriquesakata/tap/cerne`, or run the install script again, or
  `go install github.com/henriquesakata/cerne/cmd/cerne@v0.17.2` (details in
  INSTALL.md, *Updating*). `cerne --version` then prints `cerne 0.17.2`. A
  `cerne ui` that is already open offers to restart into the new binary.
- **Update every clone that delivers features.** A cerne older than 0.17.2
  shows only the last PR of a delivery in more than one PR.
- **The authoring guide and the session-start rules changed.** They renew on
  their own at the next agent session start, unless your git tracks them or
  you edited them: then run `cerne skill install` and `cerne hook install`.
- **Pin `docs.lock` on existing projects.** `cerne next` suggests
  `cerne settings set pin_branch <branch> --scope project`; new projects
  get it from `cerne init`.

**Full changelog:** [v0.17.1...v0.17.2](https://github.com/henriquesakata/cerne/compare/v0.17.1...v0.17.2)

## [0.17.1] - 2026-12-01

### Added

- `cerne import` brings in a project's `docs/superpowers/`: the spec and plan
  of the same topic become one feature, with its state read from the plan's
  checkboxes (no plan: `candidate`; all checked: `implemented`; some:
  `in_development`; none: `approved`). `runbooks/*.md` become runbooks; older
  versions of a topic and other files are counted in the summary and left
  out. No model involved.
  ([#270](https://github.com/henriquesakata/cerne/pull/270))
- A project that uses the Superpowers plugin: the work-gate hook denies a
  new spec or plan file under `docs/superpowers/specs/` or
  `docs/superpowers/plans/` and points the agent to `cerne feature new`,
  `cerne idea new` or the feature's `plan.md`. Existing files stay editable.
  ([#267](https://github.com/henriquesakata/cerne/pull/267))
- `cerne skill install --superpowers` installs two optional skills,
  `cerne-brainstorming` and `cerne-writing-plans`. They are adapted from
  obra/superpowers v7.0.2 (MIT, with the `LICENSE` in each folder). In a cerne
  project they stand in for `superpowers:brainstorming` and
  `superpowers:writing-plans`:
  - The design ends as a feature spec, an idea or nothing.
  - The human's `cerne feature approve` is the gate.
  - The plan goes into the feature's `plan.md`.

  The choice is saved in `.cernerc` (`[skills] superpowers`), so renewals keep
  both skills only in that project. `--superpowers=false` deletes both
  skills and the choice.
  ([#271](https://github.com/henriquesakata/cerne/pull/271))
- The `skills.superpowers` setting turns the optional `cerne-brainstorming`
  and `cerne-writing-plans` skills on and off from the Settings screen of
  `cerne ui` (Integrations) or `cerne settings`, off by default. Turning it on
  installs both skills; turning it off deletes their folders only, and the
  next skill renewal on another clone deletes them there too. A folder that
  cannot be deleted keeps the choice on and is named in the refusal. With
  the automatic refresh on, the session start syncs both skills with the
  committed choice.
  ([#275](https://github.com/henriquesakata/cerne/pull/275))
- `cerne hook install` and `cerne pull` write three git hooks, `post-merge`,
  `post-checkout` and `post-rewrite`, that sync `cerne-brainstorming` and
  `cerne-writing-plans` with the committed `skills.superpowers` while
  `git pull`, `git pull --rebase` or `git checkout` runs, so on another clone
  the first agent session after the pull already lists the right skills. They
  touch only those two folders, follow `hooks.auto_refresh`, never fail git,
  and append below a marker to a hook already in the slot. Under
  `core.hooksPath` cerne writes nothing and prints the line to add,
  `cerne skill sync-optional`.
  ([#276](https://github.com/henriquesakata/cerne/pull/276))
- `cerne lint` and `cerne next` now read the project's instruction files
  (`AGENTS.md`, `CLAUDE.md`, `GEMINI.md`, `.github/copilot-instructions.md`):
  `instruction-broken-path` names a cited local path that does not exist, and
  `instruction-file-lagging` names a secondary instruction file with its own
  content that fell 200 commits or more behind another one. Both are advisory.
  ([#268](https://github.com/henriquesakata/cerne/pull/268))

### Changed

- The Backlog tab of `cerne ui` is now called Brainstorming, in both
  languages, along with the texts that point to it. The kanban column of
  candidates keeps the name Backlog, and the `#/backlog` route is unchanged.
  ([#272](https://github.com/henriquesakata/cerne/pull/272))

### Fixed

- `cerne import` of `docs/superpowers/` pairs a plan whose `**Spec:**` line
  cites the spec with a markdown reference link (`[text][spec]`, with the
  `[spec]: ../specs/….md` definition anywhere in the file) with that spec,
  instead of making the plan a feature of its own.
  ([#274](https://github.com/henriquesakata/cerne/pull/274))

### Upgrading

Everything not listed here needs no action.

- **Update the binary.** Run `cerne update` in a project, or
  `brew upgrade henriquesakata/tap/cerne`, or run the install script again, or
  `go install github.com/henriquesakata/cerne/cmd/cerne@v0.17.1` (details in
  INSTALL.md, *Updating*). `cerne --version` then prints `cerne 0.17.1`. A
  `cerne ui` that is already open offers to restart into the new binary.
- **The authoring guide changed.** It renews on its own at the next agent
  session start when nobody edited it; if you did, run `cerne skill install`.
- **Three new git hooks.** The next `cerne pull` or `cerne hook install` adds
  `post-merge`, `post-checkout` and `post-rewrite` to `.git/hooks`. A hook
  you already have in one of those slots is kept, with cerne's lines added
  below a marker. With `core.hooksPath` set, add the line cerne prints.
- **Projects that use Superpowers.** An agent can no longer create a new
  spec or plan under `docs/superpowers/specs/` or `docs/superpowers/plans/`;
  it is sent to `cerne feature new` instead. Bring the existing ones in with
  `cerne import`, and turn on `skills.superpowers` for the adapted skills.
- **The Backlog tab is now Brainstorming.** Links to `#/backlog` still work.

**Full changelog:** [v0.17.0...v0.17.1](https://github.com/henriquesakata/cerne/compare/v0.17.0...v0.17.1)

## [0.17.0] - 2026-11-30

### Highlights

- **A project that only keeps knowledge.** `cerne init --knowledge` starts a
  project whose first steps are notes, references and questions. An MCP
  client with no shell can now write notes, references and runbooks by the
  same rules as the CLI, and read the tag vocabulary before it tags.
  ([#249](https://github.com/henriquesakata/cerne/pull/249),
  [#250](https://github.com/henriquesakata/cerne/pull/250),
  [#255](https://github.com/henriquesakata/cerne/pull/255),
  [#257](https://github.com/henriquesakata/cerne/pull/257))
- **`cerne ask` reads long sources whole.** Answers cite whole passages
  instead of a short snippet, and with semantic search on, a local Ollama
  model finds a source by meaning, in another language too. `cerne ask --warm`
  fills the vector cache in one go. `cerne reference new --url … --fetch`
  registers a page or a GitHub README from its URL.
  ([#251](https://github.com/henriquesakata/cerne/pull/251),
  [#253](https://github.com/henriquesakata/cerne/pull/253),
  [#256](https://github.com/henriquesakata/cerne/pull/256),
  [#260](https://github.com/henriquesakata/cerne/pull/260),
  [#262](https://github.com/henriquesakata/cerne/pull/262))
- **How long the agent really worked.** `cerne cost` measures active time
  per card, split by phase and by activity, with the time spent waiting on a
  person left out.
  ([#247](https://github.com/henriquesakata/cerne/pull/247))
- **Cursor on its own.** cerne's hooks and skills work in Cursor with no
  `.claude/` folder, sessions keep their identity and resume after a
  compaction, `cerne harness` audits `.cursor/`, and the Backlog chat reads
  images on `cursor-cli`.
  ([#242](https://github.com/henriquesakata/cerne/pull/242),
  [#243](https://github.com/henriquesakata/cerne/pull/243),
  [#244](https://github.com/henriquesakata/cerne/pull/244),
  [#245](https://github.com/henriquesakata/cerne/pull/245))

### Added

- Knowledge projects. `cerne init --knowledge` sets `project.knowledge`, and
  the end of `cerne init`, `cerne next` and the Dashboard then show first
  steps for notes, references and `cerne ask` instead of the feature steps.
  The steps are checked off from the project's own note and reference events.
  It hides no feature, gate or kanban.
  ([#249](https://github.com/henriquesakata/cerne/pull/249))
- MCP write tools. `cerne mcp` serves `note_new`, `note_supersede`,
  `reference_new` and `runbook_new` after the reading tools. Each one runs the
  CLI command of the same name and returns its output, created id included;
  a refusal (a duplicate, a near component, an unknown id) is a tool error
  and writes nothing. No tool passes `--force`, and none touches a feature,
  epic, task, bug or decision. `cerne mcp --read-only` serves the reading
  tools only, and the Codex chat turn uses it.
  ([#250](https://github.com/henriquesakata/cerne/pull/250))
- `cerne note supersede <id> --reason … [--title …]` with a body (`--file`
  or stdin) creates the successor and supersedes the old note by it in one
  commit. The successor inherits the facets, components, informs and when.
  ([#250](https://github.com/henriquesakata/cerne/pull/250))
- The MCP `tags` tool lists the components in use and the closed set of
  facets, and `cerne tags --json` now carries the facets too. A `note_new` or
  `reference_new` with no tag says so and points to the tool.
  ([#257](https://github.com/henriquesakata/cerne/pull/257))
- `cerne reference new --url <url> --fetch` (and `fetch` on the MCP
  `reference_new`) downloads the page and records its text as the body, under
  a line with the origin and the date; a GitHub repository's root gives its
  README, and the title defaults to the page's `<title>`. A video URL is
  refused: register it from a transcript with `--file`. `--fetch` is the only
  flag that makes `reference new` request anything, and the Backlog chat does
  not offer it.
  ([#253](https://github.com/henriquesakata/cerne/pull/253))
- `cerne ask` answers from whole passages. The index keeps a long document
  as overlapping passages of about 300 words, and an answer carries up to
  three of them per source.
  ([#251](https://github.com/henriquesakata/cerne/pull/251))
- Semantic search in `cerne ask`, off by default. With `ask.semantic` on and
  `ask.embed_model` set (for example `bge-m3`, pulled with `ollama pull`),
  `ask` merges the keyword order with the order of a local Ollama model's
  embeddings, so a question in one language finds a source in another. The
  text goes only to `ask.embed_url` (`http://localhost:11434` by default),
  which a project file cannot set. The vectors stay in this machine's cache,
  and only `ask` computes them; when the model cannot be reached, `ask` falls
  back to keywords and says so in one line. All three keys are human-only.
  ([#251](https://github.com/henriquesakata/cerne/pull/251))
- `cerne ask --warm` embeds every passage still without a vector, with no
  question, in batches sized by the measured speed of the model, and prints
  one progress line per batch. Ctrl-C stops between batches, and the next run
  picks up where it stopped. When a plain `ask` runs out of time, its warning
  names `--warm`.
  ([#256](https://github.com/henriquesakata/cerne/pull/256),
  [#260](https://github.com/henriquesakata/cerne/pull/260),
  [#262](https://github.com/henriquesakata/cerne/pull/262))
- An epic criterion that cites its children with `[[F-NNNN]]` counts as
  tested when every cited child is implemented or done with all of its
  criteria marked. `cerne feature approve --check` warns about an epic
  criterion that cites no child and is not marked for manual verification.
  ([#258](https://github.com/henriquesakata/cerne/pull/258))
- Active time in `cerne cost`. For each card, the time the agent worked,
  measured from the pauses in its transcripts: a pause that ends at a prompt
  or at the answer to a question, and anything past 30 minutes of any pause,
  count as waiting. The time is split by phase (spec, plan, implementation,
  review) and by activity (research, writing, code, test and build,
  delegation, reply), with the wall clock across sessions, subagents and
  waiting shown apart. It is in the `Time:` block of `cerne cost` (text and
  `--json`), the `## Custo` stamp, the project view and the Costs screen.
  Older stamps read *not measured*, never zero.
  ([#247](https://github.com/henriquesakata/cerne/pull/247))
- Cursor:
  - The Backlog chat accepts images on `cursor-cli`, passed with `--image`;
    the chat's sandbox is unchanged.
    ([#242](https://github.com/henriquesakata/cerne/pull/242))
  - A Cursor session has its own identity in the War Room, the channel,
    work and handoffs, and in doc attribution. After a compaction, the next
    tool call gets the open work or handoff back, once.
    ([#243](https://github.com/henriquesakata/cerne/pull/243))
  - `cerne hook install --provider cursor` installs the full hook set in
    `.cursor/hooks.json` and the `cerne-authoring` and `cerne-self-learning`
    skills in `.cursor/skills/`, with no `.claude/` folder needed. When
    Cursor also runs the `.claude` hooks, each hook runs once.
    ([#245](https://github.com/henriquesakata/cerne/pull/245))
  - `cerne harness` lists Cursor among the readers of the shared files and
    reports `.cursor/` hooks, rules and skills as ok, divergent or missing,
    with the command that fixes each one.
    ([#244](https://github.com/henriquesakata/cerne/pull/244))

### Changed

- `cerne mcp` is no longer read-only: it serves the four write tools unless
  started with `--read-only`. Copilot's `.mcp.json` lists the new tools, and
  the next `cerne hook install` widens an older entry.
  ([#250](https://github.com/henriquesakata/cerne/pull/250))
- The duplicate-note refusal now teaches `cerne note supersede` with a body
  instead of `note retire`.
  ([#250](https://github.com/henriquesakata/cerne/pull/250))
- Refusals sent to an MCP client name only what an MCP client can do: no
  `--force` and no `retire`. The CLI text is unchanged.
  ([#255](https://github.com/henriquesakata/cerne/pull/255))

### Fixed

- War Room: recovering a room's facilitation goes through the human gate
  again. `cerne room facilitator reset` writes the new capability itself, and
  the running `cerne ui` accepts it with no restart; the ui API no longer has
  a reset route, which any local process could call with no Origin to take
  the facilitation from the human and close the room. The command drops its
  `--port` flag, since it no longer talks to the ui.
  ([#246](https://github.com/henriquesakata/cerne/pull/246))
- The agent hook no longer binds a session to a card because a command
  quoted `cerne feature start`, `work start` or `handoff take` in its text:
  only a cerne command that actually runs counts, `cerne.exe` included.
  ([#248](https://github.com/henriquesakata/cerne/pull/248))
- An `[ESCLARECER: …]` option that holds a wiki-link (`[[F-0123]]` or
  `[[F-0123|text]]`) no longer closes the marker, and the pipe inside the
  link no longer splits the option, in the CLI and in the UI.
  ([#259](https://github.com/henriquesakata/cerne/pull/259))

### Upgrading

Everything not listed here needs no action.

- **Update the binary.** Run `cerne update` in a project, or
  `brew upgrade henriquesakata/tap/cerne`, or run the install script again, or
  `go install github.com/henriquesakata/cerne/cmd/cerne@v0.17.0` (details in
  INSTALL.md, *Updating*). `cerne --version` then prints `cerne 0.17.0`. A
  `cerne ui` that is already open offers to restart into the new binary.
- **The authoring guide changed.** It renews on its own at the next agent
  session start when nobody edited it; if you did, run `cerne skill install`.
  On Cursor, run `cerne hook install --provider cursor` to get the full hook
  set and the skills in `.cursor/skills/`.
- **MCP clients can now write.** A client configured with `cerne mcp` gets
  the note, reference and runbook write tools. To keep it read-only, add
  `--read-only` to its command.
- **`cerne room facilitator reset` has no `--port`.** Drop the flag from
  scripts that pass it.
- **Semantic search is opt-in.** Pull an embedding model (`ollama pull
  bge-m3`), set `ask.embed_model` and turn `ask.semantic` on in Settings or
  `cerne settings set`, then run `cerne ask --warm` once.

### Known limitations

- Semantic search needs a local Ollama, and embedding many sources on a
  CPU-only machine is slow the first time.
- `cerne cost` does not sum active time on an epic, the UI does not show
  seconds, and time waiting on a permission prompt counts as active.
- Images in the Backlog chat do not work on `gemini-cli` or the remote
  `cerne serve`.
- `cerne ui` trusts the `Origin` header as the page's proof, so a local
  process that forges it still passes.

**Full changelog:** [v0.16.0...v0.17.0](https://github.com/henriquesakata/cerne/compare/v0.16.0...v0.17.0)

## [0.16.0] - 2026-11-26

### Highlights

- **Acceptance by risk.** With `[gates] accept = "risk"`, a delivery that
  touches no sensitive path or facet, won its Gauntlet and has a test for
  every criterion is accepted on its own at `cerne feature complete`; every
  other card waits for the human merge and shows why. The gate learns from
  the owner: one click says whether a delivery needed you, and cerne proposes
  looser or tighter lists from those answers. The approval and acceptance
  gates are now on the Settings screen.
  ([#222](https://github.com/henriquesakata/cerne/pull/222),
  [#228](https://github.com/henriquesakata/cerne/pull/228),
  [#229](https://github.com/henriquesakata/cerne/pull/229),
  [#236](https://github.com/henriquesakata/cerne/pull/236))
- **A War Room you can leave, watch and close together.** Participants leave
  explicitly or just observe, the roster shows who is listening right now, and
  anyone can write a shared minutes draft that the facilitator closes the room
  with. Room credentials no longer travel on the command line.
  ([#213](https://github.com/henriquesakata/cerne/pull/213),
  [#214](https://github.com/henriquesakata/cerne/pull/214),
  [#215](https://github.com/henriquesakata/cerne/pull/215),
  [#216](https://github.com/henriquesakata/cerne/pull/216),
  [#217](https://github.com/henriquesakata/cerne/pull/217),
  [#218](https://github.com/henriquesakata/cerne/pull/218))
- **Images in the Backlog chat.** Paste, drop or pick a screenshot and the
  agent reads it in that turn and the next ones, on Claude Code, Codex and
  Copilot CLIs and on an Anthropic or OpenAI API key.
  ([#235](https://github.com/henriquesakata/cerne/pull/235),
  [#237](https://github.com/henriquesakata/cerne/pull/237))
- **The agent hears when you move its card.** When a human approves,
  accepts, rejects, reverts or supersedes a card, every agent session that
  worked on it sees the new state at its next turn, without asking.
  ([#187](https://github.com/henriquesakata/cerne/pull/187))
- **More places to run cerne.** Windows gets a Scoop bucket, updated by each
  stable release, and `cerne hook install --provider cursor` sets up Cursor's
  sandbox and MCP files on the first try.
  ([#202](https://github.com/henriquesakata/cerne/pull/202),
  [#220](https://github.com/henriquesakata/cerne/pull/220),
  [#221](https://github.com/henriquesakata/cerne/pull/221))

### Added

- Card notices. When a human approves, accepts, rejects, reverts or
  supersedes a card, every session on this machine that worked on it gets a
  notice, the same line `cerne feature wait` prints. The session sees it once,
  at its next session start, prompt or tool call; the actor's own session is
  skipped, and a notice older than 24 hours is dropped.
  ([#187](https://github.com/henriquesakata/cerne/pull/187))
- `cerne reference check [R-…]` requests each current external reference and
  records the date, the HTTP status and a hash of the visible text: ok,
  changed, gone or transient. `cerne reference keep R-…` confirms a changed
  source still holds. `cerne lint` flags a gone source as `reference-gone`,
  reading only the recorded check: lint, pull and push never touch the
  network.
  ([#184](https://github.com/henriquesakata/cerne/pull/184))
- Archived copies of public sources. With the human-only setting
  `references.archive` on (off by default), `cerne reference new` and
  `cerne reference archive [R-…] [--dry-run]` keep the link of a dated Wayback
  Machine copy, the capture nearest the day the reference was registered. Only
  the URL is sent, and never for an internal or private host, a URL with
  credentials or a secret, a webhook or a page an anonymous request cannot
  read. `--no-archive` and `reference archive --opt-out` keep a URL out.
  `cerne show`, `reference list`, `reference check` and `reference-gone` carry
  the copy's link.
  ([#186](https://github.com/henriquesakata/cerne/pull/186))
- `cerne links suggest | pending | accept | reject`: the configured LLM
  suggests the relations a document mentions in prose without a link, each
  with a literal excerpt, and a person accepts or rejects each one. An
  accepted relation becomes a link in the graph, in `cerne context` and in
  `cerne lint`. It spends tokens, so the project owner turns it on
  (`links.suggest`, human-only, off by default), and it shows an estimate
  before it sends anything.
  ([#191](https://github.com/henriquesakata/cerne/pull/191),
  [#192](https://github.com/henriquesakata/cerne/pull/192))
- `cerne import --agent --ingest` keeps an imported entity only with a
  literal excerpt of its source as evidence; the rest is left out and listed
  with the reason, and `cerne show` prints the excerpt.
  ([#183](https://github.com/henriquesakata/cerne/pull/183))

- Acceptance by risk. With `[gates] accept = "risk"`, `cerne feature complete`
  accepts a delivery on its own only when no changed file matches
  `gates.risk_human_paths`, the card carries no facet of
  `gates.risk_human_facets`, its last Gauntlet round is a win against a bar
  that is not exempt, and every numbered criterion has a marked test. A card
  with no facet, or a diff that cannot be read, does not pass. The accepted
  card goes to done in the same commit, marked "Accepted as low risk" with the
  measurements; a held card prints one line per failed condition, keeps those
  lines as a badge on the kanban and its page, and waits for the merge as
  under `accept = "merge"`. Both lists are human-only settings.
  ([#228](https://github.com/henriquesakata/cerne/pull/228),
  [#236](https://github.com/henriquesakata/cerne/pull/236))
- The risk gate learns from the owner.
  `cerne feature feedback <id> --should-have-asked | --not-needed` (and the
  same buttons on the feature page) records whether a delivery needed you;
  *should have asked* adds the folders and facets you name to the lists at
  once. For the first `gates.risk_calibration` deliveries (20 by default, 0
  turns it off) every delivery is held and the merged card asks "Did this
  delivery need you?", listed by `cerne next` under RISK CALIBRATION. After
  `gates.risk_relax_after` (3) *not needed* answers on one pattern, or a fix or
  revert of a low-risk card, `cerne next` shows a proposal under GATE
  PROPOSALS, applied or dismissed in Settings.
  `cerne feature set <id> --accept-mode human|auto|gate` pins one card. Every
  one of these writes is the owner's.
  ([#229](https://github.com/henriquesakata/cerne/pull/229))
- `gates.approve` (`human` | `auto`) and `gates.accept` (`human` | `merge` |
  `risk` | `auto`) are on the Settings screen and in `cerne settings set`,
  human-only. A card that an agent approved under `approve = "auto"`, or that
  reached done under `accept = "auto"`, is marked: `cerne show` says
  `approved: automatically (no human act)`, and the kanban and the feature page
  show "Approved/Accepted without human review".
  ([#222](https://github.com/henriquesakata/cerne/pull/222))
- War Room: `cerne room leave <room>` revokes your session and keeps the
  history, and a room you have not joined opens in the UI as "Observing";
  joining is only needed to post. The roster shows who is listening and when
  each participant was last active, and `cerne room list` prints
  `<N> participants (<L> listening)`.
  ([#214](https://github.com/henriquesakata/cerne/pull/214),
  [#216](https://github.com/henriquesakata/cerne/pull/216))
- War Room shared minutes: `cerne room minutes draft <room> --minutes …`
  saves a draft any participant or the facilitator can update,
  `cerne room minutes show <room> --draft` prints it, and
  `cerne room close <room> --use-draft` closes with it. The UI shows the open
  proposals and decision requests to everyone, the latest draft with its
  author, and lets the facilitator close with it in one click.
  ([#218](https://github.com/henriquesakata/cerne/pull/218))
- War Room CLI: `cerne room say` reads the message from stdin (`-`) or
  `--file`; `room read` and `room watch` show local `HH:MM` times and the
  facilitation events; `cerne room watch --once --settle <duration>` (default
  `1.5s`) gathers a whole burst of messages before it exits.
  ([#213](https://github.com/henriquesakata/cerne/pull/213),
  [#217](https://github.com/henriquesakata/cerne/pull/217))
- `cerne room facilitator reset <room>` gives the facilitator role back when
  its browser lost it, so the room can still be closed. The UI asks before it
  hands the facilitation to someone else.
  ([#212](https://github.com/henriquesakata/cerne/pull/212))
- Images in the Backlog chat: paste, drop on the panel or pick a file (PNG,
  JPEG, WebP or GIF, 10 MB each, 5 per message). The agent sees them in that
  turn and the following ones of the conversation. They stay in the project's
  local cache, never in the backend or `.docs/`, and go away with the
  conversation. Works on `claude-cli`, `codex-cli`, `copilot-cli` and byo-key
  Anthropic and OpenAI; other modes disable the button and say why.
  ([#235](https://github.com/henriquesakata/cerne/pull/235),
  [#237](https://github.com/henriquesakata/cerne/pull/237))
- Cursor: `cerne hook install --provider cursor` adds cerne's cache folders to
  `.cursor/sandbox.json` and the `cerne mcp` server to `.cursor/mcp.json`,
  keeping your own keys; with `--network` it allows only the remote backend's
  host. A file it cannot merge is left alone, with the block to add by hand.
  A clone or sync blocked by Cursor's sandbox now says so and names the fix,
  and `cerne harness` lists Cursor's MCP servers.
  ([#220](https://github.com/henriquesakata/cerne/pull/220))
- Cursor: a document written from a Cursor agent records `cursor` and its
  model as the author (never a guessed model), and Cursor sessions show in
  the Agents panel.
  ([#221](https://github.com/henriquesakata/cerne/pull/221))
- `cerne idea promote <id>` takes `--facet`, `--component` and
  `--capability`, so the card is classified in the same command.
  ([#206](https://github.com/henriquesakata/cerne/pull/206))
- `cerne idea unpromote <I-id>` (and "Undo" in the UI) undoes a promotion:
  it rejects the candidate the promote created and returns the idea to active.
  A mirrored issue stays open.
  ([#207](https://github.com/henriquesakata/cerne/pull/207))
- `--capability` on `cerne feature|epic|task new` links the capability in the
  same commit, and `cerne feature capability` takes a comma-separated batch.
  ([#219](https://github.com/henriquesakata/cerne/pull/219))
- Clarifications can carry the author's proposed answers: the recommended one
  first with a badge, "Other answer" last, in the UI and in
  `cerne clarify list`/`answer --pick`. `cerne lint` warns when a question
  marks more than one answer as recommended.
  ([#223](https://github.com/henriquesakata/cerne/pull/223))
- `cerne feature set <id> --origin human|agent [--on-behalf "<quote>"]`
  corrects who a card came from, as a human act, recorded as its own event.
  ([#226](https://github.com/henriquesakata/cerne/pull/226))
- Windows: a Scoop manifest in the `henriquesakata/scoop-bucket` bucket
  (`scoop bucket add henriquesakata https://github.com/henriquesakata/scoop-bucket`,
  `scoop install henriquesakata/cerne`), updated by each stable release.
  `cerne update` leaves a Scoop install to `scoop update cerne`.
  ([#202](https://github.com/henriquesakata/cerne/pull/202))
- INSTALL.md shows how to turn on shell completion in bash, zsh, fish and
  PowerShell, writing only inside your home.
  ([#198](https://github.com/henriquesakata/cerne/pull/198))

### Changed

- In an agent's shell (`CERNE_ACTOR=agent`), `cerne feature|bug|epic|task new`
  asks where the card came from: `--on-behalf "<the human's words>"` when a
  person asked for it, or `--origin agent` when the idea is the agent's. The
  demo, the import, the UI and the Backlog chat create cards as before.
  ([#227](https://github.com/henriquesakata/cerne/pull/227))
- `cerne idea promote` from the CLI refuses to create a card with no tag, or
  with no capability in a project that has a capability taxonomy, and names
  the flags that fix it; `--allow-incomplete` creates it anyway. The UI keeps
  its behavior.
  ([#206](https://github.com/henriquesakata/cerne/pull/206))
- `CERNE_LLM_API_KEY` is read only for Anthropic, and only for an `sk-ant-`
  key (any value with a custom `base_url`). The `openai` provider reads only
  `OPENAI_API_KEY`.
  ([#239](https://github.com/henriquesakata/cerne/pull/239))
- `cerne ui` refuses a write that does not come from its own page (no
  `Origin`, or another host's): a local script can no longer approve, accept,
  report a bug as a human or change a human-only setting through it. The UI
  and the `cerne` commands that talk to a running panel are unaffected.
  ([#234](https://github.com/henriquesakata/cerne/pull/234))
- War Room credentials stay off the command line. In an agent session,
  `cerne room join` stores the session (0600, in the cache) and `say`,
  `watch`, `propose` and `request-decision` find it, by `--nick` when you
  joined more than one; elsewhere use `CERNE_ROOM_SESSION` and
  `CERNE_ROOM_FACILITATOR`. The printed examples and the guide carry no token.
  ([#215](https://github.com/henriquesakata/cerne/pull/215))
- `cerne next` shows at most 5 findings per lint rule; `--all` shows every
  one, and `--json` is never capped.
  ([#219](https://github.com/henriquesakata/cerne/pull/219))
- Every `claude -p` call cerne makes skips Claude Code's session-title
  request, which resent the whole prompt: a `claude-cli` call costs about half
  the tokens it did.
  ([#188](https://github.com/henriquesakata/cerne/pull/188))
- Refusals and next steps point to the file you edit,
  `.docs/current/features/<id>-<slug>/<doc>`, between `cerne pull` and
  `cerne push`, instead of a path inside the backend.
  ([#197](https://github.com/henriquesakata/cerne/pull/197))
- A repeated `cerne feature accept` on a done card exits 0 with
  "already done; nothing changed".
  ([#195](https://github.com/henriquesakata/cerne/pull/195))

### Fixed

- With `mirror.close_on = "merge"`, accepting a card no longer closes its
  GitHub, GitLab or Gitea issue before the PR merges: the issue gets the
  `cerne:done` label and closes on the first mirror round after the merge. The
  accept warning says whether the PR is still open or was closed without merge.
  ([#210](https://github.com/henriquesakata/cerne/pull/210))
- Undoing an idea's promotion through `cerne idea unlink` or a reject no longer
  leaves the card driving the mirrored issue, or closes it.
  ([#207](https://github.com/henriquesakata/cerne/pull/207))
- The commit hooks read the project and branch of the tree that commits: in a
  linked worktree they no longer follow the main checkout's `.cernerc`, so
  `mirror.close_on = "merge"` writes `Closes:` as it should.
  ([#209](https://github.com/henriquesakata/cerne/pull/209))
- `cerne search` snippets no longer quote the frontmatter and the template's
  HTML comments.
  ([#199](https://github.com/henriquesakata/cerne/pull/199))
- A `<!--` quoted inside code in a spec or result no longer hides the rest of
  the document: the `Barra:` line, the `## Gauntlet` section and the cost stamp
  read right.
  ([#203](https://github.com/henriquesakata/cerne/pull/203),
  [#205](https://github.com/henriquesakata/cerne/pull/205))
- `cerne import --agent` leaves out the files cerne itself installs (the guide
  copies, the hooks, the learned skills and cerne's block in `AGENTS.md` and
  `GEMINI.md`).
  ([#190](https://github.com/henriquesakata/cerne/pull/190))
- `cerne accept queue` prints English in every project, in text and in
  `--json`.
  ([#196](https://github.com/henriquesakata/cerne/pull/196))
- An unknown facet is refused in English with the valid list, and an unknown
  capability points to `cerne capability list --tree`.
  ([#208](https://github.com/henriquesakata/cerne/pull/208),
  [#211](https://github.com/henriquesakata/cerne/pull/211))
- Under `accept = "auto"`, `cerne feature complete` stamps the cost on the
  card it carries to done, instead of warning with a command that cannot work.
  ([#231](https://github.com/henriquesakata/cerne/pull/231))
- A provider is never handed another vendor's API key: an `sk-ant-` key in
  `CERNE_LLM_API_KEY` no longer reaches `api.openai.com`, and Settings no
  longer reports it as the OpenAI key.
  ([#238](https://github.com/henriquesakata/cerne/pull/238))
- The clarification popover takes its name from the question and closes with
  Esc.
  ([#232](https://github.com/henriquesakata/cerne/pull/232))
- `docs/first-week.md` and the README Quickstart match what the release prints
  and asks, including which `.claude/` files to commit.
  ([#194](https://github.com/henriquesakata/cerne/pull/194))

### Upgrading

Everything not listed here needs no action.

- **Update the binary.** Run `cerne update` in a project, or
  `brew upgrade henriquesakata/tap/cerne`, or run the install script again, or
  `go install github.com/henriquesakata/cerne/cmd/cerne@v0.16.0` (details in
  INSTALL.md, *Updating*). `cerne --version` then prints `cerne 0.16.0`. A
  `cerne ui` that is already open offers to restart into the new binary.
- **Hooks and the authoring guide changed.** They renew on their own at the
  next agent session start when nobody edited them; if you did, run
  `cerne hook install` and `cerne skill install`. On Cursor, run
  `cerne hook install --provider cursor` (add `--network` for a remote
  backend) to get the sandbox and MCP files.
- **Agents creating cards pass an origin.** Scripts or agents that run
  `cerne feature|bug|epic|task new` with `CERNE_ACTOR=agent` add
  `--on-behalf "<quote>"` or `--origin agent`.
- **`cerne idea promote` needs the tags.** Pass `--facet`/`--component` (and
  `--capability` when the project has a taxonomy), or `--allow-incomplete`.
- **OpenAI key.** If your OpenAI key is in `CERNE_LLM_API_KEY`, move it to
  `OPENAI_API_KEY`; the error and Settings say so until you do.
- **Scripts that write through `cerne ui`.** A `curl` to its API without the
  page's `Origin` now gets 403; use the `cerne` commands instead.
- **`cerne accept queue --json`.** The Gauntlet outcome is `win`, `loss`,
  `tie` or `exempt`, and an absent field reads `not reported`.
- **Git submodules.** A submodule with no `.cernerc` of its own no longer
  borrows the superproject's project in the commit hooks; they do nothing
  there.
- **Acceptance by risk is opt-in.** Set `gates.accept` to `risk` in Settings ›
  Process or `cerne settings set`. For the first 20 deliveries
  (`gates.risk_calibration`) it holds every card and asks you to answer.

### Known limitations

- `cerne ui` trusts the `Origin` header as the page's proof, so a local
  process that forges it still passes; the facilitator reset route still
  accepts a write with no `Origin`, because `cerne room facilitator reset`
  calls it without one.
- The stored War Room session guards against accidental exposure (process
  list, shell history, transcripts), not against another process of the same
  user reading the cache.
- Images in the Backlog chat do not work on `cursor-cli`, `gemini-cli` or the
  remote `cerne serve`.
- Going back to an older binary while a War Room is open turns the sessions
  revoked by `cerne room leave` valid again.

**Full changelog:** [v0.15.2...v0.16.0](https://github.com/henriquesakata/cerne/compare/v0.15.2...v0.16.0)

## [0.15.2] - 2026-11-22

### Added

- Accept on merge. With `[gates] accept = "merge"` in `.cernerc` and a
  `[delivery] forge`, the human's merge of a card's delivery PR into the
  default branch accepts the card, for features, tasks and bugs.
  `cerne feature accept --merged [<id>]` asks the forge about each implemented
  card's PR and moves the merged ones to done; a card whose PR is still open,
  was closed without merge, was merged into another branch or belongs to
  another repository stays in Ready, with one line saying why. An agent may run
  `--merged`; a plain `accept` stays human. `cerne feature wait <id> --for done`
  records the merge as soon as it lands. Under this gate `cerne next` shows
  `WAITING FOR THE MERGE`, the shell hook refuses an agent's `gh pr merge`,
  `glab mr merge`, `tea pulls merge` and the merge API calls, and `cerne show`
  and the feature page say "Accepted on merge · PR #N". Works with GitHub,
  GitLab and Gitea.
  ([#172](https://github.com/henriquesakata/cerne/pull/172))
- `cerne feature revert` also steps back after the delivery: from Ready to In
  development (the delivery was rejected, or a bug turned up) and from Done to
  Ready (an acceptance is undone). The reason is required and the human gate
  applies; spec, plan, result and delivery links stay, and the next `complete`
  runs every gate again. On the kanban you can drag a card from Done to Ready
  or from Ready to In development, and the drop asks for the reason. A card
  accepted on merge and then reverted is not accepted again from the same
  merge.
  ([#176](https://github.com/henriquesakata/cerne/pull/176))
- A channel message for an idle Claude Code session wakes it, through Claude
  Code's cross-session messaging, when the session's last permission mode is
  `default`, `acceptEdits`, `auto` or `dontAsk`. A human's message counts for
  the sessions it names by work or by card. cerne never reads or sends the
  messaging token and never wakes a session in `bypassPermissions` or `plan`
  mode; when it does not wake a session, the channel screen says why. Codex now
  gets the channel and the prompt notes on every prompt.
  ([#177](https://github.com/henriquesakata/cerne/pull/177))
- The project channel screen keeps the composer at the bottom while only the
  messages scroll, follows new messages while you are at the end, and shows
  when each message was sent and when each target answered.
  ([#166](https://github.com/henriquesakata/cerne/pull/166))
- The UI shows dates and times in your computer's locale and time zone, no
  longer in the PT/EN switch's locale. Settings › Interface › *Date and time*
  picks another format or zone for this browser.
  ([#171](https://github.com/henriquesakata/cerne/pull/171))

### Changed

- An addressed channel message shows once per turn, not at every tool call,
  and a human's message reads as a report from its sender, with the date, the
  time and how to reply.
  ([#167](https://github.com/henriquesakata/cerne/pull/167))
- The **Update** button of `cerne ui` asks before it updates, and both update
  notices offer **Later**. Nothing is stored: the button stays in the bar.
  ([#168](https://github.com/henriquesakata/cerne/pull/168))
- The feature page: the action that moves the card forward is the one filled
  button, the side rail stays in view, and done, rejected and superseded cards
  are read-only. Secondary text meets the WCAG AA contrast and links use the
  theme's colour. The document starts higher, prose lines stop near 72
  characters, and the Agents panel, Backlinks and the delivery pendings start
  collapsed to one line. Complete and Accept ask for a second click, the page
  opens on the stage's document, and an unsaved draft survives a tab switch or
  a push underneath.
  ([#170](https://github.com/henriquesakata/cerne/pull/170),
  [#173](https://github.com/henriquesakata/cerne/pull/173),
  [#174](https://github.com/henriquesakata/cerne/pull/174),
  [#178](https://github.com/henriquesakata/cerne/pull/178),
  [#179](https://github.com/henriquesakata/cerne/pull/179))
- `cerne feature complete` on a card with no delivery link lists
  `cerne feature deliver <id> --mr <url>` before the accept, and the warning
  for an unbound cost says how a session binds.
  ([#175](https://github.com/henriquesakata/cerne/pull/175))

### Fixed

- `cerne feature wait` wakes only on a channel message the session has not
  seen yet. Since 0.15.1 an unanswered message woke it again every time the
  wait was run.
  ([#164](https://github.com/henriquesakata/cerne/pull/164))
- **Update** and **Restart the panel** in `cerne ui` no longer leave the panel
  hung on its own backend lock, with port 7717 taken until `kill -9`. A second
  Ctrl+C or SIGTERM now ends a panel that is still starting.
  ([#165](https://github.com/henriquesakata/cerne/pull/165))
- With six or more `cerne ui` tabs open, the board no longer freezes after a
  change: the tabs share one live connection.
  ([#169](https://github.com/henriquesakata/cerne/pull/169))
- A session's cost binds when `cerne feature start` runs behind `rtk proxy`,
  `rtk`, `time`, `nice`, `command` or `env`.
  ([#175](https://github.com/henriquesakata/cerne/pull/175))
- At phone width the `cerne ui` top bar wraps instead of overlapping itself
  and pushing its controls off the screen.
  ([#180](https://github.com/henriquesakata/cerne/pull/180))

### Upgrading

Everything not listed here needs no action.

- **Update the binary.** Run `cerne update` in a project, or
  `brew upgrade henriquesakata/tap/cerne`, or run the install script again, or
  `go install github.com/henriquesakata/cerne/cmd/cerne@v0.15.2` (details in
  INSTALL.md, *Updating*). `cerne --version` then prints `cerne 0.15.2`. A
  `cerne ui` that is already open offers to restart into the new binary.
- **Hooks and the authoring guide changed.** They renew on their own at the
  next agent session start when nobody edited them; if you did, run
  `cerne hook install` and `cerne skill install`. On Codex,
  `cerne hook install --provider codex` brings the channel on every prompt.
- **Accept on merge is opt-in.** Add `accept = "merge"` under `[gates]` in
  `.cernerc`; it is not on the Settings screen yet.
- **Dates and times may look different.** They follow your computer's locale
  and time zone now; Settings › Interface › *Date and time* changes that.

### Known limitations

- The merge guard sees only merges an agent runs through the shell: a merge by
  `git push`, a raw HTTP call or a tool outside the shell passes. The agent and
  the human share one forge login, so the guard stops the configured agent but
  does not prove who merged.
- Waking an idle session works only on Claude Code, and not on Windows.

**Full changelog:** [v0.15.1...v0.15.2](https://github.com/henriquesakata/cerne/compare/v0.15.1...v0.15.2)

## [0.15.1] - 2026-11-21

### Fixed

- The Vault screen has a real structure: group headings with their counts,
  one line per document with the full title on hover, a filter that stays at
  the top of the tree, a heading on the empty state, and a tree and side rail
  that no longer slide under the top bar.
  ([#154](https://github.com/henriquesakata/cerne/pull/154))
- With the mirror on and no tracker set, the Mirror tab says the mirror needs
  a tracker and links to Settings › Integrations. Before, it only said no card
  was published yet.
  ([#156](https://github.com/henriquesakata/cerne/pull/156))
- Ideas imported from a tracker, and cards linked to an issue, show a badge
  with the tracker and the issue number ("GitHub issue #4"). On Work › Ideas
  the badge links to the issue; on the Backlog and kanban cards it is a label,
  since the whole card is already a link.
  ([#157](https://github.com/henriquesakata/cerne/pull/157))
- The `component-note-only` finding of `cerne lint` names each active note
  that shares no component with any feature, with the `cerne note retag` that
  clears it, instead of charging each component. The reserved markers
  `golden-path`, `convention` and `ata` no longer count as a note's subject,
  and `component-single-use` no longer suggests renaming them.
  ([#158](https://github.com/henriquesakata/cerne/pull/158))
- The feature page gives every button and select one style: *Set epic*,
  *Run roast*, *Run plan roast* and the title pencil no longer fall back to the
  browser's default look. The Agents panel is a section like Backlinks, and on
  a phone a code block no longer makes the page wider than the screen.
  ([#160](https://github.com/henriquesakata/cerne/pull/160))
- `cerne feature wait` also ends when the project channel has a message for
  the session that nobody answered yet, such as one sent from the card's page.
  It exits 4 with the message, how to answer it and the wait to run again, so
  an idle agent waiting in the background wakes up for it. A state that was
  reached still wins, and the check needs `CERNE_SESSION`.
  ([#161](https://github.com/henriquesakata/cerne/pull/161))

### Upgrading

Everything not listed here needs no action.

- **Update the binary.** Run `cerne update` in a project, or
  `brew upgrade henriquesakata/tap/cerne`, or run the install script again, or
  `go install github.com/henriquesakata/cerne/cmd/cerne@v0.15.1` (details in
  INSTALL.md, *Updating*). `cerne --version` then prints `cerne 0.15.1`. A
  `cerne ui` that is already open offers to restart into the new binary.
- **The authoring guide teaches exit 4 of `cerne feature wait`.** It renews on
  its own at the next agent session start when nobody edited it; if you did,
  run `cerne skill install`.

**Full changelog:** [v0.15.0...v0.15.1](https://github.com/henriquesakata/cerne/compare/v0.15.0...v0.15.1)

## [0.15.0] - 2026-11-20

### Highlights

- **Mirror cards to the tracker your team already uses.** A human publishes a
  card to GitHub, GitLab, Gitea, Jira or Trello with a public title and
  summary. The issue then follows the card's state, issues opened outside come
  back as ideas, and the delivery commit cites the issue. The Mirror tab shows
  what is mirrored and what drifted. Off by default.
  ([#78](https://github.com/henriquesakata/cerne/pull/78),
  [#80](https://github.com/henriquesakata/cerne/pull/80),
  [#81](https://github.com/henriquesakata/cerne/pull/81),
  [#82](https://github.com/henriquesakata/cerne/pull/82),
  [#84](https://github.com/henriquesakata/cerne/pull/84),
  [#99](https://github.com/henriquesakata/cerne/pull/99))
- **One command to update, and the project follows.** `cerne update` updates
  the binary the way you installed it and renews the project's hooks and
  authoring guide. From then on, an agent's session start renews the managed
  files nobody edited, and `cerne ui` shows an Update button and restarts into
  the new binary without losing its projects.
  ([#127](https://github.com/henriquesakata/cerne/pull/127),
  [#139](https://github.com/henriquesakata/cerne/pull/139),
  [#132](https://github.com/henriquesakata/cerne/pull/132),
  [#134](https://github.com/henriquesakata/cerne/pull/134))
- **An agent starts a task with what it needs.** `cerne context <id>` hands
  over the task's document, its epic and the notes and decisions linked to it,
  within a size budget, from the CLI or the MCP server. `.docs/CONTEXT.md` now
  holds only what is live and stays under 16 KB.
  ([#138](https://github.com/henriquesakata/cerne/pull/138),
  [#150](https://github.com/henriquesakata/cerne/pull/150),
  [#151](https://github.com/henriquesakata/cerne/pull/151))
- **Notes show up when they matter.** A note can name the files and shell
  commands it is about, and the agent gets it, with a one-line gist, when it
  edits one of those files or runs one of those commands, on every agent cerne
  installs.
  ([#88](https://github.com/henriquesakata/cerne/pull/88),
  [#90](https://github.com/henriquesakata/cerne/pull/90))
- **More ways to get cerne.** Claude Code installs it from cerne's own plugin
  marketplace, the `cerne mcp` server is listed in the official MCP Registry
  with an MCP Bundle in every release, and outside a cerne project the server
  answers with the guide instead of failing.
  ([#77](https://github.com/henriquesakata/cerne/pull/77),
  [#76](https://github.com/henriquesakata/cerne/pull/76),
  [#79](https://github.com/henriquesakata/cerne/pull/79))

### Added

- Issue mirror on GitHub. A human publishes a card with
  `cerne feature mirror <id> --title <public title> --summary <public summary>`;
  only that public text, the card id and its state leave the backend. The issue
  then follows the card's state on every transition: open with a
  `cerne:<state>` label, closed as completed on accept, closed as not planned on
  reject and supersede. A failed or slow tracker never blocks the transition: it
  prints one warning line, and `cerne mirror sync` reapplies the state. The sync
  also imports outside issues as ideas, and promoting one hands its issue to the
  card. With the mirror on, `prepare-commit-msg` adds `Refs:` (or `Closes:` with
  `mirror.close_on = "merge"`) for the cards a commit cites in its `Cerne:`
  trailers. Off by default; `mirror.enabled` and `mirror.trackers` are
  human-only, and a tracker `label` in cerne's own `cerne:` namespace is
  refused.
  ([#78](https://github.com/henriquesakata/cerne/pull/78),
  [#111](https://github.com/henriquesakata/cerne/pull/111))
- GitLab issue mirror. `kind = "gitlab"` in `mirror.trackers` mirrors cards
  into the issues of a GitLab project, on gitlab.com or self-hosted, with
  subgroups in the `url` (`https://<host>/<group>/<subgroup>/<project>`). It
  talks through `glab` and its `glab auth login`; no token goes into
  `.cernerc`. GitLab has no "not planned" close reason, so a rejected or
  superseded card closes its issue with the `cerne:rejected` or
  `cerne:superseded` label. Needs GitLab 12.3 or newer (`add_labels` and
  `remove_labels`).
  ([#80](https://github.com/henriquesakata/cerne/pull/80))
- Gitea issue mirror. A `mirror.trackers` record with `kind = "gitea"` and an
  `https://<host>/<owner>/<repo>` URL mirrors cards as issues on that Gitea
  repository, with the login `git credential fill` holds for the host: it
  travels only in the `Authorization` header, and a redirect is never
  followed. Gitea has no close reason, so a rejected or superseded card's
  issue closes with its `cerne:rejected` or `cerne:superseded` label, created
  when the repository lacks it. An IP address or `localhost` host is refused.
  ([#81](https://github.com/henriquesakata/cerne/pull/81))
- Trello board mirror. A `mirror.trackers` record with `kind = "trello"` and
  an `https://trello.com/b/<boardId>/<slug>` URL mirrors cards as cards on that
  board. A card sits in the list of its state (`Candidate`, `Approved`,
  `In development`, `Ready`, `Done`); a list the board lacks, or one a third
  party renamed or archived, is created at the end of the board, never twice.
  Rejected and superseded archive the card where it is, with one comment giving
  the reason; done stays visible in `Done`. `cerne mirror sync` imports the
  open cards outside `Done` as ideas. Trello reads no keyword in a commit, so
  the trailer is always `Refs: https://trello.com/c/<shortLink>`. The login is
  what `git credential fill` holds for `api.trello.com`, the API key as the
  username and the token as the password (store it with
  `git credential approve`); it travels only in the `Authorization` header, and
  a redirect is never followed.
  ([#84](https://github.com/henriquesakata/cerne/pull/84))
- Jira issue mirror. A `mirror.trackers` record with `kind = "jira"` and an
  `https://<site>/browse/<KEY>` URL mirrors cards as issues of that Jira
  project, on Jira Cloud or Data Center (a context path such as
  `/jira/browse/<KEY>` too). The login is the one `git credential fill` holds
  for the site: on Cloud the account e-mail and an API token, on Data Center a
  personal access token. It travels only in the `Authorization` header, and a
  redirect is never followed. The issue moves through the project's own
  workflow by status category (To Do, In Progress, Done), with no status names
  to configure; when no transition reaches the category, the issue gets a
  `cerne:<state>` label and the transition prints a warning. A rejected or
  superseded card's issue resolves as `Won't Do` when the project has it,
  otherwise as `Done` with its `cerne:<state>` label. The commit trailer is
  `Refs: <KEY>-<n>`, and `mirror.close_on = "merge"` changes nothing on Jira.
  An IP address or `localhost` host is refused.
  ([#82](https://github.com/henriquesakata/cerne/pull/82),
  [#112](https://github.com/henriquesakata/cerne/pull/112))
- Mirror tab in the UI, read-only. It lists, per tracker, the cards a human
  mirrored (state, issue link) and the ideas `cerne mirror sync` imported.
  **Check now** asks each tracker only for its open issues and marks each card
  up to date, drifted (closed on one side only) or not checked, with the
  reason; opening the tab calls no tracker. Each card expands to the commits
  whose `Cerne:` trailer cites it, from the local git. `cerne mirror sync` now
  keeps the time and per-tracker counts of its last run in the local cache,
  shown as "last sync on this computer". Both say when a tracker's list of open
  issues stopped at 100.
  ([#99](https://github.com/henriquesakata/cerne/pull/99),
  [#116](https://github.com/henriquesakata/cerne/pull/116))
- Settings › Integrations shows `delivery.forge`, `delivery.commit_url`,
  `delivery.pr_url`, `mirror.enabled`, `mirror.trackers` and
  `mirror.close_on`. The existing `[delivery]` block is read and written as it
  is. `mirror.trackers` is a list of trackers, edited as a table in the UI and
  as JSON in `cerne settings set`. `cerne guide` answers, for each tracker, the
  shape of its address and which credential it reads.
  ([#78](https://github.com/henriquesakata/cerne/pull/78),
  [#114](https://github.com/henriquesakata/cerne/pull/114))
- `cerne update`: one command, run inside a project, updates the binary and
  the project's cerne files. The binary goes to the latest release the way it
  was installed: through `brew upgrade henriquesakata/tap/cerne` under
  Homebrew; otherwise it downloads the release file, checks it against
  `SHA256SUMS` and swaps the executable in place, keeping the old one when the
  check or the swap fails. A local build, a `go install`, a folder you cannot
  write or an agent session leave the binary alone and print the command to
  run. Then the new binary renews the hooks and the authoring guide of the
  agents already connected, like `cerne hook install` plus
  `cerne skill install`. It ends with one line per part (binary, hooks, guide)
  and exits non-zero when a part was not done. `cerne update --check` lists
  what is out of date without writing or using the network.
  ([#127](https://github.com/henriquesakata/cerne/pull/127))
- The project's hooks and authoring guide renew by themselves. At an agent's
  session start and in `cerne next`, cerne renews every connected agent whose
  managed files all match what some earlier release wrote, and says so in one
  line. An agent with a file you edited, or one a newer cerne wrote, is left
  untouched, and the notice names the files. Each file is replaced through a
  temporary file, so a hook script that is running keeps its old content.
  ([#139](https://github.com/henriquesakata/cerne/pull/139),
  [#141](https://github.com/henriquesakata/cerne/pull/141))
- `cerne ui` shows **Update to X.Y.Z** when a newer release exists, and one
  click updates cerne the way `cerne update` does. A binary the panel cannot
  replace (a local build, `go install`, a folder it cannot write) shows
  **X.Y.Z available** with the command to run instead. The panel asks GitHub
  for the latest release when it starts and every 24 hours while it is open;
  the host setting `ui.update_check` turns that off.
  ([#134](https://github.com/henriquesakata/cerne/pull/134))
- `cerne ui` notices when the cerne on disk is a different build from the one
  running (every 30 seconds, without the network), shows both versions and
  **Restart the panel**, and comes back on the same port with every registered
  project; open tabs reload where they were. A `cerne ui` started from the new
  binary restarts the panel instead of asking you to stop it.
  ([#132](https://github.com/henriquesakata/cerne/pull/132))
- `cerne context <id> [--budget N] [--json]` gives an agent what it needs to
  start a task: the task's current document whole, its epic, and around it, in
  order, the notes and decisions linked to the task, the notes whose triggers
  or cited files match a file the spec or plan names, the notes that share a
  component, and a few more from search. Linked notes and decisions come with
  their body, the rest as id, title and gist. Past the budget the outer rings
  leave first and the last line counts what left; the document is never cut.
  It reads only the local clone and index. The MCP server offers the same as
  the `context` tool, and `cerne feature start`, `cerne work start --ref` and
  `cerne handoff take` end with the index of those notes and the command.
  ([#150](https://github.com/henriquesakata/cerne/pull/150),
  [#151](https://github.com/henriquesakata/cerne/pull/151))
- `cerne note link` and `cerne decision link <id> --informs <ids>
  [--unlink <ids>]` (also `cerne decision new --informs`) link a note or a
  decision to the work it informs; `cerne show` on a decision lists it.
  `cerne lint` reports, as advice, a note no task can reach
  (`note-unreachable`).
  ([#150](https://github.com/henriquesakata/cerne/pull/150),
  [#151](https://github.com/henriquesakata/cerne/pull/151))
- Components as a shared vocabulary. `cerne tags` lists the components in use
  with a count per kind of entity; `cerne tags rename <from> <to>` renames one
  on every entity in a single commit (`--dry-run` shows the change first, and
  renaming onto a name in use merges the two); `--component a,b` on
  `note list`, `decision list` and `reference list` ranks the entries that
  carry any of them. `cerne lint` flags, as advice, a component used once,
  names that share a root and components only notes use.
  ([#138](https://github.com/henriquesakata/cerne/pull/138),
  [#144](https://github.com/henriquesakata/cerne/pull/144))
- `retag` works on entities in any state, and `cerne idea retag` and
  `cerne pending retag` are new.
  ([#135](https://github.com/henriquesakata/cerne/pull/135))
- A note can say when it shows up: `cerne note new --when 'edit:<glob>'` or
  `--when 'bash:<command>'`, and `cerne note when <id> <trigger>...` to replace
  them (`--clear` removes them). When an agent edits a matching file or runs a
  matching command, it gets up to three matching notes per event, each once per
  session: before the tool on Claude Code and Codex, after it on Cursor, Gemini
  and Copilot, where the block says the command already ran.
  ([#88](https://github.com/henriquesakata/cerne/pull/88))
- `cerne note new --gist "<one line>"` and `cerne note gist <id> "<one line>"`
  (or `--clear`) give a note a summary of at most 160 characters. It is
  printed under the note's title in the edit and command blocks, and by
  `cerne show`.
  ([#90](https://github.com/henriquesakata/cerne/pull/90))
- `cerne feature wait <id> --for <state> [--timeout 24h] [--interval 30s]`:
  an agent leaves it running in the background at a human gate and is woken
  when the human approves or accepts. It refreshes the backend clone without
  touching `.docs/` or `docs.lock`, and exits 0 when the state is reached (an
  approval gone stale does not count), 2 when the state can no longer be
  reached and 3 on timeout. The gate messages teach it to agents whose harness
  wakes them when a background command ends.
  ([#93](https://github.com/henriquesakata/cerne/pull/93))
- The feature page has an **Agents** panel with the sessions that opened the
  card or wrote its spec, plan or result, each with its folder, branch, PR and
  last activity (read from the transcript's metadata, never from the
  conversation), and a chat that sends a message only to the sessions you pick,
  through the project channel.
  ([#149](https://github.com/henriquesakata/cerne/pull/149))
- A **Vault** screen (`#/vault`): every project document in a tree, the open
  one with clickable `[[ID]]` links, its outline and its backlinks. A live
  document can be edited in place beside a preview, with `[[` completing
  entity ids; saving commits and pushes as you and never overwrites a change
  another agent made in the meantime. Concluded documents stay read-only.
  ([#95](https://github.com/henriquesakata/cerne/pull/95),
  [#100](https://github.com/henriquesakata/cerne/pull/100))
- Criteria tied to tests. A test with the comment `F-NNNN crit. N` (`T-NNNN`
  for a task; for a bug, its id alone on the regression test) proves that
  criterion. `cerne lint` reports `criterion-without-test` and
  `orphan-criterion-test`, and `cerne feature complete` refuses while either
  stands. cerne reads the marks and never runs the tests. It applies only to
  work started from 2026-11-21; `test_roots` and `test_patterns` in `.cernerc`
  say where the tests are, and the setting `lint.criterion_tests` turns it off.
  ([#124](https://github.com/henriquesakata/cerne/pull/124))
- Each release ships `cerne_<tag>.mcpb`, an MCP Bundle of the read-only
  `cerne mcp` server with the binaries for every platform, and the
  `server.json` that lists it in the official MCP Registry as
  `io.github.henriquesakata/cerne`. A client that installs MCP Bundles asks
  for the project folder and starts the server on it.
  ([#76](https://github.com/henriquesakata/cerne/pull/76))
- Claude Code can install cerne from the repository's own plugin marketplace:
  `/plugin marketplace add henriquesakata/cerne`, then
  `/plugin install cerne@cerne`. The plugin brings the authoring skills, the
  hooks and the MCP server that `cerne init` sets up for Claude Code; a hook
  the project already has takes precedence, and every hook stays quiet outside
  a cerne project. The plugin does not install the binary: its session start
  says how.
  ([#77](https://github.com/henriquesakata/cerne/pull/77))
- First use. `cerne init` ends with three first steps, the agents it connected
  and one line to connect the others; the per-file detail moved behind
  `--verbose`. `cerne next` and the dashboard show a first-steps checklist
  until the first accept. `cerne import` ends with what came in and what to do
  next, and `--delivered-state implemented|done` says where delivered features
  land (default `implemented`). A first-week guide, `docs/first-week.md`, is
  linked from the README, and `cerne guide` now answers what cerne is and what
  to do after installing.
  ([#83](https://github.com/henriquesakata/cerne/pull/83),
  [#104](https://github.com/henriquesakata/cerne/pull/104),
  [#105](https://github.com/henriquesakata/cerne/pull/105),
  [#106](https://github.com/henriquesakata/cerne/pull/106),
  [#107](https://github.com/henriquesakata/cerne/pull/107),
  [#108](https://github.com/henriquesakata/cerne/pull/108),
  [#109](https://github.com/henriquesakata/cerne/pull/109))
- `cerne hook install --provider codex` writes a `cerne` sandbox profile into
  `.codex/config.toml` with cerne's cache and local backend folders, and says
  how to trust the project; `cerne init` shows a Connect step for an agent CLI
  it detects. `--network` adds network access to that profile, never by
  default, and the two errors a cut network causes inside Codex say so.
  ([#128](https://github.com/henriquesakata/cerne/pull/128),
  [#140](https://github.com/henriquesakata/cerne/pull/140))
- cerne has a mark, a cross-section of a tree trunk: the `cerne ui` tab icon,
  the README header and the dashboard's top bar.
  ([#91](https://github.com/henriquesakata/cerne/pull/91),
  [#92](https://github.com/henriquesakata/cerne/pull/92),
  [#94](https://github.com/henriquesakata/cerne/pull/94))

### Changed

- `.docs/CONTEXT.md` lists only live work: live features, epics with a live
  child, active decisions and runbooks, and work in progress. Concluded
  features, notes and references become counts with the command that lists
  them, and the file stays within 16 KB, saying how many features it left out.
  ([#138](https://github.com/henriquesakata/cerne/pull/138))
- A new component name close to an existing one (the same root, or a few
  letters apart) is refused with the existing name; `--force` writes it.
  ([#138](https://github.com/henriquesakata/cerne/pull/138))
- `cerne feature amend --doc spec|plan` refuses a card another session is
  working on, listing those works and what the amend would cause; `--force`
  writes anyway and records that it did.
  ([#148](https://github.com/henriquesakata/cerne/pull/148))
- `cerne pull` merges your edit and the remote one line by line when both
  changed the same document. Only overlapping lines keep yours and put theirs
  in `.docs/.conflicts/`, and `cerne push` refuses that document until you
  delete the copy (or pass `--force`).
  ([#110](https://github.com/henriquesakata/cerne/pull/110))
- `cerne work done` on a work that is already done exits 0 and changes
  nothing.
  ([#137](https://github.com/henriquesakata/cerne/pull/137))
- Outside a cerne project, `cerne mcp` serves only the `guide` tool and says
  the folder is not a cerne project, instead of exiting with an error.
  ([#79](https://github.com/henriquesakata/cerne/pull/79))
- `cerne savings` and the UI call the number what it measures, the reduction
  of the corpus the agent searches, not context savings, and show the size of
  `CONTEXT.md`.
  ([#138](https://github.com/henriquesakata/cerne/pull/138),
  [#147](https://github.com/henriquesakata/cerne/pull/147))
- The authoring guide and the session-start rules name sections and forms in
  the project's documentation language. The guide asks the agent to read the
  code a request touches before writing the spec, asks for EARS-style
  criteria, and explains when knowledge is a note and when it is a reference.
  ([#129](https://github.com/henriquesakata/cerne/pull/129),
  [#133](https://github.com/henriquesakata/cerne/pull/133),
  [#136](https://github.com/henriquesakata/cerne/pull/136),
  [#146](https://github.com/henriquesakata/cerne/pull/146))
- The Backlog chat asks one question per turn, and a message sent while the
  agent works waits in a queue instead of being blocked. The candidates column
  and the conversations rail collapse, and the browser remembers it.
  ([#121](https://github.com/henriquesakata/cerne/pull/121))
- On the feature page, the **Actions** card holds only the transition
  buttons; whether the card can be approved moved to an **Approval** card
  below it.
  ([#130](https://github.com/henriquesakata/cerne/pull/130))
- A human-only switch in Settings asks before it moves away from its default:
  turning the mirror on now asks, as turning the Gauntlet off already did.
  ([#78](https://github.com/henriquesakata/cerne/pull/78))
- The README lists what cerne does not do.
  ([#75](https://github.com/henriquesakata/cerne/pull/75))

### Fixed

- `cerne ui` answers only requests whose Host is a loopback address, for
  reads as well as writes, and a write that sends an Origin must name that same
  host. A web page that rebinds its domain to 127.0.0.1 can no longer read or
  change your documents through the panel.
  ([#115](https://github.com/henriquesakata/cerne/pull/115),
  [#119](https://github.com/henriquesakata/cerne/pull/119))
- An entity id with an encoded `../` (`%2F`) could write or delete files
  outside the backend's content folder through the local server, and
  `cerne serve` accepted a project id that cloned into and read from a folder
  outside the cache. Both are refused.
  ([#115](https://github.com/henriquesakata/cerne/pull/115),
  [#120](https://github.com/henriquesakata/cerne/pull/120))
- A Claude Code shell (`CLAUDECODE=1`) and a Codex shell (`CODEX_THREAD_ID`)
  count as agents at the human gates, so an agent can no longer approve or
  accept on a machine without cerne's hooks. The refusal says how a human in
  that shell gets through.
  ([#87](https://github.com/henriquesakata/cerne/pull/87),
  [#125](https://github.com/henriquesakata/cerne/pull/125))
- The Backlog chat's agent can no longer reach a lifecycle command through a
  hidden alias or a flag placed before the verb, and the texts agents read name
  `supersede`, not its old alias.
  ([#96](https://github.com/henriquesakata/cerne/pull/96),
  [#97](https://github.com/henriquesakata/cerne/pull/97),
  [#98](https://github.com/henriquesakata/cerne/pull/98))
- Calls to `gh` and `glab` always name the host, so `GH_HOST`, `GITLAB_HOST`
  or the repository of the working directory no longer send them to another
  server, and the runbook preflight no longer hands your other token variables
  to `glab`.
  ([#86](https://github.com/henriquesakata/cerne/pull/86),
  [#89](https://github.com/henriquesakata/cerne/pull/89))
- A push after a pull conflict no longer erases the other author's edit, and a
  markdown file in a hidden folder under `.docs/` (`.obsidian/`, `.trash/`) no
  longer traps `cerne push` in a push and pull loop.
  ([#110](https://github.com/henriquesakata/cerne/pull/110))
- A human message on the project channel reaches every live work and repeats
  until each answers or acknowledges it. Sessions also hear the channel when
  you send a prompt and before a shell command, not only at session start and
  on file edits.
  ([#126](https://github.com/henriquesakata/cerne/pull/126))
- A `cerne ui` stopped with SIGTERM leaves the panel's project list and shuts
  down cleanly.
  ([#103](https://github.com/henriquesakata/cerne/pull/103))
- `cerne room watch` releases its lock on SIGTERM, and the operating system
  now holds the lock, so a watch killed by SIGKILL or a crash no longer blocks
  every later watch on that room.
  ([#113](https://github.com/henriquesakata/cerne/pull/113),
  [#118](https://github.com/henriquesakata/cerne/pull/118))
- `cerne idea link` accepts every card kind on the board (epic, task, bug), not
  only features.
  ([#74](https://github.com/henriquesakata/cerne/pull/74))
- The notes recalled from a prompt split identifiers such as
  `JsonDateSerializer`, so a prompt that says "date serializer" finds them.
  ([#72](https://github.com/henriquesakata/cerne/pull/72))
- `cerne gauntlet artifact` accepts bug cards, and the reminder to register an
  external source fires only when a command actually runs cerne.
  ([#117](https://github.com/henriquesakata/cerne/pull/117))
- When the cache or the local backend folder does not accept writes (an agent
  sandbox, for example), cerne says so, names both folders and no longer
  suggests deleting them.
  ([#122](https://github.com/henriquesakata/cerne/pull/122))
- Outside Claude Code, `cerne next` no longer lists a delivery step with no
  command, and `cerne feature complete` no longer advises a `--stamp` that
  cannot run.
  ([#123](https://github.com/henriquesakata/cerne/pull/123),
  [#131](https://github.com/henriquesakata/cerne/pull/131))
- The War Room page puts the conversation beside its side panel again, its
  composer sends with Enter and breaks the line with Shift+Enter, and the room
  list counts rooms, not participants.
  ([#121](https://github.com/henriquesakata/cerne/pull/121))

### Upgrading

Everything not listed here needs no action.

- **Update the binary.** `brew upgrade henriquesakata/tap/cerne`, or run the
  install script again, or
  `go install github.com/henriquesakata/cerne/cmd/cerne@v0.15.0` (details in
  INSTALL.md, *Updating*). `cerne --version` then prints 0.15.0. From this
  version on, `cerne update` does this for you.
- **Hooks and the authoring guide renew on their own.** After the update, the
  next agent session start or `cerne next` renews the managed files nobody
  edited and prints one line. Files you edited are left alone and named: run
  `cerne hook install` and `cerne skill install` to review them.
- **Human gates inside an agent's shell.** `cerne feature approve` and
  `accept` typed in a Claude Code or Codex shell are now refused as an agent's.
  Run them in your own terminal, or prefix them with `CERNE_ACTOR=human`.
- **Open `cerne ui` at `localhost` or `127.0.0.1`.** Any other host name, even
  one that resolves to your machine, gets a 403.
- **`GH_HOST` and `GITLAB_HOST` no longer pick the server.** cerne passes the
  host of the project's repository or tracker URL to `gh` and `glab`.
- **`CONTEXT.md` no longer lists concluded features, notes or references.**
  An agent that read them there finds them with
  `cerne feature list --state done`, `cerne note list` or `cerne search`.
- **Work started from 2026-11-21 needs its criteria tied to tests.** Mark each
  proving test with `F-NNNN crit. N`, or end an untested criterion with
  `(manual verification)`. If your tests are outside the default places, set
  `test_roots` and `test_patterns` in `.cernerc`;
  `cerne settings set lint.criterion_tests false` turns the rule off.
- **A remote copy in `.docs/.conflicts/` now blocks its push.** Reconcile the
  document, delete the copy and push again, or use `cerne push --force`.
- **New component names are checked.** A name close to one already in use is
  refused: reuse the existing one (`cerne tags` lists them), or pass `--force`.
- **`cerne ui` checks for new releases.** It asks GitHub when it starts and
  every 24 hours. Turn it off with
  `cerne settings set --scope host ui.update_check false`.

### Known limitations

- The note triggers on Gemini follow Gemini's documented hook format but were
  not checked against a live Gemini session.
- Cursor and the Copilot CLI drop the context of a prompt hook, so there the
  project channel arrives only at the other points (session start, after a
  command or an edit).
- Restarting the panel into a new binary was checked by hand on macOS only; on
  Windows the new binary starts as a child process in the same console.
- `cerne mirror sync` and **Check now** read at most 100 open issues per
  tracker, and say so when a list stops there.

**Full changelog:** [v0.14.3...v0.15.0](https://github.com/henriquesakata/cerne/compare/v0.14.3...v0.15.0)

## [0.14.3] - 2026-11-18

### Added

- `cerne cost backfill-effort` adds the measured model effort to cost stamps
  written before this release, reading it from the Claude Code transcripts. It
  writes only when the recomputed tokens equal the stamp's, adds an erratum to
  done features and is a dry run unless you pass `--apply`.
  ([#66](https://github.com/henriquesakata/cerne/pull/66))

### Changed

- The session rules, the `cerne-authoring` skill and `cerne guide` tell agents
  to run `cerne feature complete` as soon as the PR is open, not after CI or
  the merge, and `complete` ends by saying to mark the PR ready for review now:
  human review starts when the card reaches Ready.
  ([#69](https://github.com/henriquesakata/cerne/pull/69))

### Fixed

- The costs screen no longer shows the model effort as unknown when the result
  has no `**Agente:**` line. The effort now comes from the Claude Code
  transcripts, which record it on every turn: the detail pairs each model with
  its efforts (`claude-opus-5-5 xhigh, claude-sonnet-5-5 medium (measured)`)
  and adds a *By effort* breakdown, the `## Custo` block gains a
  `Por esforço:` line, and the effort filter matches every effort a feature
  spent tokens at. ([#65](https://github.com/henriquesakata/cerne/pull/65))
- Boolean settings on the Settings screen (Graph, Mindmap, Wiki, notes on edit
  and on prompt, Gauntlet) save on a real mouse click. Before, the checkbox
  snapped back and nothing was written.
  ([#67](https://github.com/henriquesakata/cerne/pull/67))
- The prompt reminder fires when your message shares two or more rare words
  with the title of a note or runbook, instead of needing half of the title.
  A long paste still needs most of the title.
  ([#68](https://github.com/henriquesakata/cerne/pull/68))
- In the Backlog chat, a round of two or more question cards is answered as
  one turn: a click picks an option and *Send answers* sends them all, so no
  card is left unanswered.
  ([#64](https://github.com/henriquesakata/cerne/pull/64))

### Upgrading

Everything not listed here needs no action.

- **Update the binary on every machine that pushes to the project.**
  `brew upgrade henriquesakata/tap/cerne`, or run the install script again, or
  `go install github.com/henriquesakata/cerne/cmd/cerne@v0.14.3` (details in
  INSTALL.md, *Updating*). `cerne --version` then prints `cerne 0.14.3`.
- **Run `cerne hook install` and `cerne skill install` in each project.** This
  brings the new session rule and the skill text on when to complete.
- **To fill the effort into older stamps, run `cerne cost backfill-effort`,
  then again with `--apply`,** on a machine that still has the Claude Code
  transcripts of those sessions. Without it, features stamped before 0.14.3
  keep the effort declared in their result, or show it as unknown.
- **Scripts that read the UI's costs API** (`/api/costs`, `/api/costs/{id}`)
  get `efforts`, a list with the heaviest effort first, instead of `effort`,
  and `effort_source` can now be `measured`.

**Full changelog:** [v0.14.2...v0.14.3](https://github.com/henriquesakata/cerne/compare/v0.14.2...v0.14.3)

## [0.14.2] - 2026-11-17

### Added

- A prompt reminder for Claude Code: when your message shares words with the
  title of an active note or runbook, the agent sees up to three of their ids
  and titles, once per session, so a recorded fix is found even when the code
  isn't in the repository. Turn it off with the `hooks.prompt_notes` setting.
  ([#57](https://github.com/henriquesakata/cerne/pull/57))
- `note`, `decision`, `runbook`, `reference`, `feature` and `bug new` take the
  title from the body's first `# ` heading when you don't pass one, from
  `--file` or stdin. ([#59](https://github.com/henriquesakata/cerne/pull/59))
- `work start --ref` accepts other works (W-), notes (N-) and runbooks (RB-),
  and `cerne show` lists them. ([#54](https://github.com/henriquesakata/cerne/pull/54))

### Changed

- The CLI speaks English throughout: `supersede` replaces `substituir`, and
  `--step`, `--no-step`, `--consolidated`, `--window`, `--steps`, `--word`,
  `--stop`, `--by`, `--evidence` and `--expected` replace their Portuguese
  names, which keep working but are no longer shown in help. Lint findings
  and hook messages are English too.
  ([#55](https://github.com/henriquesakata/cerne/pull/55))
- cerne's own AI prompts (drafts, the Backlog chat, roast, `ask`, `compile`)
  are written in English and ask for the document in your project's
  documentation language, with the section titles and protocol forms that
  language uses. ([#61](https://github.com/henriquesakata/cerne/pull/61))
- A session started in a git worktree that has no `.docs/` gets it built from
  the local backend clone, with no network and no reset, and is told to run
  `cerne pull` when that isn't possible.
  ([#56](https://github.com/henriquesakata/cerne/pull/56))

### Fixed

- Bugs, epics and tasks no longer drop out of `cerne search` and `cerne ask`
  after they change, and the commit-message guard, cost attribution and the
  Gauntlet now recognize B-, E- and T- ids.
  ([#58](https://github.com/henriquesakata/cerne/pull/58))
- A git worktree of the same repository, created from a commit older than
  `cerne init`, resolves to the project of its main checkout instead of being
  refused. Clones, fixtures and submodules are still refused.
  ([#53](https://github.com/henriquesakata/cerne/pull/53))
- Ids of every kind link to the right page in the UI, and `[[W-…]]`, `[[C-…]]`
  and `[[HO-…]]` links no longer show as broken in `cerne lint`; notes and
  runbooks get their links in the graph.
  ([#60](https://github.com/henriquesakata/cerne/pull/60))

### Upgrading

Everything not listed here needs no action.

- **Update the binary on every machine that pushes to the project.**
  `brew upgrade henriquesakata/tap/cerne`, or run the install script again, or
  `go install github.com/henriquesakata/cerne/cmd/cerne@v0.14.2` (details in
  INSTALL.md, *Updating*). `cerne --version` then prints `cerne 0.14.2`.
- **Run `cerne hook install` and `cerne skill install` in each project.** This
  adds the prompt reminder hook and teaches the skills the English command
  names.
- **Scripts that read cerne's output may need the new names.** The Portuguese
  commands and flags still work as input, but help text and printed hints now
  show only the English names (`supersede`, `--consolidated`, `--stop`…).
- **`cerne ask` in delegation mode** prints a prompt that starts with
  `Question:` instead of `Pergunta:`.

**Full changelog:** [v0.14.1...v0.14.2](https://github.com/henriquesakata/cerne/compare/v0.14.1...v0.14.2)

## [0.14.1] - 2026-11-17

### Fixed

- An entity's errata now reach everyone who reads it. `cerne pull` appends
  them to the entity's file in `.docs/` as a generated block, and
  `cerne note show` prints them as `cerne show` does. Before, only
  `cerne show` printed them, so an agent reading `.docs/` saw a corrected note
  without its correction. `cerne push` never sends the block back as body
  text. ([#44](https://github.com/henriquesakata/cerne/pull/44))
- `cerne hook install` run inside a git worktree or a submodule installs the
  `prepare-commit-msg` and `commit-msg` hooks where git runs them, instead of
  skipping them as "not a git repository". A `core.hooksPath` set for the
  repository is still honored from a worktree.
  ([#43](https://github.com/henriquesakata/cerne/pull/43))
- `cerne --version`, the UI, `cerne harness` and the MCP server show the full
  release version (`0.14.1`), so two releases of the same minor no longer look
  the same. Local builds still show `dev`.
  ([#45](https://github.com/henriquesakata/cerne/pull/45))
- The `cerne pull` summary counts notes and runbooks.
  ([#44](https://github.com/henriquesakata/cerne/pull/44))

### Changed

- Release pages open with an Update section: the command to update for each
  install method. A release whose publishing failed halfway can be run again.
  ([#40](https://github.com/henriquesakata/cerne/pull/40),
  [#41](https://github.com/henriquesakata/cerne/pull/41))

### Upgrading

Everything not listed here needs no action.

- **Update the binary on every machine that pushes to the project.**
  `brew upgrade henriquesakata/tap/cerne`, or run the install script again, or
  `go install github.com/henriquesakata/cerne/cmd/cerne@v0.14.1` (details in
  INSTALL.md, *Updating*). `cerne --version` then prints `cerne 0.14.1`. A
  0.14.0 binary pushing from a `.docs/` written by 0.14.1 would send the errata
  blocks as body text.
- **Run `cerne pull` in each project** so the files in `.docs/` get their
  errata.
- **Leave the errata block alone.** It is generated from the errata and
  rewritten on every pull. To correct an erratum, add another with
  `cerne <kind> errata`. If you edit inside the block, `cerne push` refuses
  that file: delete the whole block, markers included, or restore it.
- **Installed cerne only from inside a git worktree?** Run
  `cerne hook install` once more to get the two commit hooks.

**Full changelog:** [v0.14.0...v0.14.1](https://github.com/henriquesakata/cerne/compare/v0.14.0...v0.14.1)

## [0.14.0] - 2026-11-16

### Highlights

- **GitHub Copilot support, both ways.** Copilot can now work in a cerne project
  guided by cerne (session board, edit gate, authoring skill, read-only MCP —
  the provider parity matrix lists what Copilot cannot host), and cerne can use
  your Copilot subscription for its own AI features through the new
  `copilot-cli` mode.
  ([#28](https://github.com/henriquesakata/cerne/pull/28),
  [#29](https://github.com/henriquesakata/cerne/pull/29))
- **A Backlog chat that interviews before it proposes.** The analyst works
  through the spec's decisions in short rounds, asks each product question as
  an option card with its recommendation, lists what it assumed, and checks the
  proposal before showing it.
  ([#25](https://github.com/henriquesakata/cerne/pull/25),
  [#30](https://github.com/henriquesakata/cerne/pull/30),
  [#32](https://github.com/henriquesakata/cerne/pull/32))
- **Pick the subscription that answers, per conversation.** The chat offers
  every subscription CLI installed on your machine (Claude Code, Codex, Cursor,
  Copilot) and shows under each reply which provider and model answered.
  ([#24](https://github.com/henriquesakata/cerne/pull/24),
  [#26](https://github.com/henriquesakata/cerne/pull/26))
- **Codex can look at your code from the chat.** In `codex-cli` mode the local
  chat searches and reads the committed project files and cerne's own records,
  read-only, and answers with the files it consulted.
  ([#20](https://github.com/henriquesakata/cerne/pull/20),
  [#34](https://github.com/henriquesakata/cerne/pull/34))
- **No login or machine name in the record.** Work, event and handoff authors
  are now shown as a stable pseudonym of the machine.
  ([#27](https://github.com/henriquesakata/cerne/pull/27))

### Added

- GitHub Copilot as a project agent: `cerne hook install --provider copilot`
  writes `.github/hooks/cerne.json`, adds a read-only `cerne` server to the
  root `.mcp.json` and prints the block for the cloud agent's repository
  settings; `cerne skill install` writes the authoring skill to
  `.github/skills/cerne-authoring/` and the project rules to
  `.github/instructions/cerne.instructions.md`. Copilot is detected by its own
  files under `.github/`, never by `.github/` alone, and gets a column in the
  provider parity matrix and the `cerne harness` inventory.
  ([#28](https://github.com/henriquesakata/cerne/pull/28))
- `copilot-cli` subscription mode for `ask`, `compile`, the document drafts and
  the Backlog chat, isolated: no tools, no MCP, no custom instructions and no
  repository hooks, in an empty temporary directory with a throwaway
  `COPILOT_HOME`.
  ([#29](https://github.com/henriquesakata/cerne/pull/29))
- `cursor-cli` subscription mode through the Cursor CLI (`cursor-agent`).
  ([#24](https://github.com/henriquesakata/cerne/pull/24))
- Backlog chat: a provider menu with every installed subscription CLI, and a
  line under each reply with the provider, model and effort that answered.
  ([#26](https://github.com/henriquesakata/cerne/pull/26))
- Backlog chat: product questions as option cards with a recommended option and
  a free answer; an answered card shows the choice, and a card left behind by
  the conversation is locked.
  ([#30](https://github.com/henriquesakata/cerne/pull/30))
- Backlog chat: interview rounds over the spec's decision tree — at most three
  questions per round, low-impact decisions listed under "Assumed", a progress
  line, and no proposal while a product decision is open unless you ask for it.
  ([#32](https://github.com/henriquesakata/cerne/pull/32))
- `cerne spec check`, and the chat analyst runs it on its proposal before
  showing it. ([#25](https://github.com/henriquesakata/cerne/pull/25))
- Backlog chat: the cerne context injected in each turn is visible under the
  reply. ([#23](https://github.com/henriquesakata/cerne/pull/23))
- Backlog chat: a new-conversation button and the conversation history in the
  toolbar. ([#15](https://github.com/henriquesakata/cerne/pull/15))
- Codex chat (local `cerne ui`): finds and reads the committed project files.
  Thanks to [@GuilhermeSk](https://github.com/GuilhermeSk).
  ([#20](https://github.com/henriquesakata/cerne/pull/20))
- Codex chat (local `cerne ui`): content search and path globs over the
  committed files, plus cerne's read-only tools (status, brief, search, show,
  ask); replies cite paths relative to the project and the lines they read.
  ([#34](https://github.com/henriquesakata/cerne/pull/34))
- Codex chat offers the models of your account and passes the chosen effort.
  ([#21](https://github.com/henriquesakata/cerne/pull/21))
- The session-start board shows the work in progress, read from the backend
  clone. ([#16](https://github.com/henriquesakata/cerne/pull/16))
- `cerne pull` (with `sync_skills` on) and session start refresh the canonical
  skills and flag managed hooks that are out of date with the installed binary.
  ([#8](https://github.com/henriquesakata/cerne/pull/8))
- `cerne search` shows works in their own group and how fresh the index is.
  ([#9](https://github.com/henriquesakata/cerne/pull/9))

### Changed

- Authors of works, events and handoffs are shown as a machine pseudonym
  (`m-<8hex>`, or `agent:m-<8hex>`) everywhere: `cerne show`, `cerne work list`,
  search, the session board, `CONTEXT.md`, the UI and webhooks.
  ([#27](https://github.com/henriquesakata/cerne/pull/27))
- Backlog chat in `claude-cli` mode runs with the project's and local Claude
  Code settings only: your user-level hooks, plugins, `CLAUDE.md` and MCP
  servers no longer reach cerne's analyst. ([#36](https://github.com/henriquesakata/cerne/pull/36))
- Backlog chat in `claude-cli` mode honors the model and effort picked in the
  composer. ([#35](https://github.com/henriquesakata/cerne/pull/35))
- A Backlog proposal is written in the project's documentation language.
  ([#22](https://github.com/henriquesakata/cerne/pull/22))
- `cerne lint --staged` is much faster when you have a local edit.
  ([#10](https://github.com/henriquesakata/cerne/pull/10))
- `cerne feature learnings` lists, by default, only the features concluded since
  2026-11-13 and counts the older ones on one line; `--since` shows more.
  ([#12](https://github.com/henriquesakata/cerne/pull/12))
- The README was rewritten for first-time readers and checked against the code.
  ([#6](https://github.com/henriquesakata/cerne/pull/6),
  [#14](https://github.com/henriquesakata/cerne/pull/14),
  [#31](https://github.com/henriquesakata/cerne/pull/31),
  [#33](https://github.com/henriquesakata/cerne/pull/33),
  [#37](https://github.com/henriquesakata/cerne/pull/37))

### Fixed

- `cerne ask` through a subscription CLI no longer stops at "I will read the
  file" when the question also asks to read one: every one-shot provider is
  told it has no tools, answers from the cerne sources and declines the file.
  ([#38](https://github.com/henriquesakata/cerne/pull/38))
- A cache clone that points to another project's backend is refused instead of
  being written to. ([#17](https://github.com/henriquesakata/cerne/pull/17))
- A Backlog proposal with code blocks inside is no longer cut when registered,
  and `cerne feature approve` refuses a spec missing required sections.
  ([#18](https://github.com/henriquesakata/cerne/pull/18))
- `cerne import --agent` keeps its prompt valid UTF-8 for CLIs that reject
  invalid bytes. ([#19](https://github.com/henriquesakata/cerne/pull/19))
- `cerne lint --staged` sees the event log, so event-based rules no longer
  misfire. ([#7](https://github.com/henriquesakata/cerne/pull/7))
- Work log entries record their author without an e-mail shape and show
  Brazilian time zones by name. ([#13](https://github.com/henriquesakata/cerne/pull/13))
- `cerne cost backfill-roles` no longer attributes subagents that worked on
  another feature. ([#11](https://github.com/henriquesakata/cerne/pull/11))
- `cerne mcp --help` lists every tool the server registers, and `cerne savings`
  says what it measures. ([#33](https://github.com/henriquesakata/cerne/pull/33))

### Upgrading

Everything not listed here needs no action.

- **Update the binary.** `brew upgrade henriquesakata/tap/cerne`, or run the
  install script again, or `go install github.com/henriquesakata/cerne/cmd/cerne@v0.14.0`
  (details in INSTALL.md, *Updating*). `cerne --version` then prints 0.14.
- **Refresh the installed hooks and skill.** After updating the binary, run
  `cerne hook install` and `cerne skill install` in each project (add
  `--provider copilot` for Copilot). `cerne pull` and the session start warn
  when a managed hook is older than the binary.
- **Authors look different, nothing is rewritten.** Lists and the UI show
  `m-<8hex>` where they showed `login@host`. Stored records are left as they
  are; old and new records from the same machine still count as yours for the
  parallel-work guard.
- **Claude Code must know `--setting-sources` and `--strict-mcp-config`.** The
  `claude-cli` chat turn now passes both. An older Claude Code fails with a
  message to update it; cerne never falls back to a less isolated turn.
- **The `claude-cli` chat no longer sees your personal Claude Code setup.** If
  you relied on a user-level hook, plugin or MCP server inside the Backlog
  chat, move it to the project's settings.
- **Copilot projects get a `cerne` entry in `.mcp.json`.** It is a read-only
  stdio server; Claude Code reads the same file. Commit or ignore it as you do
  the rest of your agent configuration.
- **The Codex chat needs a commit.** A project without commits gets no
  project-file tools and no live query in the Codex chat.
- **Specs are checked the same way everywhere.** `cerne feature approve` now
  refuses a spec that is missing required sections, and the same check runs in
  `cerne spec check`, `cerne lint` and the chat, so an old spec can show new
  findings. Run `cerne feature approve <id> --check` on approved work you plan
  to change.
- **A cache clone of another project's backend is refused.** If two projects
  share a `project_id` on one machine, cerne now stops with an error instead of
  writing to the other backend: give each project its own `project_id`, or its
  own `CERNE_CACHE_DIR`.

### Known limitations

- Copilot as a project agent was verified on the Copilot CLI. VS Code agent
  mode and the Copilot cloud agent are not verified yet; the cloud agent reads
  MCP servers only from the repository settings and needs `cerne` installed in
  its environment.
- When both the Claude Code and the Copilot integrations are installed, the
  Copilot CLI also runs the hooks in `.claude/settings.json`, so their side
  effects run twice.
- `cursor-cli` mode cannot fully isolate the Cursor CLI: it runs in ask mode
  with a deny-all permissions file, but your own Cursor rules, hooks and
  plugins still load, because the CLI has no switch to turn them off.
- `copilot-cli` mode keeps your Copilot login through a throwaway `COPILOT_HOME`
  on macOS. On Linux and Windows this is not verified: set
  `COPILOT_GITHUB_TOKEN`. The Copilot CLI has no model listing, so the chat
  offers no Copilot models and the model is only the one you configure.

**Full changelog:** [v0.13.0...v0.14.0](https://github.com/henriquesakata/cerne/compare/v0.13.0...v0.14.0)

## [0.13.0] - 2026-11-15

First release published on GitHub. Versions 0.1.0 to 0.12.0 were released
before the move and have no public release notes.

[Unreleased]: https://github.com/henriquesakata/cerne/compare/v0.26.1...HEAD
[0.26.1]: https://github.com/henriquesakata/cerne/compare/v0.26.0...v0.26.1
[0.26.0]: https://github.com/henriquesakata/cerne/compare/v0.25.0...v0.26.0
[0.25.0]: https://github.com/henriquesakata/cerne/compare/v0.24.1...v0.25.0
[0.24.1]: https://github.com/henriquesakata/cerne/compare/v0.24.0...v0.24.1
[0.24.0]: https://github.com/henriquesakata/cerne/compare/v0.23.1...v0.24.0
[0.23.1]: https://github.com/henriquesakata/cerne/compare/v0.23.0...v0.23.1
[0.23.0]: https://github.com/henriquesakata/cerne/compare/v0.22.0...v0.23.0
[0.22.0]: https://github.com/henriquesakata/cerne/compare/v0.21.3...v0.22.0
[0.21.3]: https://github.com/henriquesakata/cerne/compare/v0.21.2...v0.21.3
[0.21.2]: https://github.com/henriquesakata/cerne/compare/v0.21.1...v0.21.2
[0.21.1]: https://github.com/henriquesakata/cerne/compare/v0.21.0...v0.21.1
[0.21.0]: https://github.com/henriquesakata/cerne/compare/v0.20.6...v0.21.0
[0.20.6]: https://github.com/henriquesakata/cerne/compare/v0.20.5...v0.20.6
[0.20.5]: https://github.com/henriquesakata/cerne/compare/v0.20.4...v0.20.5
[0.20.4]: https://github.com/henriquesakata/cerne/compare/v0.20.3...v0.20.4
[0.20.3]: https://github.com/henriquesakata/cerne/compare/v0.20.2...v0.20.3
[0.20.2]: https://github.com/henriquesakata/cerne/compare/v0.20.1...v0.20.2
[0.20.1]: https://github.com/henriquesakata/cerne/compare/v0.20.0...v0.20.1
[0.20.0]: https://github.com/henriquesakata/cerne/compare/v0.19.0...v0.20.0
[0.19.0]: https://github.com/henriquesakata/cerne/compare/v0.18.2...v0.19.0
[0.18.2]: https://github.com/henriquesakata/cerne/compare/v0.18.1...v0.18.2
[0.18.1]: https://github.com/henriquesakata/cerne/compare/v0.18.0...v0.18.1
[0.18.0]: https://github.com/henriquesakata/cerne/compare/v0.17.6...v0.18.0
[0.17.6]: https://github.com/henriquesakata/cerne/compare/v0.17.5...v0.17.6
[0.17.5]: https://github.com/henriquesakata/cerne/compare/v0.17.4...v0.17.5
[0.17.4]: https://github.com/henriquesakata/cerne/compare/v0.17.3...v0.17.4
[0.17.3]: https://github.com/henriquesakata/cerne/compare/v0.17.2...v0.17.3
[0.17.2]: https://github.com/henriquesakata/cerne/compare/v0.17.1...v0.17.2
[0.17.1]: https://github.com/henriquesakata/cerne/compare/v0.17.0...v0.17.1
[0.17.0]: https://github.com/henriquesakata/cerne/compare/v0.16.0...v0.17.0
[0.16.0]: https://github.com/henriquesakata/cerne/compare/v0.15.2...v0.16.0
[0.15.2]: https://github.com/henriquesakata/cerne/compare/v0.15.1...v0.15.2
[0.15.1]: https://github.com/henriquesakata/cerne/compare/v0.15.0...v0.15.1
[0.15.0]: https://github.com/henriquesakata/cerne/compare/v0.14.3...v0.15.0
[0.14.3]: https://github.com/henriquesakata/cerne/compare/v0.14.2...v0.14.3
[0.14.2]: https://github.com/henriquesakata/cerne/compare/v0.14.1...v0.14.2
[0.14.1]: https://github.com/henriquesakata/cerne/compare/v0.14.0...v0.14.1
[0.14.0]: https://github.com/henriquesakata/cerne/compare/v0.13.0...v0.14.0
[0.13.0]: https://github.com/henriquesakata/cerne/releases/tag/v0.13.0
