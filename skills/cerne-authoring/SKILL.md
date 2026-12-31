---
name: cerne-authoring
description: "Use this whenever you create, plan, finish, or manage a feature, decision (ADR), runbook, note (durable team knowledge), or external reference in a project guarded by cerne. cerne is the documentation source of truth — author through it (cerne feature new -> pull -> push -> approve/start/complete), never as loose docs/case folders. Start a session with `cerne next` and a task with `cerne context <id>`; .docs/CONTEXT.md is the map of what is live. Unsure how to do something in cerne? Run `cerne guide \"<question>\"` first. Act on the cue proactively, without being asked: record what you learned after non-trivial debugging, several attempts or a user correction, on a project fact you did not know, on a procedure likely to recur, or on \"remember this\", \"lembra disso\", \"save this\" or \"don't make me re-explain this next time\". In a note, say why it is true and what breaks if it is ignored. Route durable team knowledge an agent acquires to `cerne note new`, not the local Claude Code memory."
---

# Cerne-Native Authoring

**Documentation language.** A project documents in one language, `en` or `pt-BR`, and every document and protocol form you write uses that language's forms only. The session-start context carries a DOCS LANGUAGE line naming it and listing its section names and forms; without it, the headings of the stub you are filling tell you. This guide names each section and form in English first, with the pt-BR form beside it (`reference/language.md` has the full table).

Not sure how to do something in cerne? `cerne guide` prints the catalog of everything cerne can do; `cerne guide "<feature or question>"` returns how to use it, from this skill, the reference files, every command's help and a FAQ. The detail that is not a rule lives in the `reference/` files next to this one (other agents: `cerne guide`), indexed under **Reference files**.

## Overview

In a cerne-managed project the living documentation is owned by **cerne**: it holds the lifecycle of **features**, **decisions** (ADRs), **runbooks**, **notes** (durable team knowledge) and **references**, and is the source of truth for the current state. The backend (a git repo) is pinned by the committed `docs.lock`; `.cernerc` wires it. You author documents under `.docs/current/…` and push them back through cerne — you do **not** hand-create folders of loose markdown for tracked work.

Start a session with `cerne next`, then a task with its package, `cerne context <id>`, not by reading `.docs/CONTEXT.md`: `.docs/CONTEXT.md` is the map of what is live. To open **one entity by its id** — any kind — run **`cerne show <id>`**, never a command like `cerne feature show`, which does not exist. The real state is line 1 of `cerne show` — a status line in the body is history. A delivered card comes summarised; details (`--doc`, `--all`): reference/lifecycle.md, *Reading state: context, brief and show*.

## When to use

- **The moment you pick up a task** — register it first with `cerne feature new "<title>" --file spec.md` so in-flight work shows on the board from the start. Also for new decisions (ADRs) or registering an external source that informed your work.
- Moving a feature through its lifecycle (approve / start / complete).
- Any moment you would otherwise hand-create a tracked "case" or "feature" doc folder — don't; use this loop.

## Feature loop

cerne mints the canonical `F-NNNN` id and gates each transition on a real document. **Register at the start, not the end:** the first action when you pick up a task is step 1, *before* you build, so the work shows on the kanban from minute one; if the work is dropped, `reject` it. Full text of every step: `reference/lifecycle.md` (`cerne guide "feature loop"`).

Before writing the spec, ask the base what it knows: `cerne context --about "<question>"`, repeating `--about` for 2 to 4 short questions (`--file <path>` adds the notes on a file).

