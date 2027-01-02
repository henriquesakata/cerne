package hooks

import (
	"fmt"
	"os"
	"regexp"
	"strings"

	"github.com/henriquesakata/cerne/internal/doclang"
)

// RegisterRules is the canonical registration ruleset injected at session
// start (F-0139/F-0174) — the floor every provider gets. The Claude Code
// asset (cerne-register-reminder.sh) carries the same text in shell form;
// the Go copy exists so provider-format subcommands (`cerne hook
// session-context`) can emit it inside each provider's own envelope.
const RegisterRules = registerHead + "\n" + GauntletRule + " " + gauntletSkip + "\n" + registerTail

// SessionRules is the ruleset the dynamic session-start path injects
// (F-0364): in light mode ([gates] gauntlet = "off") the GAUNTLET item is
// left out, so a new project is not told to write a bar it is not charged.
//
// l is the project's documentation language (F-0475): the planning example
// speaks it and a DOCS LANGUAGE line lists its forms. An empty l — the
// language could not be resolved — keeps the neutral text and adds no line.
//
// flowOff is a code project with features.enabled off (F-0589); a project
// marked project.knowledge has rules of its own, KnowledgeRules.
func SessionRules(gauntletOn bool, l doclang.Lang, flowOff bool) string {
	if flowOff {
		return flowOffRules(l)
	}
	head := registerHead
	if l != "" {
		head = langHead(l)
	}
	head = WaitRules(head)
	if !gauntletOn {
		return head + "\n" + registerTail
	}
	return head + "\n" + GauntletRule + "\n" + registerTail
}

// WithModules names the project's modules in the creation commands of the
// session rules (F-0775): with two or more, a card without --module is
// refused. With fewer, rules come back as they are.
func WithModules(rules string, modules []string) string {
	if len(modules) < 2 {
		return rules
	}
	flag := " --module <" + strings.Join(modules, "|") + ">"
	for _, command := range []string{`cerne feature new "<title>"`, `cerne bug new "<what breaks>"`} {
		rules = strings.ReplaceAll(rules, command, command+flag)
	}
	return rules
}

// flowOffRules is the session text of a project whose feature flow is off
// (F-0547): no feature script, no human gates, no Gauntlet — the project
// writes notes and references, not features. The language line names the
// language only.
func flowOffRules(l doclang.Lang) string {
	return flowOffText(l, flowOffItem, headLine("- Picking up a NON-feature"))
}

func flowOffText(l doclang.Lang, items, work string) string {
	out := []string{headLine("cerne project rules"), headLine("- START"), items, work, headLine("- HANDOFF")}
	if l != "" {
		out = append(out, "- DOCS LANGUAGE: "+string(l)+" — write every document in it.")
	}
	return strings.Join(append(out, registerTail), "\n")
}

// headLine is the line of registerHead that starts with prefix.
func headLine(prefix string) string {
	for _, ln := range strings.Split(registerHead, "\n") {
		if strings.HasPrefix(ln, prefix) {
			return ln
		}
	}
	return ""
}

// KnowledgeRules is the session text of a project with project.knowledge on
// (F-0809): consult the base first, put each thing where it belongs and let
// the person decide what is kept. A question, a comparison or a record asked
// for opens no work.
func KnowledgeRules(l doclang.Lang) string {
	work := strings.NewReplacer(
		"(research, troubleshooting, a question that needs more than a quick lookup, a review, ops, an error investigation with no bug reported)", "(troubleshooting, a review, ops, an error investigation)",
		"A quick lookup (up to two tool calls, no edit) needs no work.", "Answering a question, comparing options the person asked about or recording what they sent needs no work.",
	).Replace(headLine("- Picking up a NON-feature"))
	return flowOffText(l, knowledgeItems, work) + "\n" + knowledgeWins
}

