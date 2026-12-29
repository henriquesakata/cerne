#!/bin/sh
# Before a push (B-0096): what the PR's CI fails on most, in minutes, without
# the full suite. go vet, every package whole except the four that build real
# projects or servers per test (internal/cli, internal/app, internal/server,
# e2e: minutes each), and the repo-wide guard tests of the first three, by
# name. e2e runs whole when the diff feeds it (.claude/agents/dev.md). The full
# suite runs only on the PR's CI.
#   sh scripts/preflight.sh
#
# The environment is stripped like the CI runner's: a test that passes only in
# an agent shell (CLAUDECODE, CERNE_ACTOR, CODEX_THREAD_ID...) or only with
# your ~/.gitconfig or your 'go env -w' settings fails here too.
#
# A new test in internal/cli, internal/app or internal/server that checks the
# whole repo (a contract, a golden, a list that must cover every verb) needs a
# name GUARDS matches; scripts/preflight_test.sh pins the ones that have failed
# a PR.
set -eu

GUARDS='English|Golden|KeepsTodays|Contract|^TestEvery|^TestNo[A-Z]|LifecycleMarks|IsClassified|PromptBuilder|ProtocolGuidance|^TestRefusal|HarnessIndependent|^TestDecodeHookInput_CopilotCamelCase$|^TestMCP_ToolMatchesJSONCommand$'

if [ -z "${PREFLIGHT_CLEAN:-}" ]; then
	exec env -i PREFLIGHT_CLEAN=1 HOME="$HOME" PATH="$PATH" TMPDIR="${TMPDIR:-/tmp}" \
		GIT_CONFIG_GLOBAL=/dev/null GIT_CONFIG_NOSYSTEM=1 GOENV=off sh "$0" "$@"
fi
cd "$(dirname "$0")/.."

go vet ./...
nice go test $(go list ./... | grep -v -e '/internal/cli$' -e '/internal/app$' -e '/internal/server$' -e '/e2e$') -count=1 -timeout 30m
nice go test ./internal/cli ./internal/app ./internal/server -run "$GUARDS" -count=1 -timeout 30m
echo "preflight: ok; the full suite runs on the PR's CI"
