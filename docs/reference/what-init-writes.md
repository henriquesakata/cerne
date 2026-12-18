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
| `.claude/settings.json` | Claude Code's hook settings and `CERNE_ACTOR=agent`, when `init` connects Claude Code | Yes, so a teammate's Claude Code gets the same hooks |
| `.claude/hooks/` | The hook scripts that settings file runs | Yes, for the same reason |
| `.claude/skills/` | The `cerne-authoring` and `cerne-self-learning` skills, which Copilot also reads when it is connected | No need: `cerne skill install` recreates it on each clone, so you can add it to `.gitignore` |
| `.docs/` | The projection of the current state, which your agent reads | Never: it is generated, and `init` puts it in `.gitignore` |
| `.git/hooks/` | `prepare-commit-msg` stamps the `Cerne:` trailer when the project opts in; `commit-msg` refuses a commit that cites a feature id (`F-NNNN`) still in candidate or approved state, or already closed; `post-checkout`, `post-merge` and `post-rewrite` match the Superpowers-based skills to the project's committed `skills.superpowers` setting after a pull or a checkout | Git does not version `.git/` |

`init` connects the agents it detects (Claude Code when it detects none) or the ones `--agents` names, and delivers the authoring guide to each one's folder. For Copilot that is `.github/hooks/cerne.json`, `.github/instructions/cerne.instructions.md` (commit both) and the skills in `.claude/skills/`, or `.github/skills/` when Claude Code is not connected; see [Agent integrations](agent-integrations.md#which-agents-are-detected).

## If the folder is not a git repository yet

Outside git, `init` writes `.cernerc` and `docs.lock`, and skips the rest: it has no repository to ignore `.docs/` in, to hold a `.gitattributes` for or to register the merge driver in, and the closing says so instead of naming those files. After `git init`, run `cerne pull` once. It adds `.docs/` to `.gitignore`, adds the line `docs.lock merge=cerne-lock` to `.gitattributes`, registers the `merge.cerne-lock` driver in the repository's git config, and prints which of the two files it wrote: commit them. `cerne next` reminds you while any of the three is missing. If git already tracks files of `.docs/`, `cerne pull` and `cerne next` print the command `git rm -r --cached .docs/` and leave the index to you. The `.git/hooks/` row of the table also waits for a repository: `cerne hook install` writes it.

## Outside your project

- **The local backend**, when you gave no `--backend`: a git repository in your user data folder. `init` prints its path and how to move it to a remote later ([Set up a backend](../how-to/set-up-a-backend.md)).
- **The cached clone of the backend and the search index**, in your user cache folder. Both are rebuilt from the backend.
