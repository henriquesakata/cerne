# No hosted service

[Documentation map](../../README.md#where-to-start)

cerne has no hosted service. There is no account to create, and no usage telemetry or crash reporting. There are three version checks: `cerne update`, only when you run it, and the `cerne ui` panel, which asks for the latest release when it starts and every 24 hours while it is open, to show an Update button when a newer one exists (turn it off with `cerne settings set ui.update_check false --scope host`). The third is the agent's session start, which asks about once every 24 hours and tells one agent per machine to ask you to run `cerne update`; it is opt-in, so no agent's session start asks until you turn it on with `cerne settings set update.notify true --scope host`, and `CERNE_NO_UPDATE_NOTIFIER` (or `CI`) turns it off whatever the setting says. No other command, hook or screen asks for a new version. Otherwise the binary talks to the places you point it at, and to nothing else.
