---
topic: testingbot
title: Running on TestingBot Real Devices
---

# Running on TestingBot Real Devices

[العربية](../ar/testingbot.md)

## 1. What It Is

Fahis can drive a physical Android phone or iPhone in TestingBot's EU cloud. It talks to TestingBot's Appium hub over HTTPS, so you need no local Android SDK, `adb`, Appium or Java. The `fahis` binary is all you install.

Android and iOS are available and qualified on TestingBot's real devices ([Qualification Status](#12-qualification-status)). iOS (`platform: "ios"`) runs an `.ipa`: unsigned (TestingBot re-signs it) or Enterprise-signed with `resigningEnabled: false`; see [iOS Real Devices](#13-ios-real-devices).

## 2. Account and Credentials

You need a TestingBot account:

- a free trial: <https://testingbot.com/users/sign_up>;
- the free Open Source plan, for open-source projects: <https://testingbot.com/open-source>.

Copy your API key and secret from <https://testingbot.com/members/user/edit> and export them:

```sh
export TESTINGBOT_KEY=...
export TESTINGBOT_SECRET=...
```

`TB_KEY` and `TB_SECRET` work as aliases. When both a `TESTINGBOT_*` and a `TB_*` variable are set, `TESTINGBOT_*` wins.

Credentials live only in the environment, never in `fahis.config.json`. Fahis refuses a config that tries (for example `key`, `secret`, `apiKey`, `username`, `password` or `token` inside `testingbot`, or a URL with user info):

```text
testingbot.secret: credentials are never read from fahis.config.json; set TESTINGBOT_KEY and TESTINGBOT_SECRET in the environment
```

Fahis redacts both values from all output: logs, MCP results, reports, `run.json` and error messages.

## 3. Quickstart

Add a `testingbot` object to a target:

```json fahis-config
{
  "schemaVersion": 1,
  "language": "en",
  "targets": {
    "tb": {
      "platform": "android",
      "app": "dev.pinsay.fahis.demo",
      "testingbot": {
        "appFile": "app/build/outputs/apk/debug/app-debug.apk",
        "device": "Galaxy S2*",
        "version": "13*"
      }
    }
  },
  "artifactsDir": ".fahis/artifacts",
  "allowedApps": ["dev.pinsay.fahis.demo"]
}
```

Then:

```sh
fahis doctor --testingbot                      # credentials, account minutes, device match
fahis devices --testingbot --available         # the devices that are free now
fahis run tests/ --target tb                   # run the tests on a real phone
fahis mcp --target tb                          # an agent explores the app on a real phone
```

`fahis doctor --testingbot` and `fahis devices --testingbot` start no session and use no minutes. See [CLI Reference](cli.md).

## 4. Configuration Reference

