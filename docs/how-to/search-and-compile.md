# Search, and when to compile the wiki

[Documentation map](../../README.md#where-to-start)

Use `cerne search "<words>"` when you know a word from the thing you want. Use `cerne ask "<question>"` for a question in plain language; it ranks the sources and cites them. `cerne brief` is the cheap map of what is live: `id  state  title`, with finished work counted (`--all` lists everything). `cerne guide "<question>"` answers how to use cerne itself.

`cerne search` answers a summary, one line per entity: up to three entries in force, then the five best other results of any kind, and the active works. When more than three entries are in force, the rest closes the list under `Also in force:`. Read one item with `cerne show <id>`. When you need to compare passages, add `--details` for snippets, matching documents and closed works; `--works` lists every matching work.

What the project abandoned (superseded, rejected, obsolete or retired) is not in the answer. When some of it matches, the last line says how many, what replaced it and how to list it:

```text
1 abandoned result left out (replaced by D-0004 Run on Kubernetes): cerne search 'docker' --history
```

```bash
cerne search "payment retry"
```

```text
In force now:
N-0007 [active] Retry a payment only once

Other results:
F-0012 [implemented] Payment retry
F-0019 [candidate] Payment reports
F-0008 [done] Payment by card
B-0003 [done] Retry button stays disabled
F-0021 [approved] Retry failed webhooks
3 more results and 1 closed work: cerne search 'payment retry' --details; read one with cerne show <id>
```

A note can also be found by the questions it answers, in the words of whoever does not know it yet:

```bash
cerne note questions N-0007 "can a card be charged twice?" "pagamento cobrado duas vezes"
```

`cerne decision questions` and `cerne runbook questions` do the same for a decision and a runbook.

The group in force only lists what covers enough of your words. When nothing does, the answer says `Nothing in force covers this search.` and lists the other results: try another word, read them as history, and record a note once you know the answer. When something in force shares words with your search but covers little of it, the answer says `Nothing in force covers most of this search.`: the other results come first and that group closes the answer.

The wiki is a per-module summary written from your current docs. You do not need it on day one. Compile when the project has a few accepted features or an import you want summarized:

```bash
cerne compile
```

```text
1 page(s) to compile (prompts in .docs/wiki/.pending/):
  project → .docs/wiki/.pending/project.md
Contract in .docs/wiki/.pending/manifest.json: write each response_path (echoing run_id: <id> in the frontmatter) and run 'cerne compile --ingest'.
```

A page covers what is in progress and the most recent deliveries, accepted ones included, up to a fixed size. When some do not fit, the page says how many under its title, and `cerne search` finds them. A page whose module has no feature left is removed by the next compile.

Whether `compile` calls a model itself is in [How compile picks a model](../reference/how-compile-picks-a-model.md).
