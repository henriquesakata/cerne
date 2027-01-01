#!/bin/sh
# Tests for scripts/check-secrets.sh (F-0818), on a throwaway repository and a
# worktree of it, with the environment preflight.sh leaves. Needs gitleaks.
#   sh scripts/check-secrets_test.sh
here=$(cd "$(dirname "$0")" && pwd)
command -v gitleaks >/dev/null || { echo "FAIL gitleaks is not installed"; exit 1; }
tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT
fail=0
export GIT_CONFIG_GLOBAL=/dev/null GIT_CONFIG_NOSYSTEM=1
export GIT_AUTHOR_NAME=t GIT_AUTHOR_EMAIL=t@t GIT_COMMITTER_NAME=t GIT_COMMITTER_EMAIL=t@t

# check <name> <exit> <text> [dir]: run the script in dir and see its exit and output.
check() {
  out=$(cd "${4:-$tmp/repo}" && sh "$here/check-secrets.sh" 2>&1); rc=$?
  if [ "$rc" = "$2" ] && { [ -z "$3" ] || printf '%s' "$out" | grep -qF -- "$3"; }; then
    echo "ok   $1"
  else
    echo "FAIL $1 (exit $rc): $out"; fail=1
  fi
}
commit() { git -C "$1" add -A && git -C "$1" commit -qm "$2"; }

# A fake value shaped like a token, split so that no commit of cerne holds it (N-0298).
leak="sample = \"glpat-""abcdefghij0123456789\""

r=$tmp/repo
git init -q -b main "$r"
echo a > "$r/a.txt"
echo "$leak" > "$r/old.go" # already on origin/main: not the branch's
commit "$r" base
git -C "$r" update-ref refs/remotes/origin/main HEAD
git -C "$r" switch -qc feature

# F-0818 crit. 2: a value gitleaks refuses, in a commit of the branch.
echo b > "$r/b.txt"; commit "$r" clean
check "a clean branch passes" 0 ""
git -C "$r" worktree add -q "$tmp/wt" -b in-worktree
echo "$leak" > "$tmp/wt/leak.go"; commit "$tmp/wt" leak
check "a secret fails inside a worktree" 1 "leak.go" "$tmp/wt"
check "the failure says what to do" 1 "rewrite that commit" "$tmp/wt"
check "the failure cites the note" 1 "cerne show N-0298" "$tmp/wt"
git -C "$tmp/wt" rm -q leak.go; commit "$tmp/wt" removed
check "a later commit that removes it does not help" 1 "leak.go" "$tmp/wt"

git -C "$r" switch -qc leaks feature
echo "$leak" > "$r/leak.go"; commit "$r" leak
hash=$(git -C "$r" rev-parse HEAD)
printf '[extend]\nuseDefault = true\n[[allowlists]]\npaths = ["leak"]\n' > "$r/.gitleaks.toml"
check "an uncommitted .gitleaks.toml does not count" 1 "leak.go"
echo "$hash:leak.go:gitlab-pat:1" > "$r/.gitleaksignore"
rm "$r/.gitleaks.toml"
check "an uncommitted .gitleaksignore does not count" 1 "leak.go"
commit "$r" ignore
check "a committed .gitleaksignore does" 0 ""
git -C "$r" switch -qc allowed feature
echo "$leak" > "$r/leak.go"
printf '[extend]\nuseDefault = true\n[[allowlists]]\npaths = ["leak"]\n' > "$r/.gitleaks.toml"
commit "$r" allowed
rm "$r/.gitleaks.toml"
check "the committed .gitleaks.toml counts, even when deleted on disk" 0 ""
git -C "$r" checkout -q -- .gitleaks.toml

# F-0818 crit. 2: a value that only a merge commit adds, and what would blank
# the diff gitleaks reads.
git -C "$r" switch -q main
echo theirs > "$r/a.txt"; commit "$r" theirs
git -C "$r" update-ref refs/remotes/origin/main HEAD
git -C "$r" switch -qc evil feature
git -C "$r" merge -q --no-ff --no-commit main
echo "$leak" > "$r/evil.go"; commit "$r" merge
check "a value written into a merge fails" 1 "evil.go"
git -C "$r" switch -qc conflict feature
echo ours > "$r/a.txt"; commit "$r" ours
git -C "$r" merge -q main >/dev/null 2>&1
echo "$leak" > "$r/a.txt"; commit "$r" resolved
check "a value written while resolving a conflict fails" 1 "a.txt"
git -C "$r" switch -q main
echo "$leak" > "$r/theirs.go"; commit "$r" "on main"
git -C "$r" update-ref refs/remotes/origin/main HEAD
git -C "$r" switch -qc merged feature
git -C "$r" merge -q --no-ff --no-edit main
check "a clean merge of a main that holds a value passes" 0 ""

git -C "$r" switch -qc blanked feature
echo "$leak" > "$r/leak.go"; commit "$r" leak
git -C "$r" config color.ui always
check "color.ui always does not blank the scan" 1 "leak.go"
git -C "$r" config --unset color.ui
mkdir -p "$r/.git/info"
echo '*.go -diff' > "$r/.git/info/attributes"
check "an attribute -diff does not blank the scan" 1 "leak.go"
rm "$r/.git/info/attributes"
git -C "$r" switch -qc nul feature
printf '%s\n\000\n' "$leak" > "$r/nul.go"; commit "$r" nul
check "a NUL byte does not blank the scan" 1 "nul.go"
git -C "$r" switch -qc textconv feature
echo "$leak" > "$r/leak.go"; commit "$r" leak
git -C "$r" config diff.blank.textconv true
echo '*.go diff=blank' > "$r/.git/info/attributes"
check "a textconv driver does not blank the scan" 1 "leak.go"
git -C "$r" config --unset diff.blank.textconv
rm "$r/.git/info/attributes"
git -C "$r" switch -qc image feature
cp "$here/../$(git -C "$here/.." ls-files '*.png' | head -1)" "$r/image.png"; commit "$r" image
check "a PNG of the repository passes" 0 "no leaks found"