1. **Create** — `cerne feature new "<title>" --file spec.md [--module <module>] [--facet <f>] [--component <c>] [--parent F-NNNN] [--fixes F-NNNN] --on-behalf "<human's words>"|--origin agent` → candidate; `--hold` only if asked for later or the Backlog.
   - **Context is required at creation (F-0120):** a bare `feature new` is refused. `--file <spec.md>` (or stdin) births the candidate with the full spec; `--context "<why>"`, exclusive with it, is only a quick capture that seeds the Problem (pt-BR: Problema): write the spec in the same turn. A batch registers one complete card at a time.
   - `--parent F-NNNN`: epic (which card: `reference/epics.md`), `--fixes F-NNNN` for a defect in a delivered one.
   - **Complete card at birth:** the spec, the tags (`--facet`: `infra`, `code`, `data`, `process` or `auth`, an unknown one is rejected; `--component`: pick an existing component (`cerne tags`) before creating one, a near name of an existing one is refused unless `--force`; reference/lifecycle.md, *Facets and components at card birth*) and, when the project curates a capability taxonomy, its capability (`--capability C-…`). `cerne feature approve --check` lists `untagged` and `capability-missing`; each with the command that fixes it. Re-tag with `cerne feature retag`; rename a component everywhere with `cerne tags rename <from> <to>`, `--dry-run` first.
2. **Spec** — `cerne pull`, author `.docs/current/features/F-NNNN-<slug>/spec.md` (keep the `cerne_id` frontmatter), `cerne push`, then `cerne feature approve F-NNNN --check`: it lists every impediment (stub spec, no valid `Bar:` line (pt-BR: `Barra:`), open clarifications), writes nothing and is open to agents. Criteria are numbered and testable; write behaviour in the project's EARS form (`WHEN … THE SYSTEM SHALL …`; pt-BR: `QUANDO … O SISTEMA DEVE …`) and structural invariants as a direct assertion. Fix every impediment; open clarifications are the human's questions: leave them for the approve request, never answer them. **Mark ambiguity, don't guess:** leave `[CLARIFY: question | option (recommended) | …]` (pt-BR: `[ESCLARECER: pergunta | opção (recomendada) | …]`); every marker is resolved before `cerne feature start`. Then the spec review (`cerne guide "spec review"`), which by default approves it (**Human gates** below).
3. **Plan** — `cerne feature approve` scaffolds `plan.md` (or `cerne plan draft F-NNNN`); fill it, `cerne push`, then `cerne feature start F-NNNN` (gate: a real plan).
   - Light needs no plan, nor standard if `gates.plan = advanced` (`--check` says); a light card's result is born with Result and Acceptance only.
   - A changed approved spec stales the approval until approved again, and the plan then needs the same update (`cerne lint`: `plan-older-than-spec`): reference/lifecycle.md, *Editing an approved spec*.
   - An amendment goes into the text, never appended (F-0338): `cerne feature amend F-NNNN --doc spec|plan --file <doc.md> --reason "<why>"`. In development an amend takes effect at once, with no re-approval; it is refused while another session has active work on the card (F-0485).
4. **Implement** — build it per your project's stack and conventions; add tests; review.
5. **Result** — `cerne feature start` scaffolds `result.md` (or `cerne result draft F-NNNN`); fill it with only what the code does not tell, then `cerne feature complete F-NNNN --file <result.md>` (gate: a real result). Cost stamp: reference/lifecycle.md, *The cost stamp*. `cerne feature accept` is the only way to the actual `done`.

Terminal transitions when work is dropped or replaced: `cerne feature reject F-NNNN --reason "…"`; `cerne feature supersede F-NNNN --by F-MMMM --reason "…"`.

### Human gates: approve and accept (F-0131)

**By default the spec review approves and a human accepts** (`gates.approve = review`, F-0810):

- **Start of the loop —** after `approve --check` passes, a fresh-context critic reads the spec and `cerne spec review` records its answer; an `approve` approves a card a person asked for. Your own idea, a card on hold (`--hold`: asked for later, or only for the Backlog) and `human` wait: **ask for approval and stop**, passing on open clarifications. Never review your own spec. Do not run `cerne feature approve` yourself unless `cerne next` says to — approving your own spec defeats the gate. To be woken when the human acts, leave `cerne feature wait F-NNNN --for approved` running in the background (after the complete, `--for done`), then stop; otherwise stop (always in a `claude -p`, scheduled or CI run, whose process would not end), and don't ask the human the state: reference/lifecycle.md, *Waiting for a human gate*.
- **End of the loop —** `cerne feature complete` lands the feature on `implemented` ("Ready" — code done, not yet validated), never `done`. Run `cerne feature complete` as soon as the PR is open (when the work goes through a PR or MR; card id in its title, `Acceptance criteria` in its body: `reference/lifecycle.md`): Ready is where human review and validation begin, so never wait for CI or the merge. `cerne feature accept F-NNNN` is the separate human-validation step that moves it to `done` (terminal, "Done" on the kanban). Do not run `cerne feature accept` yourself either — report the feature is implemented and ask a human to accept it. At any point of the cycle, `cerne next F-NNNN` is the source of the next step: who acts (agent or human), what, and the exact command. What the project queue lists after the complete: reference/lifecycle.md, *What the queue lists after the complete*.