// knowledgeItems are the seven rules of a knowledge project (F-0809).
const knowledgeItems = "- FIRST, for any request: `cerne search \"<the words of the request and the kind of thing: post, video, article>\"`. If a runbook (RB-) covers it, open it with `cerne show <id>` and follow it.\n" +
	"- A QUESTION? Consult the base before you answer: `cerne ask \"<question>\"` or `cerne search`, then `cerne show <id>` on what matters. Cite the ids, and keep what came from the base apart from what came from the web or general knowledge. If the base does not cover it, say so, answer from outside sources and offer to record it.\n" +
	"- IDEAS are in neither `cerne search` nor `cerne ask`: look at `cerne idea list --search \"<term>\"` too.\n" +
	"- WHERE IT GOES: \"to see later\" = idea (`cerne idea new \"<title>\"`); an outside source = reference with a summary (`cerne reference new \"<title>\" --url <url>`); a study or comparison = research (`cerne research new \"<question>\" --sources R-…`); what was learned = note (`cerne note new \"<title>\"`); a choice and its why = decision (`cerne decision new \"<title>\"`); steps that repeat = runbook (`cerne runbook new \"<title>\"`). The body goes by standard input, with no file in the project; `--component` reuses one `cerne tags` lists.\n" +
	"- RUNBOOK TITLE: the words the person would use to ask for it, because the prompt hook compares the message with the title.\n" +
	"- WHO DECIDES: record what the person tells you to keep right away. A conclusion of yours, only after their yes.\n" +
	"- INSTRUCTION FILE (CLAUDE.md, AGENTS.md): what is about one subject, source or tool goes to cerne; the file keeps only what holds for every request."

const knowledgeWins = "- THESE RULES WIN where the `cerne-authoring` skill or the cerne block of AGENTS.md or GEMINI.md says otherwise, on opening work and on recording without asking too."

const flowOffItem = "- KNOWLEDGE: learned something another person on another machine would need? `cerne note new \"<title>\"` (reuse a component `cerne tags` lists). An external article, doc or spec informed the work? `cerne reference new \"<title>\" --url <url> --informs <id>` — never a bare link in prose. `cerne-authoring` has the routing."

// planningNeutral is what the static texts (RegisterRules, the installed
// script) put where the planning word of the project's language goes.
const planningNeutral = "<planning, in the docs language>"

// langHead is registerHead with the planning word of l and the DOCS LANGUAGE
// line after it; every name comes from internal/doclang.
func langHead(l doclang.Lang) string {
	return strings.Replace(registerHead, planningNeutral, doclang.Examples(l).Planning, 1) + "\n" + langLine(l)
}

func langLine(l doclang.Lang) string {
	d := func(t doclang.Term) string { return doclang.Display(t, l) }
	return "- DOCS LANGUAGE: " + string(l) + " — write every document in it, with these forms only. Spec sections: " + strings.Join(doclang.Sections(doclang.Spec, l), " · ") +
		". plan.md is born with its own labels; `cerne result draft <id>` brings the result's. Bar line `" + d(doclang.BarLabel) + ":` (with `" + d(doclang.MethodLabel) + ":` and `" + d(doclang.ExitLabel) + ":`); evidence `" + d(doclang.Criterion) +
		" N`; open question `" + doclang.AmbiguityMarker(l) + " …]`; " + doclang.ClarifyRule(l)
}

// LangRules is what `cerne hook lang-rules` prints for the Claude Code
// script (F-0475): the planning item and, when the language is known, the
// DOCS LANGUAGE line.
func LangRules(l doclang.Lang) string {
	if l == "" {
		return planningLine(registerHead)
	}
	return planningLine(strings.Replace(registerHead, planningNeutral, doclang.Examples(l).Planning, 1)) + "\n" + langLine(l)
}

func planningLine(head string) string {
	for _, ln := range strings.Split(head, "\n") {
		if strings.Contains(ln, "ALREADY-APPROVED") {
			return ln
		}
	}
	return ""
}

// gauntletSkip is the light-mode escape the static Cursor rule carries: it is
// written once, so it cannot omit the item per project.
const gauntletSkip = `(skip it when .cernerc sets [gates] gauntlet = "off")`

