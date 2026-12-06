# No hosted service

[Documentation map](../../README.md#where-to-start)

cerne has no hosted service. There is no account to create, and no usage telemetry or crash reporting. There are two version checks: `cerne update`, only when you run it, and the `cerne ui` panel, which asks for the latest release when it starts and every 24 hours while it is open, to show an Update button when a newer one exists (turn it off with `cerne settings set ui.update_check false --scope host`). No other command, hook or screen asks for a new version. Otherwise the binary talks to the places you point it at, and to nothing else.
