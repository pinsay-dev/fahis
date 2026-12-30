---
topic: negative-tests
title: Negative Tests and Failure Evidence
---

# Negative Tests and Failure Evidence

A good suite proves two things: the app does the right thing, and the tests notice when it does not. This page covers the second half: checking an error path, declaring a test that must fail, what a failure report contains, what happens when the app crashes, and how one `fahis run` carries on after a failed test.

## Two Ways to Test a Failure

| You want to prove | Write | A passing test means |
|---|---|---|
| The app shows the right error (wrong password, empty field, offline banner) | A normal test with positive `assert` steps on the error text | The error was on screen |
| The suite catches a bug (a seeded break, a known-bad build, a regression guard) | A test with an [`expect`](#the-expect-block) block | The test failed exactly where and why it said it would |

**A positive error-path check** needs no new syntax. The error message is an element like any other: assert its text. With the default `ar` profile the comparison ignores Arabic spelling variants and digit systems; use `match: exact` when the exact characters matter; use `contains` for a fragment; use `digits` to verify the numeral system. The test passes when the error is shown.

```yaml fahis
schemaVersion: 1
name: Wrong password shows an error
status: validated
platforms: [android]
app:
  android: dev.pinsay.fahis.demo
steps:
  - id: fill-password
    fill:
      target:
        selector:
          accessibilityId: password
      text: "not-the-password"

  - id: submit
    tap:
      target:
        selector:
          role: button
          name:
            value: "دخول"

  - id: error-exact
    assert:
      predicate:
        kind: text
        selector:
          resourceId: login-error
        expected: "كلمة المرور غير صحيحة"
        match: exact

  - id: error-fragment
    assert:
      predicate:
        kind: text
        selector:
          resourceId: login-error
        contains: "غير صحيحة"

  - id: error-has-arabic-digits
    assert:
      predicate:
        kind: digits
        expected: arabic_indic
```

**An `expect` test** inverts the verdict: the body is written as if it should succeed, and the test passes only when it fails in the declared way. Use it for a build you broke on purpose, to prove the suite can see the break. It is the answer to "a test that passes is not proof if it cannot fail".

## The `expect` Block

`expect` is a top-level field of the test file (YAML only):

```yaml fahis
schemaVersion: 1
name: Seeded break, the total must be caught
status: validated
platforms: [android]
app:
  android: dev.pinsay.fahis.demo
expect:
  result: failed
  step: total-is-ten
  errorCode: ASSERTION_FAILED
  messageContains: "mismatch"
steps:
  - id: open-cart
    tap:
      target:
        selector:
          accessibilityId: cart-tab

  - id: total-is-ten
    assert:
      predicate:
        kind: text
        selector:
          accessibilityId: cart-total
        expected: "10"
```

| Field | Required | Meaning |
|---|---|---|
| `result` | yes | Always `failed`. |
| `step` | no | The ID of the step that must fail. Inside a block, the full ID (`parent/child`, `loop[2]/child`); a block's own ID matches when its child fails. Omitted: any step. |
| `errorCode` | no | `ELEMENT_NOT_FOUND`, `AMBIGUOUS_SELECTOR`, `ASSERTION_FAILED`, `WAIT_TIMEOUT`, `PRECONDITION_FAILED`, `ACTION_TIMEOUT` or `STALE_REFERENCE`. Omitted: any of these. |
| `messageContains` | no | A substring of the failed step's raw message (at most 1024 bytes), compared under the `ar` profile. |

How the verdict is made, after the attempt:

- The test is attempted **once**, whatever `--retries` says: an expected failure is never retried.
- The attempt fails at a step that matches `step`, `errorCode` and `messageContains` → the test is `passed`, and its record keeps an `expectation` with what was declared and what actually happened (`actualStep`, `actualCode`, `actualMessage`). The console prints `passed (expected failure at STEP: CODE)`, JUnit adds the properties `fahis.expected.*` and `fahis.actual.*`, and the HTML report shows an "expected failure" badge.
- The attempt passes → the test is `failed` with `ASSERTION_FAILED` and an extra step `expect`: `expected the test to fail at step total-is-ten with ASSERTION_FAILED, but every step passed (false-pass guard)`.
- The attempt fails somewhere else, or with another code or message → the test is `failed`, and the extra `expect` step says `expected failure at step total-is-ten (ASSERTION_FAILED); it failed at step open-cart (ELEMENT_NOT_FOUND): …`.

**What never counts as an expected failure**, so a broken environment cannot pass for a caught bug:

- A failure at `preflight`, `requires`, `setup` or `pass-rule`, or in the `expect` check itself.
- A crash after the last step, when `step` is set: `step` must be one of the test's steps, so an `expect` block cannot name `end-check`, also when one of the test's own steps has that id (an `expect` with `step` never matches the end check). A block without `step` matches the `end-check` failure like any other failed step.
- The codes `INVALID_INPUT`, `POLICY_DENIED`, `UNSUPPORTED_CAPABILITY`, and every infrastructure code (device, driver, transport). These keep their own result and exit code.
- An `infrastructure_error` and a cancelled run stay as they are; they are never turned into a pass.

Cleanup (`finally`) runs as always. `expect` is not available over MCP: it describes a whole file run by `fahis run`. Static validation applies as usual: a `validated` test with `expect` still needs a required assertion.

## Failure Evidence

Every failed step (not a cleanup step, not a cancelled one) carries three things, in the console, the JSON record, the HTML report and JUnit:

| Line | Meaning |
|---|---|
| `expected:` | What the step needed: the predicate kind, the selector in a fixed readable form, the expected value and its matching profile, or `one actionable element …` for an action's target. |
| `actual:` | What was observed: the text that was found, `no element matches`, `N elements match`, or the error. |
| detail lines | For a text mismatch, the normalized comparison and the first differing character; for a missing element, up to three `nearest` candidates; for `digits`, the offending elements. See [Failure Messages](arabic-profiles.md#failure-messages). |

In `run.json` they are the step's `expected`, `actual` and `detail` fields. Sensitive elements are never quoted: their observed text is `[REDACTED]` and they are never listed as candidates.

A failure printed by `fahis run`:

```
failed               tests/closet.fahis.yaml [android-dev]
  step add-button: ELEMENT_NOT_FOUND selector matched 0 elements
    expected: one actionable element text~"إضافة قطعة"(ar)
    actual: selector matched 0 elements
    nearest: match ar: expected "إضافة قطعة" → "اضافه قطعه"
    match ar: observed "اضافة قطع" → "اضافه قطع"
    first difference at character 10: expected U+0647 ARABIC LETTER HEH, observed end of text
    screenshot: .fahis/runs/RUN_ID/failures/ARTIFACT_ID.png
```

### The Failure Screenshot

When a step fails, `fahis run` takes one screenshot of the failing screen, whatever `privacy.screenshots` says (that setting governs the captures a test or an agent asks for). `privacy.failureScreenshots` in `fahis.config.json` ([Configuration](configuration.md)):

| Value | Behavior |
|---|---|
| `masked` (default) | Sensitive elements and the text this run typed are painted black. If the places to hide cannot be established, no screenshot is taken and a skipped step `failure-screenshot` says why. |
| `off` | No failure screenshot. |
| `explicit` | The screenshot as taken. Only valid together with `privacy.screenshots: "explicit"`; otherwise the configuration is `INVALID_INPUT`. |

The file is stored in the run folder (`failures/<id>.png`, mode `0600`) as an artifact of kind `failure_screenshot` tied to the step, and the console, HTML and JSON records point to it. It is captured on its own 5-second budget, so it works after a timeout; it never changes the test's result; and on a remote worker target it is skipped with a note (`failure screenshots are not available on worker targets`). A test that failed as expected still gets one: the evidence of what the break looked like.

What `masked` paints:

- the elements Fahis knows are sensitive: `sensitiveIds`, `sensitiveLabels`, password fields, and every element that shows a `secret` value or an `allowedSecretEnv` value;
- every element that shows a text this run typed with `fill`, in any test of the run, in its field or anywhere else. A text of 1 or 2 characters counts only where it stands alone, so one typed letter does not black out the page;
- a field Fahis typed in, whatever text it now holds: the app can group the digits, cut the text or scroll it. A field that is empty again stays visible.

What lies behind a dialog still shows, so it is hidden too. On iOS, Fahis paints the elements behind an alert or a sheet. On Android the screen's tree holds only the window in front: when a window behind it showed something to hide, only the dialog itself stays in the picture, and when the front window covers the whole screen and belongs to the same activity, or does not say which activity it belongs to, no picture is taken. The same holds for system prompts over the app (a permission, a fingerprint or face check). Fahis treats such a window as out of sight only while the front window belongs to the screen that last covered it; when it cannot tell, it hides more. So on Android a step can fail without a picture on a sign-in form opened a second time after a sign-out, or on a screen after a text was typed in a dialog of its own, until the app is ended or started again; and with an Appium version that gives no window ids (an old `appiumVersion`), on any screen of that activity that does not show the text.

What it cannot paint: typed text in a place Fahis cannot read (an image, a canvas, a frame inside a page, a window that never has the focus, what shows through a see-through activity on Android or through a window that covers the screen and that the app opens by itself as a test launches it, or behind a dialog after such a window, or, with such an old Appium version, behind a sheet that itself shows something Fahis paints, the word suggestions of a keyboard), typed text that an element outside the field shows in another form (part of it, in other letter case, in groups), and text entered with the keys of an on-screen keyboard, which Fahis does not know.

Masking is not a guarantee against unknown personal data: a name or an address drawn in a plain label is painted only when the run typed it. Keep run folders as private as the app's data, set `"failureScreenshots": "off"` for flows that show such data, and see [Privacy and Redaction](privacy.md).

The keys sent before the failed step are recorded in the attempt's `evidence`, also when `failureScreenshots` is `off`; see [Before the failure](reports.md#before-the-failure).

## The Foreground Guard

If the app crashes, or a step jumps to another app, the next wait would otherwise sit out its whole timeout. The foreground guard ends it early. In every place the runner observes the screen (waits, the settle before an action, swipe until), when the front app is known, is not the app under test and not in `allowedApps`, for `defaults.foregroundGuardMs` without interruption, the step fails with `PRECONDITION_FAILED`:

```
the app under test is not in front for 3.0 s (in front: com.android.launcher3); it may have crashed or opened another app. Set defaults.foregroundGuardMs: 0 if that is expected
```

The guard also fails the step at once when the app's process ended or was replaced after Fahis saw the app in front: on Android also when Android recovered the crash into an earlier screen, so the app is still in front, and the message names the exception class (never its message); on iOS when the app's process is gone and the home screen or another app is in front, and the message names the process. A crash before Fahis first saw the app is caught by the rules below. `0` turns this off too. On Android, when the device's crash log records no crash of the ended process (an app that restarts itself, or Android ending it), the message says the process changed instead: `the app under test's process changed (process 4120 ended; Android restarted the app as process 4388; no crash in the device's crash log)`; the step fails the same way.

| Value | Meaning |
|---|---|
| omitted | 3000 ms |
| `0` | The guard is off |
| `1000` to `60000` | The grace period in milliseconds |

A predicate that is satisfied wins: a `wait` for a button of a system dialog still passes while that dialog is in front. An absence check is the exception: `absent`, and `count` with `expected: 0`, are satisfied by any screen that lacks the element, so another app's screen (the home screen after a crash) never satisfies them. An `assert` of one fails at once with `PRECONDITION_FAILED` ("the app under test is not in front …"); a `wait` for one keeps polling until the app is back in front, and fails the same way when the grace period or its own timeout ends first. A system dialog (a permission prompt, an iOS alert) is another app too: check an absence after the dialog is answered, or add the dialog's app to `allowedApps` (on Android, for example `com.google.android.permissioncontroller`; on iOS a system alert is named after SpringBoard, the home screen, so do not allow it).

The same rule holds wherever Fahis decides that something is absent. A `when: {absent: …}` of a `run_flow`, and a `repeat` `while` that is an absence check, fail the block at once with `PRECONDITION_FAILED` ("… an absence condition is only judged on its screen") when another app is in front. A `skipIfAbsent` step is never skipped because of another app's screen: when its target was not found and its window ends with another app in front, it fails with `PRECONDITION_FAILED` ("… a skipIfAbsent step is only skipped on its screen") instead of being skipped; a `wait` that times out for another reason (a text mismatch) keeps its `WAIT_TIMEOUT`. A presence condition (`when: {visible: …}`, a `while` that is not an absence check) is judged as before. In MCP, `assert_state`, `wait_for` and the `assert`, `wait` and `preconditions` of `execute_batch` follow the same rule for the session's app and the apps in `allowedApps`; they have no grace period: a `wait_for` keeps polling until its own timeout while another app is in front, and fails at once with `PRECONDITION_FAILED` and the crash screen's `snapshotId` when the app crashed.

On iOS, an absence that holds within 2 seconds of the last action is checked again when those 2 seconds end, and that later screen decides. An iPhone still names the app in front for up to about a second after a tap that left it, so a check right after the tap used to pass on the screen being left. A passing `absent` right after an action therefore takes up to 2 seconds; one that fails ends at once, and a later one is not delayed. This applies to every absence check above, in `fahis run` and MCP; `foregroundGuardMs: 0` turns it off in `fahis run`. An action that leaves the app later than that (after a slow network answer, for example) is not covered: `wait` for something the next screen shows first.

A `launch` step of the app under test also checks that the launch changed the screen: it fails with `PRECONDITION_FAILED` when the app crashed, or when the app that was in front before the launch (the home screen) is still in front after the grace period. The app, an allowed app, or any other app in front (such as a permission dialog the app asks for at start) passes it. On iOS a system alert over the app is named after SpringBoard, like the home screen, so Fahis asks WebDriverAgent whether the app runs in the foreground behind it. A relaunch of the app while it is already in front is confirmed by any other screen, and a launch on a worker target (where the screen before the launch is not read) by any screen, the home screen included; a crash still fails both, and the next step judges that screen. Before, the step passed once the start command was sent.

**After the last step.** When every step passed, Fahis looks at the app once more. A crash of the app under test within 2 seconds after the last action fails the test with `PRECONDITION_FAILED` at a step named `end-check` (the message contains `after the last step`; on a TestingBot iPhone it reads `…; its screen cannot be read (seen after the last step)`). Before, a last `tap` that crashed the app passed. These do not fail: another app in front (a test may end by leaving the app), an app whose process ended with no crash in the device's crash log (it exited itself; only where the crash log can be read, a local Android device or emulator: on iOS, and on a TestingBot Android phone, an app that ends itself as the last step reads as a crash and fails the test, so end such a test with `terminate` or set `foregroundGuardMs: 0`), and a last step that is a `terminate` of the app. The cost: a test whose last action is younger than 2 seconds waits for the rest of them and reads the screen once; for a local session a test that ends with an `assert` read later than that costs nothing, but on a worker target the end check always reads the screen once. When the test's time ends (its timeout, or a cancel) before the check could run, the step `end-check` fails with `ACTION_TIMEOUT` (`the test's time ended before the app could be checked after the last step`), even when the read itself returned a clean screen. If the test's timeout ended it, that is an infrastructure error (exit code 4, an unknown verdict); if a cancel ended it, the run is cancelled (exit code 130). In both cases the test never passes, an `expect` block never matches it, and it is not retried. When the screen cannot be read at the end for another reason (a driver error), or the read ran out of its own time (`actionTimeoutMs` plus 5 seconds) while the test's time did not, or the driver could not ask whether the app still runs (a TestingBot Android phone with another app in front), the test still passes, with the warning `the app could not be checked after the last step (<error code>): a crash after it would not be seen` (the code is `ACTION_TIMEOUT` for a read that ran out of time, `DRIVER_ERROR` for an app state that could not be read). The limit: a crash later than 2 seconds is not seen, so end the test with a `wait` or `assert` on what the last action should show. `foregroundGuardMs: 0` turns this check off.

**A crash while the app starts.** A `launch` of the app under test that the device does not answer within the step's limit (once the launch command itself was sent: a `terminate` before it that did not answer leaves the step `ACTION_TIMEOUT`) used to end `ACTION_TIMEOUT` (an infrastructure error, exit code 4). On iOS (simulators and TestingBot iPhones) Fahis now asks whether the app runs, for up to 90 seconds (an iPhone whose app died while starting does not answer for about a minute). When it does not run, the step fails with `PRECONDITION_FAILED` (`the app under test crashed (it ended while starting: …)`), the result is `failed`, and the exit code is 1. When the app runs, or the device still does not answer, the step stays `ACTION_TIMEOUT`.

**A crash while the session is set up.** This is about `setup: {launch: true}`. On a TestingBot iPhone it is the session Fahis opens before the first step. An app that dies there now fails the test: the result is `failed`, the error is `PRECONDITION_FAILED`, the message says `the app under test crashed (…)`, and the exit code is 1. Before, the error was `DRIVER_ERROR` and the exit code was 4. This also holds with `foregroundGuardMs: 0`. On Android, on a local device or emulator, only a crash in the device's crash log since the launch counts; an app that is alive but does not come to the front in 15 seconds stays `DRIVER_ERROR`. On Android on TestingBot, Appium must say twice, one second apart, that the app does not run (an app that ended itself reads the same there), or the phone's log must record the crash. An app that shows its window and dies a moment later is reported the same way at the next step, by the foreground guard (so not with `foregroundGuardMs: 0`); one that is still alive in the background reads "not in front". On an iPhone on TestingBot, the message adds that a test that ran before in the same session may have caused the crash, because an app can crash late, after its own test ended. On an iOS simulator, an app that ends within about two seconds of the setup launch, while the session is still being set up, is reported the same way (`it ended right after the setup launch`). One that ends before it finishes launching (in its `init`) is too (`its process ended before it finished launching`): WebDriverAgent does not answer then, so Fahis watches the app's process on the Mac, and an app that was seen running and then has no process for 5 seconds has ended. A crash and an app that ended itself read the same there. An app that is only slow keeps its process and is waited for until the test's timeout (`ACTION_TIMEOUT`, exit code 4).

**An app that ends itself as it starts (Android).** When an app ends its own process while it starts (`System.exit()` in `onCreate`, or a crash handler that kills the process), Android starts it again at once, without end and without a crash record. Its screen can never be read, and every later test of the session used to end `DRIVER_ERROR` too. Now, when the app in front shows no window to read, or a local launch does not bring it to the front, Fahis looks in the device's log. When the log shows at least three ends within 15 seconds, each followed by a new start, the test fails with `PRECONDITION_FAILED` and exit code 1:

```text
the app under test keeps ending as it starts (its process ended 74 times within seconds and Android started it again each time: the app ends itself, or it crashes); Fahis stopped the app
```

Fahis then stops the app, so the next test starts normally (a read-only session only reports it). An app that is only slow to show its window is never stopped or reported this way: its process stays the same.

On iOS, changing the app's permission in the Settings app makes iOS end the app; after Fahis saw the app, that is reported as a crash. On Android, where it leaves no crash in the crash log, it is reported as a process change. Set `0` for a test that leaves the app on purpose for longer than the grace period (a browser sign-in, a share sheet you wait on with a different predicate), or add the other app to `allowedApps`.

On Android, a popup the app opens itself is the app, not another app: Fahis names a focused popup (for example the spell-check suggestions a tap on a focused text field opens) after the app whose window it is attached to, when it declares that app and runs under its user id. An overlay, a system window or another app's window is still another app for the guard and for `allowedApps`. On a device with more than one display the popup is not recognized and counts as another app, as before.

```yaml
defaults:
  foregroundGuardMs: 0
```

## When One Test Fails

A failed test does not stop `fahis run`. Each test gets its own attempt and its own result, the device is cleaned up (cleanup steps run, the Fahis keyboard is restored), and the next test starts from its declared `setup`. Results are reported in order, the exit code is the aggregate (`1` for a failed test, `4` for infrastructure; see [CLI Reference](cli.md#exit-codes)), and every failure keeps its step, expected, actual and screenshot. Only `--fail-fast` stops admitting new tests after the first non-passing one, and the rest are reported `skipped`, never as passed. A test that crashes the app is therefore one `failed` row, and the tests after it still run.

## A Covered Target

A tap or long press never passes on an element that something else covers. If another clickable element (a loading overlay, a snackbar, a dialog) is drawn over the target's tap point, Fahis keeps observing until `defaults.actionTimeoutMs`, so a cover that goes away is waited out; if it stays, the step fails `PRECONDITION_FAILED` ("target stayed covered by …") and nothing is dispatched. Maestro would tap the cover and pass. A cover is any visible element that takes touches (clickable or long-clickable). This check is Android only for now: within the observed window it uses the view drawing order the device reports (Z included), not the accessibility order, and when the device does not report it, there is no refusal. On iOS a cover that is in the accessibility tree hides the target from it, so the step fails with `ELEMENT_NOT_FOUND`; a touchable layer that is not in that tree cannot be seen, and the tap passes, with a warning when the screen does not change after it ([Accessibility Limits](accessibility-limits.md)).

## Compared with Maestro

| | Maestro | Fahis |
|---|---|---|
| A flow that must fail | No flag to declare it; the workaround lives outside Maestro (inverting the exit code in a script), which cannot say where or why the flow failed | `expect`: the step, the error code and the message are part of the test, and an unexpected pass or a failure elsewhere fails it |
| Checking something is absent | `assertNotVisible` | `assert` with `absent` (and `text` with `negate` for "this element shows something else"); see [Waits and Assertions](waits-assertions.md) |
| Evidence on failure | A screenshot and a view-hierarchy dump, and the failing command | `expected`, `actual`, the normalized text difference, the nearest candidates and a masked screenshot, in the console, HTML and JUnit |
| App crash | Often seen only as the next command's timeout | `PRECONDITION_FAILED` after 3 s (the foreground guard) |
| After a failed flow | `maestro test <folder>` continues with the next flow | The same: each test is its own result; `--fail-fast` is opt-in |

See [Migrating from Maestro](maestro-migration.md) for the full table.
