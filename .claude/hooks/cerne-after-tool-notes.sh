#!/usr/bin/env bash
# PostToolUse/Bash|Edit|Write|Skill hook installed by `cerne hook install`
# (F-0457, F-0667). Two jobs:
# - Cursor runs the .claude hooks through its third-party import but takes no
#   context before a tool, so the notes whose declared trigger matches a shell
#   command or an edit reach its agent right after the tool, with the session's
#   pending project-channel messages (B-0054). Claude Code already got both
#   before the tool.
# - Claude Code's Skill tool call is logged (hour, session, skill name) in the
#   project's cache. Outside Cursor the script reads the payload and calls
#   cerne only for a Skill call: a Bash, Edit or Write costs no cerne process.
# Never blocks: degrades silently (exit 0) when the cerne binary is absent or
# fails. Tool-managed — do not edit; fix it upstream in internal/hooks/assets/
# and re-run `cerne hook install`.
# To turn it off for a process (eval, CI), set CERNE_NO_AGENT_HOOKS=1; to turn
# the notes off for a project, set
# hooks.notes_on_bash / hooks.notes_on_edit = false.
[ -n "${CERNE_NO_AGENT_HOOKS:-}" ] && exit 0
payload=""
if [ -z "${CURSOR_VERSION:-}" ]; then
  # Only the head decides: tool_name comes early, and a Bash output can be
  # megabytes, so the rest of stdin stays unread for any other tool. read -n
  # takes bytes one at a time off a pipe (no over-read) and works on bash 3.2.
  IFS= read -r -d '' -n 2048 head
  case "$head" in
    *'"tool_name":"Skill"'* | *'"tool_name": "Skill"'*) ;;
    *'"tool_name"'*) exit 0 ;;
    *) # tool_name past the head (a long path before it): rare, match the whole
      head="$head$(cat)"
      case "$head" in
        *'"tool_name":"Skill"'* | *'"tool_name": "Skill"'*) ;;
        *) exit 0 ;;
      esac ;;
  esac
  payload="$head$(cat)"
fi
# A GUI host (Cursor, an IDE opened from the Dock) can run hooks with the
# bare system PATH; look where cerne installs to as well (F-0428).
command -v cerne >/dev/null 2>&1 || PATH="${PATH:+$PATH:}$HOME/go/bin:$HOME/.local/bin:/opt/homebrew/bin:/usr/local/bin"

command -v cerne >/dev/null 2>&1 || exit 0
if [ -n "$payload" ]; then
  printf '%s' "$payload" | cerne hook tool-notes --after 2>/dev/null || true
else
  cerne hook tool-notes --after 2>/dev/null || true
fi
exit 0
