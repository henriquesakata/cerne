#!/usr/bin/env bash
# SubagentStart hook installed by `cerne hook install` (F-0150). SessionStart
# does not fire inside subagents, so every subagent would otherwise start blind
# to cerne; this hook injects the condensed cerne rules plus the live work list
# via additionalContext at spawn, plus the session's pending channel messages
# (F-0325, peeked: the parent session still gets them). It degrades silently
# (exit 0, no output) when the cerne binary is absent or the directory is not a
# cerne project — it must never break a subagent spawn. Tool-managed — do not
# edit; fix it upstream in internal/hooks/assets/ and re-run
# `cerne hook install`.
# To turn it off for a process (eval, CI), set CERNE_NO_AGENT_HOOKS=1
# instead of editing it (F-0360).
[ -n "${CERNE_NO_AGENT_HOOKS:-}" ] && exit 0
# A GUI host (Cursor, an IDE opened from the Dock) can run hooks with the
# bare system PATH; look where cerne installs to as well (F-0428).
command -v cerne >/dev/null 2>&1 || PATH="${PATH:+$PATH:}$HOME/go/bin:$HOME/.local/bin:/opt/homebrew/bin:/usr/local/bin"

command -v cerne >/dev/null 2>&1 || exit 0
payload=$(cat)
worklist=$(cerne work list 2>/dev/null) || exit 0
channel=$(printf '%s' "$payload" | cerne hook channel --point subagent 2>/dev/null) || channel=""

rules=$(cat <<'RULES'
cerne project rules (subagent context — the main-session rules do not reach subagents):
- cerne is the documentation source of truth here and its use is MANDATORY.
- BEFORE acting, read the active work below: if your task overlaps an entry, join or coordinate with that work instead of duplicating it (the duplicate guard, F-0147, refuses similar titles).
- Picking up a NON-feature task (error investigation, review, ops)? First action: `cerne work start "<description>" [--ref F-...]`; when finished, `cerne work done W-... [--note "..."]`. Run `cerne work start`, `cerne feature start` and `cerne handoff take` alone, as the whole Bash call (no `&&`, `;`, `|` or redirect): the hook binds your session from that call.
- The feature lifecycle belongs to the parent flow (`cerne feature ...`); NEVER run `cerne feature approve`/`accept` yourself — those are human gates (F-0131).

ACTIVE WORK RIGHT NOW (cerne work list):
RULES
)

ctx="$rules
$worklist"
if [ -n "$channel" ]; then
  ctx="$ctx

$channel"
fi

# The JSON envelope is built in Go (encoding/json): every control character a
# channel message may carry is escaped, so the envelope is always valid.
# The payload goes by environment so the envelope can log the block's size (F-0668).
printf '%s' "$ctx" | CERNE_HOOK_PAYLOAD="$payload" cerne hook envelope --event SubagentStart 2>/dev/null || true
exit 0
