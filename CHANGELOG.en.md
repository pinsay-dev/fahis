# Changelog

[العربية](CHANGELOG.md)

## Unreleased

### Changed
- `fahis run --tag` with `--var`: a variable that only tests left out by the tags declare now fails the run with `INVALID_INPUT` (exit code `2`) before any device is touched, like a `--var` that no test declares. It was accepted in silence and changed nothing ([CLI](docs/en/cli.md#fahis-run---var)). Proven by unit tests.

### Fixed
- Secret values (`allowedSecretEnv`), emails and phone numbers are now masked in the error message of `--json` and in the messages about refused traces of `fahis ecr compile --json`, as they already were on stderr. Secret values are also masked in the output of `fahis validate` and in the MCP errors that no session masks, such as a target that could not be opened; and, in messages and logs, also in quoted form, with an escaped quote or backslash. Proven by unit tests.
- A date such as `2026-12-20` in a tag or a folder name is no longer masked as a phone number in error messages and on stderr, unless another number is next to it. Every other number of 8 digits or more stays masked ([Privacy](docs/en/privacy.md#redaction)). Proven by unit tests.

### Documentation
- [YAML Tests](docs/en/yaml-tests.md#the-return-key-of-the-iphone-keyboard) and [Reports](docs/en/reports.md#before-the-failure) also say now that Enter works on TestingBot's iPhone Duo, except in an app that listens for hardware key presses.
- What `press_key` with `enter` and `tab` does on TestingBot's iPhone Duo (iOS 27.3), where Enter now works in text fields ([TestingBot](docs/en/testingbot.md#9-capability-differences-from-a-local-emulator)). Nothing changed in Fahis.

## 0.1.29 (2027-01-02)

### Changed
- iPhone, app laid out right to left: iOS can leave the Done, Go, Search, Send or Return key of its keyboard out of what it reports, and a `tap` by its id then ends with `ELEMENT_NOT_FOUND`, unless an element of the app has the same id. When the selector has only that id (or also `role: button`), the message now says so and names the way out, `press_key` with `enter`; not through a remote worker ([YAML Tests](docs/en/yaml-tests.md#the-return-key-of-the-iphone-keyboard)). The step still fails: Fahis does not guess where the key is. Proven on TestingBot's iPhone 17 (iOS 27.0) and iPhone Air (27.2).

### Fixed
- `measure_response` with `in`: when the element changed by itself, Fahis began the wait for a page at rest before its watcher was set again, and missed a change made in between. On a slow page it could then press the key too early and measure a page that was not at rest, instead of failing with `PRECONDITION_FAILED`. Proven by unit tests.

## 0.1.28 (2026-12-31)

### Changed
- MCP: the `text` of a `fill` now has its own description in the schema; it says to give either `text` or `secretEnv`. Unit test.

### Documentation
- How to tap the Done, Go, Search, Send or Return key of the iPhone keyboard: by its id, not its label ([YAML Tests](docs/en/yaml-tests.md#the-return-key-of-the-iphone-keyboard)). Nothing changed in Fahis; checked with 0.1.27 on TestingBot's iPhone 16 (iOS 26.5), iPhone SE 2022 (17.5) and iPhone Air (27.2).

## 0.1.27 (2026-12-30)

### Changed
- TestingBot iPhones: `press_key: backspace` with no text field in focus now fails with `PRECONDITION_FAILED`. The step used to pass although nothing was deleted, so a test that relied on that now fails: tap or fill the field first, or use `erase_text` ([TestingBot](docs/en/testingbot.md#9-capability-differences-from-a-local-emulator)).

### Fixed
- TestingBot iPhones: `press_key: backspace` passed and the field kept its text, because Appium's key command ignores the delete key there. It now deletes `repeat` characters at the cursor, in password fields too. Proven on iPhone 16 (iOS 26.5), iPhone Air (27.2) and iPhone Duo (27.3).
- A selector with only `state` or `within`: the MCP error named only the place. It now says which fields to choose from (`must set at least one of "accessibilityId", …`), and the message of `fahis validate` lists the two `…Regex` fields as well. Unit tests.

### Known limit
- On TestingBot's iPhone Duo (iOS 27.3) `press_key` with `enter` or `tab` passes and the app receives no key. Other iPhones and an iPad with iOS 27.3 are not affected.

## 0.1.26 (2026-12-30)

### Fixed
- TestingBot: an app that ends at every start got no session, and every test read `DRIVER_ERROR` (exit code 4). TestingBot gives the same answer for a living app that opens another one, so Fahis now opens a second session that does not start the app, and starts it itself. When the app ended, the test fails with `the app under test crashed` and exit code 1, and the next tests use the same session. A living app is not called crashed, and when the second session cannot be opened either, the message says in plain words what to check ([TestingBot](docs/en/testingbot.md#8-sessions-minutes-and-verdicts)). An Android app that crashed at the setup launch is also stopped, because Android's message about the crash hid the next test's launch. Proven on TestingBot's Galaxy S25 and Pixel 8 (Android 17) and iPhone 16 (iOS 26.5).
- Worker: a test whose app crashed during the setup launch read as a tool error at the client when a secret's value was a word of Fahis's own crash message. The worker now marks the crash by its cause, not by the masked text; the secret stays masked. Unit tests.
- iOS simulator: an app that ends before it finishes launching (in its `init`) is a failed test that names the crash, not `ACTION_TIMEOUT` (exit code 4 to 1), when the simulator's log says that the app crashed or exited by itself. A slow app is waited for as before ([Negative Tests](docs/en/negative-tests.md)). Proven on an iOS simulator on a GitHub macOS runner.

## 0.1.25 (2026-12-30)

### Changed
- Failure screenshots (`privacy.failureScreenshots: masked`, the default): the picture of a failed step now also hides the text the run typed with `fill`, in its field, also when the app groups or cuts it, and wherever else the screen shows it; a text of 1 or 2 characters only where it stands alone. Until now only values of `secret`, `sensitiveIds`, `sensitiveLabels` and password fields were painted. `explicit` stays as captured, and MCP pictures and baselines are unchanged ([The failure screenshot](docs/en/negative-tests.md#the-failure-screenshot)). Proven on a Galaxy S23 (Android 13) and an iPhone 16 (iOS 26.5) on TestingBot, and on Chrome 159.0.8154.113 and Chromium 63.0.3239.0 (browser TV targets); no TV was run.
- Reports: when repeating errors fill Markdown's last 10 rows, the last key or text sent and the first page error after it come before them, with a line that says how many rows between are not shown; 12 rows at most ([Reports](docs/en/reports.md#before-the-failure)). Checked on the same two browsers.
- An unknown field in a YAML test, a config file or a selector gets the name of the field it is close to: `unknown member "txt" at $.selector (did you mean "text"?)`. MCP does the same for a field inside a selector with a three-letter name, and for a wrong `kind` or `op`, without repeating the caller's text. The predicate `not_exists` suggests `absent`. Unit tests.

### Fixed
- Failure screenshots: a sensitive value behind a dialog, an alert or a sheet showed in the picture, because the phone leaves what is behind out of the tree or calls it hidden. iOS: it is painted. Android: only the dialog stays, and no picture is taken when a window of the same activity covers the whole screen. Proven on the same phones.
- Masked pictures on Android: the painted boxes were in the wrong place when the window in front was a dialog. Unit test; the right place was checked on the Galaxy S23.
- `save_test` and `fahis save`: the text in an input field is no longer used as its selector, so the saved test still finds the field when the text changes. The field gets its id, its name or its place (`role`, with `within`); without one the file is a draft that says why ([What an export produces](docs/en/yaml-tests.md#what-an-export-produces)). The tool's description says that the text of a `fill` is written in the file, and that `secretEnv` keeps it out. Checked on the same two browsers.
- `fahis validate --lang ar` prints the findings of the static checks in Arabic, such as a missing required assertion. Errors of the YAML parser stay in English, and so does `--json`. Unit tests.

## 0.1.24 (2026-12-29)

### Fixed
- Android: an app that ends itself as it starts (`System.exit()` in `onCreate`, or a crash handler that kills the process) is started again by Android without end, and one such start made every later test of the session `DRIVER_ERROR`. The test now fails with exit code 1 and the message `the app under test keeps ending as it starts`, and Fahis stops the app, so the tests after it run ([Negative Tests](docs/en/negative-tests.md#the-foreground-guard)). Proven on a Galaxy S21 (Android 11), a Galaxy S23 (13) and a Pixel 8 (17) on TestingBot, and on an Android 14 emulator.
- Android: an app that shows its window and dies a moment after the setup launch reads `the app under test crashed` instead of `not in front`. Locally the crash log must record it, on TestingBot the app's state or the phone's log. An app that is alive in the background still reads `not in front`. Proven on the same phones and emulator.
- iOS simulator: an app that ends within about two seconds of the setup launch is a failed test, not `DRIVER_ERROR` (exit 4 to 1). An app that ends before it finishes launching still ends `ACTION_TIMEOUT`. Proven on an iOS simulator on a GitHub macOS runner.

### Changed
- Android on TestingBot: sessions ask Appium to keep only the phone's log lines about processes that start, end or crash (`appium:logcatFilterSpecs`), unless `cloudLogs` is on ([TestingBot](docs/en/testingbot.md#7-privacy)).

## 0.1.23 (2026-12-29)

### Added
- `press_dpad` accepts `IME_DONE` and `IME_CANCEL`, the Done and Cancel keys of the Samsung TV keyboard, on Tizen browser targets; other platforms refuse them ([TV Compatibility](docs/en/tv-compatibility.md#samsung-tv-keyboard-done-and-cancel)). An older Fahis refuses a test or an MCP call with these names. Checked on Chrome 159.0.8154.113 and Chromium 63.0.3239.0 (browser TV targets), not on a TV.
- Reports: console lines that the report would show alike (level, source, masked text and places) are now one row at the time of the first, with how many there were and when the last came, as in `console, error: retry failed (×118, last at 15:04:05.304, 0.900 s before the failure)`. Lines are compared only after masking, and the report never says that hidden parts differed. The limits of 100 and 20 now count rows, the counts count lines, and a joined row does not show which keys the lines in the middle came between. Markdown chooses its last 10 rows by the time of each row's last line, so an error that still repeats is among them. Reading and masking share 1.8 seconds: lines not masked by then are only counted, and the report says that counts and first times may be incomplete. `run.json` gets `count`, `lastAt` and `lastBeforeFailureMs` on a joined row and `console.incomplete` when needed; a row of a line that came once, and a run without repeats, keep the fields of 0.1.22. An older Fahis refuses a `run.json` that has them, and `fahis report` does not join the rows of an old record ([Reports](docs/en/reports.md#the-pages-console)). Checked on Chrome 159.0.8154.113 and Chromium 63.0.3239.0 (browser TV targets), not on a TV.

### Changed
- An unknown field in an MCP call that is close to exactly one field of Fahis now also gets that field's name in the `INVALID_INPUT` message, as in `1 unknown field (did you mean "timeoutMs"?)`. The caller's name is still not repeated, and the call is still refused ([MCP Server](docs/en/mcp.md#tools)).
- `measure_response` warns when the measured slowdown is over 125% of the `cpuSlowdown` asked: the times are longer than at the asked slowdown. The result, the limit and the exit code do not change ([YAML Tests](docs/en/yaml-tests.md#slowing-the-cpu)).
- A test with no required assertion now says what to add: `platform android has no required assertion: add an assert step that always runs on android and is not optional (a wait does not count)`. Which tests are accepted does not change ([YAML Tests](docs/en/yaml-tests.md#draft-and-validated)).

### Fixed
- Reports: a value of `secretEnv` in a console line that came together only when Fahis removed a part of an address is now replaced before the line is cut at its limit. Before, the first characters of such a value could stay at the cut.

## 0.1.22 (2026-12-28)

### Added
- Reports: on a browser TV target, a failed step's report now includes the page's console when `privacy.failureConsole` is `errors` or `all`. The lines are read only after the failure, with their times and places, and masked before they are stored. `run.json` holds all of it in `attempts[].evidence`: `counts.pageErrors` and `counts.consoleLines`, the new `cut` fields (`consoleLines`, `earlierLines`, `earlierErrors`, `tooLong`), the `console` object (`status`, `mode`, `reason`, `clockErrorMs`, `approximate`, `reloaded`, `browserFull`), and rows with `kind` `console`, `page_start` or `page_loaded` and the fields `level`, `source`, `text`, `places`, `shortened` and `orderUncertain`. HTML shows it in the timeline under the failed step, and Markdown the last rows and the counts ([Reports](docs/en/reports.md#before-the-failure)). An older Fahis refuses a config with this key and a `run.json` with these fields. Checked on Chrome 159.0.8154.113 and Chromium 63.0.3239.0 (browser TV targets), not on a TV.
- `privacy.failureConsole` (`off` by default): `errors` keeps error lines only, `all` every level; browser TV targets only. It is off by default because no masking can find every private value ([Privacy](docs/en/privacy.md#the-pages-console)).

## 0.1.21 (2026-12-25)

### Added
- Reports: when a step fails, the report now lists the keys Fahis sent before it, with their times and how long the browser or device took to reply. `run.json` has the full list in `attempts[].evidence`, HTML and Markdown show it, and JUnit gives the counts. Typed text and its length are never recorded, and nothing here says whether the app handled a key ([Before the failure](docs/en/reports.md#before-the-failure)). Checked on Chrome 159 and Chromium 63 (browser TV targets), and on a Galaxy S24 (Android 14) and iPhone 17 (iOS 26.0 and 27.0) in TestingBot; not on a TV. Android TV: unit tests only.
- `privacy.failureKeys` (`on` by default): set it to `off` for a project that types a PIN or a password on an on-screen keyboard, because the order of the keys can reveal it ([Privacy](docs/en/privacy.md)). An older Fahis refuses a config with this key, and a `run.json` with `evidence`.

## 0.1.20 (2026-12-24)

### Added
- MCP: every tool accepts a `requestId`. `start_session`, `execute_batch`, `press_dpad` and `save_test` still require it and follow the same rules as before; the others ignore it and run again on every call ([MCP Server](docs/en/mcp.md#retries-without-repeating-requestid)). Proven with `fahis mcp` on Chrome 159.

### Fixed
- MCP: an `INVALID_INPUT` for an unknown field says where it is and lists the accepted fields, also inside a predicate, a selector or a batch action. The field is named only when it is a field of some Fahis tool; any other name, and every value, stays out of the message. Before, it said only `invalid input at /`, or repeated a name the caller wrote inside a predicate. Proven with `fahis mcp` on Chrome 159.
- When a selector matches several elements (a dialog over a card that keeps its focus class, for example), the failure says to add `within`, in MCP and in `fahis run` ([Two Focused Elements](docs/en/waits-assertions.md#two-focused-elements)). Which checks pass is unchanged. Proven on Chrome 159.
- Docs: `texts` sits beside `element` in the reply of `get_focused_element`; after a key that scrolls, use `wait`, not `assert` ([After a Key That Scrolls](docs/en/waits-assertions.md#after-a-key-that-scrolls)). Both checked on Chrome 159.

## 0.1.19 (2026-12-24)

### Fixed
- Android: an app that crashes at the setup launch is a failed test, not `DRIVER_ERROR` (exit 4 to 1). It stays `DRIVER_ERROR` when a local device's crash log cannot be read; on TestingBot an app that ended itself reads the same as a crash. The session's result on TestingBot is then failed too. Proven on a Galaxy S23 on TestingBot and on an Android 14 emulator.
- iOS on TestingBot: a crash that lands while the next test's session is set up gets the same change. Proven on an iPhone 16 (iOS 26.5) on TestingBot. A worker target reports both the same way when the worker and the controller have this version (unit tests only).
- Android on TestingBot: `fill` and `erase_text` over a slow connection no longer end `ACTION_TIMEOUT` after 15 s; they get 30 s more. Proven on a Galaxy S25 on TestingBot over a connection slowed on purpose.
- `fahis ecr replay` shows a `warning:` line, and `result.warnings` in JSON, when the app could not be checked after the last step; the result and exit code are unchanged (unit tests only). See [Replay Explore-Compile-Replay Traces](docs/en/ecr-replay.md).

## 0.1.18 (2026-12-24)

### Added
- `measure_response` (YAML only): presses keys on TV web and reports, for each key, how long the page takes to answer, with an optional `limitMs` that fails the step when the median stays over it, `cpuSlowdown` to slow the page's script, and `in` to watch one element. The numbers are measured in a browser on a computer, not on a TV. They compare two builds of your app; they are not the TV's speed. A page that changes by itself, or a key with no response, gives no number rather than a wrong one ([Measuring speed on TV web](docs/en/yaml-tests.md#measuring-speed-on-tv-web)). Schema 1 now accepts this step, so an older Fahis version refuses a test that uses it. Checked on Chrome 159 and Chromium 63, not on a TV.
- `measure_layers` (YAML only): counts the browser's layers (all, and those that draw), estimates their memory and lists the 10 largest, with an optional `maxLayers` that fails the step above it. The numbers are measured in a browser on a computer, not on a TV. They compare two builds of your app; they are not the TV's speed. Layer counts belong to one browser version. Schema 1 now accepts this step, so an older Fahis version refuses a test that uses it. Checked on Chrome 159 and Chromium 63, not on a TV.
- Reports: the results of both steps show in `run.json`, HTML and Markdown ([Reports](docs/en/reports.md#response-time-and-layers)).

### Fixed
- Docs: why Enter can submit a form twice on Android, and what to do in the test and in the app ([YAML Tests](docs/en/yaml-tests.md#enter-submits-twice-on-android)). Fahis's behaviour is unchanged.

## 0.1.17 (2026-12-23)

### Fixed
- TV web: on Chrome for macOS, a `press_dpad` whose key the app does not handle itself (no `preventDefault()`) no longer hides the page. Before, `document.visibilityState` became `hidden` and `requestAnimationFrame` stopped, so animations froze and an app that pauses when hidden did so. The page gets the same key events as before (checked on Chrome 159 and Chromium 63, not on a TV).

## 0.1.16 (2026-12-23)

### Fixed
- Android: `fill` with `replace: false` no longer passes with a wrong value when the app changes the field as it takes focus and reports the change late (seen on web pages in a WebView whose script stays busy after it writes): the text the app added was lost and the step passed. `erase_text` with `chars` failed there with "erase_text did not shorten the field" although it had deleted the characters. When Fahis has to focus the field first, it now waits until the field reads the same for 1 second (about 2 seconds at most) before it appends or deletes, so such a step takes 1 to 2 seconds longer. If the field loses the focus meanwhile, the step fails with `PRECONDITION_FAILED` and nothing is typed or deleted. A change the app makes or reports later than that is still not seen: tap the field and `wait` for its text before the `fill`.
- Android on TestingBot: `fill` into a field that already holds text no longer doubles it now and then (`abc` and `X` gave `abcabcX`), which failed with "entered text did not match after set_text". The standard request adds to the field's text there; Fahis now uses Appium's replace command. Local devices were not affected.

## 0.1.15 (2026-12-22)

### Added
- `press_dpad` accepts the color keys `RED`, `GREEN`, `YELLOW` and `BLUE` on TV web, Android and Android TV (`KEYCODE_PROG_RED` … `KEYCODE_PROG_BLUE`). On TV web they send key codes 403 to 406 (`ColorF0Red` … `ColorF3Blue`). Most apps ignore them unless they handle these keys; a browser run does not check `tizen.tvinputdevice.registerKey` ([TV Compatibility](docs/en/tv-compatibility.md#tizen-browser-targets-keys-text-and-focus)) (the TV web part was checked on headless Chrome and Chromium 63, not on a TV).
- `get_focused_element` returns `texts`: the visible texts of the focused element and of what is inside it (an element with no text gives its accessible name; at most 20). A client that checks answers against the previous schema must take the new one ([MCP Server](docs/en/mcp.md)).

### Fixed
- Android: `fill` no longer fails with `INPUT_VERIFICATION_UNAVAILABLE` ("entered text did not match …") when the text is in the field but the screen does not change otherwise, for example a TV search field whose query has no results. The UiAutomator2 server answered Fahis's read-back from an old copy of the screen; Fahis now refreshes it before reading the field again. `erase_text` reads the field the same way.
- A crash of the app under test right after the last step now fails the test, at the step `end-check` with `PRECONDITION_FAILED`; before, it passed. It looks for a crash within 2 seconds after the last action, so a test whose last action is that young waits for the rest of them. A crash later than that is not seen: end the test with a `wait` or `assert`. `defaults.foregroundGuardMs: 0` turns it off ([The Foreground Guard](docs/en/negative-tests.md#the-foreground-guard)).
- iOS: a `launch` of an app that dies while starting is reported as a crash (`PRECONDITION_FAILED`, exit code 1), not as `ACTION_TIMEOUT` (exit code 4).
- Android on TestingBot: a crash is reported as a crash (the app's process end is read from its state in Appium), not only as "not in front". An app that ends itself reads the same there, because the crash log cannot be read ([TestingBot](docs/en/testingbot.md)).
- `focused`: when the matched element is a label inside the focused element, the failure now says that it is inside the focused element and does not have focus itself, and names the `within_bounds` check to use ([Waits and Assertions](docs/en/waits-assertions.md)).
- TV web: a screen's `locale` and `layoutDirection` are read at `<body>` (inherited from `<html>`), not at `<html>` alone; when neither states a direction, at the closest element that holds all the visible text. A page whose `<html>` says `en` but whose `<body>` or root container says `ar` and `rtl` now reports `ar` and `rtl`, as its elements do. A page with two languages side by side still reports `en` and `ltr` (checked on headless Chrome and Chromium 63, not on a TV).
- MCP: a call that leaves out a required field of the tool (for example `requestId`) now names it. Inside a predicate, selector or action the message still gives only the place.
- `fahis doctor`: when `sdb` or `tizen` is missing, the fix text starts with the browser way (add a target with `--devtools`), then the TV way.
- `fahis init --help` lists the files `init` writes, for each agent, and both forms of `--agents`.

## 0.1.14 (2026-12-22)

### Added
- Tizen browser targets: `focusClass` names the CSS class an app marks its focused element with, for TV web apps that never move the browser's real focus. `focused`, `state: {focused: true}` and `get_focused_element` follow it ([TV Setup](docs/en/tv-setup.md#focus-shown-with-a-css-class)).
- Tizen browser targets: `initScript` runs a JavaScript file before the app's own scripts, for example a `tizen` stub ([TV Setup](docs/en/tv-setup.md#a-script-before-the-app-loads)). `fahis target add` has `--focus-class` and `--init-script`.

### Fixed
- Android: an app whose process ends or restarts without a crash (an app that restarts itself, or Android ending it) is no longer reported as "the app under test crashed". When the device's crash log records no crash of the ended process, the message says `the app under test's process changed (…; no crash in the device's crash log)`; the step still fails with `PRECONDITION_FAILED`. A logged Java or native crash, or a crash log Fahis cannot read, is still reported as a crash. MCP snapshots carry it as the new optional field `appProcessChanged` (omitted when false), next to `appCrash`; a client that checks snapshots against the previous schema must take the new one. ([Negative Tests](docs/en/negative-tests.md#the-foreground-guard)).
- iOS on TestingBot real iPhones: a crash of the app under test is reported as a crash. The next step that reads the screen fails with `PRECONDITION_FAILED` ("the app under test crashed (process … ended); its screen cannot be read") and exit code `1`. A `launch` of an app that crashes at start fails the same way ("it ended before Fahis saw it in front"). After a crash TestingBot's server gives no screen at all, only "not running, possibly crashed"; Fahis reported that as `DRIVER_ERROR … server error` with exit code `4`, as if the device had failed, and often started a new device session for the next test; it now keeps the session. With `foregroundGuardMs: 0` a `launch` is not confirmed, as before, but the next step that reads the screen still fails: there is no screen to check.
- iOS on TestingBot real iPhones: `tap`, `fill`, `long_press` and `erase_text` on an element that has no accessibility identifier (found by its label, placeholder or type) no longer always fail with `DRIVER_ERROR POST /session/{id}/elements: server error`: Fahis sends the locator names TestingBot's server accepts.
- iOS: an absence check (`absent`, `count` with `expected: 0`, `when: {absent: …}`, `while`, `skipIfAbsent`, and the same checks in MCP) right after an action that leaves the app no longer passes. A real iPhone still names the app in front for up to about a second after the tap, so the check passed on the screen being left. An absence that holds within 2 seconds of the last action is now checked again when they end, and that screen decides; such a passing check takes up to 2 seconds ([Negative Tests](docs/en/negative-tests.md#the-foreground-guard)).
- iOS simulators: an absence check no longer passes on the home screen while the app is crashing. For a moment after a crash the simulator still names the app in front although its screen is gone, and Fahis took the home screen for the app's. It now asks again until the two agree, so the check fails with `PRECONDITION_FAILED`; if they never agree the read fails with `DRIVER_ERROR`.
- MCP: when the session is busy after an earlier action of an `execute_batch` has run, the `SESSION_BUSY` error now has `outcome: "unknown"` and is not retryable, and sending the same `requestId` again returns the stored result. Before, it said `not_started`, and sending it again repeated the finished actions.
- TestingBot: a session no longer fails with "Invalid appiumVersion 3.8.0" on phones that do not have the newest Appium (seen on iPhone 14 Plus, 15 Pro and 15 Pro Max). Fahis always asked for `latest`; it now sends `appiumVersion` only when you set it, and TestingBot picks a version the device supports.
- TV web targets: elements inside a wrapper with no height or width whose contents overflow it are no longer dropped as hidden, so checks on them no longer fail while they are on screen. The same holds for a visible child of an off-screen or `visibility: hidden` parent. Contents clipped away by an empty or off-screen `overflow: hidden` box stay hidden. An absence check on such overflowing contents that passed before now fails: they are on screen.
- iOS: `hide_keyboard` finds the Done key in the bar above the keyboard (a SwiftUI keyboard toolbar or a UIKit `inputAccessoryView`). Before, it looked only at the keys of the keyboard itself, left the keyboard shown with the warning "no Done or Hide keyboard key", and the next step on a button under the keyboard failed. A Done button of the page itself is never tapped. Keyboards with no such key still stay ([YAML Tests](docs/en/yaml-tests.md#ios-keyboards-that-stay)).
- Docs: YAML Tests said only `android` and `android-tv` targets run. `ios` (simulators and real iPhones on TestingBot) and `tizen` browser targets run too, and are picked without `--target`; each platform's limits are listed, and a docs test fails when the page and the code disagree ([YAML Tests](docs/en/yaml-tests.md#top-level-fields)).

## 0.1.13 (2026-12-21)

### Added
- Samsung Tizen web apps in a browser: a `tizen` target with `devtools` (a loopback DevTools port of a Chromium-based browser) runs through `fahis run` and MCP, with page selection (`page`), the media keys on `press_dpad` (`MEDIA_PLAY`, `MEDIA_PAUSE`, `MEDIA_PLAY_PAUSE`, `MEDIA_STOP`, `MEDIA_FAST_FORWARD`, `MEDIA_REWIND`, `MEDIA_NEXT`, `MEDIA_PREVIOUS`), `erase_text` on DOM fields and `no_overflow`. `fahis target add --platform tizen --devtools URL [--page MATCH]` writes such a target, `fahis doctor --platform tizen` checks its endpoint, and JSON reports name the browser engine. Qualified in headless Chrome and on Chromium 63.0.3239.0 in a container; no television was driven, and a TV through `sdb` is still refused ([TV Setup](docs/en/tv-setup.md#samsung-tizen-in-a-browser)).

### Fixed
- `no_overflow` in `fahis run` and MCP no longer refuses every element with "DOM metrics unavailable for this element" on a TV web target: it reads the page's DOM metrics.
- Docs: the support matrix and the comparison page say exactly what each Samsung Tizen row covers, and a docs test fails when a qualified row of a platform that `fahis run` and MCP refuse does not say so.
- The remaining absence checks no longer pass on another app's screen (one not in `allowedApps`), as `assert` and `wait` stopped doing in 0.1.12. With the foreground guard on (the default), a `when: {absent: …}` of a `run_flow` and a `repeat` `while` that is an absence check (`absent`, or `count` with `expected: 0`) now fail the block with `PRECONDITION_FAILED` when another app is in front, and a `skipIfAbsent` step whose window ends with another app in front fails with `PRECONDITION_FAILED` instead of being skipped (a `wait` that times out for another reason, such as a text mismatch, keeps its `WAIT_TIMEOUT`). Before, after a crash the flow ran, the loop went on or the step was skipped on the home screen, and the test passed. In MCP, `assert_state`, `wait_for` and the `assert`, `wait` and `preconditions` of `execute_batch` follow the same rule for the session's app: an assert fails at once, a wait polls until its own timeout while another app is in front, and a crash fails it at once ([Negative Tests](docs/en/negative-tests.md#the-foreground-guard)).

## 0.1.12 (2026-12-20)

### Added
- iOS: a `tap` on an element in `fahis run` after which the app's tree does not change within about 1 second now passes with the warning `the screen did not change within about 1 s of the tap`. On iOS a touchable layer that is not in the accessibility tree (for example a see-through SwiftUI view with only a tap gesture) can take a tap meant for the element under it, and Fahis cannot see that layer before the tap, so such a tap passed with no sign. The step still passes, and a tap that rightly changes nothing on screen gets the same warning. The limit is described in [Accessibility Limits](docs/en/accessibility-limits.md).

### Fixed
- Android: a `fill` with `inputMode` `auto` (the default) or `set_text` on a Flutter text field that was not focused no longer passes with nothing typed. Flutter ignores the text until the field is focused, but still reports the text as entered, so the step passed, and a later `text` check of the field passed too, while the app held nothing (also for passwords). Fahis now focuses every field that can take focus before it types, and the step fails with `PRECONDITION_FAILED` when the field does not take focus. Before, only a Flutter field with a `Semantics` identifier was focused first; a `tap` on the field before the `fill` is no longer needed. Because the field is now tapped, a device keyboard other than the Fahis keyboard may open: put `hide_keyboard` before a `tap` on an element it covers. When a field takes focus only from a tap and the keyboard covers its centre (as far as Fahis can read the keyboard's area: like `tap`, an unreadable area does not count as covered), Fahis does not tap the keyboard: the step fails with `PRECONDITION_FAILED` and nothing is typed.
- An absence check (`absent`, or `count` with `expected: 0`) no longer passes on another app's screen (one not in `allowedApps`; a front app Fahis cannot read is judged as before). When the app under test crashed while starting, or crashed on iOS, the check passed on the home screen and the run exited 0. With the foreground guard on (the default), an `assert` of an absence now fails with `PRECONDITION_FAILED` when another app is in front, and a `wait` keeps polling until the app is back and fails when the guard's grace or its timeout ends. Such a check that passed before may now fail: it was not checking the app. An absence check still passes on a blank or loading screen of the app itself; the docs now say to `wait` first for something the loaded screen always shows ([Waits and Assertions](docs/en/waits-assertions.md)).
- iOS: a crash of the app under test after Fahis saw it in front is now reported, as on Android: the next step fails at once with `PRECONDITION_FAILED` ("the app under test crashed (process … ended)"). Before, every check went on against the home screen.
- A `launch` step of the app under test now fails with `PRECONDITION_FAILED` when the app crashed, or when the app in front before the launch (the home screen) is still in front after `defaults.foregroundGuardMs`; before, it passed once the start command was sent. The app, an allowed app or another app in front (such as a permission dialog the app asks for at start) passes it; a relaunch of the app already in front is confirmed by any other screen, and a launch on a worker target by any screen ([Negative Tests](docs/en/negative-tests.md#the-foreground-guard)).

- `fahis run --tag` that selects no test now fails with `INVALID_INPUT` (exit code `2`), like a run with no test files, and names the tags the files have: `no test has --tag "smok" (12 test files, tags in them: login, smoke)`; for `--tag smoke,login` (one tag) it says to give one tag per flag. Before, a mistyped tag ran zero tests and exited `0`, so a CI job passed without testing anything. When one `--tag` selects tests and another selects none, the run goes on and prints `warning: no test has --tag "<tag>"`.

## 0.1.11 (2026-12-16)

### Fixed
- Android: a session that opens while the app in front does not respond (for example the launcher of a device that just booted) no longer runs without the Fahis keyboard. Android does not start a new keyboard until a responding app is in front, so Fahis now connects to it at the first step that needs it. Before, such a session failed with `UNSUPPORTED_CAPABILITY` when a step typed a secret such as a password without replacing the field's content (as `ecr replay` does), also in 0.1.10.

## 0.1.10 (2026-12-16)

### Fixed
- Android emulators and devices connected with adb: a normal install can now type a secret such as a password with `ecr replay`, or with a `fill` that has `replace: false` or `inputMode: ime`. The Fahis keyboard app is inside the binary and the first session installs it. Fahis 0.1.9 and earlier did not contain it, so these steps failed with `UNSUPPORTED_CAPABILITY` unless the keyboard was built from source ([Unicode Input](docs/en/unicode-input.md)). A secret `fill` with the default `replace: true` was not affected. TestingBot's cloud devices still cannot use the keyboard.
- Android: the first session on a slow or just-booted device is much less likely to run without the Fahis keyboard. Fahis gave the keyboard about 2 seconds to start after installing it; it now waits up to 15 seconds.

## 0.1.9 (2026-12-15)

### Added
- **Explore-Compile-Replay:** `fahis ecr compile` turns [Explore-Compile-Replay](https://github.com/pierridotite/explore-compile-replay) traces (for example from mobile-agent-testers) into Fahis tests with a source map, and `fahis ecr replay` runs one on an Android or iOS target with no model and prints `pass`, `bug`, `fixed` or `FAIL` like `ecr replay` ([Replay Explore-Compile-Replay Traces](docs/en/ecr-replay.md)).
- **Selector `label`** (a Schema 1 addition): matches an element's text or its accessibility label, as Maestro's `text` does ([YAML Tests](docs/en/yaml-tests.md)).
- **Step `hide_keyboard`** in YAML and MCP (a Schema 1 addition): hides the on-screen keyboard when one is shown, and does nothing when none is. On iOS a keyboard with no Done or Hide key stays (Return is never pressed): the step passes with the warning "keyboard still shown", and a later `tap` or `long_press` under the keyboard is refused with `PRECONDITION_FAILED`; a `tap`, `long_press`, `fill` or `erase_text` whose target is not found after it fails with `ELEMENT_NOT_FOUND` and a message saying the keyboard may cover it ([YAML Tests](docs/en/yaml-tests.md)).
- **iOS simulators:** `setup.reset: clear_data` now works (the installed app is reinstalled from a copy of its bundle; tvOS still refuses it) ([Apple Setup](docs/en/apple-setup.md)).
- **iOS simulators:** `clear_state` and `launch` with `clearState` now work; they reinstall the installed app, and keychain items stay ([Apple Setup](docs/en/apple-setup.md)).
- **Support matrix:** iPhones in TestingBot's cloud are now `qualified on TestingBot real devices` (iPhone 16, iOS 26.5; [evidence](qualification/testingbot-real-devices.md)). iPhones on a local USB port stay `unqualified on hardware`.

### Fixed
- Selector `label` with lossy Arabic matching: when normalization makes two different texts equal on one chain (an element and its own label), the match stays `AMBIGUOUS_SELECTOR` instead of picking the deepest one, and the error says normalization made distinct texts equal.
- iOS simulators: `clear_state` (and `launch` with `clearState`) keeps the copy of the app when the uninstall or the reinstall fails and names its path in the error with the command that installs it again; before, the copy was deleted and the app could be lost. When the step's own time ran out first, the step reports the timeout; the copy is still kept in the temp folder. (On TestingBot iPhones the app is installed again from the session's app URL; no local copy is made.)
- iOS simulators: once `clear_state` (or `launch` with `clearState`) has started the uninstall, the reset goes on to the reinstall even when the step's time runs out (up to 3 minutes; when the uninstall or the reinstall fails, the copy is kept as above); a step that ends before the uninstall, or a failed terminate, leaves the app installed with its data; before, a step deadline between the two left the app uninstalled, and every later run failed with "not installed on the simulator".
- A step that resets the app (`clear_state`, `launch` with `clearState`) gets 120 s more than `actionTimeoutMs` + 5 s before the driver call counts as unanswered; an iOS simulator reset copies, uninstalls and reinstalls the app, which took longer than that on a 3-core CI machine.
- iOS: a `tap` or `long_press` after a `hide_keyboard` that left the keyboard fails with the read error when the keyboard frame cannot be read, and dispatches nothing; before, the touch went on.
- `fahis ecr replay` reports `bug` only when the oracle was evaluated and failed (`WAIT_TIMEOUT` or `ASSERTION_FAILED`) and the teardown succeeded; any other failure at that step, or a failed teardown, is `FAIL`.
- `fahis ecr compile` refuses a `tapOn` with an `at` offset before `eraseText` unless its x is 90% or more (the trailing end of the field); before, any offset became a plain tap.
- `fahis ecr compile` refuses an `inputText` or `eraseText` after an earlier edit of a field that its `tapOn` finds by `text` (the edit changed the text); give the field an id in the trace.
- `fahis ecr compile` refuses two traces whose compiled tests would be written to the same file with different content (for example the ids `a b` and `a/b` with one `--out`); before, the later one silently replaced the earlier.
- `fahis ecr replay` refuses an ordinary parameter whose value comes from `ECR_PARAM_<NAME>` when that variable is listed in `allowedSecretEnv` (`POLICY_DENIED`; on Windows the name matches without regard to case, as Windows reads it); Fahis passes such a value only as a secret. The refusal comes before anything is written. An ordinary parameter whose value comes from `--params` is not refused by this rule; a parameter declared `secret` stays a secret wherever its value comes from, and its `ECR_PARAM_<NAME>` must still be listed in `allowedSecretEnv`.
- iOS: when the text a `fill` typed reads back wrong, Fahis clears the field and types it once more at a slower speed before it fails. A React Native field in a just-installed app dropped a repeated letter at the default typing speed ("Anna" became "Ana"). A field that does not read back empty after the clear is never retyped, and a fill that still does not verify now fails with `INPUT_VERIFICATION_UNAVAILABLE` ("did not verify, also after one slower retype") instead of a bare `DRIVER_ERROR` "the action failed".
- iOS: an empty secure field no longer counts its placeholder as a secret value, so a `label` selector on it (for example `label: Password`) finds it; before, the placeholder was redacted and the selector matched nothing (as on Android).
- Android: an empty password field's hint is no longer taken for a secret value, so a `label` selector on it (for example `label: Password`) finds it.
- iOS: `fill` and `erase_text` find a field that has only a placeholder (no identifier or label); before, they failed with `INVALID_INPUT` "fill target has no identifier or label".
- iOS: a SwiftUI toolbar button on iOS 26.5 no longer matches twice (wrapper rule looks through anonymous layers).
- iOS: a tap on an element whose SwiftUI wrapper repeats its identifier and frame is no longer refused as ambiguous (the lookup tells them apart by type).
- TestingBot: the "devices are busy, session queued" warning is shown only on the test that waited for the device, not on every test that reuses the session.

## 0.1.8 (2026-12-13)

### Added
- **TestingBot real devices (Android, cloud):** `fahis run` and `fahis mcp` can drive a physical Android phone in TestingBot's cloud, with no local Android SDK, `adb` or Appium. A target gets a `testingbot` object (`targets.<name>.testingbot`, a Schema 1 addition); credentials are only `TESTINGBOT_KEY` and `TESTINGBOT_SECRET` (or `TB_KEY`, `TB_SECRET`) in the environment, and a config that holds them is refused. New: `fahis devices --testingbot [--platform android|ios] [--available] [--json]` and `fahis doctor --testingbot`. Privacy-safe defaults (no public session page, no cloud video, screenshots or logs; each opt-in prints a warning), one reused session per target, the verdict sent to TestingBot, and the session and dashboard link in `run.json` and the reports ([TestingBot Real Devices](docs/en/testingbot.md)).
- **Support matrix:** Android phones in TestingBot's cloud are now `qualified on TestingBot real devices` (Pixel 8, Android 17; [evidence](qualification/testingbot-real-devices.md)). Phones on a local USB port stay `unqualified on hardware`.
- **TestingBot: iOS real devices** (XCUITest through TestingBot's hub), not yet qualified ([TestingBot Real Devices](docs/en/testingbot.md#13-ios-real-devices)).

### Fixed
- TestingBot: a `device`/`version` pattern now asks for a free matching device by its exact name (patterns were sent unchanged and never got a device), and an allocation cut short by the test's timeout is reported as `RESOURCE_LIMIT`.
- TestingBot iOS: `erase_text` deletes through the element (it reported success and erased nothing) and fails when the text did not change; `clear_state` leaves the session usable; a pooled session that stops answering is replaced; a SwiftUI wrapper no longer makes an `accessibilityId` selector match twice.
- `terminate` no longer reads the screen tree before and after it (on a slow cloud iPhone it overran the cleanup time); on iOS a wrapper of any type that repeats its only child's identifier, label and frame no longer makes a selector match twice.
- TestingBot: the verdict sent to TestingBot is a failure when a `finally` step fails; a session that fails right after allocation on iOS is closed; `resigningEnabled` (iOS) keeps an Enterprise signature; `fahis devices --testingbot` shows the resolution.
- Android: a `tap` or `long_press` whose point is under the on-screen keyboard is now refused with `PRECONDITION_FAILED` ("covered by the on-screen keyboard"; nothing is dispatched). Before, the touch went to the keyboard and the step was reported `confirmed` (since 0.1.0). Emulators with the Fahis IME show no keyboard, so they were not affected. Hide the keyboard first (`press_key: {key: back}`).

## 0.1.7 (2026-12-08)

### Fixed
- Android: a session no longer fails with `INSTALL_FAILED_VERSION_DOWNGRADE` (or a signature mismatch) when another version of the UiAutomator2 helper is on the device, e.g. a newer one left by Appium (since 0.1.0). Fahis uninstalls the helper that differs, installs its pinned one, and says what it replaced: `fahis run` now prints the session's setup warnings (`setup warning: …`, also the existing "unicode IME not available") and `run.json` keeps them under each attempt's `warnings`. It only ever removes the two helper packages, and only on the target's device ([Troubleshooting](docs/en/troubleshooting.md#uia2-server-install-failures)).

## 0.1.6 (2026-12-06)

### Fixed
- The native Android demo shows `Waiting` (`انتظار` in Arabic) under its delay button while its 2 s timer runs, instead of an empty label. Fahis's own test suite no longer fails on a busy machine or an API 34 emulator: its timing checks now wait for events or use fake time, and a time limit only catches a hang.
- On iOS, `open_link` with a link scheme of the app under test no longer stops at the system prompt "Open in <app>?" on a new simulator (since 0.1.0): Fahis pre-approves that scheme for that app on the simulator first. Another app's scheme is never approved.

## 0.1.5 (2026-12-06)

### Added
- **Docs and skills inside the binary:** `fahis docs [TOPIC]` prints the documentation and the planner, generator and healer skills (`--lang ar|en`), and the MCP tool `get_docs` returns the same text, so an agent reads the YAML reference of the installed version without a repository or a network ([CLI Reference](docs/en/cli.md#fahis-docs), [MCP Server](docs/en/mcp.md#reading-the-docs-get_docs)). A new "With an AI Agent" section in [Quick Start](docs/en/quick-start.md) and in the npm README walks through install, `fahis init`, `fahis target add`, tests and report.
- **`fahis init` connects an agent:** it installs the three skills for Claude Code under `.claude/skills/`, points the instruction files at `fahis docs`, and adds the `fahis` MCP server to `.mcp.json`, `.cursor/mcp.json` and `.vscode/mcp.json` (an existing entry is kept; approve the server when the agent asks) ([MCP Server](docs/en/mcp.md#what-fahis-init-writes)).
- **`fahis target add NAME --apk FILE --avd AVD`** adds the app as a target and to `allowedApps`; a target with `avd` finds the running emulator of that AVD when a session or run starts, so a restarted emulator with a new serial still works ([CLI Reference](docs/en/cli.md#fahis-target-add), [Configuration](docs/en/configuration.md#targets)).
- **`setup.locale`** in a test, and `locale` on the MCP `start_session`, set the app's language before launch (Android 13+ and iOS); it stays set after the test, so use `locale: en` to go back ([YAML Tests](docs/en/yaml-tests.md#app-language-setuplocale)).
- **`fahis validate --promote`** turns a draft that has no finding into `validated` by changing its `status` line; `fahis device stop` takes `--platform` like `device start` ([CLI Reference](docs/en/cli.md#fahis-validate---promote)).
- **Reports:** `fahis run` writes `report.html` by default and prints its path; `--report md` (and `fahis report --format md`) writes a short Markdown summary; the Arabic report shows its values (results, outcomes, settings) in Arabic ([Reports](docs/en/reports.md)).
- **Checking RTL and truncation on native Android and iOS:** a recipe with the geometry predicates and exact text, since `layout_direction` and `no_overflow` are unsupported there ([RTL and Screen Geometry](docs/en/rtl-geometry.md#5-checking-rtl-and-truncation-on-native-android-and-ios)).
- `launch` takes `arguments` (strings, integers, booleans or a secret), passed as intent extras on Android (the launcher activity is started fresh) and as launch arguments on iOS simulators, like Maestro's `launchApp: arguments`. See [YAML Tests](docs/en/yaml-tests.md#launch-arguments).
- iOS: a test can drive the system photo picker an app opens (see a photo, tap it, close the picker with `Cancel`) ([Apple Setup](docs/en/apple-setup.md#system-photo-picker)).
- `launch` permissions take `unset`: back to "not asked" on iOS simulators (`simctl privacy reset`) and Android (revoke and clear the user flags).

### Changed
- `fahis doctor` and `fahis doctor --fix` on a computer where the Android emulator does not run (for example Windows on ARM) say so in plain words and recommend a phone, instead of recommending a `--fix` that fails; the plan of `doctor --fix` writes each licence text to `$FAHIS_HOME/licenses/<id>.txt` and names the file, so the licence can be read before it is accepted; the internal wording about phases is gone from doctor and from the draft message of `fahis run`, which now names `fahis validate --promote` ([Doctor](docs/en/doctor.md), [doctor --fix and SDK Licences](docs/en/doctor-licenses.md)).

### Fixed
- One lookup finds the Android SDK for every command: after `fahis doctor --fix`, `devices`, `device start`, `run` and the MCP server find the managed SDK without `ANDROID_HOME`; doctor counts the AVDs of the managed SDK (no more "No AVDs found" right after `--fix`); and the Fahis home folder is created with mode `0700`.
- An element with no ID of its own now gets a key that depends on its content below it, so the rows of a list keep their keys between two reads and a ref from the snapshot just read is no longer `STALE_REFERENCE`.
- The MCP server re-reads `fahis.config.json` at every `start_session`; when a device is gone (the emulator closed or crashed) the failing call says `device … is no longer connected`, what to do, and that Fahis ended the session, instead of a bare "UIA2 transport error" ([Troubleshooting](docs/en/troubleshooting.md)).
- Lower peak memory use when a failed step takes its masked screenshot: skip decoding when no sensitive fields are present, and mask supported decoded images in place.
- On Android, a crash that Android recovers into an earlier activity (the app restarts as a new process and is still in front) now fails the step at once with `PRECONDITION_FAILED` ("the app under test crashed …", naming the exception class) instead of a 30 s `WAIT_TIMEOUT`; `defaults.foregroundGuardMs: 0` turns this off.
- A node with a resource ID that holds only one element (for example an app bar whose toolbar shows only a title, or a Flutter `Semantics(identifier)` wrapper) is no longer dropped from the screen tree, on every platform, so `resourceId`, `accessibilityId` and `within` selectors find it (since 0.1.0). Snapshots now list such nodes, so element refs and keys below them differ from earlier versions; a ref below repeated identical rows (each with the same ID) is now refused with `STALE_REFERENCE` (`ambiguous ancestor`), as it already was for rows with several elements: use a selector there.
- An `exists` assertion whose selector matches no element now fails with reason `not_found` instead of `mismatch` (with a `text` or `name` selector it names the nearest elements); a `wait` on `exists` with `skipIfAbsent: true` is now skipped when its selector, `state` included, matches nothing at the timeout, as documented (since 0.1.0).
- iOS: React Native and Expo screens deeper than 50 levels lost their lower elements (a photo picker showed only a toolbar): Fahis now sets WebDriverAgent's snapshot depth to 62.

## 0.1.4 (2026-12-05)

### Changed
- **Faster swipes on Android:** after a swipe, Fahis reads the screen every 100 ms without UiAutomator's idle wait until two reads show every element at the same place (the rule `swipe … until` already used), for at most 1.5 s, then goes on with the last read; an action that starts on a screen proven still this way needs no new read. On the native demo list a swipe step takes 1.43 s instead of 2.33 s (median of 5 runs each; Maestro 2.13.0 on the same device and list: 1.80 s per swipe).
- **Fewer reads before every action:** the stability check counts the previous step's read as its first observation (still two reads at least `pollMs` apart) and the action is sent against the read that passed the check instead of a third one.
- **Faster session start on Android:** the installed helper APKs are checked with `sha256sum` on the device instead of being copied to the computer, and the Unicode keyboard is set up while the helper starts. Opening a session (app launch included) and closing it went from 3.6–6.2 s to 1.9–2.6 s on the native demo.

### Fixed
- A one-shot `assert` right after a plain swipe no longer reads a list in the middle of its fling when the list stops within 1.5 s (a list still moving after that is read as it is).
- An action is no longer sent after two reads closer together than `pollMs` (possible when `actionTimeoutMs` is shorter than `pollMs`) or after a read that ended past `actionTimeoutMs`; it fails with `ACTION_TIMEOUT` instead.
- On iOS, a session no longer fails to start when another WebDriverAgent (another tool, or another Fahis run) takes the same local port while Fahis starts its own (since 0.1.1). Fahis now claims WDA ports across its processes, sends nothing to a port until it has proven the listener belongs to the target simulator, and moves on to the next free port (up to 5 tries); otherwise it fails with `RESOURCE_LIMIT` and names the ports.

## 0.1.3 (2026-12-04)

### Fixed
- On Android, tapping a focused text field that opens the spell-check suggestions popup no longer fails the next step with `POLICY_DENIED` (since 0.1.0); multi-display devices keep the old refusal.

## 0.1.2 (2026-12-04): Maestro parity

Flows ported from Maestro now map to Fahis steps one to one. Details: [Maestro Migration](docs/en/maestro-migration.md), [Arabic Matching Profiles](docs/en/arabic-profiles.md), [Waits and Assertions](docs/en/waits-assertions.md), [Negative Tests](docs/en/negative-tests.md).

### Added
- **Text matching:** `contains` and `regex` on text selectors, with the default `ar` profile applied (diacritics, tatweel, alef, yeh and teh marbuta variants folded). Set `match: exact` to opt out. Arabic-Indic and Latin digits compare as equal.
- **New actions:** `open_link`, `press_key`, `erase_text`, `clear_state`, `launch` with permissions, and `add_media`.
- **Control flow:** `run_flow`, `repeat`, `skipIfAbsent` (tolerates absence only; an ambiguous or disabled target still fails), `copy_text` and captures.
- **`swipe … until`:** swipes until an element is visible, the list ends, or `maxSwipes` is reached.
- **`expect`:** a step that checks a condition.
- **Failure evidence:** a failed step saves evidence, with screenshots masked by default.

### Changed
- **Android observe** now runs over the adb wire protocol, which lowers CPU use.
- **Covered-tap check:** a tap whose target is covered by another element is waited for, then refused with `PRECONDITION_FAILED` (`covered`).

### Fixed
- `erase_text` now works in right-to-left fields on Android; a shown hint counts as an empty field.
