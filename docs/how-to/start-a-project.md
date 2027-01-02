# Start a project

[Documentation map](../../README.md#where-to-start)

Inside your project's repository:

<!-- quickstart -->
```bash
cerne init --name my-project   # no --backend: creates a local backend in your user data dir
# or, for a team, an existing empty remote:
# cerne init --backend git@github.com:you/my-project-docs.git --name my-project
git add .cernerc docs.lock .gitattributes .gitignore .claude/settings.json .claude/hooks
git commit -m "chore: adopt cerne"
```

cerne scaffolds your documents (specs, plans, results, decisions, runbooks) in English. For Portuguese, add `--docs-language pt-BR` to `cerne init`. The language is recorded in the backend, so everyone on the project gets the same one.

What each of those files is, what can stay out of git and what `init` writes outside your project: [What init writes](../reference/what-init-writes.md).

Day to day:

```bash
cerne feature new "Sign in with Google" --context "Users asked for social login."
cerne pull          # materializes the current state into .docs/ (what the agent reads)
# edit .docs/current/features/F-0001-.../spec.md
cerne push          # sends your edits back to the backend
cerne status        # open features by state (candidate → approved → in development → implemented); done ones are counted
cerne status --person   # the same cards by whose turn it is, short: what a person reads from the phone
cerne ui            # web dashboard at http://localhost:7717
```