# a git older than 2.36 cannot redo a merge: the check says so and fails.
mkdir "$tmp/oldgit"
cat > "$tmp/oldgit/git" <<EOF
#!/bin/sh
for a; do [ "\$a" != --diff-merges=remerge ] || { echo "fatal: unknown value for --diff-merges: remerge" >&2; exit 128; }; done
exec "$(command -v git)" "\$@"
EOF
chmod +x "$tmp/oldgit/git"
old=$PATH
PATH=$tmp/oldgit:$old
check "a git too old for merges fails saying so" 1 "git 2.36 or newer"
PATH=$old
git -C "$r" switch -q main

# F-0818 crit. 3: what stops the check fails it, with what to do.
git -C "$r" switch -qc deletes main
git -C "$r" rm -q a.txt; commit "$r" delete
check "a branch that only deletes passes" 0 ""
git -C "$r" switch -qc renames main
git -C "$r" mv a.txt c.txt; commit "$r" rename
check "a branch that only renames passes" 0 ""

out=$(cd "$r" && PATH=/usr/bin:/bin sh "$here/check-secrets.sh" 2>&1); rc=$?
[ $rc = 1 ] && printf '%s' "$out" | grep -qF "brew install gitleaks" \
  && echo "ok   without gitleaks it fails saying how to install it" || { echo "FAIL without gitleaks (exit $rc): $out"; fail=1; }

mkdir "$tmp/bin"
printf '#!/bin/sh\necho "gitleaks broke" >&2\nexit 126\n' > "$tmp/bin/gitleaks"
chmod +x "$tmp/bin/gitleaks"
old=$PATH
PATH=$tmp/bin:$old
check "a gitleaks that fails, fails" 1 "gitleaks did not finish"
# gitleaks 8 exits 0 when its git fails, and only logs it.
printf '#!/bin/sh\necho "10:00PM ERR [git] fatal: bad object" >&2\necho "10:00PM INF no leaks found" >&2\n' > "$tmp/bin/gitleaks"
check "a git error inside gitleaks fails" 1 "gitleaks did not finish"
PATH=$old
mkdir "$tmp/plain"
check "outside a repository it fails" 1 "git cannot read this checkout" "$tmp/plain"

git clone -q --single-branch -b deletes "file://$r" "$tmp/lone"
git -C "$tmp/lone" update-ref -d refs/remotes/origin/main
check "no origin/main fails with the fetch" 1 "git fetch origin main:refs/remotes/origin/main" "$tmp/lone"

git -C "$r" switch -q main
echo more >> "$r/a.txt"; commit "$r" ahead
git clone -q --depth 1 --no-single-branch -b deletes "file://$r" "$tmp/shallow"
check "a shallow clone fails with the fetch" 1 "git fetch --unshallow origin" "$tmp/shallow"
(cd "$tmp/shallow" && git fetch -q --unshallow origin)
check "the printed unshallow works" 0 "" "$tmp/shallow"

# B-0202: the CI reads what a merge commit adds. The command of gitleaks.yml,
# with its own --log-opts, on a history of its own: old.go above would be a
# finding in every branch of the first one.
opts=$(sed -n 's/^ *--log-opts="\([^"]*\)" *$/\1/p; s/^ *--log-opts=\([^" ]*\) *$/\1/p' "$here/../.github/workflows/gitleaks.yml")
[ -n "$opts" ] || { echo "FAIL .github/workflows/gitleaks.yml has no line holding only --log-opts=VALUE or --log-opts=\"VALUES\""; exit 1; }
# ci <name> <exit> <text>: scan the branch checked out as the CI does.
ci() {
  out=$(cd "$c" && gitleaks git . --redact --no-banner --no-color --verbose --log-opts="$opts" 2>&1); rc=$?
  if [ "$rc" = "$2" ] && printf '%s' "$out" | grep -qF -- "$3" && ! printf '%s' "$out" | grep -q '^[^ ]* ERR '; then
    echo "ok   $1"
  else
    echo "FAIL $1 (exit $rc): $out"; fail=1
  fi
}

c=$tmp/ci
git init -q -b main "$c"
echo a > "$c/a.txt"; commit "$c" base
git -C "$c" switch -qc side
echo b > "$c/b.txt"; commit "$c" side
git -C "$c" switch -q main
echo theirs > "$c/a.txt"; commit "$c" theirs
git -C "$c" switch -qc clean side
git -C "$c" merge -q --no-ff --no-edit main
ci "CI passes a clean history with a merge" 0 "no leaks found"
echo "$leak" > "$c/leak.go"; commit "$c" leak
ci "CI fails a value of an ordinary commit" 1 "leak.go"
git -C "$c" switch -qc evil side
git -C "$c" merge -q --no-ff --no-commit main
echo "$leak" > "$c/evil.go"; commit "$c" merge
ci "CI fails a value written into a merge" 1 "evil.go"
git -C "$c" switch -qc conflict side
echo ours > "$c/a.txt"; commit "$c" ours
git -C "$c" merge -q main >/dev/null 2>&1
echo "$leak" > "$c/a.txt"; commit "$c" resolved
ci "CI fails a value written while resolving a conflict" 1 "a.txt"

[ $fail = 0 ]
