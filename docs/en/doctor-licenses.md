---
topic: doctor-licenses
title: doctor --fix and SDK Licences
---

# `fahis doctor --fix` and SDK Licences

`fahis doctor --fix` installs a managed Android SDK and one virtual device (AVD) for you. It prints a plan first, never accepts a licence on your behalf, and only ever writes inside Fahis's own folder. Without `--fix`, `fahis doctor` stays read-only (see [Doctor Diagnostics](doctor.md)).

## What Gets Installed

Everything goes under `$FAHIS_HOME/android-sdk` (`FAHIS_HOME` defaults to `~/.fahis`). The versions are fixed by `drivers.lock.json` (`androidSdk`) in your Fahis release:

| Package | Notes |
|---|---|
| `platform-tools` | Provides `adb`. |
| `emulator` | The Android Emulator. |
| `system-images;android-35;google_apis;<abi>` | `arm64-v8a` on arm64 hosts, `x86_64` on amd64 hosts. |
| AVD `fahis-api-35` | API 35, tag `google_apis`, device `fahis-phone`, 2048 MB RAM, 6144 MB data partition, 1080x2400 at 420 dpi, no Play Store. |
| On request (`--image`, `--avd`): `system-images;android-34;android-tv;arm64-v8a` and AVD `fahis-tv-34` | The Android TV image and its AVD (API 34, tag `android-tv`, 1920x1080, DPAD). See [Android TV](android-tv.md). |

Supported hosts: macOS, Linux and Windows, each on arm64 or amd64. A host or package the release lock does not qualify (no locked SHA-256 for its archive) is refused with `PREREQUISITE_MISSING`.

`--platform` selects what to fix. Without it, Android is included. For any other platform Fahis prints `nothing automatic for <platform>`.

## The Plan

Before anything is downloaded, Fahis prints the plan:

- the install location;
- for each package: name, revision, licence ID, source URL, size, SHA-1 and SHA-256;
- a disk estimate (the downloaded archives, which stay in the cache, plus each package unpacked once, plus the AVD's data partition; it is a peak-space estimate);
- each licence ID with the SHA-256 of its exact text, and a `text:` line with the path of a file that holds that text (`$FAHIS_HOME/licenses/<id>.txt`, mode `0600`), so you can read what you accept before you accept it (offline, where Fahis has no text, the line says so and points to `https://developer.android.com/studio/terms`);
- the AVD settings and its folder;
- `Device-side helper changes: none`.

With `--json`, the plan goes to standard error so standard output stays one JSON document.

Unless `--offline`, the plan is checked against Google's official repository manifests: the locked revision, licence, URL, size and SHA-1 must all match, or Fahis stops with `PREREQUISITE_MISSING`. It never falls back to a newer revision. Manifest and archive downloads must use `https` and a host on a fixed allow list (`dl.google.com` for the SDK), with at most 5 redirects. An archive is accepted only if its SHA-256 equals the locked value (and its SHA-1 and size match the manifest) and it extracts safely.

## Authorizing the Plan: `--yes`

`--yes` authorizes the printed plan. That is all it does: **it never accepts a licence.**

- On an interactive terminal without `--yes`, Fahis asks `Proceed? [y/N]`.
- Without a terminal and without `--yes`, it stops: `PREREQUISITE_MISSING` (exit code `3`), `re-run with --yes to authorize the install plan`.

## Accepting Licences

Each licence in the plan must be accepted before the first download, in one of three ways:

1. **An earlier acceptance** with the same licence ID and the same text hash, recorded in `$FAHIS_HOME/android-sdk/licenses.json`.
2. **The flag** `--accept-license ID=SHA256`, repeatable. `SHA256` is 64 lowercase hex characters and must equal the hash of the text in the plan. A different hash is refused.
3. **The terminal**: Fahis prints the full licence text and asks you to type `yes`.

Read the licence text in the file named on the plan's `text:` line, then take the hash from the plan you were shown, not from this page. The licences a plan needs depend on your host: for example, system images for arm64 hosts use a different licence from the one for platform-tools and the emulator.

```sh
fahis doctor --fix --platform android --yes \
  --accept-license android-sdk-license=<sha256-from-the-plan> \
  --accept-license android-sdk-arm-dbt-license=<sha256-from-the-plan>
```

If the licence text at Google differs from the one locked in your release, the plan warns (`the upstream text of <id> differs from the release lock`) and prints the new hash. You must accept that new hash; an old acceptance does not carry over, because a record matches only on both ID and hash.

Acceptances are saved in `licenses.json` (mode `0600`) with the ID, hash, time, source URL and mode (`interactive` or `flag`).

| Situation | Result |
|---|---|
| No acceptance given | `POLICY_DENIED` (exit code `5`); the message names the flag to pass. |
| `--accept-license` hash does not match the text | `POLICY_DENIED` (exit code `5`). |
| Not `yes` at the prompt | `POLICY_DENIED` (exit code `5`). |
| `ID=SHA256` malformed, or the same ID twice with different hashes | `INVALID_INPUT` (exit code `2`). |
| `--yes` or `--accept-license` without `--fix` | `INVALID_INPUT` (exit code `2`). |

## Offline Installs: `--offline`

`--offline` uses no network. It installs only archives already downloaded and verified in `$FAHIS_HOME/android-sdk/.downloads/`; any other package fails with `PREREQUISITE_MISSING` (`offline and <package> not downloaded`). The plan cannot print licence text offline, so accept licences with `--accept-license` (or an earlier record); the hash shown is the locked one.

## Where Fahis Writes, and What It Refuses

- Only `$FAHIS_HOME/android-sdk`. `--sdk-root` is accepted only when it is that same folder. Any other SDK is externally managed and refused with `PREREQUISITE_MISSING`: `doctor --fix` never changes an SDK you manage yourself.
- AVDs: only names starting with `fahis-`, only inside `<managed SDK>/avd`. It will not modify an AVD folder that Fahis did not write (`POLICY_DENIED`).
- A package counts as installed only when its folder holds a matching `.fahis-installed.json` marker (path, revision, SHA-256). A folder without one is a partial install and is removed and redone, so an interrupted run can simply be repeated.
- After placing each package Fahis runs one harmless check: `adb version`, `emulator -version`, or the presence of `system.img`.
- `--avd` selects a locked AVD (`fahis-api-35`, the default, or `fahis-tv-34`) and `--image` a locked system image of that AVD's API level and tag; any other value is `INVALID_INPUT`, before any download. Both need `--fix` (without it: `INVALID_INPUT`). The TV image and AVD are described in [Android TV](android-tv.md).

When the install finishes, `fahis doctor` runs its checks as usual and reports the result (see [Android Setup](android-setup.md) to start the emulator).
