# Already have a project?

[Documentation map](../../README.md#where-to-start)

If it already has documentation (specs, ADRs, RFCs, plans, in any layout), bring it in. cerne maps the tree with your AI and shows the plan before writing anything:

```bash
cerne import --agent                  # map the docs; the plan lands in .docs/import/
cerne import --agent --ingest         # validate the plan and show what it would create
cerne import --agent --ingest --yes   # apply it
```

`--root <dir>` points it at a docs folder other than the project root. With a subscription CLI or an API key set, cerne drafts the plan itself; in delegation mode it hands the mapping prompt to the agent you already run.

A project with only code needs no import: run `cerne init`, then ask your agent to register the features in progress and the decisions in force (`cerne feature new`, `cerne decision new`). From there, follow the [first-week guide](../first-week.md): the first feature, the backlog and the daily routine.

If the project already had docs, `cerne import --agent` maps them. When you apply the plan with `--yes`, it ends by saying what came in:

```text
What came in:
  features 1: 1 implemented
  decisions 1: 1 active
Next steps:
  1. Search what came in:  cerne search "Postgres"
  2. Ask your agent for the first feature:
     "Use cerne to plan <a small change you want>: register the feature and write its spec."
First-week guide: https://github.com/henriquesakata/cerne/blob/main/docs/first-week.md
```

When the import brings delivered features and you gave no `--delivered-state`, the import asks on a terminal dry-run, never with `--yes`: it asks once whether they enter as `implemented` (delivered, waiting for your accept) or `done` (already validated). In a script or an agent run (no terminal) the dry-run does not ask; it prints `N delivered feature(s) will enter as implemented; add --delivered-state done to enter them as done.`, so pass `--delivered-state implemented|done` when you apply. Imported features that are `implemented` count as waiting for accept; `done` ones do not.
