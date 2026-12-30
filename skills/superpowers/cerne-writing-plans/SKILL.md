---
name: cerne-writing-plans
description: In a cerne project, use this instead of superpowers:writing-plans. Use when you have a spec or requirements for a multi-step task, before touching code - in cerne, an approved feature whose plan.md is still to be written
---

Adapted from obra/superpowers v7.0.2 (commit 22f0b463e7a5), MIT License — see LICENSE.

# Writing Plans

## Overview

Write implementation plans for an engineer who has not seen this codebase or this spec. Assume they write idiomatic code in the project's language once they know the exact interface and the exact test, and that they will make a reasonable choice wherever the plan leaves one open. What they cannot know is what you decided: which files, which names and signatures, which values from the spec, which tests prove each task. Document those. Give them the whole plan as bite-sized tasks. DRY. YAGNI. TDD. Frequent commits.

**Announce at start:** "I'm using the writing-plans skill to create the implementation plan."

**Context:** If working in an isolated worktree, it should have been created via the `superpowers:using-git-worktrees` skill at execution time.

**Where the plan goes:** in a cerne project the plan is the `plan.md` of
the approved feature, never a file under `docs/superpowers/`. Before
writing it:

1. Confirm the feature is approved: `cerne show <id>`. A candidate is not
   yours to plan: the approve is your human partner's (`cerne feature approve <id>`,
   run by them), and you never run it.
2. Register the pickup: `cerne work start "<id>: <what> — planning" --ref <id>`,
   the description in the project's documentation language, with no other
   flag. It closes by itself at `cerne feature start`. If the session stops
   before `cerne feature start`, close it yourself:
   `cerne work done W-… --note "<where it stopped>"`.
3. `cerne pull`. When the card needs no plan (light, or standard under
   `gates.plan = advanced`), there is no file yet: `cerne plan draft <id>`
   brings one. Otherwise the approve created `.docs/current/features/<id>-<slug>/plan.md`
   from cerne's short template. This skill writes a detailed plan instead:
   keep the frontmatter and the title, and replace the whole template (guide
   comments and headings) with the six sections below.
4. `cerne push` once the plan is written, and again after each fix.

The language is the project's `docs_language`, never that of a guide answer,
of an earlier conclusion or of this skill: the DOCS LANGUAGE line of the
session-start context names it, and the backend's `project.json` records it.
`cerne guide` does not know the project's language. Write the whole plan in it, under its headings:

| `en` | `pt-BR` | What goes there |
|---|---|---|
| Strategy | Estratégia | the Goal, Architecture and Tech Stack |
| Task sequence | Sequência de tarefas | the tasks, each citing the spec criterion its test proves (`criterion N`, `critério N` in pt-BR) |
| Dependencies and order | Dependências e ordem | what unblocks what |
| Risks and rollback | Riscos e rollback | Review Focus |
| Constraints for the agent | Restrições para o agente | Global Constraints |
| Definition of done | Definição de pronto | every criterion and the test that proves it |

Under the title, write the metadata lines: Spec, Branch and the Gauntlet exit
(`Exit (Gauntlet):` and `Bar:` in `en`, `Saída (Gauntlet):` and `Barra:` in
`pt-BR`). The Gauntlet exit inherits the spec's bar.

## Scope Check

If the spec covers multiple independent subsystems, it should have been broken into sub-project specs during brainstorming. If it wasn't, suggest breaking this into separate plans — one per subsystem. Each plan should produce working, testable software on its own.

## File Structure

Before defining tasks, map out which files will be created or modified and what each one is responsible for. This is where decomposition decisions get locked in.

- Design units with clear boundaries and well-defined interfaces. Each file should have one clear responsibility.
- You reason best about code you can hold in context at once, and your edits are more reliable when files are focused. Prefer smaller, focused files over large ones that do too much.
- Files that change together should live together. Split by responsibility, not by technical layer.
- In existing codebases, follow established patterns. If the codebase uses large files, don't unilaterally restructure - but if a file you're modifying has grown unwieldy, including a split in the plan is reasonable.