**Closing includes triaging the learnings (F-0401).** `cerne feature complete` lists the items of the result's learnings section; decide for each item with the bar of *Capture what you learned*. What passes becomes a note (`cerne note new … --informs F-NNNN --component <topic>`, plus `golden-path` when it is a procedure). Before recording, look for a note that already covers it: reference/lifecycle.md, *The note a learning complements*. Nothing durable: `cerne feature learnings --skip F-NNNN --reason "..."`. The complete also asks about the notes the card was shown (F-0710): answer once with `cerne note feedback <id> --helped N-x --noise N-y`, leaving out what you are unsure of.

One exception: a bug an agent found is approved by an independent agent's check (`cerne bug verify`), unless `gates.bug_check` is `off`: `cerne guide "check a bug an agent found"`.

Both gates are the owner's settings `gates.approve`/`gates.accept` (`[gates]` in `.cernerc`, defaults `"review"`/`"human"`): never change them to cross a gate. They read `CERNE_ACTOR` (`cerne hook install` sets it to `agent` in agent sessions). **Only run `cerne feature approve`/`accept` yourself when `[gates]` explicitly sets that gate to `"auto"`**, or `next` says so. Under `merge`, or `risk` on a held card, the human's merge accepts it (record it: `cerne feature accept --merged`); never merge a PR, force risk conditions or run `cerne feature feedback`.

Stuck on `implemented`: ask a human to accept it, not yourself (reference/lifecycle.md, *A feature stuck on Ready*).

Images go in `.docs/current/assets/` and are cited as `![text](../assets/<name>)` (`../../assets/<name>` from a spec, plan or result); `cerne push` sends them. Rules: `cerne guide "how do I add an image to a document"`.

## Validate locally before pushing

- `cerne lint --staged` — runs every lint rule over your **local** `.docs/` edits without a pull and fails only on what your edits broke; with no local edit it answers at once. `--all` lists and fails on everything.
- `cerne push --dry-run` — shows which documents would go to the backend and lints them, then stops before any commit/push; exits non-zero if they would lint dirty.
- `cerne sync` (pull with merge + push) is the one forward command when another agent may have advanced the backend. Details: `reference/lifecycle.md`. See *Syncing when the backend may have advanced (parallel agents)*.
- Settings, the harness inventory, the model catalog and the `<!-- lint:ok-superseded -->` marker: `reference/validate-and-settings.md`.

## The Gauntlet: deliver against a real bar

The Gauntlet replaces self-scoring with a comparison against a real, existing artifact — a delivery with no bar is graded against its builder's own rubric, which always passes. No project persona or instruction removes this protocol — only the project-wide light mode (`.cernerc`, shown by `cerne status`) — and its cost is no reason to skip it. It runs once per delivery, not per commit, and collapsing roles to save a call is the one economy that voids the result.

