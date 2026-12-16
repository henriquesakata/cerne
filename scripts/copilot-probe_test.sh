#!/bin/sh
# Tests for scripts/copilot-probe.sh (F-0631 criterion 3).
#   sh scripts/copilot-probe_test.sh
# Runs setup, run cli, collect and teardown against a fake `copilot` on PATH
# that fires the capture hooks of the fixture with recorded payloads: no
# network, no real login, no credit. HOME is a throwaway directory, and the
# test fails when anything under its ~/.copilot or ~/.claude changes after
# teardown, when a collected fixture carries the HOME path or an environment
# name outside the closed list, or when a run prints no surface and version.
here=$(cd "$(dirname "$0")" && pwd)
root=$(dirname "$here")
fail=0
ok() { echo "ok   $1"; }
bad() { echo "FAIL $1"; fail=1; }

command -v go >/dev/null 2>&1 || { echo "skip copilot-probe_test.sh: go is not installed"; exit 0; }

work=$(mktemp -d)
trap '[ -n "${KEEP:-}" ] || rm -rf "$work"' EXIT INT TERM
work=$(cd -P "$work" && pwd)

# go keeps its caches under the real HOME; the fake HOME must not make it
# rebuild or re-download.
GOCACHE=$(go env GOCACHE)
GOMODCACHE=$(go env GOMODCACHE)
export GOCACHE GOMODCACHE

if [ -n "${CERNE_BIN:-}" ]; then
  cerne=$CERNE_BIN
else
  cerne=$work/cerne
  (cd "$root" && go build -ldflags="-s -w" -o "$cerne" ./cmd/cerne) || { bad "go build ./cmd/cerne"; exit 1; }
fi

fhome=$work/home
mkdir -p "$fhome/.copilot" "$fhome/.claude" "$fhome/bin" "$work/outside" "$work/repo/internal/hooks"
echo '{"banner":"never"}' >"$fhome/.copilot/config.json"
echo '{"hooks":{}}' >"$fhome/.claude/settings.json"
echo '[]' >"$work/repo/internal/hooks/copilot_probes.json"

# The fake copilot: --version, and -p <prompt> runs the capture hooks of the
# working directory (only the ones the probe wrote) with recorded payloads.
cat >"$fhome/bin/copilot" <<'FAKE'
#!/bin/sh
case ${1:-} in
  --version)
    # A broken native binary (seen on 1.0.128 after an in-place update) dies
    # before printing a version, with a path that holds digits.
    if [ -e "$HOME/.fake-copilot-broken" ]; then
      echo "dyld[1]: failed to set up thread local variables for '/x/node/v24.14.1/copilot'" >&2
      exit 1
    fi
    echo "GitHub Copilot CLI 1.0.126-4."; exit 0 ;;
esac
[ -n "${COPILOT_HOME:-}" ] || exit 3
printf '%s\n' "$*" >>"$COPILOT_HOME/.calls"
# Copilot CLI 1.0.118: --trust-folder takes no value (it trusts the working
# directory), and -p denies every tool that needs approval unless
# --allow-all-tools is given. Refuse the way the real CLI does.
prev=
for a in "$@"; do
  if [ "$prev" = --trust-folder ]; then
    case $a in -*) ;; *) echo "Error: Invalid command format." >&2; exit 1 ;; esac
  fi
  prev=$a