This structure informs the task decomposition. Each task should produce self-contained changes that make sense independently.

## Task Right-Sizing

A task is the smallest unit that carries its own test cycle and is worth a
fresh reviewer's gate. When drawing task boundaries: fold setup,
configuration, scaffolding, and documentation steps into the task whose
deliverable needs them; split only where a reviewer could meaningfully
reject one task while approving its neighbor. Each task ends with an
independently testable deliverable.

## Step Granularity

**Each step is one action with a checkable result:**
- "Write the failing test" - step
- "Run it to make sure it fails" - step
- "Implement the minimal code to make the test pass" - step
- "Run the tests and make sure they pass" - step
- "Commit" - step

## Plan Document Header

**Every plan MUST start with this header** (the title and metadata lines, then
the first section; headings in the project's language):

```markdown
# [Feature Name] (the title the file already has)

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Spec:** [the feature's spec.md — the plan argues from the spec, so the spec
travels with it; executors read both]

[The other metadata lines, filled: Branch, and the Gauntlet exit.]

## Strategy

**Goal:** [One sentence describing what this builds]

**Architecture:** [2-3 sentences about approach]

**Tech Stack:** [Key technologies/libraries]
```

**Two later sections of the plan carry the rest of the header:**

```markdown
## Risks and rollback

### Review Focus

[The five input classes or failure modes the spec implies but no task's
tests exercise that are most likely to bite a person using this software
— one line each, naming the input or condition and the behavior a
reasonable person would expect, most likely first. The spec is a vision
document: it says what the software must do, not everything it will
meet, and its silence on an input is not permission for that input to
break the program. Write the list here, once, with the spec in front of
you. Then, for each line, add the test that pins it to the task that
owns the code, in that task's own step style.]

## Constraints for the agent

### Global Constraints

[The spec's project-wide requirements — version floors, dependency limits,
naming and copy rules, platform requirements — one line each, with exact
values copied verbatim from the spec. Every task's requirements implicitly
include this section.]
```

## Task Structure

````markdown
### Task N: [Component Name]

**Files:**
- Create: `exact/path/to/file.py`
- Modify: `exact/path/to/existing.py:123-145`
- Test: `tests/exact/path/to/test.py`

**Interfaces:**
- Consumes: [what this task uses from earlier tasks — exact signatures]
- Produces: [what later tasks rely on — exact function names, parameter
  and return types. A task's implementer sees only their own task; this
  block is how they learn the names and types neighboring tasks use.]

- [ ] **Step 1: Write the failing test**

```python
def test_specific_behavior():
    result = function(input)
    assert result == expected
```

- [ ] **Step 2: Run test to verify it fails**

Run: `pytest tests/path/test.py::test_name -v`
Expected: FAIL with "function not defined"

- [ ] **Step 3: Implement `function(input: InputType) -> ResultType` in `exact/path/to/file.py`**

One line on the approach when the signature and the test leave a choice
(which library call, which data structure); a code block only for an
algorithm they do not determine.

- [ ] **Step 4: Run test to verify it passes**

Run: `pytest tests/path/test.py::test_name -v`
Expected: PASS

- [ ] **Step 5: Commit**

```bash
git add tests/path/test.py src/path/file.py
git commit -m "feat: add specific feature"
```
````

## What a Step Contains

A step is done when the implementer can write exactly one reasonable thing
from it. That is the whole requirement: unambiguous, not complete. Each kind
of step carries what makes it unambiguous and nothing more:

- **A test step:** the test's name and its assertions, as code, with the
  spec's exact values in them.
- **A code step:** the exact signature (name, parameters, return type), the
  file it lives in, and the specific values the spec pins. The implementer
  writes the body. A body appears only for an algorithm the signature and
  tests do not determine, or for exact copy the spec fixes.
- **A verification step:** the command to run and the output that means it
  passed.
- **A reference to another task:** that task's Interfaces block says what
  to use; the plan does not repeat that task's code.

A plan is the set of decisions the implementer cannot make alone. A plan
longer than the code it describes has written the code instead. Lines that
decide nothing ("TBD", "handle edge cases", "add appropriate validation",
"write tests for the above", a type or function no task defines) are the
opposite failure, and the self-review catches both.

## Self-Review

After writing the complete plan, look at the spec with fresh eyes and check the plan against it. This is a checklist you run yourself — not a subagent dispatch.

**1. Spec coverage:** Skim each section/requirement in the spec. Can you point to a task that implements it? List any gaps.

**2. Step scan:** Every step must let the implementer write exactly one reasonable thing, and no step may carry more than that: a line that decides nothing is a gap, a function body the signature and tests already determine is a transcript. Fix both.

**3. Type consistency:** Do the types, method signatures, and property names you used in later tasks match what you defined in earlier tasks? A function called `clearLayers()` in Task 3 but `clearFullLayers()` in Task 7 is a bug.

**4. Review Focus:** For each input class or failure mode the spec implies, is there a task whose tests exercise it? The five uncovered ones most likely to bite a person go in the Review Focus section, and each line there gets its test added to the owning task. An empty section means you checked and found none, not that you skipped the check.

**5. Proportion:** Compare the plan's length to the spec's. A plan several times longer than the spec it implements is a transcript of the program, not a plan. If code blocks are most of the document, replace bodies with signatures, test names and assertions, and check that each step is still unambiguous.

**6. Named tests:** Any test named anywhere in the plan (Review Focus, Global Constraints, Definition of done) must appear as a step in the task that owns it, or be removed from the text.

If you find issues, fix them inline. No need to re-review — just fix and move on. If you find a spec requirement with no task, add the task.

## Execution Handoff

After saving (`cerne push`) and self-reviewing the plan, link it for your human partner
to read. If they have already explicitly supplied an execution method, ask
them to review the plan and confirm it captures what they want; wait for that
review before implementation, then use the preserved method. Otherwise, ask
them to review the plan and choose an execution method before implementation.

**When no execution method has already been supplied:**

**"Plan complete and saved to `.docs/current/features/<id>-<slug>/plan.md` (pushed to cerne). Please review the plan. Which execution approach would you prefer?**

- **Subagent-driven** - A fresh subagent implements each task and a fresh reviewer checks it before the next one starts, then a whole-branch review at the end. Most thorough; costs a fresh context per task and per review.
- **Native** - I implement every task myself in this session, the way this harness runs work, then one fresh reviewer on the most capable model checks the whole branch. Cheapest and fastest; no independent review until the end. Runs well with a mid-tier session model, since the plan carries the design.

**For this plan I recommend <one of the two>, because <one sentence from the plan: how much the tasks depend on each other's interfaces, how many there are, what a shipped mistake would cost>. Does the plan capture what you want, and which approach should we use?"**

**When an execution method has already been supplied:**

**"Plan complete and saved to `.docs/current/features/<id>-<slug>/plan.md` (pushed to cerne). Please review the plan. Does it capture what you want?"**

Once the human has chosen the execution method, run `cerne feature start <id>`,
then the sub-skill below; with a method supplied earlier, their
confirmation of the plan is that choice. Never start before it. If it
refuses, fix what it lists in the plan, `cerne push`, and run it again.
If the human says to stop before execution, do not start, and say so:
the feature stays approved with its plan, and you close your work with
`cerne work done W-… --note "<where it stopped>"`.

**If Subagent-driven chosen:**
- **REQUIRED SUB-SKILL:** Use superpowers:subagent-driven-development

**If Native chosen:**
- **REQUIRED SUB-SKILL:** Use superpowers:executing-plans