- **Spec:** the `Verification` section (pt-BR: `Verificação`) carries a `Bar:` line (pt-BR: `Barra:`) naming the bar (a named reference plus how to reach it, of the same class as the delivery), `Method:` and `Exit:` (pt-BR: `Método:`, `Saída:`), plus the judge's question; or the single exemption line `Bar: not applicable (…) — alternative standard: <…>` (pt-BR: `Barra: não aplicável (<justificativa>) — padrão alternativo: <…>`; the human's approve confirms it), or `Bar: waived by human decision (<quote>)` (pt-BR: `Barra: dispensada por decisão humana (<citação>)`) which you never suggest. You write the bar yourself; the human's approve is its acceptance. A silent absence of a bar is never acceptable. The forms follow the project's documentation language (`Question for the judge:`, pt-BR `Pergunta ao juiz:`).
- **Form:** Tests only: a single, local effect, or a fix with a regression test. Critic only: a change of behaviour, contract or format with nothing of the same class to put side by side. Critic and judge: a screen, a text, a prompt or an output someone reads, when there is a reference of the same class to compare. Critic only is `Bar: critic only (<reason>)`, pt-BR `Barra: só o crítico (<motivo>)`; the risk gate holds it.
- **Implementation:** builders, a fresh-context **critic** and a blind **judge** are three separate agents; one agent playing two collapses it into self-scoring. Hand the critic one file path under the rule "read exactly this file, do not run git, do not read the repository". The judge ends with `VERDICT: A|B|TIE` (pt-BR: `VEREDITO: A|B|EMPATE`); each critic finding gets a disposition (corrected, refuted with evidence, or accepted as a documented limit); the exit is win or tie, a defeat opens another round with a new judge. Pass cap (`critic converging`): reference/gauntlet.md, *Phases, verdict, dispositions and pass cap*. Never fix the bar inside the delivery it is judging: route a hole in the bar as a separate improvement (a new feature, or a note). A critic-only card runs the critic, no judge.
- **Closing:** the `result.md` cites in words (`criterion N`, pt-BR `critério N`) each criterion with no marked test, or with a reservation, and records the loop under `## Gauntlet` (`Bar:`, one `Round N` line per round, `Critic findings`; pt-BR: `Barra:`, `Rodada N`, `Achados do crítico`). Use `cerne gauntlet artifact` for the critic's bundle, `critic` per pass, `record` per round; never hand-write the lines. A `Round N` line carries the judge's quoted verdict; a critic-only pass (no judge) goes on the `Critic findings` line, never on a `Round N` line. `cerne feature complete` refuses a result whose record `cerne lint` would flag (a numbered criterion neither cited nor proved by its mark, or no valid `## Gauntlet`), and `--force` does not cross it. A critic-only card owes the recorded pass, not the round.
- **Light mode (F-0364):** `[gates] gauntlet = "off"` (setting `gates.gauntlet`) lets a project run the cycle without the bar and the judge. Do not switch it yourself to get past a gate: turning the Gauntlet off is the project owner's decision, and the setting refuses an agent.

Phases in full, the exemptions, when the tests suffice, cost per role: `reference/gauntlet.md` (`cerne guide "gauntlet"`).

## Criteria and tests: mark the test that proves each criterion

Every numbered criterion of a feature or task, and every bug, closes with a test that says so. The mark is a comment in the test file: `// F-0123 crit. 2` (also `criterion 2`, `critério 2`; same for `T-0123`). A bug takes `// B-0123` with no number, on its regression test. One test mark may cite several criteria. A criterion that is not tested ends with `(verificação manual)` (`(manual verification)` in an English project) and is no longer charged. What lint reports (`criterion-without-test`, `orphan-criterion-test`; `complete` refuses while either stands), who is charged, the settings: reference/templates.md, *What lint reports on criteria and tests*.

## A change request is the same card

Before the accept, a request to fix a delivery changes that card, never a new one: `cerne feature amend <id> --doc spec --file <spec.md> --reason "<their words>"`, or `cerne feature revert <id> --reason "<why>"` when only the code erred; fix it in the same PR and `complete` again. After `done`, offer the human reopen or `--fixes`. See `reference/lifecycle.md`.

## Errata: a concluded entity is history

A concluded entity — a `done`/`rejected`/`superseded` feature, a `superseded`/`obsolete` decision, runbook or note — is **history: its body is immutable**. When such a record carries a stale reference or needs a clarification, do **not** rewrite it and do **not** reopen it. Append an **erratum** instead: `cerne <kind> errata <id> "<text>"` (kind: feature, decision, runbook, note, research). Until the human `accept`, an `implemented` result is edited in `.docs/` and sent by `cerne push --reason`, and only the **tags** of a concluded entity stay open (`retag`, any state): reference/errata.md, *Editing an implemented result, retagging*. The marker for an intentional mention of a superseded entity, the runbook errata and the rest: `reference/errata.md`.