const registerHead = `cerne project rules:
- START a session with ` + "`" + `cerne next` + "`" + `, then a task with its package, ` + "`" + `cerne context <id>` + "`" + ` (its document, its epic and the notes that inform it), not by reading ` + "`" + `.docs/CONTEXT.md` + "`" + `, which is only the map of what is live. Tagging? Reuse a component ` + "`" + `cerne tags` + "`" + ` lists.
- HUMAN GATES: ` + "`" + `cerne feature accept` + "`" + ` is human; approval defaults to a fresh critic (` + "`" + `cerne spec review` + "`" + `). Own idea, on hold or ` + "`" + `human` + "`" + `: ask, STOP. Approve/accept only if ` + "`" + `cerne next` + "`" + ` or [gates] auto says so, and never merge a PR yourself: under [gates] accept = "merge" the human's merge is the acceptance, recorded with ` + "`" + `cerne feature accept --merged` + "`" + `; under accept = "risk" only a low-risk delivery is accepted alone, and you never force a condition to pass. Exception: a bug you found is approved by an independent agent's check (` + "`cerne bug verify`" + `), unless gates.bug_check is off.` + waitRule + `
- WHICH CARD? The first yes decides: something that exists fails, misses what was promised or does what nobody would want = bug (B-, ` + "`" + `cerne bug new` + "`" + `); a step of an epic or feature that says why, if it can be approved and accepted with it = task (T-, ` + "`" + `cerne task new --parent` + "`" + `, the parent may still be a candidate); needs more than one delivery = epic (E-, ` + "`" + `cerne epic new` + "`" + `), one task per step; a result a person approves before and accepts after, even with no product change = feature (F-); none of these (research, investigation, ops) = work (W-, ` + "`" + `cerne work start` + "`" + `).
- Picking up a FEATURE? First action: ` + "`" + `cerne feature new "<title>" --file spec.md --facet … --component … [--capability C-…] --on-behalf "…"` + "`" + `. Before writing that spec, ask what the base knows, ` + "`" + `cerne context --about "<question>"` + "`" + `, repeating --about for 2 to 4 short questions, and read the code the request touches: the Problem proves the pain of today with one or two real file:line. The spec holds the demand and the criteria, and elsewhere only what an agent would not find in the code or would not look for, such as the other places the change reaches (found by search); "N/A" in a section with nothing of that. Register it complete in that same act, with spec, tags and, once the project has a taxonomy, capability: ` + "`" + `cerne feature approve <id> --check` + "`" + ` flags what is missing. Register a batch (epic, children) one complete card at a time. In an agent shell a card creation needs ` + "`" + `--on-behalf "<the human's literal words>"` + "`" + ` if a human asked, or ` + "`" + `--origin agent` + "`" + ` if the idea is yours; work start and work handoff take neither; a creation with neither is refused; ` + "`" + `--hold` + "`" + ` only if asked for later or the Backlog, ` + "`" + `--reason` + "`" + ` the person's. Then: spec -> approve, plan -> ` + "`" + `cerne feature start` + "`" + `, result -> ` + "`" + `cerne feature complete <id> --file <result.md>` + "`" + ` as soon as the PR is open (never wait for CI or the merge). A light feature needs no plan (start right after the approve); a standard one needs one unless gates.plan is advanced (approve --check says what applies to the card), and a light card's result is born with Result and Acceptance only. Abandoned? ` + "`" + `cerne feature reject <id> --reason "..."` + "`" + `. In one call: ` + "`cerne show A B --doc spec,plan`" + `.
- Will you implement an ALREADY-APPROVED feature, now or after another one? First action, before planning it: ` + "`" + `cerne work start "F-NNNN: <what> — ` + planningNeutral + `" --ref F-NNNN` + "`" + ` (F-0208), one per queued card, and leave it open until ` + "`" + `cerne feature start` + "`" + `: it marks the card as taken. A ` + "`" + `cerne push` + "`" + ` of the plan auto-opens the same work if you forget. It closes by itself at ` + "`" + `cerne feature start` + "`" + ` (F-0341).
- A human REPORTS A BUG (something that should work does not)? First action: ` + "`" + `cerne bug new "<what breaks>" --context "<what happens, where>" --steps "<numbered steps>" --expected "<should happen × what happened>" --level <light|standard|advanced> --on-behalf "<their words>"` + "`" + ` — a B- card, not a feature and not a work entry, even when you must investigate first. Their report is the approval: ` + "`" + `cerne feature start B-NNNN` + "`" + ` at once (no plan), a regression test red first marked ` + "`" + `// B-NNNN` + "`" + `, then ` + "`" + `cerne feature complete B-NNNN --file <result.md>` + "`" + ` once the PR is open.
- Picking up a NON-feature task (research, troubleshooting, a question that needs more than a quick lookup, a review, ops, an error investigation with no bug reported)? First action: ` + "`" + `cerne work start "<verb + object>" [--ref F-...]` + "`" + `; when finished, ` + "`" + `cerne work done W-... [--note "..."]` + "`" + `. Tokens and active time are recorded only by ` + "`" + `cerne work done` + "`" + `. In an investigation, log each finding as it appears — ` + "`" + `cerne work log W-… "<finding>"` + "`" + `, ruled-out hypotheses too — and close with the conclusion and what was left unverified, in the note or a research with ` + "`" + `--informs W-…` + "`" + `. A quick lookup (up to two tool calls, no edit) needs no work. BEFORE delegating an error investigation to another agent, run ` + "`" + `cerne work list` + "`" + ` — someone may already be on it. Run ` + "`" + `cerne work start` + "`" + `, ` + "`" + `cerne feature start` + "`" + ` and ` + "`" + `cerne handoff take` + "`" + ` alone, as the whole Bash call (no ` + "`" + `&&` + "`" + `, ` + "`" + `;` + "`" + `, ` + "`" + `|` + "`" + ` or redirect): the hook binds your session from that call.
- HANDOFF: Passing the baton? ` + "`cerne work handoff W-… --next …`" + ` and pass only the HO- code. Received an HO-? First action: ` + "`cerne handoff take HO-…`" + `. Continuing a card another session started, with no HO- (a fork, an app handoff)? First action: ` + "`cerne work start \"F-NNNN: <what>\" --ref F-NNNN`" + ` — it binds your session to the card's cost.`

