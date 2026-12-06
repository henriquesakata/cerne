# Agent sandboxes

[Documentation map](../../README.md#where-to-start)

## Codex

The sandbox also cuts the network, because `:workspace` has none. Inside Codex, `cerne pull` and `cerne push` with a remote backend (SSH or HTTPS) and the AI layer (`plan draft`, `result draft`, `ask`, `compile`, which call your subscription CLI and fail with `Not logged in`) fail, and cerne's error says the Codex sandbox may be cutting the network. To open it, run `cerne hook install --provider codex --network`: it adds `[permissions.cerne.network]` with `enabled = true` to the profile, also in a project that already has it. This opens the whole network to the agent in this project, because Codex has no domain list. That is why it is never the default, and `cerne init` never suggests it. To turn it off, set `enabled = false` (or delete the table) in `.codex/config.toml`.

## Cursor

The sandbox also denies the network, so inside Cursor `cerne pull` and `cerne push` with a remote backend fail, and cerne's error says the Cursor sandbox may be cutting the network. Run `cerne hook install --provider cursor --network`: it adds only the backend's host (`github.com` for `git@github.com:you/docs.git`) to `networkPolicy.allow`, sets no `default`, and writes nothing (saying which entry) when an entry of your `networkPolicy.deny` could match the host: the host itself, `*`, a `*.` wildcard, an IP or a CIDR. With a local backend there is no host to allow, so nothing opens. The AI layer (`plan draft`, `ask`, `compile`) calls your provider's hosts, which you add to `networkPolicy.allow` yourself.
