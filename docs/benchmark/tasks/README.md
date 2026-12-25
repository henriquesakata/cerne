# The tasks

[Protocol](../README.md)

**Status: selection. No task is built and no hidden test has run. One point is open: how to count the criteria of a bug (below). It decides four places.**

Data as of 2026-12-25: the project's cards and events (the documents repository), the pull requests of this repository, and `git diff --numstat` from each merge commit's first parent.

## The pool

277 features and bugs were created on or after 2026-12-01.

| Left out before reading | Cards |
|---|---|
| Rejected | 5 |
| Superseded | 2 |
| F-0741 to F-0745, the plan this experiment belongs to | 5 |
| No delivery pull request | 1 |
| Delivered by two pull requests into `main`, or by one shared with another card | 5 |
| More than 600 added lines of Go outside tests | 16 |
| **In the pool** | **243** |

F-0547 and F-0697 are in the pool: a first pull request of each went into a stacked branch, and one pull request delivered the card into `main`.

The first selection gave other counts and was wrong: it counted those two cards as delivered twice, six epics as cards without a pull request and a task card as a card without approval.

## The draw

Cards are read in the order of the SHA-256 of `745:<card id>`. A card enters when at least two of its criteria, and at least half of the ones about something other than a screen, fail on the commit before the delivery. A criterion is counted as about a screen when only a screen can show it.

**Open point.** A bug's report has no numbered criteria. Reading A counts one criterion for each separate demand of "what was expected"; reading B counts the report as one, so that no bug can enter. The protocol states neither.

"Checked" says how "fails before" was judged: `tried` on a build of the commit before, `read` from the spec and the code of that commit. Criteria are the numbers in the spec; for a bug, the demands in the order of the report. A criterion not listed as counting, holding or screen could not be settled or checked, and does not count.

| # | Card | PR | Go | Reading A | Reading B | Counts | Holds before | Screen | Not counted | Checked |
|---|---|---|---|---|---|---|---|---|---|---|
| 1 | F-0730 | 564 | 131 | task 1 | task 1 | 1,2,4,5,6,7 | 3 | | | read |
| 2 | F-0706 | 528 | 18 | out: screen | | | | | | read |
| 3 | B-0109 | 328 | 0 | out: the fix is in a script | | | | | | read |
| 4 | F-0691 | 493 | 19 | out: screen | | | | 1,2,4,5 | | read |
| 5 | F-0712 | 536 | 14 | task 2 | task 2 | 1,3,6 | 2,4 | | 5 (needs an issue tracker) | read |
| 6 | B-0158 | 553 | 184 | out: a built binary is a local build and stays silent, so only one demand can be seen | | | | | | read |
| 7 | F-0704 | 524 | 0 | out: screen | | | | | | read |
| 8 | F-0690 | 486 | 241 | out: screen | | | | 2,3,4 | | read |
| 9 | F-0571 | 316 | 223 | task 3 | task 3 | 1,2,3,4,5,7 | 6,9,10 | 8 | | read |
| 10 | F-0687 | 489 | 367 | task 4 | task 4 | 1,2,3,8 | 7 | 4,5 | 6 (wording not fixed) | read |
| 11 | F-0595 | 364 | 69 | task 5 | task 5 | 1,4,5 | 2,3 | | | read |
| 12 | F-0723 | 555 | 49 | out: screen | | | | | | read |
| 13 | F-0575 | 315 | 142 | task 6 | task 6 | 1,3,4,5 | 2,6,7 | | | 5 tried; others read |
| 14 | F-0614 | 382 | 312 | task 7 | task 7 | 1,2,3,4,7,8,9,10,11 | | 5,6,12 | | read |
| 15 | F-0653 | 447 | 0 | out: the criteria are about the repository's tests | | | | | | read |
| 16 | F-0556 | 293 | 173 | out: 3 of 7 | | 1,6,7 | 2,3,4,5 | | | read |
| 17 | B-0164 | 572 | 8 | out: one demand | | | | | | read |
| 18 | B-0152 | 537 | 12 | task 8 | out: one criterion | 1,2,3 | | | | read |
| 19 | B-0127 | 428 | 15 | out: one of two demands already holds | | | | | | read |
| 20 | F-0656 | 450 | 114 | task 9 | task 8 | 1,2,3,4,5 | | | | read |
| 21 | B-0157 | 554 | 158 | out: screen | | | | | | read |
| 22 | F-0667 | 458 | 466 | task 10 | task 9 | 2,5,6 | | 3,4 | 1 (needs another tool's payload) | read |
| 23 | F-0740 | 583 | 376 | out: most criteria need a field the spec does not name | | | | | | read |
| 24 | B-0108 | 326 | 7 | out: one demand | | | | | | read |
| 25 | F-0729 | 561 | 0 | out: the criteria are about test messages | | | | | | read |
| 26 | F-0631 | 430 | 41 | out: the criteria are about a script that probes another tool | | | | | | read |
| 27 | F-0666 | 463 | 148 | pilot | task 10 | 1,6 | 4,5 | 2,3 | | 6 tried; others read |
| 28 | F-0610 | 378 | 47 | pilot | pilot | 1,2,3,4,5,6,7,8,9 | | | | read |
| 29 | F-0583 | 336 | 0 | out: only one criterion can be checked by the binary | | | | | | read |
| 30 | B-0125 | 434 | 96 | reserve | out: one criterion | 1,2,3 | | | | read |
| 31 | F-0591 | 355 | 432 | out: screen | | | | 7,8,9,10,11 | | read |
| 32 | F-0681 | 481 | 12 | out: screen | | | | 3,4,5,6,7 | | read |
| 33 | F-0569 | 310 | 334 | reserve | pilot | 1,2,4,5,6,7,8 | | 9 | 3 (needs another tool's payload) | read |
| 34 | F-0542 | 271 | 173 | | reserve | 1,2,3,4,5,6,7 | | | | read |
| 35 | F-0616 | 385 | 0 | | out: screen | | | | | read |
| 36 | F-0555 | 291 | 124 | | reserve | 1,3,4,5 | 2,6 | | | read |

Under reading A the list ends at card 33.

Calls that a second reader should check:

- F-0712 enters only if criterion 3 counts. It says the agent is still refused after returning the card, and it fails before because the card cannot be returned. F-0610 criterion 8 is of the same kind.
- F-0687 is out if criterion 6 is taken to be about a screen (3 of 8).
- F-0595 criterion 5 uses the series of critic passes that the Problem section of the spec lists.

## The previous selection

The first protocol wanted five tasks that depend on the knowledge base. 50 cards that cite a note in force were read: 16 could not be checked by the binary or were about a screen, and in none of the other 34 did a criterion fail for not knowing a cited note. Where a note bore on the product, the approved criteria already said what the note says, or the code already showed it.

This reading moves one card from the first group to the second: F-0687 can be checked. The finding holds: its criterion that rests on a note (keep counts, never text) spells it out.
