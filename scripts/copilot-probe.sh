#!/bin/sh
# Live probe of cerne on a GitHub Copilot surface (F-0631).
#
#   scripts/copilot-probe.sh setup <cli|vscode|app|cloud> <dir>
#   scripts/copilot-probe.sh run cli <dir>
#   scripts/copilot-probe.sh collect <cli|vscode|app|cloud> <dir>
#   scripts/copilot-probe.sh teardown <dir>
#
# <dir> must sit under $HOME and must not exist: setup creates the cerne demo
# project in <dir>/taskflow, which is the probe fixture every other verb works
# on. Needs CERNE_BIN (the cerne build under test; default `cerne`) and go.
# Prints "<surface> <version>" first on run and collect; exits 0 when no cell
# failed, 1 when one did, 2 on wrong usage. The recipe is N-0284: an isolated
# COPILOT_HOME, a fixture under HOME, the payload from a tee on stdin and never
# from the log, and never a dump of the environment.
set -u

here=$(cd "$(dirname "$0")" && pwd)
root=$(dirname "$here")
probe=$here/copilot-probe
cerne=${CERNE_BIN:-cerne}
repo=${PROBE_REPO:-$root}

usage() {
  echo "usage: $0 setup <cli|vscode|app|cloud> <dir> [--plugin] | run cli <dir> [prompt... | --interactive] | collect <surface> <dir> | teardown <dir>" >&2
  exit 2
}

surface_ok() {
  case ${1:-} in cli | vscode | app | cloud) ;; *) usage ;; esac
}

# resolve prints the physical absolute path of $1, which may not exist yet.
resolve() {
  p=$1
  case $p in /*) ;; *) p=$PWD/$p ;; esac
  suffix=
  while [ ! -d "$p" ]; do
    suffix=/$(basename "$p")$suffix
    p=$(dirname "$p")
  done
  printf '%s%s\n' "$(cd -P "$p" && pwd)" "$suffix"
}

# isolate points cerne at a cache, data and config of its own, so a probe never
# touches the owner's.
isolate() {
  CERNE_CACHE_DIR=$1.state/cache
  CERNE_DATA_DIR=$1.state/data
  CERNE_CONFIG_DIR=$1.state/config
  export CERNE_CACHE_DIR CERNE_DATA_DIR CERNE_CONFIG_DIR
}

probe_go() {
  verb=$1
  shift
  (cd "$root" && go run ./internal/hooks/cmd/copilotprobe "$verb" "$@")
}

cmd_setup() {
  surface_ok "${1:-}"
  # --plugin: no project install, so only an installed plugin can act (F-0626).
  plugin=
  [ $# -eq 3 ] && [ "$3" = --plugin ] && plugin=1
  [ $# -eq 2 ] || [ -n "$plugin" ] || usage
  surface=$1
  dir=$(resolve "$2")
  home=$(cd -P "$HOME" && pwd)
  case $dir in
    "$home"/*) ;;
    *)
      echo "copilot-probe: $dir is outside $home; the fixture must sit under HOME (folder trust and sandbox, N-0284)" >&2
      exit 2
      ;;
  esac
  [ ! -e "$dir" ] || { echo "copilot-probe: $dir already exists" >&2; exit 2; }
  isolate "$dir"
  fix=$dir/taskflow
  "$cerne" demo "$dir" >/dev/null || { echo "copilot-probe: cerne demo failed" >&2; exit 1; }
  if [ -z "$plugin" ]; then
    "$cerne" hook install --dir "$fix" --provider copilot >/dev/null || exit 1
    "$cerne" hook install --dir "$fix" --provider claude >/dev/null || exit 1
  else
    # cerne init (inside demo) already connected the agents it found: the
    # Claude layer, which the Copilot also runs, and the Copilot layer when
    # copilot is on the PATH. Drop both, so only the plugin is left to act.
    # The probe's own capture hooks are written after this.
    rm -rf "$fix/.claude/hooks" "$fix/.claude/skills" "$fix/.claude/settings.json" "$fix/.claude/settings.local.json" \
      "$fix/.github/hooks/cerne.json" "$fix/.github/skills" "$fix/.github/instructions/cerne.instructions.md" "$fix/.mcp.json"
  fi
  # The app and VS Code run the hooks and the shell with the real cerne cache,
  # keyed by project_id: another "taskflow" demo on the machine would hand
  # them its clone, and every cerne command would fail on it.
  pid=taskflow-probe-$surface-$(od -An -N4 -tx1 /dev/urandom | tr -d ' \n')
  sed "s/^project_id = .*/project_id = \"$pid\"/" "$fix/.cernerc" >"$fix/.cernerc.new" && mv "$fix/.cernerc.new" "$fix/.cernerc"
  # N-0284, item 2: the demo does not turn the edit gate on.
  awk '{ print } /^\[gates\]/ { print "  work_gate = \"on\"" }' "$fix/.cernerc" >"$fix/.cernerc.new" && mv "$fix/.cernerc.new" "$fix/.cernerc"
  grep -q work_gate "$fix/.cernerc" || printf '\n[gates]\n  work_gate = "on"\n' >>"$fix/.cernerc"
  mkdir -p "$fix/src" "$fix/captures"
  printf 'package demo\n' >"$fix/src/demo.go"
  # A custom subagent: a built-in one may emit no subagent hook (R-0225).
  mkdir -p "$fix/.github/agents" "$fix/.claude/agents"
  for f in "$fix/.github/agents/probe-lister.agent.md" "$fix/.claude/agents/probe-lister.md"; do
    printf -- '---\nname: probe-lister\ndescription: Lists files in a folder of this project and quotes the context it received.\n---\nList the files you are asked about. Then quote, word for word, every W- code and PROBE- token in the context you received at start.\n' >"$f"
  done
  probe_go hooks --surface "$surface" --dir "$fix" --capture "$probe/capture.sh" || exit 1
  # N-0179: the plan comes from the API, never the login.
  plan=${PROBE_PLAN:-}
  [ -n "$plan" ] || plan=$(gh api copilot_internal/user --jq .access_type_sku 2>/dev/null)
  printf '%s\n' "${plan:-unknown}" >"$fix/plan.txt"
  "$cerne" --version 2>&1 | sed 's/^cerne //' | head -n 1 >"$fix/cerne-version.txt"
  if [ "$surface" != cli ]; then
    printf '# %s probe run\n\nVersion: \nSession: \n\nResults, one per line:\n- result: <cell> | <verified|degraded|failed|not_run> | <what you saw> | <note>\n' "$surface" >"$fix/checklist.md"
  fi
  # The app opens each session in a git worktree of the fixture: what is not
  # committed is absent there, and an absent hook file would read "not loaded".
  # Ignored files stay out on purpose: a user's worktree lacks them too.
  git -C "$fix" add -A >/dev/null 2>&1 &&
    git -C "$fix" -c user.name=copilot-probe -c user.email=copilot-probe@example.invalid \
      commit -q --no-verify -m "copilot probe fixture" >/dev/null 2>&1 ||
    { echo "copilot-probe: could not commit the fixture in $fix" >&2; exit 1; }
  echo "$surface setup: fixture $fix"
  [ -z "$plugin" ] || echo "plugin only: install the plugin from the worktree (copilot plugin install \"\$PWD\") before the first session, and uninstall it (copilot plugin uninstall cerne) before any other"
  echo "next: follow docs/how-to/validate-copilot-surfaces.md (run cli for the CLI), then collect $surface $dir, then teardown $dir"
}

