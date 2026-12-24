# What each install method does

[Documentation map](../../README.md#where-to-start)

Where each way of installing cerne puts the binary, what it checks, and how `cerne update` treats it afterwards. The steps are in [Installing cerne](../../INSTALL.md).

## Install scripts

| Script | Installs to | Checks | Rights and `PATH` |
|---|---|---|---|
| `install.sh` (macOS and Linux) | `/usr/local/bin` when you can write there, otherwise `~/.local/bin`, as `cerne` | The release file for your machine, against the release's `SHA256SUMS` | Never calls `sudo` and never edits your shell profile. When the folder is not on your `PATH`, it prints the line to add |
| `install.ps1` (Windows PowerShell 5.1 or PowerShell 7) | `%LOCALAPPDATA%\Programs\cerne`, as `cerne.exe` | The latest release's `cerne.exe`, against the release's `SHA256SUMS` | No admin rights. Adds the folder to your user `PATH`, and to the current session, when it is not there yet. On Windows on ARM it installs the amd64 build, which Windows 11 runs under emulation |

Both scripts read the same two variables:

| Variable | Effect |
|---|---|
| `CERNE_VERSION` | Install a specific release, e.g. `CERNE_VERSION=v0.5.0` |
| `CERNE_INSTALL_DIR` | Install into this directory instead |

## Package managers and other methods

- **Homebrew** (`henriquesakata/tap/cerne`). Since Homebrew 6.0 a third-party tap must be trusted before use. Installing by the full name trusts this formula only, in the same command.
- **Scoop** (`henriquesakata/cerne`, from the `henriquesakata` bucket). The manifest installs the release's `cerne.exe`, checked against its SHA-256, and each stable release updates it.
- **AUR** (`cerne-bin`). Not published yet: the AUR closed new account registrations before the package could be created. It ships with the first stable release after registrations reopen. It will install the release binary as `/usr/bin/cerne` (x86_64 and aarch64), checked against the release's `SHA256SUMS`.
- **`go install`.** A binary installed this way from a release tag (`@latest`, `@v0.5.0`) reports that version, like the release binaries.
- **Release provenance.** Every release file carries a build provenance attestation, signed by the GitHub Actions run that built it. The install scripts check the SHA-256 against `SHA256SUMS`; the attestation also proves where `SHA256SUMS` came from.

## What cerne update does

Run inside a project, `cerne update` updates the binary the way you installed it, then renews the hooks and the authoring guide of the agents already connected to that project:

| Installed with | What happens to the binary |
|---|---|
| Homebrew | It runs `brew upgrade henriquesakata/tap/cerne`, so Homebrew's own records stay right |
| The AUR package, once it exists | It leaves `/usr/bin/cerne` alone, because pacman replaces it, and tells you to update the `cerne-bin` package with your AUR helper |
| Scoop | It leaves the binary alone, because Scoop replaces it, and prints `scoop update cerne` |
| An install script, or a release file put in place by hand | It downloads the latest release, checks it against the release's `SHA256SUMS` and replaces the executable in the same place. If the check or the swap fails, the old executable stays in place and working. A running `cerne ui` does not block it on Windows |
| A local build or a `go install`, or a folder you cannot write | It leaves the binary alone and prints the command to run |

- **Output.** It ends with one line per part (binary, hooks, guide): updated, up to date, or not done with the reason and the command to run. The exit code is 0 only when nothing was left not done.
- **When the new hooks apply.** From your agent's next session.
- **`--check`.** It only lists the project files that are out of date. It writes nothing and uses no network.
- **Outside a project.** It updates the binary alone.
- **Run by an agent.** An agent can run it too, but only to renew the project files. Replacing the binary is left to you, in your own terminal.

## When the hooks and the guide renew by themselves

After a new binary the hooks and the guide of a connected agent renew by themselves, at your agent's session start and in `cerne next`, when every managed file of that agent is exactly one a past cerne release wrote: nothing you edited is overwritten, and a line says which agents were renewed (the change applies from the next session). When any file of an agent is one cerne does not recognize (you edited it, or a newer cerne wrote it), it touches nothing of that agent and only warns, naming the file; `cerne update` replaces it when you decide. It uses no network and connects no new agent. To turn it off, run `cerne settings set hooks.auto_refresh false --scope project` (`--scope host` for every project on this machine).