## Knowledge routing: cerne note vs. local memory

When you acquire knowledge worth keeping, route it by **who it belongs to**, not by reflex:

- **Durable, team-relevant project knowledge → `cerne note new`.** Gotchas, invariants, hard-won conventions, "why X and not Y" — anything a teammate or your own agent on another machine would need.
- **Personal or machine-specific knowledge → stays in local Claude Code memory, never pushed.** Who you are and how you like to work (`user`/`feedback`-class) is personal — sharing it imposes one person's style on the team. **Machine-specific** facts are worse, so leave them local: reference/notes-and-knowledge.md, *Why machine-specific memory stays local*.
- **When in doubt, ask:** would this still be true and useful for a different person on a different machine? If yes, it is a note. If it only holds for *you* or *this box*, keep it local. Never bulk-sync memory into cerne — the boundary requires this per-item judgment.
- **Guidance → note, source → reference.** A note says what to do; its source is a reference the note points to (`--informs N-NNNN`), never pasted in; glossary: `cerne note forbid`: `reference/notes-and-knowledge.md`.

### Capture what you learned

Each of these is a cue: it worked only after several attempts, wrong turns or a user correction; you found a project fact you did not know; you worked out a procedure likely to recur; the user says "remember this", "lembra disso", "save this" or "don't make me re-explain this". **Act on the cue proactively**: record it without asking for permission, then report what you recorded and its id.

The bar: it was costly to learn, it applies again, and it is written nowhere else. Only verified experience, never a guess. Look for an existing note first (`cerne search "<key terms>"`): if one covers it, update it instead of creating a near-duplicate. Destination:

- procedure with a passing check, a named failure pattern and a ruled-out dead-end → `cerne runbook new "<title>" --facet <f> --component <c> --file <body.md>`;
- project fact, gotcha or invariant, or a procedure missing any of those three → `cerne note new` with the same flags: the fact, why it is true and what breaks if ignored;
- personal or machine-local detail → local agent memory;
- one-off → skip.

Never record secrets, credentials or tokens. Detail: `reference/capturing-knowledge.md`.

## External sources (provenance)

The moment an external source (article, RFC, vendor/API doc, spec) **shapes** a feature, decision, or fix, register it — as you use it, **without waiting to be asked** — instead of leaving a bare URL in prose: `cerne reference new "<title>" --url <url> --informs F-NNNN,D-NNNN [--facet <f>] [--component <c>] [--file <summary> | stdin]`. Register **only the sources that actually informed the outcome**. Listing, retagging, retiring and linking references: `reference/external-sources.md`.

## Rules that apply when you do these things

- **Language** (`reference/language.md`): Write every document in the project's language: check the headings of the stub you are filling.
- **Non-feature work:** The moment you pick up a non-feature task, register it with `cerne work start "<description>" [--ref F-NNNN]`; run `cerne work list` before delegating an investigation so nobody duplicates it. Investigating? `cerne work log W-… "<finding>"` each finding; close with the conclusion (`--note` or research `--informs W-…`) (`reference/work-and-handoffs.md`).
- **Ideas** (`reference/ideas-pendings.md`): Ideas are on demand only: never pull ideas in unasked. Exception: run `cerne spec check --file spec.md --title "<title>"` before `feature new`; of the candidates it or the birth prints, show the human only those on the same problem; link only what they confirm.
- **Research** (`reference/research.md`): Look for earlier ones (`cerne search`, `cerne research list`); record with `cerne research new` (sources, gaps); fix a mistake in the record: `cerne research errata`; retag: `cerne research retag`.
- **Pendings:** `cerne feature complete` refuses a result that does not cite every pending the feature pays, and a promoted pending is never closed by hand: its feature's accept resolves it (`reference/ideas-pendings.md`).

## Hard rules

