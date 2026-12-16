---
topic: installation
title: Installation
---

# Installation

Fahis is distributed as a single Go binary without Node.js, Python, or a host Java runtime (YAML replay, the MCP server and `doctor --fix` are built in). Platform prerequisites (such as `adb` and an Android emulator) are documented in [Android Setup](android-setup.md).

> **Note:** Fahis 0.1.11 is published: npm, GitHub Releases, the POSIX installer and the PowerShell installer are available now. The Homebrew tap (`pinsay-dev/tap`), Scoop and Winget are not published yet. You can also build from source with `go build -o fahis ./cmd/fahis` (Go version as in `go.mod`).

## Channels

### Homebrew (macOS and Linux)

Not published yet. Once the tap is published:

```sh
brew install pinsay-dev/tap/fahis
```

Homebrew checks the archive against the SHA-256 checksum in the cask and trusts the tap; it does not verify the Fahis release signature. The cask removes the macOS download quarantine from the fahis binary after installing it. For signature verification use the POSIX installer, or verify a manual download as described in GitHub Releases.

### POSIX Installer (macOS and Linux)

The POSIX installer (`scripts/install.sh`) requires an exact `--version <X.Y.Z>` (without a leading `v`; `latest` is not allowed) and **OpenSSL >= 1.1.1** with Ed25519 (`-rawin`) support (for example `brew install openssl@3` on macOS, or `apt-get install openssl` / `apk add openssl` on Linux).

Signature and checksum verification are automatic and cannot be skipped: the installer downloads `manifest.json` and `manifest.json.sig` for the requested version, verifies the Ed25519 signature with its embedded public key, checks the archive SHA-256 against the signed manifest, and installs only the `fahis` binary.

**Download, inspect, and run (recommended):**

Replace `0.1.0` with the exact release version:

```sh
curl -fsSLO https://raw.githubusercontent.com/pinsay-dev/fahis/v0.1.0/scripts/install.sh
less install.sh
sh install.sh --version 0.1.0
```

**One-line option:**

```sh
curl -fsSL https://raw.githubusercontent.com/pinsay-dev/fahis/v0.1.0/scripts/install.sh | sh -s -- --version 0.1.0
```

**Install directory and `PATH`:**

By default, `install.sh` installs `fahis` into `$HOME/.local/bin` (override with `--dir <DIR>`). If `$HOME/.local/bin` is not in your `PATH`, add it to your shell profile:

```sh
export PATH="$HOME/.local/bin:$PATH"
```

### macOS: Gatekeeper warning

Fahis release binaries for macOS are not signed with an Apple Developer ID or notarized. The POSIX installer verifies the Ed25519 signature of the Fahis release manifest automatically; npm and Homebrew rely on their registry/checksum.

These installs set no quarantine flag and run without the warning; they are recommended on macOS:

- npm: `npm install -g @pinsay/fahis`
- the Homebrew cask, once the tap is published (it clears the flag after install)
- the POSIX installer (`install.sh`, which downloads with curl or wget)

A release archive downloaded in a browser gets the quarantine flag, and macOS shows "Apple could not verify "fahis" is free of malware that may harm your Mac or compromise your privacy." First verify the archive against the signed manifest as described in GitHub Releases (Manual Verification), then:

```sh
xattr -d com.apple.quarantine /path/to/fahis
```

or open System Settings > Privacy & Security > Open Anyway.

`fahis doctor` reports this as the check `host.gatekeeper`.

### GitHub Releases (Manual Verification)

Prebuilt archives for macOS (`arm64`, `amd64`), Linux (`arm64`, `amd64`), and Windows (`arm64`, `amd64`) are published on the [GitHub Releases](https://github.com/pinsay-dev/fahis/releases) page alongside `manifest.json`, `manifest.json.sig`, and `checksums.txt`.

Always authenticate `manifest.json` with the trusted Fahis Ed25519 public key before trusting any archive hash:

1. Download `manifest.json`, `manifest.json.sig`, and the archive for your OS and architecture from the exact release tag (for example `v0.1.0`).
2. Save the trusted Fahis release Ed25519 public key to `pub.pem`, decode the base64 signature (3rd field of `manifest.json.sig`), and verify `manifest.json` with OpenSSL >= 1.1.1:

```sh
awk '{ print $3 }' manifest.json.sig | openssl base64 -d -A > manifest.sig.bin
openssl pkeyutl -verify -pubin -inkey pub.pem -rawin -in manifest.json -sigfile manifest.sig.bin
```

3. Verify the archive SHA-256 checksum matches the corresponding entry in the authenticated `manifest.json` (using `sha256sum` on Linux or `shasum -a 256` on macOS).
4. Extract `fahis` (or `fahis.exe` on Windows) into a directory on your `PATH`.
5. Confirm installation:

```sh
fahis version
```

## npm

```sh
npm install -g @pinsay/fahis
# or, without installing:
npx @pinsay/fahis version
```

The `@pinsay/fahis` wrapper installs the matching platform package (`@pinsay/fahis-<os>-<arch>`) and runs its binary. npm checks the registry integrity hash; it does not verify the Fahis release signature.

## PowerShell Installer (Windows)

`scripts/install.ps1` requires an exact `-Version` and verifies the signed manifest and the archive SHA-256 like the POSIX installer. It installs into `%LOCALAPPDATA%\Programs\fahis` (override with `-InstallDir`):

```powershell
Invoke-WebRequest https://raw.githubusercontent.com/pinsay-dev/fahis/v0.1.0/scripts/install.ps1 -OutFile install.ps1
powershell -NoProfile -ExecutionPolicy Bypass -File install.ps1 -Version 0.1.0
```

## Not Published Yet

- **Homebrew** tap `pinsay-dev/tap`
- **Scoop** bucket (Windows)
- **Winget** (Windows)

After installing, run `fahis doctor --platform android`; `fahis doctor --fix` can install a managed Android SDK (see [doctor --fix and SDK Licences](doctor-licenses.md)).

See [Support Matrix](support-matrix.md) and [Release Policy](release-policy.md) for phased delivery details.