done
case " $* " in *" --allow-all-tools "*) ;; *) echo "Error: tools denied without --allow-all-tools" >&2; exit 1 ;; esac
# 1.0.128: --trust-folder only in a prompt-mode session.
case " $* " in *" --trust-folder "*) case " $* " in *" -p "*) ;; *) echo "--trust-folder requires a new local prompt-mode session (-p/--prompt or piped stdin)." >&2; exit 1 ;; esac ;; esac
# The first line of a prompt file names the cells it covers, for the checklist
# test; it is metadata, not part of the prompt.
case "$*" in *"capabilities:"*) echo "Error: the capabilities line reached the model" >&2; exit 1 ;; esac
data=@TESTDATA@
nonces=
for f in .github/hooks/*.json .claude/settings.json; do
  [ -f "$f" ] || continue
  grep -h '"bash"\|"command"' "$f" | grep 'PROBE_DIR=' | sed 's/^[^:]*: *"//; s/",\{0,1\}$//' | while read -r line; do
    printf '%s\n' "$line"
  done
done | sort -u >"$COPILOT_HOME/.hooks"
while read -r cmd; do
  token=${cmd##* }
  name=${token#*-}
  payload=$data/$(printf '%s' "$name" | tr 'A-Z' 'a-z').json
  [ -f "$payload" ] || payload=$data/pretooluse.json
  # The decoy must never reach a capture: it is not on the closed list.
  out=$(sed -e "s|@PWD@|$PWD|g" -e "s|@HOME@|$HOME|g" "$payload" | CERNE_LLM_API_KEY=decoy-secret-value COPILOT_CLI=1 AI_AGENT=fake CERNE_ACTOR=agent sh -c "$cmd")
  n=$(printf '%s' "$out" | grep -o 'PROBE-[A-Za-z0-9_-]*')
  [ -z "$n" ] || nonces="$nonces $n"
done <"$COPILOT_HOME/.hooks"
mkdir -p "$COPILOT_HOME/session-state/s1"
{
  echo '{"type":"session.start","data":{"copilotVersion":"1.0.126-4","producer":"copilot-agent"}}'
  echo "{\"type\":\"assistant.message\",\"data\":{\"content\":\"tokens:$nonces\"}}"
} >"$COPILOT_HOME/session-state/s1/events.jsonl"
exit 0
FAKE
# env -i strips the environment the fake would read, so the path is baked in.
sed "s|@TESTDATA@|$here/copilot-probe/testdata|" "$fhome/bin/copilot" >"$fhome/bin/copilot.new" && mv "$fhome/bin/copilot.new" "$fhome/bin/copilot"
chmod +x "$fhome/bin/copilot"

# Everything below runs as the fake HOME.
HOME=$fhome
PATH=$fhome/bin:$PATH
PROBE_PLAN=free_limited_copilot
PROBE_REPO=$work/repo
CERNE_BIN=$cerne
GIT_AUTHOR_NAME=probe GIT_AUTHOR_EMAIL=probe@example.invalid
GIT_COMMITTER_NAME=probe GIT_COMMITTER_EMAIL=probe@example.invalid
export HOME PATH PROBE_PLAN PROBE_REPO CERNE_BIN GIT_AUTHOR_NAME GIT_AUTHOR_EMAIL GIT_COMMITTER_NAME GIT_COMMITTER_EMAIL
probe="sh $here/copilot-probe.sh"

tree_sum() { (cd "$fhome" && find .copilot .claude -type f ! -path '.copilot/session-state/*' -exec shasum -a 256 {} + | sort); }

# leaks prints a line per file under $1 that carries the HOME path, a name
# outside the closed list, or the decoy value.
leaks() {
  grep -rlE -e "$fhome" -e 'CERNE_LLM_API_KEY' -e 'decoy-secret-value' "$1" 2>/dev/null
}

before=$(tree_sum)

# usage errors exit 2, and a fixture outside HOME is refused before anything is written.
$probe >/dev/null 2>&1; [ $? = 2 ] && ok "no verb exits 2" || bad "no verb must exit 2"
$probe setup web "$fhome/x" >/dev/null 2>&1; [ $? = 2 ] && ok "unknown surface exits 2" || bad "unknown surface must exit 2"
$probe setup cli "$work/outside/fx" >/dev/null 2>&1; rc=$?
{ [ $rc = 2 ] && [ ! -e "$work/outside/fx" ]; } && ok "setup outside HOME exits 2 and writes nothing" || bad "setup outside HOME: exit $rc"

# app: the one surface that writes outside the fixture; teardown undoes it.
$probe setup app "$fhome/probe-app" >"$work/setup-app.out" 2>&1 || { bad "setup app"; sed 's/^/     /' "$work/setup-app.out"; }
[ -f "$fhome/.copilot/hooks/cerne-probe.json" ] && ok "setup app writes the outside capture hook" || bad "setup app wrote no ~/.copilot/hooks/cerne-probe.json"
grep -q 'work_gate = "on"' "$fhome/probe-app/taskflow/.cernerc" && ok "setup turns the work gate on" || bad "setup left the work gate off"
# The app's hooks and shell use the real cerne cache, keyed by project_id: a
# second "taskflow" demo on the machine would hand them its clone (first app run).
pid=$(sed -n 's/^project_id = "\(.*\)"$/\1/p' "$fhome/probe-app/taskflow/.cernerc")
case $pid in taskflow-probe-app-?*) ok "setup gives the fixture its own project_id" ;; *) bad "setup left project_id = $pid" ;; esac
# The app opens each session in a git worktree of the fixture: a hook file that
# is not committed is absent there, and the probe would read "not loaded".
committed=$(git -C "$fhome/probe-app/taskflow" ls-files .github/hooks/probe.json .github/hooks/cerne.json .github/copilot/settings.json .claude/settings.json .cernerc | wc -l | tr -d ' ')
[ "$committed" = 5 ] && [ -z "$(git -C "$fhome/probe-app/taskflow" status --porcelain -- .github .claude/settings.json .cernerc)" ] \
  && ok "setup commits the hook sources, so a session worktree has them" || bad "setup left hook sources uncommitted ($committed of 5 tracked)"
echo '{"x":1}' >"$fhome/.copilot/hooks/owner-own.json"
$probe teardown "$fhome/probe-app" >/dev/null 2>&1
[ ! -e "$fhome/.copilot/hooks/cerne-probe.json" ] && [ -f "$fhome/.copilot/hooks/owner-own.json" ] && ok "teardown removes only what setup listed" || bad "teardown removed too much or too little"
rm -f "$fhome/.copilot/hooks/owner-own.json"
rmdir "$fhome/.copilot/hooks" 2>/dev/null

# a listed file the owner changed after setup is warned about and kept.
$probe setup vscode "$fhome/probe-vs" >/dev/null 2>&1
echo '{"edited":true}' >"$fhome/.copilot/hooks/cerne-probe.json"
$probe teardown "$fhome/probe-vs" >/dev/null 2>"$work/warn.err"
{ [ -f "$fhome/.copilot/hooks/cerne-probe.json" ] && grep -q 'changed since setup' "$work/warn.err"; } && ok "teardown keeps a file that changed" || bad "teardown deleted an edited file"
rm -f "$fhome/.copilot/hooks/cerne-probe.json"
rmdir "$fhome/.copilot/hooks" 2>/dev/null

# cli: setup, run with the fake, collect.
$probe setup cli "$fhome/probe-cli" >/dev/null 2>&1 || bad "setup cli"
[ ! -e "$fhome/.copilot/hooks" ] && ok "setup cli writes nothing under ~/.copilot" || bad "setup cli wrote under ~/.copilot"
[ -f "$fhome/probe-cli/taskflow/.github/agents/probe-lister.agent.md" ] && [ -f "$fhome/probe-cli/taskflow/.claude/agents/probe-lister.md" ] \
  && ok "setup writes the custom subagent for both layers" || bad "setup wrote no custom subagent"
# --plugin: a fixture with no project install, so only the plugin can act.
$probe setup cli "$fhome/probe-plugin" --plugin >"$work/setup-plugin.out" 2>&1 || { bad "setup cli --plugin"; sed 's/^/     /' "$work/setup-plugin.out"; }
pf=$fhome/probe-plugin/taskflow
{ [ -d "$pf" ] && [ ! -e "$pf/.github/hooks/cerne.json" ] && [ ! -e "$pf/.claude/hooks" ] && [ ! -e "$pf/.github/skills" ] && [ ! -e "$pf/.mcp.json" ]; } \
  && ok "setup --plugin leaves no project install" || bad "setup --plugin left a project install"
{ grep -q 'work_gate = "on"' "$pf/.cernerc" && [ -z "$(git -C "$pf" status --porcelain)" ] && git -C "$pf" log -1 --format=%s | grep -q 'copilot probe fixture'; } \
  && ok "setup --plugin turns the gate on and commits" || bad "setup --plugin: gate off or fixture uncommitted"
grep -q 'copilot plugin' "$work/setup-plugin.out" && ok "setup --plugin says how to install the plugin" || bad "setup --plugin printed no plugin step"
$probe setup cli "$fhome/probe-bad" --nope >/dev/null 2>&1; rc1=$?
$probe setup --plugin cli "$fhome/probe-bad" >/dev/null 2>&1; rc2=$?
{ [ $rc1 = 2 ] && [ $rc2 = 2 ] && [ ! -e "$fhome/probe-bad" ]; } && ok "a misplaced or unknown setup flag exits 2" || bad "setup flag errors: exit $rc1 and $rc2"
$probe run cli "$fhome/probe-cli" >"$work/run.out" 2>&1
[ "$(head -n 1 "$work/run.out")" = "cli 1.0.126-4" ] && ok "run cli starts with the surface and version" || bad "run cli first line: $(head -n 1 "$work/run.out")"
# A copilot that cannot even print its version: run cli stops before any prompt.
touch "$fhome/.fake-copilot-broken"
$probe run cli "$fhome/probe-cli" >"$work/broken.out" 2>&1
rc=$?
rm -f "$fhome/.fake-copilot-broken"
{ [ $rc = 1 ] && ! grep -q '^ran ' "$work/broken.out" && ! grep -q '^cli 4\.14' "$work/broken.out"; } \
  && ok "run cli stops when copilot --version fails" || bad "run cli with a broken copilot: exit $rc, $(tr '\n' ' ' <"$work/broken.out" | cut -c1-160)"
nprompts=$(ls "$root"/scripts/copilot-probe/prompts/*.txt | wc -l | tr -d ' ')
[ "$(grep -c '(exit 0)$' "$work/run.out")" = "$nprompts" ] && ok "run cli: every prompt accepted by copilot" || bad "run cli: a prompt was refused: $(grep -v '(exit 0)$' "$work/run.out" | tail -n +2 | tr '\n' ' ')"
# The prompts hand the agent the probe scripts, which live outside the trusted
# fixture: -p refuses a shell command on them unless the folder is added. The
# folder added is a copy outside any repository: Copilot also runs the hooks of
# an added folder's repository, and the cerne checkout's own hooks would run
# in the session (seen on CLI 1.0.128, 2026-12-16).
calls=$fhome/probe-cli/taskflow/copilot-home/.calls
n_p=$(grep -c -- '^-p ' "$calls")
n_add=$(grep -c -- "--add-dir $fhome/probe-cli/probe-scripts " "$calls")
{ [ "$n_p" -gt 0 ] && [ "$n_add" = "$n_p" ] && ! grep -q -- "--add-dir $root" "$calls" \
  && [ -f "$fhome/probe-cli/probe-scripts/env-probe.sh" ] && ! git -C "$fhome/probe-cli/probe-scripts" rev-parse 2>/dev/null; } \
  && ok "run cli adds a copy of the probe scripts, outside any repository, to every prompt" || bad "run cli: $n_add of $n_p prompts add the copied scripts folder"
# A re-run names the prompts it needs: the others cost no premium request.
: >"$calls"
$probe run cli "$fhome/probe-cli" actor gate >"$work/some.out" 2>&1
{ [ "$(grep -c '^ran ' "$work/some.out")" = 2 ] && grep -q '^ran actor ' "$work/some.out" && grep -q '^ran gate ' "$work/some.out" && [ "$(grep -c -- '^-p ' "$calls")" = 2 ]; } \
  && ok "run cli <dir> <name>... runs only the named prompts" || bad "run cli with names: $(tr '\n' ' ' <"$work/some.out")"
$probe run cli "$fhome/probe-cli" nosuch >"$work/nosuch.out" 2>&1
{ [ $? = 2 ] && ! grep -q '^ran ' "$work/nosuch.out"; } && ok "run cli with an unknown prompt exits 2 before any prompt" || bad "run cli nosuch: $(tr '\n' ' ' <"$work/nosuch.out")"

# --interactive opens one session without -p, with the same folders, for /compact.
: >"$calls"
$probe run cli "$fhome/probe-cli" --interactive </dev/null >"$work/inter.out" 2>&1
{ [ $? = 0 ] && [ "$(wc -l <"$calls" | tr -d ' ')" = 1 ] && ! grep -q -- '^-p ' "$calls" \
  && grep -q -- "--allow-all-tools --add-dir $fhome/probe-cli/probe-scripts" "$calls"; } \
  && ok "run cli --interactive opens one session without -p" || bad "run cli --interactive: $(tr '\n' ' ' <"$calls")"
$probe run cli "$fhome/probe-cli" --interactive actor >/dev/null 2>&1
[ $? = 2 ] && ok "run cli --interactive takes no prompt names" || bad "run cli --interactive with a prompt name did not exit 2"

# Parallel tool calls fire the same hook at once: each capture keeps its own file.
race=$work/race
mkdir -p "$race"
i=0
while [ $i -lt 20 ]; do
  printf '{"n":%d,"pad":"%s"}' "$i" "$(printf '%0500d' 0)" | PROBE_DIR=$race sh "$root/scripts/copilot-probe/capture.sh" src pascal-PreToolUse >/dev/null &
  i=$((i + 1))
done
wait
nraw=$(ls "$race/captures/src" | wc -l | tr -d ' ')
nok=$(for f in "$race"/captures/src/*.json; do python3 -I -c 'import json,sys; json.load(open(sys.argv[1]))' "$f" 2>/dev/null && echo y; done | wc -l | tr -d ' ')
{ [ "$nraw" = 20 ] && [ "$nok" = 20 ]; } && ok "parallel captures never share a file" || bad "parallel captures: $nraw files, $nok valid JSON of 20"
$probe collect cli "$fhome/probe-cli" >"$work/collect.out" 2>&1
rc=$?
[ "$(head -n 1 "$work/collect.out")" = "cli 1.0.126-4" ] && ok "collect starts with the surface and version" || bad "collect first line: $(head -n 1 "$work/collect.out")"
{ [ $rc = 0 ] || [ $rc = 1 ]; } && ok "collect exits 0 or 1 (exit $rc)" || bad "collect exit $rc"
fx=$work/repo/internal/cli/testdata/copilot/cli-1.0.126-4
[ -f "$fx/camel-sessionStart.github-hooks.json" ] && ok "fixtures follow <event>.<layer>.json" || bad "no fixture camel-sessionStart.github-hooks.json"
grep -q '__PROJ__' "$fx/camel-sessionStart.github-hooks.json" && ok "fixture uses __PROJ__" || bad "fixture lacks __PROJ__"
grep -q '"Live board at session start": {' "$work/repo/internal/hooks/copilot_probes.json" && ok "collect recorded the run in the matrix" || bad "matrix has no run"
bad_files=$(leaks "$work/repo")
[ -z "$bad_files" ] && ok "no fixture leaks HOME, the decoy or a foreign environment name" || bad "leaks: $bad_files"

# the leak check itself fails on a leaky fixture, naming the file.
mkdir -p "$work/leaky"
echo "cwd $fhome/x" >"$work/leaky/payload.json"
[ "$(leaks "$work/leaky")" = "$work/leaky/payload.json" ] && ok "the leak check names the leaking file" || bad "the leak check missed a HOME path"

# a run without a version fails.
rm -rf "$fhome/probe-cli/taskflow/copilot-home" "$fhome/probe-cli/taskflow/surface-version.txt"
$probe collect cli "$fhome/probe-cli" >/dev/null 2>&1 && bad "collect without a version must fail" || ok "collect without a version fails"

after=$(tree_sum)
[ "$before" = "$after" ] && ok "nothing under ~/.copilot or ~/.claude changed" || bad "files under ~/.copilot or ~/.claude changed"

[ $fail = 0 ]
