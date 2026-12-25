---
topic: ci
title: Continuous Integration
---

# Continuous Integration

Replaying YAML tests in CI needs only the `fahis` binary, your app, and an Android emulator or device that CI can reach. This page gives a GitHub Actions example. It is a **starting point to adapt, not a tested template**: this project's own CI does not run it.

## Read This First

- **A hosted CI runner must be able to run an Android emulator.** That depends on the runner's CPU and its virtualization support; without hardware acceleration the emulator is too slow or will not start (see [Troubleshooting](troubleshooting.md)). If your hosted runners cannot do it, use a self-hosted runner or a machine with a device attached.
- Fahis does not start the emulator in the example below. The example uses a third-party emulator action to boot one and then runs Fahis inside it. Choose an action your organization trusts and pin it to a full commit SHA, as you would any third-party action.
- Replace `0.1.0` with the Fahis release you install, and see [Installation](installation.md) for the verified installer.

## The Steps

1. Install `fahis` (the installer verifies the signed manifest and the archive checksum).
2. `fahis validate tests/`: parse every test, no device needed. A draft or invalid file fails here with exit code `2`, before any emulator time is spent.
3. Boot the emulator, install the app, then `fahis run tests/ --target android-ci --report json,junit`.
4. Upload the run folder (`.fahis/runs`) and publish `junit.xml`, even when the run failed.

## Configuration

Commit a `fahis.config.json` with a target for CI. A hosted emulator is normally `emulator-5554`; the app must be listed in `allowedApps`, and every secret variable in `allowedSecretEnv`.

```json fahis-config
{
  "schemaVersion": 1,
  "language": "en",
  "targets": {
    "android-ci": {
      "platform": "android",
      "device": "emulator-5554",
      "app": "dev.pinsay.fahis.demo"
    }
  },
  "artifactsDir": ".fahis/artifacts",
  "allowedApps": ["dev.pinsay.fahis.demo"],
  "allowedSecretEnv": ["FAHIS_DEMO_PASSWORD"],
  "privacy": {
    "screenshots": "off",
    "video": false
  }
}
```

## GitHub Actions Example

```yaml
name: fahis
on: [pull_request]

jobs:
  android:
    runs-on: ubuntu-latest        # must be able to run an Android emulator
    steps:
      - uses: actions/checkout@v4

      - name: Build the app
        run: ./gradlew assembleDebug       # your own build; produces app/build/outputs/apk/debug/app-debug.apk

      - name: Install Fahis
        run: |
          curl -fsSLO https://raw.githubusercontent.com/pinsay-dev/fahis/v0.1.0/scripts/install.sh
          sh install.sh --version 0.1.0
          echo "$HOME/.local/bin" >> "$GITHUB_PATH"

      - name: Validate the tests
        run: fahis validate tests/

      - name: Run the tests on an emulator
        # Replace with the emulator action you trust, pinned to a commit SHA.
        uses: <owner>/<android-emulator-action>@<commit-sha>
        env:
          FAHIS_DEMO_PASSWORD: ${{ secrets.FAHIS_DEMO_PASSWORD }}
        with:
          api-level: 35
          script: |
            fahis app install app/build/outputs/apk/debug/app-debug.apk --target android-ci --replace
            fahis run tests/ --target android-ci --report json,junit

      - name: Upload the run folder
        if: always()
        uses: actions/upload-artifact@v4
        with:
          name: fahis-runs
          path: .fahis/runs
```

The inputs of the emulator action (`api-level`, `script`) are the ones that action defines; follow its documentation. The `script` there runs on the runner, with the emulator booted, so `fahis` finds it through `adb`.

## Exit Codes in CI

`fahis run` exits `0` only when every selected test passed. The job fails otherwise:

| Code | Meaning |
|---|---|
| `0` | All tests passed. |
| `1` | A test failed or was flaky (passed only on a retry). |
| `2` | Invalid test file, configuration or input (`fahis validate` fails the same way), or `--tag` flags that together select no test (a `--tag` that matches nothing beside one that does only warns). |
| `3` | A missing prerequisite or an unsupported capability. |
| `4` | Device, driver or infrastructure failure, including a mutation whose outcome is unknown. |
| `5` | A security policy or licence refusal. |
| `130` | Cancelled. |

A flaky test is a failure, never a plain pass. `--retries N` (0 to 5) lets Fahis retry a failed test; the run record shows every attempt.

## The Run Folder

`--report json,junit` (the default) writes `.fahis/runs/<runId>/run.json` and `junit.xml`. `run.json` is the full record with every attempt and step; `junit.xml` has one suite per target and can be read by any CI system that understands JUnit reports. Both have secret values removed. The keys sent before a failed step stay in them: if a test types a PIN or a password on an on-screen keyboard, set [`privacy.failureKeys`](privacy.md) to `off` before you upload reports. `--output DIR` changes the folder. To produce another report from a saved run:

```sh
fahis report <runId> --format junit --out report.xml
```

To write the HTML page too, use `--report json,junit,html`: it is `report.html` in the same run folder ([Reports](reports.md)).

## Self-Hosted Runners

On a self-hosted runner you can let Fahis install the SDK itself, with the licence hashes you reviewed once (one `--accept-license` for every licence the plan lists):

```sh
fahis doctor --fix --platform android --yes --accept-license android-sdk-license=<sha256-from-the-plan>
fahis device start fahis-api-35 --platform android
```

See [doctor --fix and SDK Licences](doctor-licenses.md) for the plan, the licences and `--offline`.
