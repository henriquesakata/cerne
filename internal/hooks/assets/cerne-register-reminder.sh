#!/usr/bin/env bash
# SessionStart hook installed by `cerne hook install` (F-0139). Its stdout is
# injected as session context, so the agent sees the registration rules before
# touching code. The rules are static but for the GAUNTLET item (F-0364);
# the one call after them (F-0325) is
# local only (cache + backend clone, never SSH/network) and fail-open: it
# exports CERNE_SESSION for the session's own cerne commands and prints the
# session's card notices, or nothing. The hook payload is read
# once, up front, and handed to that call on its stdin. Tool-managed — do not
# edit; fix it upstream in internal/hooks/assets/ and re-run
# `cerne hook install`.
# To turn it off for a process (eval, CI), set CERNE_NO_AGENT_HOOKS=1
# instead of editing it (F-0360).
[ -n "${CERNE_NO_AGENT_HOOKS:-}" ] && exit 0
# A GUI host (Cursor, an IDE opened from the Dock) can run hooks with the
# bare system PATH; look where cerne installs to as well (F-0428).
command -v cerne >/dev/null 2>&1 || PATH="${PATH:+$PATH:}$HOME/go/bin:$HOME/.local/bin:/opt/homebrew/bin:/usr/local/bin"
payload=$(cat)
# Cursor runs this script through its import of the .claude hooks and reads
# the hook's stdout as JSON. Its payload carries cursor_version: it gets the
# same rules and live board in its own envelope (F-0428), unless the project's
# .cursor/hooks.json already wires cerne's native sessionStart.
case $payload in
*'"cursor_version"'*)
  grep -qs 'cerne hook session-context' "${CURSOR_PROJECT_DIR:-${CLAUDE_PROJECT_DIR:-.}}/.cursor/hooks.json" && exit 0
  command -v cerne >/dev/null 2>&1 || exit 0
  printf '%s' "$payload" | cerne hook session-context --format cursor 2>/dev/null || true
  exit 0
  ;;
esac
# A subagent that compacts runs this hook with its own agent_id beside the
# parent's session id (B-0201): it gets what its start gives, under this event's
# name, and nothing of the parent's. With no cerne, or one that does not know
# the command, it gets nothing, as at its start. Quotes inside a JSON text are
# escaped, so only a real key matches.
case $payload in
*'"agent_id":""'* | *'"agent_id": ""'*) ;;
*'"agent_id":"'* | *'"agent_id": "'*)
  command -v cerne >/dev/null 2>&1 || exit 0
  out=$(printf '%s' "$payload" | cerne hook subagent-context --format claude 2>/dev/null) || exit 0
  case $out in '{'*) printf '%s\n' "$out" | sed 's/"hookEventName":"SubagentStart"/"hookEventName":"SessionStart"/' ;; esac
  exit 0
  ;;
esac
# A project marked project.knowledge gets its own rules from cerne (F-0547):
# only that block is printed. With no output, no cerne or a cerne that fails,
# the static rules below are printed as written.
knowledge_rules=""
if command -v cerne >/dev/null 2>&1; then
  knowledge_rules=$(cerne hook session-rules </dev/null 2>/dev/null) || knowledge_rules=""
