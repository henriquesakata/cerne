# cerne

This file holds only what every task here needs and the code does not tell. Everything else lives in cerne.

## Use cerne

- Start with `cerne next`. For a card, `cerne context <id>` brings its document and the notes that apply to it.
- Before you decide or debug something, run `cerne search "<topic>"`: it may be decided or solved already. `cerne show <id>` opens one entity.
- Register the work before you start it (`cerne feature new`, `cerne bug new`, `cerne work start`).
- Learned something the code does not tell? Record it with `cerne note new`, not here.
- `accept` and the PR merge are the owner's. Who approves a spec: `cerne next <id>` says.
- How to do anything else: `cerne guide "<question>"`.

## Build / test / run

```bash
go build -ldflags="-s -w" -o bin/cerne ./cmd/cerne   # bin/cerne.exe on Windows
go vet ./... && go test ./... -count=1 -timeout 30m  # full suite; the PR's CI runs it
sh scripts/preflight.sh                              # green before the push that opens a PR (needs gitleaks)
```

- The `cerne` on PATH is the latest release, without your change: run `./bin/cerne …`, and `./bin/cerne ui --port 7718` to see a screen.
- Never `go install ./cmd/cerne`: it shadows the release, and every session and hook would run your branch.
- Never commit `docs.lock` or `ui/dist`: CI writes both on `main`.

## Conventions

- TDD, strictly: write the failing test, run it red, implement minimally, run it green, commit. One concern per commit.
- Minimal surface: no speculative API; export only what has a consumer.
- Layers: domain pure, store below app, cli and server outermost (checked by `e2e/boundaries_test.go`).
- Language (N-0068): everything an agent reads is English (code, CLI output, hooks, skills, prompts). Only document content follows the project's `docs_language`. The React UI follows the viewer's locale.
- A screen change (`ui/src/**`) gets an `impeccable` pass before the merge, planned in the spec (N-0289).
- A new command or a changed flow lands with its explanation in the same PR, and `cerne guide` finds it (N-0245).
- Commits: Conventional Commits, ending with a `Co-Authored-By:` trailer naming the model that actually wrote the change.
