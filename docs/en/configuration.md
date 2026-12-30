---
topic: configuration
title: Configuration
---

# Configuration

The default project configuration file is `fahis.config.json`. Configuration loading is strict: unknown fields, duplicate or case-confusable keys, and invalid combinations fail with exit code `2`.

## Precedence

Settings are resolved in the following order (highest to lowest):

1. Explicit CLI flags.
2. Supported `FAHIS_*` environment variables (`FAHIS_HOME`, `FAHIS_CONFIG`, `FAHIS_LANG`, `FAHIS_LOG_LEVEL`, `FAHIS_NO_COLOR`).
3. Project configuration (`fahis.config.json`).
4. User configuration (`$FAHIS_HOME/config.json`, where `FAHIS_HOME` defaults to `~/.fahis`).
5. Built-in defaults.

## Discovery

Fahis searches from the current working directory upward to the repository root or filesystem root for `fahis.config.json`. Passing `--config PATH` (or setting `FAHIS_CONFIG`) disables discovery. Relative paths inside a configuration file resolve against that file's directory.

## Example `fahis.config.json`

```json
{
  "schemaVersion": 1,
  "language": "ar",
  "textMatch": "ar",
  "targets": {
    "android-dev": {
      "platform": "android",
      "device": "emulator-5554",
      "app": "dev.pinsay.fahis.demo"
    },
    "iphone-ci": {
      "platform": "ios",
      "worker": "mac-ci",
      "device": "SIMULATOR-UUID",
      "app": "dev.pinsay.fahis.demo"
    }
  },
  "workers": {
    "mac-ci": {
      "url": "https://mac-ci.example:7443",
      "caFile": ".fahis/certs/ca.pem",
      "certFile": ".fahis/certs/client.pem",
      "keyFile": ".fahis/certs/client-key.pem"
    }
  },
  "timeouts": {
    "actionMs": 10000,
    "waitMs": 10000,
    "testMs": 120000
  },
  "resources": {
    "workers": "auto",
    "reserveHostMiB": 2048,
    "androidEmulatorMiB": 2560,
    "appleSimulatorMiB": 2048,
    "existingSessionMiB": 256
  },
  "privacy": {
    "sensitiveIds": ["password", "national_id"],
    "sensitiveLabels": [],
    "screenshots": "off",
    "failureScreenshots": "masked",
    "failureKeys": "on",
    "failureConsole": "off",
    "video": false,
    "retentionDays": 7
  },
  "artifactsDir": ".fahis/artifacts",
  "baselinesDir": ".fahis/baselines",
  "allowedApps": ["dev.pinsay.fahis.demo"],
  "allowedSecretEnv": ["FAHIS_DEMO_PASSWORD"]
}
```

