# What init writes

[Documentation map](../../README.md#where-to-start)

Everything `cerne init` writes in your project, which of it to commit, and what it keeps outside the project.

## What to commit

| Path | What it is | Commit it? |
|---|---|---|
| `.cernerc` | The project's settings: its id, its backend and its gates | Yes |
| `docs.lock` | The pin of the backend snapshot your code goes with | Yes |
| `.gitattributes` | Wires the `docs.lock` merge driver, so parallel branches do not conflict on the pin | Yes |
| `.gitignore` | `init` adds `.docs/` to it, unless git already ignores that folder | Yes, when `init` changed it |
| `.claude/settings.json` | Claude Code's hook settings and `CERNE_ACTOR=agent` | Yes, so a teammate's Claude Code gets the same hooks |
| `.claude/hooks/` | The hook scripts that settings file runs | Yes, for the same reason |
| `.claude/skills/` | The `cerne-authoring` and `cerne-self-learning` skills | No need: `cerne skill install` recreates it on each clone, so you can add it to `.gitignore` |
| `.docs/` | The projection of the current state, which your agent reads | Never: it is generated, and `init` puts it in `.gitignore` |
| `.git/hooks/` | `prepare-commit-msg` stamps the `Cerne:` trailer when the project opts in; `commit-msg` refuses a commit that cites a feature id (`F-NNNN`) still in candidate or approved state, or already closed; `post-checkout`, `post-merge` and `post-rewrite` match the Superpowers-based skills to the project's committed `skills.superpowers` setting after a pull or a checkout | Git does not version `.git/` |

For an agent other than Claude Code that `init` detects, it also delivers the authoring guide to that agent's folder; see [Agent integrations](agent-integrations.md#which-agents-are-detected).

## Outside your project

- **The local backend**, when you gave no `--backend`: a git repository in your user data folder. `init` prints its path and how to move it to a remote later ([Set up a backend](../how-to/set-up-a-backend.md)).
- **The cached clone of the backend and the search index**, in your user cache folder. Both are rebuilt from the backend.
