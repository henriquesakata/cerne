#!/bin/sh
# The repository is public: a secret is out the moment it is pushed. Runs
# gitleaks on the commits of the branch that origin/main does not have, with the
# rules of the last commit, never those of the working tree.
# Called by scripts/preflight.sh; gitleaks.yml scans the whole history on push.
#   sh scripts/check-secrets.sh
# cerne:enforces N-0298
set -eu
fail() {
	echo "check-secrets: $1 (why: cerne show N-0298)" >&2
	exit 1
}

command -v gitleaks >/dev/null ||
	fail "gitleaks is not installed: run 'brew install gitleaks' (or see https://github.com/gitleaks/gitleaks#installing), then run this again"
top=$(git rev-parse --show-toplevel) || fail "git cannot read this checkout: fix the error above and run it again"
cd "$top"
git rev-parse -q --verify refs/remotes/origin/main >/dev/null ||
	fail "origin/main is not on this machine: run 'git fetch origin main:refs/remotes/origin/main'"
if ! git merge-base refs/remotes/origin/main HEAD >/dev/null; then
	[ "$(git rev-parse --is-shallow-repository)" != true ] ||
		fail "the clone is too shallow to find where the branch left origin/main: run 'git fetch --unshallow origin'"
	fail "git finds no point where the branch left origin/main: run 'git fetch origin main'"
fi

tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT
printf '[extend]\nuseDefault = true\n' >"$tmp/config.toml"
: >"$tmp/.gitleaksignore"
for file in .gitleaks.toml:config.toml .gitleaksignore:.gitleaksignore; do
	entry=$(git ls-tree HEAD -- "${file%:*}") || fail "git cannot read HEAD: fix the error above and run it again"
	[ -z "$entry" ] || git show "HEAD:${file%:*}" >"$tmp/${file#*:}" ||
		fail "git cannot read ${file%:*} of HEAD: fix the error above and run it again"
done

# git prints no diff for a merge unless it redoes it and shows what the commit
# added on top (git 2.36). An older git would scan merges as empty.
git log -1 --diff-merges=remerge --format= HEAD >/dev/null 2>&1 ||
	fail "git 2.36 or newer is needed to read what a merge commit adds: update git and run this again"

# The flags keep the diff whole whatever the repository sets: no colour, no
# textconv, and a file marked binary (or holding a NUL) read as text.
# The git directory and not the checkout, and an explicit ignore path: gitleaks
# reads a .gitleaksignore from both the source and the current directory.
rc=0
gitleaks git "$(git rev-parse --absolute-git-dir)" --config "$tmp/config.toml" --gitleaks-ignore-path "$tmp" \
	--log-opts="--diff-merges=remerge --no-color --no-textconv --text refs/remotes/origin/main..HEAD" --redact --verbose --no-banner --no-color --exit-code 3 >"$tmp/out" 2>&1 || rc=$?
cat "$tmp/out"
[ $rc != 3 ] ||
	fail "a commit of this branch holds something shaped like a secret: rewrite that commit (a new one on top does not fix it); a fake value for a test is written split in two literals"
# gitleaks exits 0 when its git fails, and only logs an error.
if [ $rc != 0 ] || grep -q '^[^ ]* ERR ' "$tmp/out"; then
	fail "gitleaks did not finish: fix the error above and run it again"
fi
