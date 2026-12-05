# Which file to download

[Documentation map](../../README.md#where-to-start)

Binaries are published on the [Releases page](https://github.com/henriquesakata/cerne/releases), with the version in the name (e.g. `cerne_v0.5.0_darwin_arm64`), next to a `SHA256SUMS` file.

| System | File |
|---|---|
| Mac with Apple silicon (M1, M2, M3…) | `darwin_arm64` |
| Mac with Intel | `darwin_amd64` |
| Windows | `windows_amd64.exe` |
| Linux (regular PC/server) | `linux_amd64` |
| Linux ARM (Raspberry Pi, Graviton…) | `linux_arm64` |

Not sure on Mac/Linux? Run `uname -m`: `arm64`/`aarch64` → arm64; `x86_64` → amd64.

Rename the downloaded file to `cerne` (or `cerne.exe` on Windows).
