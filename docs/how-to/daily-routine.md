# The daily routine

[Documentation map](../../README.md#where-to-start)

1. Start with `cerne next`: what needs a spec, an approval, work, or your accept. Below it are the documentation debts. Your agent starts each task from its package, `cerne context <id>`; `.docs/CONTEXT.md` is the map of what is live, not its first read.
2. Approve the candidates whose spec you read, in the dashboard or with `cerne feature approve <id>`.
3. Let the agent work. When it completes a feature, review it and accept it (`cerne accept queue` lists them).
4. When something changes your plan, reject or supersede with a reason.
5. `cerne sync` brings in what others changed and sends your own edits. `cerne lint` lists stale documentation. While it finds no test file in the project root or in `test_roots`, it also warns `CRITERION-TESTS-CONFIG`: point `test_roots` (and `test_patterns`) in `.cernerc` at your tests, so it can link each criterion to the test that proves it.
6. When a new cerne release comes out, run `cerne update` inside the project. It updates the binary, then renews the hooks and the guide your agent reads. While the project's files are older than the binary, `cerne next` opens with a line asking for it. The hooks and the guide also renew by themselves at the next session start or `cerne next` when no one edited them (a line says so); a file you edited, or one a newer cerne wrote, is never overwritten: cerne only warns, naming it, until you run `cerne update`. To turn that off: `cerne settings set hooks.auto_refresh false`. On a version without the command, update the binary first with `brew upgrade henriquesakata/tap/cerne` or the install script.

When you forget a command, ask: `cerne guide "how do I close a feature"`.
