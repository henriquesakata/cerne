# Installing cerne

[Documentation map](README.md#where-to-start)

cerne is a single executable with no dependencies. Install it one of the ways below, then check that `cerne --version` answers. Where each way installs, what it checks and how it updates: [What each install method does](docs/reference/install-methods.md). What else cerne uses on your machine: [What you need](docs/reference/what-you-need.md).

## Homebrew (macOS and Linux)

```bash
brew install henriquesakata/tap/cerne
```

Use the full name `henriquesakata/tap/cerne`: since Homebrew 6.0 a third-party tap must be trusted before use, and the full name trusts this formula in the same command.

## Quick install (macOS and Linux)

```bash
curl -fsSL https://raw.githubusercontent.com/henriquesakata/cerne/main/install.sh | sh
```

If the script prints a line to add to your shell profile, add it and open a new shell. To install a specific release, put the variable before `sh`: `curl -fsSL … | CERNE_VERSION=v0.5.0 sh`. To install into another folder, set `CERNE_INSTALL_DIR` the same way.

## Quick install (Windows)

In PowerShell (Windows PowerShell 5.1 or PowerShell 7):

```powershell
irm https://raw.githubusercontent.com/henriquesakata/cerne/main/install.ps1 | iex
```

`cerne` works right away, in this terminal and in new ones. To install a specific release, set the variable before the line: `$env:CERNE_VERSION = 'v0.5.0'; irm … | iex`.

## Scoop (Windows)

```powershell
scoop bucket add henriquesakata https://github.com/henriquesakata/scoop-bucket
scoop install henriquesakata/cerne
```

To update the binary later, run `scoop update cerne`.

## Arch Linux

The AUR package `cerne-bin` is not published yet: the AUR closed new account registrations before it could be created. Until it ships, use the [quick install](#quick-install-macos-and-linux).

## By hand

1. Download the file for your system from the latest release: [Which file to download](docs/reference/which-file-to-download.md).
2. Rename it to `cerne` (`cerne.exe` on Windows).
3. In a terminal, in the folder that holds the file, follow the steps for your system below.

### macOS

```bash
xattr -c cerne          # remove the download quarantine (otherwise macOS blocks it)
chmod +x cerne
sudo mkdir -p /usr/local/bin
sudo mv cerne /usr/local/bin/
cerne --version
```

If you see *"cerne cannot be opened because Apple cannot check it"*, the `xattr -c` was skipped: run `sudo xattr -c /usr/local/bin/cerne`.

### Linux

```bash
chmod +x cerne
sudo mv cerne /usr/local/bin/
cerne --version
```

### Windows (PowerShell)

The [quick install](#quick-install-windows) does all of this in one line. By hand, in the folder that holds `cerne.exe`:

```powershell
Unblock-File .\cerne.exe
$dir = "$env:LOCALAPPDATA\Programs\cerne"
New-Item -ItemType Directory -Force $dir | Out-Null
Move-Item .\cerne.exe $dir -Force
[Environment]::SetEnvironmentVariable("Path", [Environment]::GetEnvironmentVariable("Path", "User") + ";$dir", "User")
```

Close and reopen the terminal, then run `cerne --version`. If Windows shows *"Windows protected your PC"*, click **More info → Run anyway**.

### With Go instead

If you have Go installed, build it yourself:

```bash
go install github.com/henriquesakata/cerne/cmd/cerne@latest
```

## After installing

### Shell completion

`cerne completion <shell>` prints a script that completes cerne's commands and flags when you press Tab. Run the block for your shell once; it writes only inside your home folder, no `sudo`. Then open a new shell and try `cerne fea<Tab>`. To try it in the current shell only, without saving anything, use the one-liner from `cerne completion <shell> --help`.

**bash** needs the `bash-completion` package, version 2 (most Linux distributions install it; on macOS run `brew install bash-completion@2` and add the line it prints to `~/.bash_profile`):

```bash
mkdir -p ~/.local/share/bash-completion/completions
cerne completion bash > ~/.local/share/bash-completion/completions/cerne
```

**zsh** (if your `~/.zshrc` does not turn completion on yet, as oh-my-zsh and most setups do, first add `autoload -U compinit; compinit` to it):

```zsh
echo 'source <(cerne completion zsh)' >> ~/.zshrc
```

**fish:**

```fish
mkdir -p ~/.config/fish/completions
cerne completion fish > ~/.config/fish/completions/cerne.fish
```

**PowerShell:**

```powershell
if (!(Test-Path $PROFILE)) { New-Item -Path $PROFILE -ItemType File -Force | Out-Null }
Add-Content $PROFILE 'cerne completion powershell | Out-String | Invoke-Expression'
```

### Verifying a release

With the [GitHub CLI](https://cli.github.com/), check the release file you downloaded:

```bash
gh attestation verify cerne_v0.5.0_darwin_arm64 --repo henriquesakata/cerne
```

It confirms the file was built by this repository's release workflow, from the tagged commit.

### Updating

1. To see first what is out of date in a project, without changing anything, run `cerne update --check` inside it.
2. Run `cerne update` inside the project. It updates the binary the way you installed it and renews the hooks and the guide of the agents connected to that project.
3. If it prints a command for you to run (a Scoop install, a `go install`, a folder you cannot write), run that command.
4. Run `cerne update` again inside each of your other projects. New hooks apply from your agent's next session.

On a version without the command (`cerne update` answers `unknown command`), update the binary first with `brew upgrade henriquesakata/tap/cerne` or the install script, then run `cerne update` in each project.

What it does for each install method, and when the hooks renew by themselves: [What each install method does](docs/reference/install-methods.md#what-cerne-update-does).

## Next

Start your first project with the [Quickstart](docs/tutorials/quickstart.md). To connect an agent other than Claude Code, see [Connect your agents](docs/how-to/connect-agents.md).
