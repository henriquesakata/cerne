#!/bin/sh
# ui/dist is written only by the main-branch writer (ui-dist-build.yml, F-0652):
# the commits of a branch must carry the one origin/main had where it left.
# Called by scripts/preflight.sh; ui-dist-drift.yml repeats it on the PR.
#   sh scripts/check-ui-dist.sh
# cerne:enforces N-0291
set -eu
fail() {
	echo "check-ui-dist: $1 (why: cerne show N-0291)" >&2
	exit 1
}

top=$(git rev-parse --show-toplevel) || fail "git cannot read this checkout: fix the error above and run it again"
cd "$top"
git rev-parse -q --verify refs/remotes/origin/main >/dev/null ||
	fail "origin/main is not on this machine: run 'git fetch origin main:refs/remotes/origin/main'"
if ! base=$(git merge-base refs/remotes/origin/main HEAD); then
	[ "$(git rev-parse --is-shallow-repository)" != true ] ||
		fail "the clone is too shallow to find where the branch left origin/main: run 'git fetch --unshallow origin'"
	fail "git finds no point where the branch left origin/main: run 'git fetch origin main'"
fi

rc=0
git diff --quiet --no-ext-diff "$base" HEAD -- ui/dist || rc=$?
case $rc in
0) ;;
1) fail "the commits of this branch change ui/dist, which only main writes: keep only ui/src. Fix: git restore --source=\"\$(git merge-base origin/main HEAD)\" --staged --worktree ui/dist, then commit" ;;
*) fail "git diff failed: fix the git error above and run it again" ;;
esac
