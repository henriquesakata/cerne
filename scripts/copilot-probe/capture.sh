#!/bin/sh
# Capture hook of the Copilot live probe (F-0631):
#
#   PROBE_DIR=<fixture> sh capture.sh <source> <event-token>
#
# Tees the hook's stdin to <fixture>/captures/<source>/<event-token>-<n>.json,
# records which names of the closed environment list the hook process has (never
# the whole environment, never any other name), and on the events with a context
# channel answers a nonce the agent can quote back. Always exits 0: a probe
# hook must never break the session it observes (N-0021).
dir=${PROBE_DIR:-}
src=${1:-}
ev=${2:-}
[ -n "$dir" ] && [ -n "$src" ] && [ -n "$ev" ] || exit 0
d=$dir/captures/$src
mkdir -p "$d" "$dir/captures/env" 2>/dev/null || exit 0

# Parallel tool calls fire the same hook at once: claim the file name with
# noclobber (an exclusive create), so two captures never share a file.
n=1
while ! (set -C; : >"$d/$ev-$n.json") 2>/dev/null; do
  n=$((n + 1))
  [ $n -le 10000 ] || exit 0
done
cat >>"$d/$ev-$n.json" 2>/dev/null

# The closed list of spec criterion 1c, one name at a time.
{
  for name in COPILOT_CLI COPILOT_HOOK_DIR COPILOT_PROJECT_DIR COPILOT_HOOK_DEPTH \
    COPILOT_AGENT_SESSION_ID AI_AGENT CLAUDECODE CERNE_ACTOR CERNE_PROVIDER; do
    eval "set_=\${$name+set}"
    if [ "$set_" = set ]; then
      eval "val=\$$name"
      printf '%s=%s\n' "$name" "$val"
    fi
  done
} >"$dir/captures/env/hook-$src-$ev.env" 2>/dev/null

lower=$(printf '%s' "$ev" | tr 'A-Z' 'a-z')
case $lower in
  *-sessionstart | *-subagentstart | *-posttooluse | *-userpromptsubmit | *-userpromptsubmitted)
    nonce=$(od -An -N4 -tx1 /dev/urandom 2>/dev/null | tr -d ' \n')
    [ -n "$nonce" ] || nonce=$$$n
    printf '{"additionalContext":"PROBE-%s-%s-%s"}\n' "$src" "$ev" "$nonce"
    ;;
esac
exit 0