// waitRule closes the HUMAN GATES item: the background wait (F-0460). The item
// comes second so it is inside the 2 KB an oversized hook output still shows
// (B-0190).
const waitRule = ` To be woken when the human acts: if your harness wakes you when a background command ends (interactive Claude Code does), leave ` + "`cerne feature wait F-… --for approved`" + ` (` + "`--for done`" + ` after the complete) running in the background, then stop; otherwise just stop.`

// Unattended reports a session no person attends: Claude Code sets
// CLAUDE_CODE_SESSION_ATTENDED=0 in the hooks and tool shells of a claude -p
// run, over whatever it inherited (B-0162). It says the same in an Orca
// session, which a person does attend (F-0813). Other harnesses set nothing.
func Unattended() bool { return os.Getenv("CLAUDE_CODE_SESSION_ATTENDED") == "0" && !orcaSession() }

// InBackground is how a wait instruction says to leave the command. An Orca
// session stops a background command at the Bash tool's time limit, 30
// minutes unless the call asks for more (F-0813).
func InBackground() string {
	if orcaSession() {
		return inBackground + " with the longest Bash `timeout`"
	}
	return inBackground
}

const inBackground = "running in the background"

// WaitRules fits the wait of the HUMAN GATES item to the session; rules
// without that item come back as they are.
func WaitRules(rules string) string {
	if Unattended() {
		return waitSentence.ReplaceAllLiteralString(rules, " At a human gate "+NoWait+".")
	}
	return strings.Replace(rules, inBackground+", then stop", InBackground()+", then stop", 1)
}

