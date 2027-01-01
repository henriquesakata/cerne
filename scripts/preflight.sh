#!/bin/sh
# Before a push (B-0096): what the PR's CI fails on most, in minutes, without
# the full suite. The function size check, ui/dist and secrets in the branch's
# commits (gitleaks must be installed), go vet, every package whole except the four that build real
# projects or servers per test (internal/cli, internal/app, internal/server,
# e2e: minutes each), and the repo-wide guard tests of the first three, by
# name. e2e runs whole when the diff feeds it (.claude/agents/dev.md). The full
# suite runs only on the PR's CI.
#   sh scripts/preflight.sh
#
# The environment is stripped like the CI runner's: a test that passes only in
# an agent shell (CLAUDECODE, CERNE_ACTOR, CODEX_THREAD_ID...) or only with
# your ~/.gitconfig fails here too.
#
# A new test in internal/cli, internal/app or internal/server that checks the
# whole repo (a contract, a golden, a list that must cover every verb) needs a
# name GUARDS matches; scripts/preflight_test.sh pins the ones that have failed
# a PR.
set -eu

GUARDS='English|Golden|KeepsTodays|Contract|^TestEvery|^TestNo[A-Z]|^TestOnly[A-Z]|LifecycleMarks|IsClassified|PromptBuilder|ProtocolGuidance|^TestRefusal|HarnessIndependent|^TestDecodeHookInput_CopilotCamelCase$|^TestMCP_ToolMatchesJSONCommand$'

if [ -z "${PREFLIGHT_CLEAN:-}" ]; then
	exec env -i PREFLIGHT_CLEAN=1 HOME="$HOME" PATH="$PATH" TMPDIR="${TMPDIR:-/tmp}" \
		GIT_CONFIG_GLOBAL=/dev/null GIT_CONFIG_NOSYSTEM=1 sh "$0" "$@"
fi
cd "$(dirname "$0")/.."

# The function size check, first and apart: on a clean clone and without the
# machine's go and git settings, so that no ignored file or exported variable
# turns it off with no trace in the diff (F-0782). The other steps do read the go
# env file: scripts/benchmark.sh sets up its runs there.
commit=$(mktemp -d)
trap 'rm -rf "$commit"' EXIT
env -i HOME="$HOME" PATH="$PATH" TMPDIR="${TMPDIR:-/tmp}" \
	GIT_CONFIG_GLOBAL=/dev/null GIT_CONFIG_NOSYSTEM=1 GOENV=off sh -euc '
	git clone -q --shared --no-checkout --template= . "$1"
	cd "$1"
	git checkout -q HEAD -- go.mod go.sum internal/funclen ":(glob)**/*.go"
	go test ./internal/funclen -count=1' sh "$commit"

# The checks that a push would reveal too late (F-0818): ui/dist in the
# commits of the branch, and a secret in them.
sh scripts/check-ui-dist.sh
sh scripts/check-secrets.sh

go vet ./...
nice go test $(go list ./... | grep -v -e '/internal/cli$' -e '/internal/app$' -e '/internal/server$' -e '/e2e$') -count=1 -timeout 30m
nice go test ./internal/cli ./internal/app ./internal/server -run "$GUARDS" -count=1 -timeout 30m
echo "preflight: ok; the full suite runs on the PR's CI"
