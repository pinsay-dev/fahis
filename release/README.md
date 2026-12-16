# Fahis Release Guide

This document describes how `devops` builds, signs, verifies, and publishes Fahis releases.

## Prerequisites

Install the following tools on the release host before cutting a release:

- **Go** (matching `go.mod`)
- **GoReleaser** v2 (`goreleaser --version`, tested with v2.20.3)
- **Syft** (`brew install syft` or from Anchore releases) -- required by `.goreleaser.yaml` (`sboms: artifacts: archive`) to generate per-archive SBOMs.
- **OpenSSL** >= 1.1.1 with Ed25519 (`-rawin`) support (for verification)
- **GitHub CLI** (`gh`) authenticated with release permissions for `pinsay-dev/fahis` and `pinsay-dev/homebrew-tap`

## Key Custody Rules

1. **Separate development and production keys.** The repository embeds the production Ed25519 public key (`0349674986ee2885`, generated 2026-12-04) in `internal/trust/keys.go`, `scripts/install.sh` and `scripts/install.ps1`. Snapshot test runs that sign with a throwaway development key must build their binary and installers with that key's public half instead.
2. **Never commit private keys.** Private key files must never be added to git, CI logs, container images, or release archives.
3. **Storage and permissions.** Generate the production private key offline on a trusted release host or hardware-backed store with file mode `0600`:
   ```sh
   go run ./release/signmanifest --generate-key /secure/path/fahis-release-signing.key
   ```
   Store an encrypted backup in the organization's secret vault with restricted operator access.
4. **No automated signing in GoReleaser.** Manifest signing is intentionally excluded from `.goreleaser.yaml` (`after` hooks) so the private key is only handled during the explicit signing step.
5. **Key rotation.** When rotating keys, keep the previous public key in `internal/trust/keys.go` during the overlap window so existing clients can verify prior releases, and update `scripts/install.sh` with the active key ID and PEM public key.

## The Android Keyboard (Fahis Unicode IME)

Every Fahis binary embeds `internal/imeapk/apk/fahis-ime.apk`, signed with its own Android key. The APK is signed once and committed, not built per release. Sign it again only when `android/unicode-ime` changes; a Go test and the `ime-apk` gate fail until then.

Keep the keystore (PKCS12, certificate name `CN=Fahis Unicode IME`) outside every repository with mode `0600`, and its password in a secret store. Neither goes to GitHub, CI or npm. The signing script reads the password from standard input, so it is never in a file or an argument. With the password in the macOS Keychain:

```sh
security find-generic-password -s fahis-ime-signing -w |
  FAHIS_IME_KEYSTORE=/secure/path/fahis-ime-signing.p12 sh android/unicode-ime/sign-release.sh
```

Commit the three files it writes (`fahis-ime.apk`, `SOURCE.sha256`, `CERT.sha256`). When the key is lost or leaked, make a new one and add `--rotate`: Fahis replaces a keyboard signed with another key on the device.

## Release Workflow

All publishing actions require explicit maintainer approval. Never push tags or publish a release without approval.

### 1. Validate Configuration and Local Snapshot

Run a configuration check and a local snapshot build before tagging:

```sh
goreleaser check
sh scripts/install_test.sh
```

Verify that `dist/` contains all 6 platform archives (`darwin`, `linux`, `windows` x `arm64`, `amd64`).

### 2. Tag and Build Draft Release

The release commit moves the first heading of `CHANGELOG.en.md` (`Unreleased`) and `CHANGELOG.md` (`غير مُصدَر بعد`) to `X.Y.Z (date)`. The results pages read the current release from `CHANGELOG.en.md`, so regenerate the site in that same commit and run the gate before tagging; otherwise `go test ./...` in the GoReleaser before-hook fails (`TestSiteUpToDate`):

```sh
go run ./internal/benchsite/gen
sh scripts/check.sh
```

Commit, then run the release gate on that commit. Do not tag when it prints a `FAIL` line:

```sh
sh scripts/release-readiness.sh
```

