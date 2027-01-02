#!/bin/sh
# Tests for .github/scripts/ui-dist-push.sh against a local bare remote (F-0652).
#   sh .github/scripts/ui-dist-push_test.sh
here=$(cd "$(dirname "$0")" && pwd)
tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT
fail=0
ok() { echo "ok   $1"; }
bad() { echo "FAIL $1"; fail=1; }

# fresh <name>: a bare remote plus a clone with ui/src and ui/dist on main.
fresh() {
  git init -q --bare -b main "$tmp/$1.git"
  git clone -q "$tmp/$1.git" "$tmp/$1" 2>/dev/null
  (cd "$tmp/$1" && git config user.name t && git config user.email t@t && mkdir -p ui/src ui/dist \
    && echo v1 >ui/src/a && echo v1 >ui/dist/a && git add -A && git commit -qm init && git push -q origin HEAD:main)
}
run() { # run <name> <build cmd>; extra env passes through
  (cd "$tmp/$1" && UI_DIST_PAUSE=0 UI_DIST_CMD="$2" sh "$here/ui-dist-push.sh" >"$tmp/$1.out" 2>&1)
}
remote_log() { git -C "$tmp/$1.git" log --format=%an%n%B main -n1; }

# F-0652 crit. 1: no change in ui/dist -> no commit.
fresh same
run same 'echo v1 >ui/dist/a'
[ "$(git -C "$tmp/same.git" rev-list --count main)" = 1 ] && ok "no commit when the dist is unchanged" || bad "no commit when the dist is unchanged"

# F-0652 crit. 1, 5: a changed dist is committed by cerne-ci, without [skip ci], and pushed.
fresh changed
run changed 'echo v2 >ui/dist/a'
log=$(remote_log changed)
case "$log" in
  *cerne-ci*"chore(ui): rebuild ui/dist"*) ok "dist commit pushed with an identifiable author and message" ;;
  *) bad "dist commit pushed ($log)" ;;
esac
case "$log" in *"[skip ci]"*) bad "no [skip ci]" ;; *) ok "no [skip ci] in the commit" ;; esac

# F-0652 crit. 1: main advanced meanwhile -> fetch, reset, REBUILD (the build sees the new tree), push.
fresh race
git clone -q "$tmp/race.git" "$tmp/other" 2>/dev/null
(cd "$tmp/other" && git config user.name o && git config user.email o@o && echo v2 >ui/src/a)
cmd='cp ui/src/a ui/dist/a; cp ui/src/a ui/dist/b; if [ ! -f "'$tmp'/raced" ]; then touch "'$tmp'/raced"; (cd "'$tmp'/other" && git commit -qam ui && git push -q origin HEAD:main); fi'
run race "$cmd"
[ "$(git -C "$tmp/race.git" show main:ui/dist/b)" = v2 ] && [ "$(git -C "$tmp/race.git" rev-list --count main)" = 3 ] \
  && ok "retry rebuilds on the new tip" || { bad "retry rebuilds on the new tip"; cat "$tmp/race.out"; }

# F-0652 crit. 1: a changed path outside ui/dist is refused.
fresh stray
run stray 'echo v2 >ui/dist/a; echo x >ui/src/a'
rc=$?
[ "$rc" != 0 ] && [ "$(git -C "$tmp/stray.git" rev-list --count main)" = 1 ] && ok "refuses paths outside ui/dist" || bad "refuses paths outside ui/dist"

# B-0209: main moves between the server's check and its ref update: retried. The
# update hook runs exactly there; the wording is the local git's.
fresh mid
cat >"$tmp/mid.git/hooks/update" <<'EOF'
#!/bin/sh
[ -f raced ] && exit 0
: >raced
c=$(git -c user.name=o -c user.email=o@o commit-tree -p refs/heads/main -m other 'refs/heads/main^{tree}')
git update-ref refs/heads/main "$c"
EOF
chmod +x "$tmp/mid.git/hooks/update"
run mid 'echo v2 >ui/dist/a' && [ "$(git -C "$tmp/mid.git" show main:ui/dist/a)" = v2 ] \
  && git -C "$tmp/mid.git" log --format=%s main | grep -qx other \
  && ok "retries when main moves during the push" || { bad "retries when main moves during the push"; cat "$tmp/mid.out"; }

# B-0209: both wordings of that race, whatever git runs here: a fake git in PATH
# refuses the first push only.
mkdir "$tmp/bin"
cat >"$tmp/bin/git" <<'EOF'
#!/bin/sh
if [ "$1" = push ] && [ ! -f "$FAKE_PUSHED" ]; then
  : >"$FAKE_PUSHED"
  echo " ! [remote rejected] HEAD -> main ($FAKE_REASON)" >&2
  exit 1
fi
exec "$REAL_GIT" "$@"
EOF
chmod +x "$tmp/bin/git"
real_git=$(command -v git)
n=0
for reason in "cannot lock ref 'refs/heads/main': is at 71fa311 but expected 6f9fe1c" "incorrect old value provided"; do
  n=$((n+1))
  fresh "word$n"
  (export PATH="$tmp/bin:$PATH" REAL_GIT="$real_git" FAKE_REASON="$reason" FAKE_PUSHED="$tmp/word$n.pushed"; run "word$n" 'echo v2 >ui/dist/a') \
    && [ "$(git -C "$tmp/word$n.git" show main:ui/dist/a)" = v2 ] \
    && ok "retries on: $reason" || { bad "retries on: $reason"; cat "$tmp/word$n.out"; }
done

# B-0209: a lock file left on the server never clears: one attempt, refused.
fresh locked
: >"$tmp/locked.git/refs/heads/main.lock"
run locked 'echo v2 >ui/dist/a'
rc=$?
[ "$rc" != 0 ] && grep -q 'push was refused' "$tmp/locked.out" && ! grep -q 'fetching and' "$tmp/locked.out" \
  && ok "a leftover ref lock is not retried" || { bad "a leftover ref lock is not retried"; cat "$tmp/locked.out"; }

exit $fail
