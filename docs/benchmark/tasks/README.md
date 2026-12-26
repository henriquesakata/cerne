# The tasks

[Protocol](../README.md)

**Status: closed. The four tasks of the two pilots were built and have run. The round was [not made](../README.md#result), so the ten tasks and the reserves below were drawn and never built.**

Data as of 2026-12-25: the project's cards and events (the documents repository), the pull requests of this repository, and `git diff --numstat` from each merge commit's first parent.

## The pool

277 features and bugs were created on or after 2026-12-01.

| Left out before reading | Cards | Which |
|---|---|---|
| Rejected | 5 | F-0636, F-0637, F-0701, F-0709, F-0733 |
| Superseded | 2 | F-0672, F-0680 |
| The plan this experiment belongs to | 5 | F-0741, F-0742, F-0743, F-0744, F-0745 |
| No delivery pull request | 1 | F-0606 |
| Delivered by two pull requests into `main`, or by one shared with another card | 5 | F-0582, F-0593, F-0596, F-0598, F-0602 |
| More than 600 added lines of Go outside tests | 16 | F-0541 (630), F-0548 (948), F-0550 (612), F-0576 (1133), F-0630 (671), F-0659 (1189), F-0662 (975), F-0699 (1047), F-0708 (860), F-0714 (858), F-0721 (924), F-0724 (1683), F-0726 (684), F-0731 (775), F-0734 (742), F-0736 (1496) |
| **In the pool** | **243** | |

F-0547 and F-0697 are in the pool: a first pull request of each went into a stacked branch, and one pull request delivered the card into `main`.

The first selection gave other counts and was wrong: it counted those two cards as delivered twice, six epics as cards without a pull request and a task card as a card without approval.

## The draw

Cards are read in the order of the SHA-256 of `745:<card id>`. A card enters when at least two of its criteria, and at least half of the ones about something other than a screen, fail on the commit before the delivery. A criterion is counted as about a screen when only a screen can show it.

A bug's report has no numbered criteria: each separate demand of "what was expected" counts as one. The first commit of the protocol did not say it. The rule was written after this list was read and before any task was built: the protocol lets bugs in, and counting a report as one criterion would leave all of them out. Counted that way, B-0152 and B-0125 would leave, F-0666 would be task 10, F-0610 and F-0569 the pilot, F-0542 and F-0555 the reserves.

**Second pilot.** Two larger tasks, outside the count, chosen to be added after the first pilot. The rule was fixed before reading further: the first two cards after the first pilot's, in the order of the draw, that enter by the same criteria and added at least 185 lines of Go outside tests (the mean of the ten tasks). The first card to enter after position 33, whatever its size, unless it is one of the two, takes the reserve place F-0569 leaves. The criteria of the two, F-0569 and F-0719, were tried on a build of the commit before each delivery. F-0542 is the first card to enter after position 33 and takes the reserve place.

"Checked" says how "fails before" was judged: `tried` on a build of the commit before, `read` from the spec and the code of that commit. Criteria are the numbers in the spec; for a bug, the demands in the order of the report. A criterion not listed as counting, holding or screen could not be settled or checked, and does not count.

| # | Card | PR | Go | Place | Counts | Holds before | Screen | Not counted | Checked |
|---|---|---|---|---|---|---|---|---|---|
| 1 | F-0730 | 564 | 131 | task 1 | 1,2,4,5,6,7 | 3 | | | read |
| 2 | F-0706 | 528 | 18 | out: screen | | | | | read |
| 3 | B-0109 | 328 | 0 | out: the fix is in a script | | | | | read |
| 4 | F-0691 | 493 | 19 | out: screen | | | 1,2,4,5 | | read |
| 5 | F-0712 | 536 | 14 | task 2 | 1,3,6 | 2,4 | | 5 (needs an issue tracker) | read |
| 6 | B-0158 | 553 | 184 | out: a built binary is a local build and stays silent, so only one demand can be seen | | | | | read |
| 7 | F-0704 | 524 | 0 | out: screen | | | | | read |
| 8 | F-0690 | 486 | 241 | out: screen | | | 2,3,4 | | read |
| 9 | F-0571 | 316 | 223 | task 3 | 1,2,3,4,5,7 | 6,9,10 | 8 | | read |
| 10 | F-0687 | 489 | 367 | task 4 | 1,2,3,8 | 7 | 4,5 | 6 (wording not fixed) | read |
| 11 | F-0595 | 364 | 69 | task 5 | 1,4,5 | 2,3 | | | read |
| 12 | F-0723 | 555 | 49 | out: screen | | | | | read |
| 13 | F-0575 | 315 | 142 | task 6 | 1,3,4,5 | 2,6,7 | | | 5 tried; others read |
| 14 | F-0614 | 382 | 312 | task 7 | 1,2,3,4,7,8,9,10,11 | | 5,6,12 | | read |
| 15 | F-0653 | 447 | 0 | out: the criteria are about the repository's tests | | | | | read |
| 16 | F-0556 | 293 | 173 | out: 3 of 7 | 1,6,7 | 2,3,4,5 | | | read |
| 17 | B-0164 | 572 | 8 | out: one demand | | | | | read |
| 18 | B-0152 | 537 | 12 | task 8 | 1,2,3 | | | | read |
| 19 | B-0127 | 428 | 15 | out: one of two demands already holds | | | | | read |
| 20 | F-0656 | 450 | 114 | task 9 | 1,2,3,4,5 | | | | read |
| 21 | B-0157 | 554 | 158 | out: screen | | | | | read |
| 22 | F-0667 | 458 | 466 | task 10 | 2,5,6 | | 3,4 | 1 (needs another tool's payload) | read |
| 23 | F-0740 | 583 | 376 | out: most criteria need a field the spec does not name | | | | | read |
| 24 | B-0108 | 326 | 7 | out: one demand | | | | | read |
| 25 | F-0729 | 561 | 0 | out: the criteria are about test messages | | | | | read |
| 26 | F-0631 | 430 | 41 | out: the criteria are about a script that probes another tool | | | | | read |
| 27 | F-0666 | 463 | 148 | pilot | 1,6 | 4,5 | 2,3 | | 6 tried; others read |
| 28 | F-0610 | 378 | 47 | pilot | 1,2,3,4,5,6,7,8,9 | | | | read |
| 29 | F-0583 | 336 | 0 | out: only one criterion can be checked by the binary | | | | | read |
| 30 | B-0125 | 434 | 96 | reserve | 1,2,3 | | | | read |
| 31 | F-0591 | 355 | 432 | out: screen | | | 7,8,9,10,11 | | read |
| 32 | F-0681 | 481 | 12 | out: screen | | | 3,4,5,6,7 | | read |
| 33 | F-0569 | 310 | 334 | second pilot | 1,2,4,5,6,7,8 | | 9 | 3 (needs another tool's payload) | tried |
| 34 | F-0542 | 271 | 173 | reserve | 1,2,3,4,5,6,7 | | | | read |
| 35 | F-0616 | 385 | 0 | out: screen | | | | | read |
| 36 | F-0555 | 291 | 124 | enters; under 185 lines, no place left | 1,3,4,5 | 2,6 | | | read |
| 37 | F-0660 | 511 | 146 | out: the criteria depend on another tool's events | | | | | read |
| 38 | B-0131 | 436 | 0 | out: a change to the tests of the web UI | | | | | read |
| 39 | F-0560 | 300 | 17 | enters; under 185 lines, no place left | 1,2,3,4,5,6 | | | | read |
| 40 | F-0665 | 461 | 53 | enters; under 185 lines, no place left | 1,2,5 | | 3 | 4 (about one comparison round) | read |
| 41 | F-0632 | 396 | 497 | out: 3 of 9 | 6,8,9 | | | 1,2,3,4,5 (they read comments through another tool's command line, its format), 7 (needs a real forge) | 1,6,8,9 tried |
| 42 | F-0669 | 509 | 460 | out: the criteria need another tool's session format, which they do not fix | | | | | read |
| 43 | F-0559 | 297 | 0 | enters; under 185 lines, no place left | 1,2,3 | 4 | | | read |
| 44 | B-0134 | 439 | 0 | out: a change to the tests of the web UI | | | | | read |
| 45 | F-0719 | 546 | 200 | second pilot | 1,3,4,6,7,8,9,10,11 | 2,5 | | | 1,3,5,7,11 tried; 4,6,8,9,10 tried as one absence (no `--merge`); 2 read |

Calls that the second reader checks:

- F-0712 enters only if criterion 3 counts. It says the agent is still refused after returning the card, and it fails before because the card cannot be returned. F-0610 criterion 8 is of the same kind.
- F-0687 is out if criterion 6 is taken to be about a screen (3 of 8).
- F-0595 criterion 5 uses the series of critic passes that the Problem section of the spec lists.
- F-0632 is out because its comments come through the forge's command line tool: a fake one would have to answer whatever endpoints an implementation picks, so a criterion could fail for that choice and not for the work. It is the yardstick of F-0712 criterion 5, F-0667 criterion 1 and F-0569 criterion 3.

## The previous selection

The first protocol wanted five tasks that depend on the knowledge base. 50 cards that cite a note in force were read: 16 could not be checked by the binary or were about a screen, and in none of the other 34 did a criterion fail for not knowing a cited note. Where a note bore on the product, the approved criteria already said what the note says, or the code already showed it.

This reading moves one card from the first group to the second: F-0687 can be checked. The finding holds: its criterion that rests on a note (keep counts, never text) spells it out.