fi
# The rules are captured to count their bytes (F-0668); the trailing "." keeps
# their final newlines, which $( ) would cut. Printed exactly as before.
rules=$(
if [ -n "$knowledge_rules" ]; then
  printf '%s\n' "$knowledge_rules"
else
cat <<'RULES'
cerne project rules:
- START a session with `cerne next`, then a task with its package, `cerne context <id>` (its document, its epic and the notes that inform it), not by reading `.docs/CONTEXT.md`, which is only the map of what is live. Tagging? Reuse a component `cerne tags` lists.
- HUMAN GATES: `cerne feature accept` is human; approval defaults to a fresh critic (`cerne spec review`). Own idea, irreversible or structural change, on hold or `human`: ask, STOP. Approve/accept only if `cerne next` or [gates] auto says so, and never merge a PR yourself: under [gates] accept = "merge" the human's merge is the acceptance, recorded with `cerne feature accept --merged`; under accept = "risk" only a low-risk delivery is accepted alone, and you never force a condition to pass. Exception: a bug you found is approved by an independent agent's check (`cerne bug verify`), unless gates.bug_check is off. To be woken when the human acts: if your harness wakes you when a background command ends (interactive Claude Code does), leave `cerne feature wait F-… --for approved` (`--for done` after the complete) running in the background, then stop; otherwise just stop.
- WHICH CARD? The first yes decides: something that exists fails, misses what was promised or does what nobody would want = bug (B-, `cerne bug new`); a step of an epic or feature that says why, if it can be approved and accepted with it = task (T-, `cerne task new --parent`, the parent may still be a candidate); needs more than one delivery = epic (E-, `cerne epic new`), one task per step; a result a person approves before and accepts after, even with no product change = feature (F-); none of these (research, investigation, ops) = work (W-, `cerne work start`).
- Picking up a FEATURE? First action: `cerne feature new "<title>" --file spec.md --facet … --component … [--capability C-…] --on-behalf "…"`. Before writing that spec, ask what the base knows, `cerne context --about "<question>"`, repeating --about for 2 to 4 short questions, and read the code the request touches: the Problem proves the pain of today with one or two real file:line. The spec holds the demand and the criteria, and elsewhere only what an agent would not find in the code or would not look for, such as the other places the change reaches (found by search); "N/A" in a section with nothing of that. Register it complete in that same act, with spec, tags and, once the project has a taxonomy, capability: `cerne feature approve <id> --check` flags what is missing. Register a batch (epic, children) one complete card at a time. In an agent shell a card creation needs `--on-behalf "<the human's literal words>"` if a human asked, or `--origin agent` if the idea is yours; work start and work handoff take neither; a creation with neither is refused; `--hold` only if asked for later or the Backlog, `--reason` the person's. Then: spec -> approve, plan -> `cerne feature start`, result -> `cerne feature complete <id> --file <result.md>` as soon as the PR is open (never wait for CI or the merge). A light feature needs no plan (start right after the approve); a standard one needs one unless gates.plan is advanced (approve --check says what applies to the card), and a light card's result is born with Result and Acceptance only. Abandoned? `cerne feature reject <id> --reason "..."`. In one call: `cerne show A B --doc spec,plan`.
RULES
# The planning item and the DOCS LANGUAGE line come from cerne (F-0475): the
# example speaks the project's documentation language and the line lists its
# forms. With no cerne, or a cerne that fails, the item is printed in the
# neutral form written here and the line is left out.
lang_rules=""
if command -v cerne >/dev/null 2>&1; then
  lang_rules=$(cerne hook lang-rules </dev/null 2>/dev/null) || lang_rules=""
fi
if [ -n "$lang_rules" ]; then
  printf '%s\n' "$lang_rules"
else
  cat <<'PLANNING'
- Will you implement an ALREADY-APPROVED feature, now or after another one? First action, before planning it: `cerne work start "F-NNNN: <what> — <planning, in the docs language>" --ref F-NNNN` (F-0208), one per queued card, and leave it open until `cerne feature start`: it marks the card as taken. A `cerne push` of the plan auto-opens the same work if you forget. It closes by itself at `cerne feature start` (F-0341).
PLANNING
fi
cat <<'RULES'
- A human REPORTS A BUG (something that should work does not)? First action: `cerne bug new "<what breaks>" --context "<what happens, where>" --steps "<numbered steps>" --expected "<should happen × what happened>" --level <light|standard|advanced> --on-behalf "<their words>"` — a B- card, not a feature and not a work entry, even when you must investigate first. Their report is the approval: `cerne feature start B-NNNN` at once (no plan), a regression test red first marked `// B-NNNN`, then `cerne feature complete B-NNNN --file <result.md>` once the PR is open.
- Picking up a NON-feature task (research, troubleshooting, a question that needs more than a quick lookup, a review, ops, an error investigation with no bug reported)? First action: `cerne work start "<verb + object>" [--ref F-...]`; when finished, `cerne work done W-... [--note "..."]`. Tokens and active time are recorded only by `cerne work done`. In an investigation, log each finding as it appears — `cerne work log W-… "<finding>"`, ruled-out hypotheses too — and close with the conclusion and what was left unverified, in the note or a research with `--informs W-…`. A quick lookup (up to two tool calls, no edit) needs no work. BEFORE delegating an error investigation to another agent, run `cerne work list` — someone may already be on it. Run `cerne work start`, `cerne feature start` and `cerne handoff take` alone, as the whole Bash call (no `&&`, `;`, `|` or redirect): the hook binds your session from that call.
- HANDOFF: Passing the baton? `cerne work handoff W-… --next …` and pass only the HO- code. Received an HO-? First action: `cerne handoff take HO-…`. Continuing a card another session started, with no HO- (a fork, an app handoff)? First action: `cerne work start "F-NNNN: <what>" --ref F-NNNN` — it binds your session to the card's cost.
RULES
# The GAUNTLET item comes from cerne (F-0364): nothing when the project runs in
# light mode ([gates] gauntlet = "off"). Fail-safe toward the Gauntlet: with
# no cerne, or a cerne that fails, the item is printed as written here.
if ! { command -v cerne >/dev/null 2>&1 && cerne hook gauntlet-rule </dev/null 2>/dev/null; }; then
  cat <<'GAUNTLET'
- GAUNTLET (F-0270): every feature is born with a bar and does not close without the loop. The spec's Verification (pt-BR: Verificação) section carries a literal bar line, `Bar:` (pt-BR: `Barra:`): the line you write is a proposal and the human approve is its acceptance, so run `cerne feature approve <id> --check` before asking for it. `result.md` carries `## Gauntlet` with the judge's quoted verdict. Protocol: cerne-authoring skill.
GAUNTLET
fi
cat <<'RULES'
- DUPLICATE GUARD: `feature new`/`work start` refuse a title similar to a live feature or active work — join that work instead; --force only for a genuinely distinct problem.
RULES
# The compact list of command names comes from cerne (F-0605), after the rules
# of a normal project; a knowledge project's block above already carries it.
# With no cerne, or a cerne that fails, nothing is added. A cerne that knows
# CERNE_HOOK_NAMES_BY_CHANNEL prints nothing here and names them in the channel
# below, where the size of the whole start is known.
command -v cerne >/dev/null 2>&1 && CERNE_HOOK_NAMES_BY_CHANNEL=1 cerne hook command-names </dev/null 2>/dev/null || true
fi
printf .
)
# B-0162: an unattended session (claude -p) only ends when its background
# commands do, so its HUMAN GATES item drops the wait (hooks.NoWait). An Orca
# session reports the same and may be attended (F-0813): there cerne reads the
# process tree and answers. With no cerne, an older one or a failure, the wait
# is dropped.
if [ "${CLAUDE_CODE_SESSION_ATTENDED:-}" = 0 ]; then
  fitted=""
  if [ -n "${ORCA_STRUCTURED_SESSION:-}" ] && command -v cerne >/dev/null 2>&1; then
    fitted=$(printf '%s' "$rules" | cerne hook wait-rules 2>/dev/null) || fitted=""
  fi
  case $fitted in
  'cerne project rules'*) rules=$fitted ;;
  *) rules=$(printf '%s' "$rules" | sed 's/ To be woken when the human acts: .*$/ At a human gate no person attends this session: leave no cerne feature wait running (its process would not end), just stop./') ;;
  esac
fi
# The creation commands name the project's modules (F-0775), before the count
# below. With no cerne, an older one or a failure, the text stays as built.
if command -v cerne >/dev/null 2>&1; then
  named=$(printf '%s' "$rules" | cerne hook module-rules 2>/dev/null) || named=""
  case $named in 'cerne project rules'*) rules=$named ;; esac
fi
rules=${rules%.}
printf '%s' "$rules"

command -v cerne >/dev/null 2>&1 || exit 0
# The limit of a session start counts characters (B-0190): the UTF-8 bytes
# that do not continue one, whatever the locale. The bytes stay for an older
# cerne.
chars=$(printf '%s' "$rules" | LC_ALL=C tr -d '\200-\277' | wc -c)
printf '%s' "$payload" | CERNE_HOOK_RULES_CHARS="$chars" CERNE_HOOK_RULES_BYTES="$(printf '%s' "$rules" | wc -c)" cerne hook channel --point session-start 2>/dev/null || true
exit 0
