# cerne

This file holds only what the code does not tell. For the rest, read the code, ask `cerne guide "<question>"`, or load the `cerne-authoring` skill.

## The docs are cerne's

- This repo dogfoods cerne: the source of truth is the `cerne-docs` backend, not `docs/`. The SessionStart hook gives the working rules.
- `skills/` is the source of the `cerne-authoring` skill. `.claude/skills/cerne-authoring/` is an installed, gitignored copy: never edit it; fix `skills/` and run `cerne skill install`.
- Never `cerne import` a new case: the old case-dir numbering diverged from the backend ids, so it mints a duplicate. Register with `cerne feature new --file`. An implemented case (no longer in `.docs/`) is edited in the `cerne-docs` clone.
- Never commit `docs.lock` in a PR: with `pin_branch = "main"`, only `pin.yml` writes it, on `main`. An unchanged `docs.lock` on a branch is correct.

## Build / test / run

```bash
go build -ldflags="-s -w" -o bin/cerne ./cmd/cerne   # bin/cerne.exe on Windows
go vet ./... && go test ./... -count=1 -timeout 30m  # full suite
sh scripts/preflight.sh                              # green before the push that opens a PR (B-0096)
```

- `-ldflags="-s -w"` on every build: it takes the link from 11 s to 3.5 s. Leave it out only for a `delve` build.
- `-timeout 30m` is required (F-0289): with parallel agents on the machine, `internal/cli` and `internal/app` pass Go's 10 min default and die as `panic: test timed out`, with a goroutine dump in `os/exec`/`gitback` that reads like a deadlock. It is not one.
- The `cerne` on PATH is the latest release (brew, or `install.ps1` on Windows). A change you just made is not in it: run `./bin/cerne …` from the worktree build, and `./bin/cerne ui --port 7718` to see a UI change (a `cerne ui` already running keeps serving the binary it started with).
- Never `go install ./cmd/cerne`: `$(go env GOPATH)/bin` usually comes first on PATH, so every session and hook would run your branch instead of the release.
- Never commit `ui/dist` (F-0652): `ui-dist-build.yml` writes it on `main` after the merge. Build it locally only to look at a change, then discard it.
- CI red? First check whether `main` fails the same test (`gh run list --workflow ci.yml --branch main -L 1`): a red `main` is fixed once, in its own PR, not inside each PR that inherited it.

## Conventions

- TDD, strictly: write the failing test, run it red, implement minimally, run it green, commit. One concern per commit.
- Minimal surface: no speculative API; export only what has a consumer.
- Layer boundaries (domain pure, store below app, cli and server outermost) are checked against the import graph by `e2e/boundaries_test.go` (F-0519): a forbidden import fails there with the rule it breaks.
- Language (N-0068): everything an agent reads is English (code, CLI output, hooks, skills, prompts). Only document content follows the project's `docs_language`. The React UI follows the viewer's locale.
- Every screen change (`ui/src/**`) gets an `impeccable` pass before the merge (N-0067), planned from the start: the spec's `Verificação` names it, and the plan has a tech-lead task for it after the dev's delivery and before the Gauntlet or any screen capture. The `dev` subagent has no `Skill` tool, so the tech lead runs it (N-0081).
- A new command or a changed flow lands with its explanation in the same PR (F-0583): an entry in `internal/guide/faq.md` or a reference file of `skills/cerne-authoring/`. Then check that `cerne guide "<the question an agent would ask, without the feature's name>"` answers it at rank 1.
- Commits: Conventional Commits, ending with a `Co-Authored-By:` trailer naming the model that actually wrote the change.
- Observer / memory sessions: every turn emits exactly one correctly-tagged output (`observation` or `summary`, as asked), never empty, with no commentary about the tag. Skip a checkpoint when nothing happened since the last summary.