- **Register the task at the start.** The first action when you pick up a task is `cerne feature new "<title>" --file spec.md` (it lands as a candidate on the kanban, bare creation is refused). Advance it as you go (spec → `approve`, plan → `start`, result → `complete`); if it is abandoned, `cerne feature reject <id> --reason "…"` so the board stays honest. Stale candidates: reference/lifecycle.md, *When lint flags a stale candidate*.
- **Register the sources that shaped a decision** as you use them (`cerne reference new`, *External sources* above); `cerne lint` flags an `unregistered-source`: reference/external-sources.md, *Unregistered source findings*.
- **Author through cerne**, not as loose markdown folders for tracked features/decisions — loose markdown is authoring input, not authority.
- **Never hand-edit generated outputs:** `.docs/CONTEXT.md` and the compiled wiki regenerate (`cerne pull` / `cerne compile`).
- **Review pending automatic updates.** When `cerne next` reports drift updates awaiting review, handle them (`cerne drift pending` → `ack` or correct) as part of the session's work; why: reference/drift.md, *Why drift needs a review*.
- After a `cerne push` that changes the backend, commit the updated `docs.lock` alongside your code change — **unless the project sets `pin_branch` in `.cernerc` and you are on another branch** (F-0102): there cerne leaves `docs.lock` untouched on purpose (the live snapshot lives in the gitignored `.docs/.snapshot`), the pin advances on the first cerne operation on the pin branch after merge, and MRs stop conflicting on it. Don't "fix" an unchanged `docs.lock` by hand.
- `.docs/` is gitignored; commit `.cernerc`, `docs.lock` **and `.gitattributes`** in your project repo. Why: reference/validate-and-settings.md, *The code-docs pin: .gitattributes and pin_branch*.
- **Bulk-importing an existing doc tree:** `cerne import` (bootstrap only, not for registering a single new case); forms: reference/housekeeping.md, *Bulk-importing a doc tree*.

## What cerne can do

One line per functionality; `cerne guide "<name>"` returns how to use it, and `cerne guide` alone prints this catalog from the command tree.

