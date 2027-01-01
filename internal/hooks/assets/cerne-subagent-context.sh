#!/usr/bin/env bash
# SubagentStart hook installed by `cerne hook install` (F-0150). SessionStart
# does not fire when a subagent starts, only after it compacts (B-0201), so every
# subagent would otherwise start blind to cerne; this hook injects, via additionalContext at spawn, the condensed
# cerne rules, the live work list and the session's task (F-0661). cerne builds
# them in one process and asks no remote (F-0805). It degrades silently
# (exit 0, no output) when the cerne binary is absent or older than the command,
# the directory is not a cerne project or it has no copy of the base — it must
# never break a subagent spawn. Tool-managed — do not edit; fix it upstream in
# internal/hooks/assets/ and re-run `cerne hook install`.
# To turn it off for a process (eval, CI), set CERNE_NO_AGENT_HOOKS=1
# instead of editing it (F-0360).
[ -n "${CERNE_NO_AGENT_HOOKS:-}" ] && exit 0
# A GUI host (Cursor, an IDE opened from the Dock) can run hooks with the
# bare system PATH; look where cerne installs to as well (F-0428).
command -v cerne >/dev/null 2>&1 || PATH="${PATH:+$PATH:}$HOME/go/bin:$HOME/.local/bin:/opt/homebrew/bin:/usr/local/bin"

command -v cerne >/dev/null 2>&1 || exit 0
# The payload passes through on stdin. An older cerne answers nothing, an error
# or help text, never an envelope.
out=$(cerne hook subagent-context --format claude 2>/dev/null) || exit 0
case $out in '{'*) printf '%s\n' "$out" ;; esac
exit 0
