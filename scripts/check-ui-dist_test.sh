#!/bin/sh
# Tests for scripts/check-ui-dist.sh (F-0818), on a throwaway repository and a
# worktree of it, with the environment preflight.sh leaves.
#   sh scripts/check-ui-dist_test.sh
here=$(cd "$(dirname "$0")" && pwd)
tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT
fail=0
export GIT_CONFIG_GLOBAL=/dev/null GIT_CONFIG_NOSYSTEM=1
export GIT_AUTHOR_NAME=t GIT_AUTHOR_EMAIL=t@t GIT_COMMITTER_NAME=t GIT_COMMITTER_EMAIL=t@t

# check <name> <exit> <text> [dir]: run the script in dir and see its exit and output.
check() {
  out=$(cd "${4:-$tmp/repo}" && sh "$here/check-ui-dist.sh" 2>&1); rc=$?
  if [ "$rc" = "$2" ] && { [ -z "$3" ] || printf '%s' "$out" | grep -qF -- "$3"; }; then
    echo "ok   $1"
  else
    echo "FAIL $1 (exit $rc): $out"; fail=1
  fi
}
commit() { git -C "$1" add -A && git -C "$1" commit -qm "$2"; }

r=$tmp/repo
git init -q -b main "$r"
mkdir -p "$r/ui/dist" "$r/ui/src"
echo built > "$r/ui/dist/app.js"
echo source > "$r/ui/src/app.tsx"
commit "$r" base
git -C "$r" update-ref refs/remotes/origin/main HEAD
git -C "$r" switch -qc feature

# F-0818 crit. 1: the branch's commits carry another ui/dist.
echo changed > "$r/ui/src/app.tsx"; commit "$r" src
check "a clean branch passes" 0 ""
echo dirty > "$r/ui/dist/app.js"
check "an uncommitted ui/dist is not in the branch" 0 ""
echo extra > "$r/ui/dist/new.js"; commit "$r" dist
check "a committed ui/dist fails" 1 'git restore --source="$(git merge-base origin/main HEAD)" --staged --worktree ui/dist'
check "the failure cites the note" 1 "cerne show N-0291"
(cd "$r" && git restore --source="$(git merge-base origin/main HEAD)" --staged --worktree ui/dist && git commit -qm fix)
check "the printed fix works" 0 ""
git -C "$r" worktree add -q "$tmp/wt" -b in-worktree
echo other > "$tmp/wt/ui/dist/app.js"; commit "$tmp/wt" dist
check "fails inside a worktree" 1 "cerne show N-0291" "$tmp/wt"

# main moved on with its own dist after the branch left: not the branch's.
git -C "$r" switch -q main
echo rebuilt > "$r/ui/dist/app.js"; commit "$r" rebuild
git -C "$r" update-ref refs/remotes/origin/main HEAD
git -C "$r" switch -q feature
check "a newer dist on origin/main is not the branch's" 0 ""

# F-0818 crit. 3: deletes and renames pass; no origin/main or a shallow clone
# fail with the fetch that solves it.
git -C "$r" switch -qc deletes main
git -C "$r" rm -q ui/src/app.tsx; commit "$r" delete
check "a branch that only deletes passes" 0 ""
git -C "$r" switch -qc renames main
git -C "$r" mv ui/src/app.tsx ui/src/main.tsx; commit "$r" rename
check "a branch that only renames passes" 0 ""

git clone -q --single-branch -b deletes "file://$r" "$tmp/lone"
git -C "$tmp/lone" update-ref -d refs/remotes/origin/main
check "no origin/main fails with the fetch" 1 "git fetch origin main:refs/remotes/origin/main" "$tmp/lone"
(cd "$tmp/lone" && git fetch -q origin main:refs/remotes/origin/main)
check "the printed fetch works" 0 "" "$tmp/lone"

git -C "$r" switch -q main
echo more >> "$r/ui/src/app.tsx"; commit "$r" ahead
git clone -q --depth 1 --no-single-branch -b deletes "file://$r" "$tmp/shallow"
check "a shallow clone fails with the fetch" 1 "git fetch --unshallow origin" "$tmp/shallow"
(cd "$tmp/shallow" && git fetch -q --unshallow origin)
check "the printed unshallow works" 0 "" "$tmp/shallow"

[ $fail = 0 ]