Create an annotated tag `vX.Y.Z` on the approved commit on `main`, then run GoReleaser to build archives, checksums, SBOMs, and the draft GitHub release (`release.draft: true`):

```sh
git tag -a vX.Y.Z -m "Release vX.Y.Z"
git push origin vX.Y.Z
goreleaser release --clean
```

`goreleaser.yaml` runs `go mod tidy` and `go test ./...` in `before.hooks`, builds static binaries (`CGO_ENABLED=0`, `-trimpath`), creates the 6 archives with `LICENSE`, `NOTICE`, `THIRD_PARTY_NOTICES.md`, `README.md`, `README.en.md`, and `drivers.lock.json` (when present), generates `checksums.txt` (SHA-256), catalogs SBOMs with `syft`, creates a **draft** GitHub release on `pinsay-dev/fahis`, and updates the Homebrew tap (`pinsay-dev/homebrew-tap`) when not a pre-release (`skip_upload: auto`).

### 3. Build and Sign `manifest.json`

Sign the release artifacts in `dist/` using the production Ed25519 private key:

```sh
go run ./release/signmanifest \
  --key /secure/path/fahis-release-signing.key \
  --dist dist \
  --version X.Y.Z
```

This writes `dist/manifest.json`, `dist/manifest.json.sig` (`fahis-signature-v1 <keyid> <base64-sig>`) and `dist/manifest.json.sshsig`. The three files carry one signed statement in two forms: `.sig` is the raw Ed25519 signature that `scripts/install.sh` and `fahis update` verify with the embedded key; `.sshsig` is an OpenSSH SSHSIG (namespace `fahis-release`, hash `sha512`) of the same manifest bytes made with the same key, which `scripts/install.ps1` verifies with the Windows `ssh-keygen -Y verify` (Windows has no OpenSSL Ed25519 verifier). `go run ./release/signmanifest --key <key> --print-allowed-signer` prints the `allowed_signers` line that `install.ps1` embeds; upload all three files with the release, and when the key is replaced update `scripts/install.ps1` as well. The npm packages do not verify either signature: they carry the binaries from the release archives, whose SHA-256 the package builder checked against `checksums.txt` at pack time, and npm's own registry integrity applies after publication. Checksum checks are not publisher authentication (SPEC §19.4).

### 4. Verify Before Publishing

1. Verify `dist/manifest.json.sig` against `dist/manifest.json` using OpenSSL >= 1.1.1 and the embedded production PEM public key:
   ```sh
   awk '{print $3}' dist/manifest.json.sig | openssl base64 -d -A > /tmp/manifest.sig.bin
   openssl pkeyutl -verify -pubin -inkey /path/to/pub.pem -rawin \
     -in dist/manifest.json -sigfile /tmp/manifest.sig.bin
   rm -f /tmp/manifest.sig.bin
   ```
2. Verify every archive SHA-256 in `dist/checksums.txt` matches `dist/manifest.json`.
3. Test `scripts/install.sh` against the local `dist/` directory (using `FAHIS_INSTALL_BASE_URL=http://127.0.0.1:8799`) and in a clean Linux container (`alpine:3.21`).
4. Build the npm packages into `dist/npm` (`sh scripts/npm-pack.sh dist X.Y.Z`) and run the gate on everything that will be published. It must print no `FAIL` line:
   ```sh
   sh scripts/release-readiness.sh --dist dist
   ```

### 5. Upload Signed Manifest and Publish

Upload `dist/manifest.json`, `dist/manifest.json.sig` and `dist/manifest.json.sshsig` to the draft GitHub release, review the draft notes and asset list, and publish:

```sh
gh release upload vX.Y.Z dist/manifest.json dist/manifest.json.sig dist/manifest.json.sshsig --repo pinsay-dev/fahis
gh release edit vX.Y.Z --draft=false --repo pinsay-dev/fahis
```

After publishing, run a final clean-host check with `scripts/install.sh --version X.Y.Z` against the live GitHub Release URL.
