# F-0365: cerne init without --backend creates a local backend

Pilot task, outside the ten. Delivered by pull request 31.

## Half: does not depend on the base

- The card's spec cites no note, and no note was recorded as helpful (the card is older than that record).
- Of the notes, decisions and runbooks in force at the approval, one mentions `cerne init` or a local backend: a runbook about trying `cerne room` on a separate server. It says nothing this task needs.

## The request

The spec's problem, criteria and out-of-scope sections, unchanged. No criterion is about a screen. The header lines of the spec (type, origin, level) are not sections of the request. It links to no card and no note.

## How each criterion is checked

`check.sh` runs `cerne init --name` in throwaway git repositories under a temporary HOME, and looks at the folders, the output and git.

| Criterion | Measured | Check |
|---|---|---|
| 1 | yes | exit 0, exactly one new bare repository, its HEAD holds `project.json`, `cerne pull` works, and the output prints the path (full, or starting at `~`) |
| 2 | yes | the repository is outside the project folder and outside the cache folders; the same name from another folder gives no second path, another name gives one; after the cache is deleted the project still pulls and lists its card |
| 3 | yes | a card is written from the first folder; a second `init` with the same name exits 0, adds no repository, keeps the earlier commit in the history and lists the card |
| 4 | yes | one output line holds the word "local" and names a `cerne`, `git` or `gh` command; paths are removed from the line first, so a folder called `.local` does not count |
| 5 | no | "behaves as today with `--backend`" passes on the commit before as well |
| 6 | no | about `README.md` and `INSTALL.md`, not about the binary |

The wording of the output is not demanded beyond the two things criterion 4 names.

## Proof

Written from the criteria before the diff of the delivery was opened; the diff was not opened afterwards either. One fix after the first run on the delivery, a mistake of the test: `feature new` needs `--context`, and the marker card of criterion 3 was not being written.

Results are in the selection page, [`../README.md`](../README.md#pilot-proof).
