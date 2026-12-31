# The daily routine

[Documentation map](../../README.md#where-to-start)

The loop to run once a project is set up: what to look at first, what to approve and accept, and how to keep the documentation and cerne current.

1. Start with `cerne next`: what needs a spec, an approval, work, or your accept. Below it are the documentation debts. Your agent starts each task from its package, `cerne context <id>`; `.docs/CONTEXT.md` is the map of what is live, not its first read.
2. Approve the candidates that wait for you, after reading the spec (by default a critic agent approves the ones you asked for when it finds nothing to change), in the dashboard or with `cerne feature approve <id>`.
3. Let the agent work. When it completes a feature, review it and accept it (`cerne accept queue` lists them).
4. When something changes your plan, reject or supersede with a reason.
5. `cerne sync` brings in what others changed and sends your own edits. `cerne lint` lists stale documentation. While it finds no test file in the project root or in `test_roots`, it also warns `CRITERION-TESTS-CONFIG`: point `test_roots` (and `test_patterns`) in `.cernerc` at your tests, so it can link each criterion to the test that proves it.
6. When a new cerne release comes out, run `cerne update` inside each project, as in [Updating](../../INSTALL.md#updating). While the project's files are older than the binary, `cerne next` opens with a line asking for it. How the hooks and the guide renew between updates: [What each install method does](../reference/install-methods.md#when-the-hooks-and-the-guide-renew-by-themselves).

When you forget a command, ask: `cerne guide "how do I close a feature"`.