// waitSentence is waitRule however a script of another version words it: up to
// the end of its line, as the script's sed cuts it.
var waitSentence = regexp.MustCompile(" To be woken when the human acts: .*")

// NoWait replaces every "wait in the background" instruction of an unattended
// session, whose process only exits when its background commands do.
const NoWait = "no person attends this session: leave no cerne feature wait running (its process would not end), just stop"

// GauntletRule is the GAUNTLET item — F-0270 is the protocol's origin. The
// Claude Code script prints it through 'cerne hook gauntlet-rule', which says
// nothing in light mode (F-0364).
const GauntletRule = `- GAUNTLET (F-0270): every feature is born with a bar and does not close without the loop. The spec's Verification (pt-BR: Verificação) section carries a literal bar line, ` + "`" + `Bar:` + "`" + ` (pt-BR: ` + "`" + `Barra:` + "`" + `): the line you write is a proposal and the human approve is its acceptance, so run ` + "`" + `cerne feature approve <id> --check` + "`" + ` before asking for it. ` + "`" + `result.md` + "`" + ` carries ` + "`" + `## Gauntlet` + "`" + ` with the judge's quoted verdict. Protocol: cerne-authoring skill.`

const registerTail = `- DUPLICATE GUARD: ` + "`" + `feature new` + "`" + `/` + "`" + `work start` + "`" + ` refuse a title similar to a live feature or active work — join that work instead; --force only for a genuinely distinct problem.`

// SubagentRules is the condensed rule text a subagent gets at spawn, ahead of
// the live work list: SessionStart does not fire when a subagent starts (F-0150),
// only after it compacts, and then this same text is handed to it (B-0201).
func SubagentRules() string { return subagentRules }

// SubagentRulesCodex is the same rules for a block that lists no work (F-0661):
// the first-action bullet sends the subagent to cerne work list, and the
// header of the list that is not there is dropped. Derived, not copied.
func SubagentRulesCodex() string {
	r := strings.Replace(subagentRules, "BEFORE acting, read the active work below:", "BEFORE acting, run `cerne work list` (this block does not list other sessions' work):", 1)
	return strings.TrimSuffix(r, "\n\nACTIVE WORK RIGHT NOW (cerne work list):")
}

const subagentRules = `cerne project rules (subagent context — the main-session rules do not reach subagents):
- cerne is the documentation source of truth here and its use is MANDATORY.
- BEFORE acting, read the active work below: if your task overlaps an entry, join or coordinate with that work instead of duplicating it (the duplicate guard, F-0147, refuses similar titles).
- Picking up a NON-feature task (error investigation, review, ops)? First action: ` + "`cerne work start \"<description>\" [--ref F-...]`" + `; when finished, ` + "`cerne work done W-... [--note \"...\"]`" + `. Run ` + "`cerne work start`" + `, ` + "`cerne feature start`" + ` and ` + "`cerne handoff take`" + ` alone, as the whole Bash call (no ` + "`&&`" + `, ` + "`;`" + `, ` + "`|`" + ` or redirect): the hook binds your session from that call.
- The feature lifecycle belongs to the parent flow (` + "`cerne feature ...`" + `); NEVER run ` + "`cerne feature approve`/`accept`" + ` yourself, nor release a card on hold (F-0131).
- In your final report, say which cerne notes helped you, which deserve a star (without one you would have made a mistake or redone work) and which were noise, before any last line your task fixes.

ACTIVE WORK RIGHT NOW (cerne work list):`

// LinkedBaseRule is the line the session rules of a project linked to the base
// name end with (F-0766).
func LinkedBaseRule(name string) string {
	return fmt.Sprintf("\n- LINKED BASE: a note whose rule names no file, screen or data of this project alone serves its bases too: mark it ('cerne note new --candidate-for %[1]s', or 'cerne note candidate <id> --for %[1]s'); a person promotes it.", name)
}