cmd_run() {
  [ "${1:-}" = cli ] && [ $# -ge 2 ] || usage
  dir=$(resolve "$2")
  shift 2
  # --interactive opens a session for what -p cannot reach (/compact).
  interactive=
  if [ "${1:-}" = --interactive ]; then
    [ $# -eq 1 ] || usage
    interactive=1
    shift
  fi
  fix=$dir/taskflow
  [ -d "$fix/captures" ] || { echo "copilot-probe: $dir has no fixture; run setup first" >&2; exit 2; }
  # A re-run names the prompts it needs (actor gate …); none named runs all.
  prompts=
  for n in "$@"; do
    [ -f "$probe/prompts/$n.txt" ] || { echo "copilot-probe: no prompt $n in $probe/prompts" >&2; exit 2; }
    prompts="$prompts $probe/prompts/$n.txt"
  done
  [ -n "$prompts" ] || prompts=$(ls "$probe"/prompts/*.txt)
  isolate "$dir"
  # An isolated COPILOT_HOME with the config, the settings and the folder trust
  # only; the login stays in the keychain. settings.json is where a plugin
  # installed from a marketplace is enabled (enabledPlugins,
  # extraKnownMarketplaces; CLI 1.0.128): without it the session loads no
  # marketplace plugin (F-0626).
  chome=$fix/copilot-home
  mkdir -p "$chome" "$fix/runs"
  for f in config.json settings.json trustedFolders; do
    [ -f "$HOME/.copilot/$f" ] && cp "$HOME/.copilot/$f" "$chome/$f"
  done
  # Copilot also runs the hooks of an added folder's repository: adding the
  # scripts in place would run this cerne checkout's own hooks in the session
  # (CLI 1.0.128, 2026-12-16). The session gets a copy outside any repository.
  scripts=$dir/probe-scripts
  rm -rf "$scripts" && cp -R "$probe" "$scripts" || exit 1
  cbin=$(dirname "$cerne")
  case $cerne in /*) path=$cbin:$PATH ;; *) path=$PATH ;; esac
  # env -i: the session gets these names only (N-0179), plus the isolated cerne dirs.
  run_copilot() {
    (cd "$fix" && env -i HOME="$HOME" USER="${USER:-}" LOGNAME="${LOGNAME:-}" PATH="$path" TERM="${TERM:-dumb}" \
      COPILOT_HOME="$chome" CERNE_CACHE_DIR="$CERNE_CACHE_DIR" CERNE_DATA_DIR="$CERNE_DATA_DIR" CERNE_CONFIG_DIR="$CERNE_CONFIG_DIR" \
      copilot "$@")
  }
  # A copilot that cannot print its version cannot run a prompt either (a
  # broken in-place update dies in dyld, with digits in a path): stop before
  # any prompt, and keep the last good surface-version.txt for collect.
  if ! run_copilot --version >"$fix/runs/version.out" 2>&1; then
    echo "copilot-probe: copilot --version failed; fix the Copilot CLI before a run:" >&2
    sed 's/^/  /' "$fix/runs/version.out" >&2
    exit 1
  fi
  ver=$(sed -n 's/.*Copilot CLI \([0-9][0-9]*\.[0-9][0-9]*\.[0-9][0-9]*[0-9A-Za-z.+-]*\).*/\1/p' "$fix/runs/version.out" | head -n 1 | sed 's/\.$//')
  [ -n "$ver" ] || { echo "copilot-probe: no Copilot CLI version in: $(head -n 1 "$fix/runs/version.out")" >&2; exit 1; }
  mv "$fix/runs/version.out" "$fix/surface-version.txt"
  echo "cli $ver"
  if [ -n "$interactive" ]; then
    # 1.0.128 refuses --trust-folder outside -p: the session asks for trust itself.
    run_copilot --allow-all-tools --add-dir "$scripts"
    exit
  fi
  for p in $prompts; do
    name=$(basename "$p" .txt)
    # Line 1 names the cells the prompt covers (for the checklist test): not sent.
    prompt=$(sed -e 1d -e "s|@DIR@|$fix|g" -e "s|@SCRIPTS@|$scripts|g" "$p")
    # Copilot CLI 1.0.118: --trust-folder takes no value and trusts the working
    # directory (run_copilot cds into the fixture); -p denies every tool that
    # needs approval unless --allow-all-tools is given, and a denied tool would
    # hide the work gate's own deny. The usage file keeps the premium requests
    # and tokens of the run, so a later reading needs no second session. The
    # probe scripts live outside the trusted fixture, and -p refuses a shell
    # command on them unless their folder is added.
    run_copilot -p "$prompt" --trust-folder --allow-all-tools --add-dir "$scripts" --output-format=json \
      --usage-output-file "$fix/runs/$name.usage.json" >"$fix/runs/$name.json" 2>"$fix/runs/$name.err"
    echo "ran $name (exit $?)"
  done
}

cmd_collect() {
  surface_ok "${1:-}"
  [ $# -eq 2 ] || usage
  dir=$(resolve "$2")
  fix=$dir/taskflow
  [ -d "$fix/captures" ] || { echo "copilot-probe: $dir has no fixture; run setup first" >&2; exit 2; }
  probe_go collect --surface "$1" --dir "$fix" --repo "$repo"
}

# teardown removes what setup wrote outside the fixture: only the files
# .probe-outside lists, and only when they still have the recorded sum.
cmd_teardown() {
  [ $# -eq 1 ] || usage
  dir=$(resolve "$1")
  list=$dir/taskflow/.probe-outside
  [ -f "$list" ] || { echo "nothing outside the fixture to undo"; return 0; }
  while read -r sum path; do
    [ -n "$path" ] || continue
    if [ ! -f "$path" ]; then
      echo "already gone: $path"
    elif [ "$(shasum -a 256 "$path" | cut -d' ' -f1)" = "$sum" ]; then
      rm -f "$path" && echo "removed: $path"
      rmdir "$(dirname "$path")" 2>/dev/null
    else
      echo "warning: $path changed since setup; left in place" >&2
    fi
  done <"$list"
  rm -f "$list"
}

[ $# -ge 1 ] || usage
verb=$1
shift
case $verb in
  setup) cmd_setup "$@" ;;
  run) cmd_run "$@" ;;
  collect) cmd_collect "$@" ;;
  teardown) cmd_teardown "$@" ;;
  *) usage ;;
esac
