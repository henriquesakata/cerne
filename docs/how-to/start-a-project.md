# Start a project

[Documentation map](../../README.md#where-to-start)

Inside your project's repository:

<!-- quickstart -->
```bash
cerne init --name my-project   # no --backend: creates a local backend in your user data dir
# or, for a team, an existing empty remote:
# cerne init --backend git@github.com:you/my-project-docs.git --name my-project
git add .cernerc docs.lock .gitattributes .gitignore
git commit -m "chore: adopt cerne"
```

cerne scaffolds your documents (specs, plans, results, decisions, runbooks) in English. For Portuguese, add `--docs-language pt-BR` to `cerne init`. The language is recorded in the backend, so everyone on the project gets the same one.

Besides those files, `init` also writes:

- `.claude/` for Claude Code: the `cerne-authoring` and `cerne-self-learning` skills, hooks, and `settings.json`. This repository commits `.claude/settings.json` and `.claude/hooks/` and ignores `.claude/skills/`, which `cerne skill install` recreates.
- Two git hooks in `.git/hooks/`: `prepare-commit-msg` and `commit-msg`. The latter refuses a commit that cites a feature id (`F-NNNN`) still in candidate or approved state, or already closed.

Day to day:

```bash
cerne feature new "Sign in with Google" --context "Users asked for social login."
cerne pull          # materializes the current state into .docs/ (what the agent reads)
# edit .docs/current/features/F-0001-.../spec.md
cerne push          # sends your edits back to the backend
cerne status        # features by state (candidate → approved → in development → implemented → done)
cerne ui            # web dashboard at http://localhost:7717
```
