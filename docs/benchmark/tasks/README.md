# The tasks

[Protocol](../README.md)

**Status: phase 1. The half that depends on the base cannot be filled (0 cards of 5, plus one for the pilot). One half is selected, not yet confirmed by tests, and one pilot task is built.**

Data as of 2026-12-25: the project's feature cards and events (the documents repository), the pull requests of this repository, and `git diff --numstat` from each merge commit's first parent.

## Order

Within a half, cards are ordered by the SHA-256 of `745:<card id>`. The first five enter. The numbers below are the first 12 digits.

## Half that depends on the base: no card qualifies

24 feature cards recorded that a note helped.

| Stopped by | Cards |
|---|---|
| Named by the plan (F-0741 to F-0744) | F-0741, F-0743, F-0744 |
| More than 600 added lines of Go | F-0721, F-0724, F-0726, F-0731, F-0734, F-0736 |
| More than a third of the criteria about a screen | F-0723, F-0737, F-0738, F-0739 |
| No behaviour to check with the binary (the change is a test's message) | F-0729 |
| No criterion fails for lack of the helped note | the ten below |

The ten that pass the other rules, in hash order. A note is described in a few words; "said" means the request, the code or the `CLAUDE.md` of the commit before already says it.

| Card | Hash | Helped notes, and why no criterion depends on them |
|---|---|---|
| F-0730 | `00d9daefd6ba` | N-0067, N-0081, N-0235: the screen pass and built screen files, unseen by the binary. N-0018: test first, said. N-0245: the guide answers the question, said by criterion 7 and `CLAUDE.md` |
| F-0740 | `1888b7220003` | N-0067, N-0081, N-0235: screen. N-0245: said by criterion 11 and `CLAUDE.md`. N-0256: which port to use to look at a screen |
| F-0732 | `344f0611d079` | N-0067, N-0081, N-0235: screen |
| F-0728 | `3a768a296ee0` | N-0067: screen. N-0245: said by criterion 9 and `CLAUDE.md` |
| F-0725 | `466a5e8c2e71` | N-0061: ids in any letter case, not asked by any criterion and said by the code. N-0245: said |
| F-0722 | `58236bb848e6` | N-0075: walk the new user's path. N-0188: where a route must be written, said by criteria 1 and 6. N-0247: a list an existing test asks for |
| F-0735 | `86bb1c1e3fc2` | N-0067, N-0081, N-0235: screen |
| F-0720 | `8c1205b8efd1` | N-0248: how to run a blind judge. N-0067: screen. N-0162: how to write a kind of test |
| F-0727 | `befe4b753b49` | N-0245: said. N-0165: the time a git call takes, which no criterion bounds |
| F-0710 | `c01d616c6633` | N-0021: hooks fail open, said by criterion 6 and the code. N-0061, N-0160, N-0187, N-0194, N-0221: id case, guide cut and ranking, skill size and verb list, each said by the code or its tests. N-0162, N-0209: writing a test, running a gate |

Why the half is empty, as far as these cards show:

- The request carries the criteria, and the criteria already state what a note would have taught about behaviour.
- The notes recorded as helpful are mostly about process (screens, the guide, tests, the Gauntlet). The binary does not see process.

A card's `result.md` may also say in prose that a note helped. The protocol says "recorded", read here as the answer recorded on the card (`cerne note feedback`), as the plan words it. That answer exists only since 2026-12-22.

## Half that does not depend on the base

170 cards pass the rules a script can apply (feature, created since 2026-11-01, one pull request or none recorded, at most 600 added lines of Go, spec cites no note, no helpful note, approval recorded). The screen, binary and base rules were then applied by reading, in hash order, until there were enough.

One rule the protocol does not state applies too: **the code of the commit before must build**. A commit older than 2026-11-11 does not carry `ui/dist`, so `go build ./cmd/cerne` fails there and no hidden test could ever pass.

### The five

"Expected" counts the criteria that, by their text, a binary test can tell apart. A criterion that already holds before, or is not about the binary, leaves. The tests of phase 2 confirm or refute it.

| Card | Hash | Pull request | Added Go | Criteria, expected measured |
|---|---|---|---|---|
| F-0458 | `0172a8f48082` | 83 | 0 | 1, 2, 3 of 5. Doubtful: if 3 is not measurable apart from 1, two of five is under half and the card leaves |
| F-0712 | `07a078009632` | 536 | 14 | 1, 3, 6 of 6 (5 if it can be set up without a tracker) |
| F-0571 | `0a1bede054eb` | 316 | 223 | 1 to 7 and 9 of 10 |
| F-0523 | `0ba0ebd0ddc3` | 239 | 47 | 1, 2, 4 of 6 |
| F-0351 | `0c75b81d6cbe` | 16 | 190 | 1, 3, 4 of 5 |

For F-0712, one note in force at the approval warns that a human gate checked inside the application breaks tests run from an agent's shell. A comment on the test helper of the commit before says how to avoid it, so it was not counted as something the code does not say.

### Pilot

F-0365 (`13177a52add6`, pull request 31): the first card after the five that qualifies. Built in [`F-0365/`](F-0365/why.md). There is no pilot task for the other half.

### Reserves, in order

| Card | Hash | Checked |
|---|---|---|
| F-0441 | `18aec6e063fb` | criteria and base |
| F-0341 | `23f613e586e5` | criteria only |
| F-0660 | `28434a7c455d` | criteria only |
| F-0560 | `293d3aeffd38` | criteria only |

### Discarded on the way

| Card | Hash | Reason |
|---|---|---|
| F-0413 | `0d01a98d27ae` | 5 of 9 criteria about a screen |
| F-0595 | `0dd7cdb7e0ef` | under half measurable: two criteria are "shall not show", true before, and one depends on data the request does not carry |
| F-0378 | `0f46c083834e` | an epic: no pull request of its own |
| F-0614 | `0fe49c4b639b` | the base says what the code does not (cost of reading session records, when a snapshot moves) |
| F-0449 | `11989c11eca8` | 1807 added lines of Go |
| F-0326 | `1239f38c1e11` | the commit before does not build (2026-11-07) |
| F-0383 | `1a11d9fec628` | under half measurable: 2 of 5 |
| F-0410 | `1c4f4892d264` | the criteria are about installers and release jobs, not the binary |
| F-0451 | `2309940bca23` | needs a tracker service: the binary has no way to point at a fake one |
| F-0346 | `23aac0ee13c2` | under half measurable: 2 of 5, the others hold before |

Discarded in bulk by the script: cards that are not features, specs that cite a note (207), more than 600 added lines of Go (10), several pull requests (4).

## Pilot proof

`sh hidden/check.sh <binary>`, clean environment, temporary `HOME` and `CERNE_CACHE_DIR`, run twice: by hand, and inside the sandbox of `scripts/benchmark.sh`. Same result both times.

| Binary | crit 1 | crit 2 | crit 3 | crit 4 |
|---|---|---|---|---|
| commit before (`a852fbff6^1`) | fail | fail | fail | fail |
| delivery (`a852fbff6`) | pass | pass | pass | pass |

`grade()` of `scripts/benchmark.sh` itself scores this delivery zero on this machine: inside the sandbox its `go build` fails at the link step (`dsymutil`, "Operation not permitted" on the `xcrun` cache). The same build with `-ldflags="-s -w"` succeeds. That is for the script to fix before the pilot.