Note: `ios` targets run locally on macOS against `fahis-*` simulators (see [Apple Setup](apple-setup.md)); `tvos` targets and Apple targets on workers are not wired yet. Worker entries are described under [Workers](#workers).

## Targets

Each entry of `targets` names one device and app. `fahis target add` writes it ([CLI Reference](cli.md#fahis-target-add)).

| Key | Rule |
|---|---|
| `targets.NAME.platform` | `android`, `android-tv`, `ios`, `tvos`, `tizen` or `webos`. |
| `targets.NAME.app` | The app ID. It must also be in `allowedApps`. |
| `targets.NAME.device` | A fixed device serial (or simulator name). |
| `targets.NAME.avd` | An AVD name (letters, digits, `.`, `_`, `-`) instead of `device`. At the start of each session and run Fahis looks for the running emulator of that AVD and uses its current serial, so the target keeps working when the emulator restarts under a new serial. No running emulator for it: `PREREQUISITE_MISSING`, with the `fahis device start NAME` command to fix it. |
| `targets.NAME.devtools` | A `tizen` target only: the DevTools endpoint of a Chromium-based browser, `http://127.0.0.1:PORT` (`localhost` and `[::1]` also work). It makes the target a browser target ([TV Setup](tv-setup.md#samsung-tizen-in-a-browser)). Not with `device`, and refused with `worker`. A non-loopback endpoint is `POLICY_DENIED`. |
| `targets.NAME.page` | A `tizen` target only: picks the browser page, as a path segment or an http(s) URL prefix. Without it Fahis matches the path segment from the app id. No match: `PREREQUISITE_MISSING`, naming the open pages; more than one: `AMBIGUOUS_SELECTOR`. |
| `targets.NAME.focusClass` | A `tizen` target with `devtools` only: the CSS class the app puts on its focused element, without the dot (`"focusClass": "f"`). For apps that never move the browser's real focus. With it set, an element is focused when it has the class, and the browser's own focus is ignored ([TV Setup](tv-setup.md#focus-shown-with-a-css-class)). |
| `targets.NAME.initScript` | A `tizen` target with `devtools` only: a `.js` file that runs before the app's own scripts, for example a `tizen` stub. A relative path resolves against the config file's folder. It runs with `launch: true`, which reloads the page ([TV Setup](tv-setup.md#a-script-before-the-app-loads)). |

A `tizen` target sets exactly one of `device` and `devtools`.

Set `device` or `avd`, not both. Point one emulator at one target only: a target with `avd` and another with that emulator's `device` serial are run at the same time and one fails on the lease. The MCP server re-reads `fahis.config.json` at every `start_session`, so a change to a target or to `allowedApps` applies to the next session without restarting the server.

### TestingBot

A target with a `testingbot` object runs on a physical Android phone (or, with `platform: "ios"`, an iPhone) in TestingBot's cloud instead of a local device. Credentials are never in the config: set `TESTINGBOT_KEY` and `TESTINGBOT_SECRET` in the environment. `appFile` is an `.apk` for Android and an `.ipa` for iOS. Fields: `appFile`, `appUrl`, `device`, `version`, `deviceId`, `realDevice`, `phoneOnly`, `tabletOnly`, `appiumVersion`, `locale`, `tunnelIdentifier`, `resigningEnabled`, `build`, `name`, `sessionPerTest`, `allocationTimeoutSec`, `idleTimeoutSec`, `maxDurationSec`, `cloudVideo`, `cloudScreenshots`, `cloudLogs`, `hubUrl`, `apiUrl`. Types, defaults and ranges: [TestingBot Real Devices](testingbot.md#4-configuration-reference).

## Workers

A `workers` entry describes one remote worker. A target refers to it with its `worker` field. See [Remote Workers](workers.md).

| Key | Rule |
|---|---|
| `workers.NAME.url` | `https://` address of the worker's `fahis worker serve` listener. |
| `workers.NAME.caFile` | PEM certificate authority that signs the worker's server certificate. When omitted, system roots are used. |
| `workers.NAME.certFile` | PEM client certificate. The controller always presents it. |
| `workers.NAME.keyFile` | PEM private key of `certFile`. The controller always presents it. Keep it at mode 600. |

A target with a `worker` field runs on that worker. Its `device` must be a device in the worker's policy, and its `app` must be in the worker's `allowedApps`. The controller also checks its own `allowedApps` and `allowedSecretEnv` ([Remote Workers](workers.md#3-policy-file)).

## Resources and Retention

| Key | Default | Rule |
|---|---|---|
| `resources.workers` | `auto` | `auto`, or an integer from 1 to 64. The `--workers` flag overrides it. |
| `resources.reserveHostMiB` | `2048` | Integer, 0 or more. Memory kept free for the host. |
| `resources.existingSessionMiB` | `256` | Integer, 0 or more. Memory reserved for one unit on an existing device. |
| `resources.androidEmulatorMiB` | `2560` | Integer, 0 or more. Not used by `fahis run` in this release. |
| `resources.appleSimulatorMiB` | `2048` | Integer, 0 or more. Not used by `fahis run` in this release. |
| `privacy.retentionDays` | `7` | Integer from 1 to 365. The age after which artifacts expire ([Privacy](privacy.md)). |

How slots are computed is described in [Scheduling and Resources](scheduling.md).

## Text Matching and Failure Screenshots

| Key | Default | Rule |
|---|---|---|
| `textMatch` | `ar` | The project's default matching profile for text and names: `ar`, `exact`, `nfc`, `ar-search` or `ar-legacy`. A test's `defaults.match` overrides it, and a selector's or predicate's own `match` overrides both. It also applies to MCP sessions, so an exploration and the test exported from it compare text alike. `"textMatch": "exact"` turns the Arabic folding off for the whole project ([Arabic Matching Profiles](arabic-profiles.md#default-and-how-to-opt-out)). |
| `privacy.failureScreenshots` | `masked` | The screenshot `fahis run` takes when a step fails: `off`, `masked` (sensitive elements and the text the run typed painted black; no screenshot if masking cannot be established) or `explicit` (as taken; only allowed together with `"screenshots": "explicit"`, otherwise `INVALID_INPUT`). It is independent of `privacy.screenshots`, never changes a test's result, and stays in the local run folder ([Negative Tests and Failure Evidence](negative-tests.md#the-failure-screenshot)). |
| `privacy.failureKeys` | `on` | `on` or `off`. Records what was sent before a failed step in the attempt's `evidence` ([Before the failure](reports.md#before-the-failure)); `off` leaves it out. |
| `privacy.failureConsole` | `off` | `off`, `errors` or `all`. With `errors` or `all`, the page's console is read after a failed step and its lines are in the attempt's `evidence` ([Before the failure](reports.md#before-the-failure)): `errors` keeps error lines only, `all` every level. Browser TV targets only; another target records no console text. |

## Secrets

Plaintext secrets never belong in `fahis.config.json`. Secret values are read from environment variables explicitly listed in `allowedSecretEnv`. See [Privacy and Redaction](privacy.md) for redaction details.
