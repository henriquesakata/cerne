#!/bin/sh
# Run by the agent through its shell tool (F-0631 criterion 1c):
#
#   sh env-probe.sh <fixture>
#
# Records which names of the closed list are set in the tool shell. It never
# prints the environment: only these names, one at a time.
dir=${1:?usage: env-probe.sh <fixture>}
mkdir -p "$dir/captures/env"
{
  for name in COPILOT_CLI COPILOT_HOOK_DIR COPILOT_PROJECT_DIR COPILOT_HOOK_DEPTH \
    COPILOT_AGENT_SESSION_ID AI_AGENT CLAUDECODE CERNE_ACTOR CERNE_PROVIDER; do
    eval "set_=\${$name+set}"
    if [ "$set_" = set ]; then
      eval "val=\$$name"
      printf '%s=%s\n' "$name" "$val"
    fi
  done
} >"$dir/captures/env/tool-shell.env"
echo "recorded $(wc -l <"$dir/captures/env/tool-shell.env" | tr -d ' ') names"
