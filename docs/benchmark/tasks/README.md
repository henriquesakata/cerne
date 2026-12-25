# The tasks

[Protocol](../README.md)

**Status: phase 1, second selection. The half that depends on the base is not filled: 0 of the 50 cards read qualify, for 5 places and 1 for the pilot. The other half is selected but not yet confirmed by tests. No task is built.**

Data as of 2026-12-25: the project's cards and events (the documents repository), the pull requests of this repository, and `git diff --numstat` from each merge commit's first parent.

## Order and filters

Within a half, cards are ordered by the SHA-256 of `745:<card id>`; the numbers below are its first 12 digits.

Candidates: features and bugs created on or after 2026-12-01 and delivered. Epics are not candidates.

| Left out before reading | Cards |
|---|---|
| Delivered by more than one pull request | 7 |
| No pull request merged into `main` recorded | 7 |
| More than 600 added lines of Go outside tests | 16 |
| F-0741, F-0743, F-0744 (the experiment's own plan) | 3 |
| No approval or start event | 1 |

After these, 187 cards cite a note in force (in spec, plan or result) when approved (a bug: when started). 114 have a spec that cites no note and no note recorded as helpful; a card whose plan or result cites a note can be in both lists. Screen criteria and whether the binary can check the card were judged by reading it.

## Half that depends on the base: none of the first 50 qualifies

| Stopped by | Cards |
|---|---|
| More than a third of the criteria are about a screen (9) | F-0706, F-0691, F-0704, F-0690, F-0687, F-0723, F-0681, F-0616, F-0677 |
| Running the built binary cannot check the criteria: tests, scripts, a script to probe another tool, or a real agent session (7) | B-0109, F-0653, F-0729, F-0631, B-0134, B-0135, B-0162 |
| No criterion fails for not knowing a cited note (34) | F-0730, F-0712, B-0158, F-0571, F-0595, F-0575, F-0614, F-0556, F-0656, B-0157, F-0667, F-0740, F-0666, F-0610, F-0583, F-0591, F-0569, F-0542, F-0555, F-0660, F-0560, F-0665, F-0632, F-0669, F-0719, F-0638, F-0678, F-0539, F-0624, F-0668, F-0618, F-0732, F-0611, F-0728 |

In the third group, most cited notes say how to work on this repository (tests, review, the judged comparison, the queue) and nothing a criterion depends on. The ones closest to qualifying:

| Card | Note | About | Why it does not count |
|---|---|---|---|
| F-0638 | N-0201 | what Copilot loads and trusts | the criteria spell the file, the key and the format |
| F-0569 | N-0104 | how a tool server must be started | the code of that commit already writes it that way for other agents |
| F-0575 | N-0021, N-0027 | hooks fail open; one unsafe git call | the criteria spell both |
| F-0610 | N-0193 | pull before recording a review | the criteria spell it |
| F-0668 | N-0134 | installed hooks run the released binary | it bears on the design only; no criterion observes it |
| F-0614 | N-0099, N-0134 | cost of one reading; old and new formats together | no criterion observes either |
| F-0556, F-0656 | process notes | review and test habits | no criterion depends on them |

## Half that does not depend on the base

In hash order: the first five enter, the next serves the pilot, two are reserves. Not yet confirmed: no hidden test of these has run.

| Place | Card | Hash | PR | Go lines |
|---|---|---|---|---|
| 1 | F-0712 | `07a078009632` | 536 | 14 |
| 2 | F-0571 | `0a1bede054eb` | 316 | 223 |
| 3 | B-0152 | `1223ac6b6a21` | 537 | 12 |
| 4 | B-0125 | `1e93e503367a` | 434 | 96 |
| 5 | F-0560 | `293d3aeffd38` | 300 | 17 |
| pilot | F-0559 | `2cdc6e522bfb` | 297 | 0 |
| reserve | F-0719 | `2e4f93e02712` | 546 | 200 |
| reserve | F-0624 | `2f82ea34193f` | 403 | 376 |

Discarded on the way, in the same order:

| Card | Reason |
|---|---|
| B-0109 | the fix is in a script; the binary cannot show it |
| F-0595 | fewer than half of the criteria can fail before the delivery |
| F-0614 | the base holds knowledge about the work that the code does not say (see above) |
| B-0164, B-0108 | the report has a single expectation: fewer than two criteria |
| B-0127 | of its two expectations, one already holds before the delivery |
| F-0660 | the criteria depend on another tool's events, which they do not fix |
| B-0131 | a change to the tests of the web UI |
| F-0669 | the criteria need another tool's session format, which they do not fix |

B-0152 and B-0125 count one criterion for each separate demand of "what was expected".

A task needs at least two criteria that fail before the delivery, and at least half of its criteria. This rule comes from the writing of the tasks and is not in the protocol; it drops most bugs whose report has one expectation.