- **Read state:** cerne status, cerne brief, cerne tags, cerne next, cerne show, cerne context, cerne search, cerne ask, cerne graph, cerne stats, cerne savings, cerne cost, cerne harness, cerne gaps. `.docs/CONTEXT.md` maps what is live and the note components; reading an open feature prints the document of its stage.
- **Feature lifecycle:** cerne feature new, cerne feature spec, cerne feature approve, cerne feature start, cerne feature complete, cerne feature accept, cerne feature reject, cerne feature supersede, cerne feature revert, cerne feature amend, cerne feature errata, cerne feature deliver, cerne feature learnings, cerne feature wait (reference/lifecycle.md).
- **Feature card:** cerne feature list, cerne feature set, cerne feature rename, cerne feature mirror, cerne feature retag, cerne feature capability, cerne feature reparent, cerne epic new, cerne epic coverage, cerne task new, cerne bug new, cerne capability list, cerne capability new, cerne capability retire, cerne capability bootstrap, cerne classify (reference/epics.md).
- **Docs sync:** cerne pull, cerne push, cerne sync, cerne mirror sync, cerne lint, cerne init, cerne import, cerne hook install, cerne update, cerne mcp, cerne demo, cerne guide (reference/validate-and-settings.md, reference/mcp-and-demo.md).
- **Authoring aids (LLM layer):** cerne spec draft, cerne spec diagram, cerne spec check (lint a draft before registering it), cerne plan draft, cerne result draft, cerne decision draft, cerne runbook draft, cerne compile, cerne clarify list, cerne clarify answer, cerne clarify correct — resolve `[CLARIFY]` (pt-BR: `[ESCLARECER]`) markers from the terminal (reference/templates.md).
- **Gauntlet:** cerne gauntlet artifact, cerne gauntlet critic, cerne gauntlet judge-pack, cerne gauntlet usage, cerne gauntlet pass, cerne gauntlet log, cerne gauntlet record, cerne cost attribute, cerne cost backfill-roles (reference/gauntlet.md).
- **Decisions (ADRs):** cerne decision new, cerne decision list, cerne decision link, cerne decision keep, cerne decision questions, cerne decision retag, cerne decision retire, cerne decision supersede, cerne decision errata (reference/decisions-runbooks.md).
- **Runbooks:** cerne runbook new, cerne runbook errata, cerne runbook retag, cerne runbook keep, cerne runbook questions, cerne runbook retire, cerne runbook supersede, cerne runbook decide, cerne runbook merge, cerne runbook run, cerne runbook step, cerne runbook preflight, cerne runbook report, cerne runbook migrate.
- **Notes:** cerne note new, cerne note list, cerne note show, cerne note keep, cerne note retag, cerne note when, cerne note link, cerne note gist, cerne note questions, cerne note tags, cerne note retire, cerne note supersede, cerne note merge, cerne note check, cerne note candidate, cerne note promote, cerne note errata, cerne note harvest, cerne note feedback, cerne lint ack; implicit links: cerne links suggest, cerne links pending, cerne links accept, cerne links reject; what repeats across sessions: cerne dream pending, cerne dream accept, cerne dream reject, cerne dream forget (reference/notes-and-knowledge.md).
- **External references:** cerne reference new, cerne reference list, cerne reference link, cerne reference retag, cerne reference retire, cerne reference check, cerne reference keep, cerne reference archive (reference/external-sources.md).
- **Errata of the concluded:** cerne accept queue (the human's queue), cerne retire and cerne forget-alias (legacy entities), cerne cost backfill-effort (measured effort of old cost anchors), cerne drift, cerne drift pending, cerne drift ack (reference/errata.md, reference/drift.md, reference/housekeeping.md).
- **Agent activity and handoffs:** cerne work start, cerne work list, cerne work log, cerne work done, cerne work abandon, cerne work handoff, cerne handoff list, cerne handoff take, cerne handoff cancel (reference/work-and-handoffs.md).
- **Fix a pending handoff in place:** cerne handoff link, cerne handoff amend, cerne work link (reference/work-and-handoffs.md).
- **Temporary warnings to every agent:** cerne caveat new, cerne caveat list, cerne caveat show, cerne caveat done, cerne caveat drop, cerne caveat extend (reference/work-and-handoffs.md).
- **Pendings and ideas:** cerne pending new, cerne pending list, cerne pending show, cerne pending promote, cerne pending link, cerne pending unlink, cerne pending resolve, cerne pending drop, cerne pending retag, cerne idea new, cerne idea list, cerne idea show, cerne idea promote, cerne idea resolve, cerne idea link, cerne idea unlink, cerne idea unpromote, cerne idea migrate, cerne idea drop, cerne idea retag, cerne idea edit, cerne idea restore (reference/ideas-pendings.md).
- **War room:** cerne room open, cerne room join, cerne room leave, cerne room say, cerne room read, cerne room watch, cerne room list, cerne room close, cerne room propose, cerne room request-decision, cerne room pending, cerne room resolve, cerne room facilitator handoff, cerne room facilitator reset, cerne room minutes draft, cerne room minutes register, cerne room minutes show, cerne room minutes template (reference/war-room-channel.md).
- **Settings and models:** cerne settings list, cerne settings get, cerne settings set, cerne settings unset, cerne models refresh (reference/validate-and-settings.md).
- **Linked bases** (read only): `cerne show <name>:<id>` opens its note, decision, runbook, reference or research; cerne backend list. cerne backend link and cerne backend unlink are a person's acts (cerne guide "backend link").
- **Queued writes:** cerne queue retry, cerne queue drop.

## Reference files

The detail behind each rule and feature, next to this file in `reference/`: `lifecycle.md` (feature loop, syncing), `templates.md` (spec, plan, result, ADR and runbook structure, clarifications), `gauntlet.md`, `errata.md`, `epics.md`, `decisions-runbooks.md`, `notes-and-knowledge.md`, `external-sources.md`, `research.md`, `work-and-handoffs.md`, `ideas-pendings.md`, `war-room-channel.md`, `drift.md`, `language.md` (documentation language), `housekeeping.md` (classify, import, retire, graph, stats, cost, savings), `validate-and-settings.md`, `mcp-and-demo.md`. Also `capturing-knowledge.md` (recording what you learned). Without file access: `cerne guide "<topic>"`.