All fields are optional unless noted, and live under `targets.NAME.testingbot` ([Configuration](configuration.md#targets)). Set exactly one of `appFile` and `appUrl`, and either `device` or `deviceId`.

| Field | Type | Default | Meaning |
|---|---|---|---|
| `appFile` | string | none | Local `.apk` (Android) or `.ipa` (iOS). A relative path resolves against the config file's folder. |
| `appUrl` | string | none | `tb://<appkey>` from a TestingBot upload, or an `https://` URL. |
| `device` | string | none | Device name or `*` pattern, for example `Pixel 8` or `Galaxy S2*`. |
| `version` | string | any | OS version or `*` pattern, for example `14` or `1*`. |
| `deviceId` | integer | none | Exact id from `fahis devices --testingbot`. It fixes model and version; set it alone. |
| `realDevice` | boolean | `true` | Request a physical device. |
| `phoneOnly` | boolean | `false` | Only phones. Excludes `tabletOnly`. |
| `tabletOnly` | boolean | `false` | Only tablets. Excludes `phoneOnly`. |
| `appiumVersion` | string | TestingBot's choice | The Appium version TestingBot runs. Leave it out unless you need one version: TestingBot then picks one the device supports. `latest` is refused on some phones. |
| `locale` | string | device's | `ar` or `ar-SA`: sets the app language (and region) for the session. |
| `tunnelIdentifier` | string | none | A TestingBot Tunnel to reach apps behind a firewall. |
| `resigningEnabled` | boolean | TestingBot's default (re-sign) | iOS only. `false` for an Enterprise-signed `.ipa` that TestingBot must not re-sign. Refused on Android. |
| `build` | string | automatic | Build name in the TestingBot dashboard ([section 8](#8-sessions-minutes-and-verdicts)). |
| `name` | string | automatic | Test name in the dashboard. |
| `sessionPerTest` | boolean | `false` | One session per test instead of one per target. |
| `allocationTimeoutSec` | integer | `300` | How long to wait for a free device. Range 30 to 3600. |
| `idleTimeoutSec` | integer | `300` | TestingBot ends a session with no commands after this time. Range 60 to 7200. |
| `maxDurationSec` | integer | `1800` | Longest a session lives. Range 300 to 10800. |
| `cloudVideo` | boolean | `false` | Opt in: TestingBot records the screen. |
| `cloudScreenshots` | boolean | `false` | Opt in: TestingBot takes step screenshots. |
| `cloudLogs` | string | `off` | `off`, `strip-parameters` or `full` ([section 7](#7-privacy)). |
| `hubUrl` | string | `https://hub.testingbot.com/wd/hub` | Appium hub. `https://` only (`http://` only for loopback). |
| `apiUrl` | string | `https://api.testingbot.com/v1` | REST API. Same rule. |

A target that has `testingbot` must not also set `device`, `avd`, `worker`, `start`, `apple` or `vendorDevice`: pick the device in `testingbot.device` or `testingbot.deviceId`.

## 5. Choosing a Device

- `device` is a name or a `*` pattern; `version` is a version or a `*` pattern. Both match the TestingBot catalog (`fahis devices --testingbot`).
- `deviceId` pins one catalog entry, so its model and version. Set it alone.
- `phoneOnly` or `tabletOnly` narrows the match.

Fahis checks the catalog before it asks for a session. When nothing matches, it fails at once with exit code `2` and lists up to 10 available names. TestingBot itself would keep the request waiting with no answer. With a pattern, Fahis asks TestingBot for the exact name and version of a matching device that is free at that moment. When devices match but all are busy (or your plan's concurrency is in use), the request queues for up to `allocationTimeoutSec`, then fails with exit code `4`. Allocation also counts against the test's `--timeout` (default 2 minutes): raise it when devices are often busy.

## 6. The App

- `appFile`: Fahis reads the package name from the APK and checks it against the target's `app` before it uploads anything, then uploads the file once per run. A different package is refused.
- `appUrl`: a `tb://…` key from an earlier upload, or an `https://` URL that TestingBot downloads.

TestingBot installs the app when the session starts. There are no installs during a session, so `app install` is not available on these targets, and `fahis mcp --read-only` is refused on them with `UNSUPPORTED_CAPABILITY`.

## 7. Privacy

Whatever TestingBot records is stored in TestingBot's cloud, outside Fahis's redaction. So Fahis sends the most private settings by default:

| Capability sent | Value | Why |
|---|---|---|
| `public` | `false` | The session page is not public. |
| `screenrecorder` | `false` | No cloud video, unless `cloudVideo`. |
| `screenshot` | `false` | No step screenshots, unless `cloudScreenshots`. |
| `recordLogs` | `false` | No Appium logs, unless `cloudLogs`. |
| `appium:logcatFilterSpecs` (Android) | `ActivityManager:I`, `AndroidRuntime:E`, `DEBUG:F`, `*:S` | Appium keeps only the phone's log lines about processes that start, end or crash. Fahis searches them when the app cannot be read, and never stores or shows them. Not sent with `cloudLogs`, so your recorded logs stay whole. |

The default for `cloudLogs` is `off`, not `strip-parameters`. TestingBot keeps the Appium logs even when it strips parameters, and those logs carry the text a test types. `full` records everything.

Each opt-in is allowed, and Fahis prints a warning for it:

```text
TestingBot cloud video is on: what TestingBot records is outside Fahis's redaction
```

(`screenshots` and `logs` the same way.) Fahis's own screenshots and failure screenshots follow `privacy.*` exactly as on a local device ([Privacy and Redaction](privacy.md#testingbot-cloud-devices)).

## 8. Sessions, Minutes and Verdicts

- **One session per target.** `fahis run` opens a session on the first test of a target and reuses it for the next tests. Set `sessionPerTest: true` for a fresh session per test (more minutes, more device queueing). Tests on one target never overlap.
- **An app that does not start.** TestingBot starts the app before it gives a session, and gives none when the app does not come to the front. Its answer is the same for an app that crashes and for a living app that opens another one, so Fahis does not call that a crash. It opens a second session that does not start the app (`appium:autoLaunch: false`), says so in a warning when the test goes on, and starts the app itself: an app that ended, by the app's state or (Android) the phone's log, fails the test with `the app under test crashed (…)` and exit code 1 (on an iPhone also one that takes so long to start that iOS ends it), and the next tests of the run use the same session. A living app that goes behind another one is not called crashed: the test says that the app is `not in front` (exit code 1), or that it `did not reach the foreground` (exit code 4) when it was never seen there. The first attempt and the second session both use minutes and the test's `--timeout`: with the default of 2 minutes, the first test of an iPhone run often ends before Fahis knows more. Use `--timeout 5m` there. An app file that cannot be installed, a wrong name and a busy device keep their own errors.
- **Retiring.** Fahis ends a session before it would pass `maxDurationSec` (it keeps a 60 s margin plus the test timeout) and opens a new one for the next test.
- **Cleanup.** When the run ends, Fahis ends every session it opened. If Fahis is killed (a crash, `kill -9`), TestingBot ends the session itself after `idleTimeoutSec`. Minutes run until then, so keep that value low. A request cancelled by `allocationTimeoutSec` can still receive a device later, and the device stays until `idleTimeoutSec`.
- **Verdict.** At the end of a session Fahis tells TestingBot the result: passed only when every test in the session passed, a message such as `3 passed, 1 failed; first failure: tests/login.fahis.yaml`, and the group `fahis`. This is best effort: a failure to send it is a warning, not a test failure. An MCP session sends only a name (`fahis mcp <session id>`) and the group.
- **Build name.** `testingbot.build`, else `TESTINGBOT_BUILD`, else the CI build (GitHub Actions `$GITHUB_REPOSITORY #$GITHUB_RUN_NUMBER`, GitLab CI, CircleCI, Jenkins), else `fahis <yyyy-mm-dd>` in UTC.
- **Test name.** `testingbot.name`, else the test's path when each test has its own session, else `fahis run <run id>`.
- **Reports.** `run.json` records the provider, the device name and OS, the session id and the dashboard link (`https://testingbot.com/members/tests/<id>`). The HTML and Markdown reports and the run summary show them ([Reports](reports.md)).

## 9. Capability Differences from a Local Emulator

| Capability | On TestingBot real devices |
|---|---|
| Unicode input | `set_text` with read-back verification; the Fahis IME cannot be installed. Arabic text is typed and checked exactly. Reported as limited. |
| On-screen keyboard | The device's own keyboard stays up after a `fill`. A `tap` or `long_press` whose point is under it is refused with `PRECONDITION_FAILED` (nothing is dispatched). Hide it first with `press_key: {key: back}`. |
| `press_key: backspace` (iPhone) | Needs a text field with the focus: tap or fill it first, or use `erase_text`. Without one the step fails with `PRECONDITION_FAILED` and nothing is sent. It deletes at the cursor, also in a text view and in a web view's fields. |
| `press_key: enter` and `tab` (iPhone) | Sent as key presses. Both worked on other iPhones (iOS 17.5 to 27.2) and on an iPad with iOS 27.3. TestingBot's iPhone Duo (iOS 27.3) has limits of its own, which are not Fahis's (2027-01-02, one try each: Enter in a text field and a password field and Tab in a text field through Fahis, the rest straight through Appium). Enter works there in text fields, password fields, text views (a new line) and web forms. Tab moves the focus in a web form but not in a native app: it types a tab character in a text field or text view and does nothing in a password field, so tap or fill the next field instead. An app that listens for hardware key presses receives neither key there, and the step still passes. On every iPhone, follow the key with a check of what it should change. Instead of Enter you can also [tap the keyboard's own key](yaml-tests.md#the-return-key-of-the-iphone-keyboard). |
| Video | No local video. `cloudVideo` records in TestingBot's cloud (see [section 7](#7-privacy)). |
| `app_install` | Unsupported: TestingBot installs the app at session start. |
| `media_push` | Unsupported: `adb push` is not available. |
| `permissions` | Unsupported: `pm grant` and `pm revoke` are refused. TestingBot grants the permissions the app requests at install. |
| `setup.locale` | Not available. Set `testingbot.locale` instead. |
| Crash detection | `pidof` and `logcat` are refused, so Fahis asks Appium for the app's state while another app is in front. An app that was in front and no longer runs is reported as crashed (`its process ended; this device does not let Fahis read its crash log …`), also when the app ended itself, because the crash log cannot be read there. An app that restarts at once, or a crash Android recovers into an earlier screen of the app, is not seen, except an app that [ends again and again as it starts](negative-tests.md#the-foreground-guard): the phone's log, read through Appium, shows that. Fahis also asks this when the setup launch does not bring the app to the front in 15 seconds. A phone may keep a crashed app's process while it shows a message about it: after a setup launch Fahis then looks for the crash in the phone's log. An app that ends at every start gets [a second session](#8-sessions-minutes-and-verdicts), in which Fahis starts it and names the crash when the app's state or the phone's log proves it. |
| Time for an action | A step gets `actionTimeoutMs` plus 5 seconds to answer; on TestingBot 30 seconds more, because one `fill` or `erase_text` is about 30 calls to the hub, and a slow connection alone could reach the limit (`ACTION_TIMEOUT`, exit code 4) although the text was entered. Fahis never sends the action again. Two exceptions: a `launch` keeps the plain 5 seconds, and a step that resets the app gets 120 seconds more, as on a local device. |
| Deep links | Supported, through Appium. |
| Clear data | Supported, through `pm clear`. |

TestingBot's published whitelist lists some shell commands that its real devices refuse. We observed on 2026-12-08 that `am`, `getprop`, `monkey`, `pidof`, `logcat`, `cmd` and `pm grant` return HTTP 403, while `dumpsys`, `pm clear` and `input` work. Fahis maps what it needs to Appium commands (`activateApp`, `terminateApp`, `deepLink`, `deviceInfo`) and reports the rest as unsupported. This can change on TestingBot's side without notice.

## 10. CI

A GitHub Actions job. Install Fahis as in [Continuous Integration](ci.md), and keep the key and secret in repository secrets:

```yaml
name: fahis-testingbot
on: [pull_request]

jobs:
  real-device:
    runs-on: ubuntu-latest
    env:
      TESTINGBOT_KEY: ${{ secrets.TESTINGBOT_KEY }}
      TESTINGBOT_SECRET: ${{ secrets.TESTINGBOT_SECRET }}
    steps:
      - uses: actions/checkout@v4

      - name: Build the app
        run: ./gradlew assembleDebug

      - name: Install Fahis
        run: |
          curl -fsSLO https://raw.githubusercontent.com/pinsay-dev/fahis/v0.1.0/scripts/install.sh
          sh install.sh --version 0.1.0
          echo "$HOME/.local/bin" >> "$GITHUB_PATH"

      - name: Check the account and the device
        run: fahis doctor --testingbot

      - name: Run the tests on a real device
        run: fahis run tests/ --target tb --report json,junit

      - name: Upload the run folder
        if: always()
        uses: actions/upload-artifact@v4
        with:
          name: fahis-runs
          path: .fahis/
```

Replace `0.1.0` with the Fahis release you install. Pull requests from forks get no repository secrets, so the job fails with exit code `3` there; run it on pushes or only for pull requests from the same repository. The build name defaults to `<repository> #<run number>`.

## 11. Troubleshooting

| Message | Exit | Fix |
|---|---|---|
| `TestingBot credentials are not set: set TESTINGBOT_KEY and TESTINGBOT_SECRET (or TB_KEY and TB_SECRET)` | `3` | Export the missing variable(s) from <https://testingbot.com/members/user/edit>. The message names only what is missing. |
| `TestingBot rejected the credentials (HTTP 401)` (or `403`) | `3` | The key or secret is wrong or was reset. Copy both again. |
| `the TestingBot account has no minutes left` | `3` | Wait for the plan to renew, or use the Open Source plan. `fahis doctor --testingbot` warns below 10 minutes. |
| `no TestingBot android device matches device=… version=…; available names: …` | `2` | Run `fahis devices --testingbot`, then fix `device`, `version` or `deviceId`. |
| `no TestingBot device was allocated within <n> s: the matching devices are busy or the account's concurrency limit (<m>) is in use` | `4` | Retry later, widen `device` with a `*` pattern, raise `allocationTimeoutSec`, or end other sessions on the account. |
| `TestingBot could not start the app <app>, and does not say why. …` | `4` | The app did not come to the front, and the second session could not be opened either, or was not tried because the test's time had ended (the message says why). Check that this build opens and stays open on a real phone with that system version, then raise `--timeout` and run again. |
| `testingbot hub HTTP 404: Session … ended …` | `4` | The session ended mid-run, usually by `idleTimeoutSec` or `maxDurationSec`. Raise them, or shorten the test. |
| `targets.<t>.testingbot.hubUrl: must be https:// (http only for loopback)` | `2` | Use an `https://` URL (same for `apiUrl`). |
| `testingbot.appFile <path> is package <x>, not the target app <y>` | `5` | Point `appFile` at the APK of the target's `app`, or fix `app` and `allowedApps`. |
| `read-only sessions are not available on TestingBot targets: TestingBot installs the app at session start` | `3` | Run `fahis mcp --target tb` without `--read-only`. |

## 12. Qualification Status

Android phones on TestingBot are `qualified on TestingBot real devices`: a live suite passed on a physical Pixel 8 (Android 17) on 2026-12-08 ([evidence](../../qualification/testingbot-real-devices.md)). Other models and versions have not been run, and this does not cover phones on a local USB port. See the [Support Matrix](support-matrix.md).

iPhones on TestingBot are `qualified on TestingBot real devices`: the iOS demo contract suite passed on a physical iPhone 16 (iOS 26.5) on 2026-12-15 ([evidence](../../qualification/testingbot-real-devices.md#ios-run-2026-12-15-on-fc7b89f)). Other models and versions have not been passed, and this does not cover iPhones on a local USB port.

## 13. iOS Real Devices

Fahis can also drive a real iPhone on TestingBot (XCUITest through TestingBot's hub). You need no Apple Developer account and no Mac in CI beyond the build.

**Build an unsigned `.ipa`.** Build for a device without signing, then zip the `.app` into a `Payload` folder:

```sh
xcodebuild -project App.xcodeproj -scheme App -configuration Release -sdk iphoneos \
  -destination 'generic/platform=iOS' -derivedDataPath build CODE_SIGNING_ALLOWED=NO build
mkdir Payload && cp -R build/Build/Products/Release-iphoneos/App.app Payload/ && zip -qr app.ipa Payload
```

**Re-signing.** TestingBot re-signs the `.ipa` when you upload it. Entitlements such as push notifications, associated domains (universal links), app groups and iCloud stop working. Custom URL schemes keep working. An Enterprise-signed build can keep its own signature with `"resigningEnabled": false`.

**Configuration.** Use `platform: "ios"`, put the bundle id in `app`, and point `testingbot.appFile` at the `.ipa`:

```json fahis-config
{
  "schemaVersion": 1,
  "language": "en",
  "targets": {
    "tb-ios": {
      "platform": "ios",
      "app": "dev.pinsay.fahis.demo",
      "testingbot": {
        "appFile": "app.ipa",
        "device": "iPhone*",
        "version": "26*"
      }
    }
  },
  "artifactsDir": ".fahis/artifacts",
  "allowedApps": ["dev.pinsay.fahis.demo"]
}
```

**Capability differences.** iOS on TestingBot matches the iOS simulator except for these:

| Capability | On TestingBot real iPhones |
|---|---|
| Deep links | Supported (`mobile: deepLink`). |
| `app_reset` | Supported (`removeApp` + `installApp` with the session's app URL). |
| `key_press` | Limited: home does not leave the app on TestingBot real iPhones. |
| Unicode input | Limited: `set_value` with read-back verification; Arabic text passed live on an iPhone 16 (iOS 26.5). |
| `app_install` | Unsupported: TestingBot installs the app at session start; no installs during a session. |
| `media_push` | Unsupported: pushing files is not available on TestingBot real iPhones. |
| `permissions` | Unsupported: permission changes need a simulator; TestingBot grants nothing at runtime on real iPhones. |
| Video | Unsupported: local screen recording is not available on TestingBot; `testingbot.cloudVideo` records in TestingBot's cloud. |

**Busy devices.** When the exact device you named is in use, TestingBot gives up after about 390 seconds with "device is currently in use". Prefer a `device` pattern (`iPhone*`) over one exact name: Fahis then picks a matching device that is free. Fahis reports the failure as `RESOURCE_LIMIT`.

**Status.** iOS on TestingBot is `qualified on TestingBot real devices` (iPhone 16, iOS 26.5): see [Qualification Status](#12-qualification-status).
