---
topic: maestro-migration
title: Migrating from Maestro
---

# Migrating from Maestro

This page maps each [Maestro](https://maestro.mobile.dev) construct to its Fahis form. It was written from a real port: four journeys of an Arabic app (sign-in, onboarding, home, closet) were ported from Maestro to Fahis, and every construct that could not be ported, had to be narrowed, or lived outside the test is covered here. Where Fahis has no equivalent, the table says so and gives the alternative.

## Differences That Change How You Port

- **Text and IDs.** Maestro treats `text` and `id` values as regular expressions. In Fahis a plain value is an exact (profile-normalized) comparison: write `text: {value: "…"}` for a plain string, and `regex`, `contains`, `resourceIdRegex` or `accessibilityIdRegex` for a pattern. Patterns are [RE2](https://github.com/google/re2/wiki/Syntax), anchored as a full match, with no lookahead or backreferences; `(?i)` works.
- **Arabic matching is on by default.** The default profile `ar` ignores diacritics and tatweel, folds alef, yeh and teh marbuta variants, and treats Arabic-Indic and Latin digits as equal in plain comparisons, so a Maestro regex written to survive those variants is usually just a plain `value` ([Arabic Matching Profiles](arabic-profiles.md)).
- **An assertion observes once.** Maestro's assertions keep looking for a short time; a Fahis `assert` is one fresh observation. Put a `wait` (synchronization) before the `assert` (proof). Waits never count as assertions.
- **No coordinates, no scripts, no `index`.** Fahis acts on elements it can name uniquely. A selector that matches two elements is `AMBIGUOUS_SELECTOR`, never "the first one".
- **Every repetition is bounded**, and every loop, condition and capture is visible in the file and in the results.

## Maestro → Fahis

| Maestro | Fahis | Notes |
|---|---|---|
| `assertVisible: "text"` | `assert` with `kind: visible` (or `exists`), `selector.text.value` | With the default `ar` profile spelling variants match. Add a `wait` first if the screen is still settling. |
| `assertVisible: {id: "a\|b\|c"}` (alternatives) | `selector: {resourceIdRegex: "a\|b\|c"}` | One `exists` step replaces a list of literal checks. `accessibilityIdRegex` for accessibility IDs. |
| `assertVisible: {id: "x", text: ".*فقرة.*"}` | `selector: {resourceId: x, text: {contains: "فقرة"}}` | `id` and `text` are ANDed in one selector. A regex stays `regex: ".*فقرة.*"`. |
| `assertVisible: {id: x, enabled: false}` | `selector: {resourceId: x, state: {enabled: false}}` | `state` also has `checked`, `selected`, `focused`, `visible`. |
| `assertVisible: {id: a, rightOf: {id: b}}` | `assert` with `kind: relation`, `relation: right_of`, `selector: a`, `other: b` | Both selectors must be unique. `below`, `above`, `leftOf` map to `below`, `above`, `left_of`. |
| `assertVisible: {id: "tile-.*", index: 0}` | no equivalent | Fahis never picks the n-th of several matches. Give each element a unique selector (`resourceId: "tile-${ITEM}"`), then use `relation`. |
| `assertNotVisible: "text"` / `{id: x}` | `assert` with `kind: absent` and the same selector | Absence is a count of zero. `kind: text` with `negate` is not the same: it needs the element to exist. |
| `assertNotVisible: "(?i).*(guest\|skip).*"` (regex, case-insensitive) | `kind: absent`, `selector: {text: {regex: "(?i).*(guest\|skip).*"}}` | One step instead of one literal absent per alternative. |
| `assertNotVisible: {id: ".*(email\|password).*"}` | `kind: absent`, `selector: {resourceIdRegex: ".*(email\|password).*"}` | |
| `extendedWaitUntil: {visible: X, timeout: 10000}` | `wait` with `kind: visible`, `timeoutMs: 10000` | `notVisible` becomes `kind: absent`. A wait on text regex works: `selector: {text: {regex: "الرياض · [٠-٩]+° .+"}}`. |
| `waitForAnimationToEnd` | `wait` with the predicate you need next and `stableForMs: 500` | The predicate must hold, unchanged, for that long. There is no "screen settled" predicate by design. |
| `scrollUntilVisible: {element: X, direction: DOWN}` | `swipe` with `until: {selector: X}`, `maxSwipes` | Stops when the element is fully visible, at the end of the list, or after `maxSwipes`. See below. |
| `swipe: {start: "90%,50%", end: "10%,50%"}` | `swipe` with `direction` and a `target` element | No coordinates or percentages: the swipe is on an element's scroll container. See the example below. |
| `swipe: {direction: UP}` | `swipe: {direction: up}` | Without a target, the viewport. `distance` 0.1 to 0.9, `durationMs` 50 to 5000. |
| `tapOn: "text"` / `{id: x}` | `tap` with `target.selector` | The target must be one element; Fahis waits for it to be stable, then taps once. `selector.label` matches text or accessibility label, as Maestro's `text` does. |
| `tapOn: {point: "50%,50%"}` | no equivalent | No coordinate taps. Select an element. |
| `tapOn: {text: "Cancel\|إلغاء", optional: true}` | `tap` with `selector.text.regex: "Cancel\|إلغاء"` and `skipIfAbsent: true` | Tolerates **absence only** (after `absentTimeoutMs`, default 3000). An ambiguous or disabled target still fails. Fahis's own `optional` means something else (unsupported capability). |
| `repeat: {times: 5, commands: […]}` | `repeat: {times: 5, steps: […]}` | `times` is required (1 to 100). |
| `repeat: {while: {notVisible: X}, commands: […]}` | `repeat: {times: N, while: {kind: absent, selector: X}, steps: […]}` | A loop always needs a bound. Maestro's `while` without `times` has no counterpart. Check the outcome with an `assert` afterwards. |
| `runFlow: sub.yaml` | `run_flow: {file: flows/sub.fahis-flow.yaml}` | Flow files have `kind: flow`, `params` and `steps`; they stay inside the project. |
| `runFlow: {file: sub.yaml, env: {A: 1}}` | `run_flow: {file: …, params: {A: "1"}}` | Declared in the flow's `params` (required, or with a `default`); used as `${A}` inside. `fahis run --var A=1` overrides test variables. |
| `runFlow: {when: {visible: X}, file: …}` | `run_flow: {when: {visible: X}, file: …}` | `when` takes one of `visible`, `absent`, `platform`. |
| `runFlow: {when: {notVisible: X}, …}` | `run_flow: {when: {absent: X}, …}` | |
| `runFlow: {when: {platform: Android}, …}` | `run_flow: {when: {platform: [android]}, …}` | |
| `runFlow: {when: {true: "${js}"}, …}` | no equivalent | No expressions. Use `visible`, `absent` or `platform`. |
| `runFlow: {commands: […]}` | `run_flow: {steps: […]}` | |
| `launchApp: {clearState: true, permissions: {location: allow}}` | `launch: {appId: "$app", clearState: true, permissions: {location: allow}}` | Named permissions only (`location`, `camera`, `microphone`, `photos`, `notifications`, `contacts`, `calendar`); there is no `all`. `clearState` is Android only. `permissions: {camera: unset}` works the same as in Maestro (back to "not asked"). |
| `launchApp: {arguments: {key: value}}` | `launch: {appId: "$app", arguments: {key: value}}` | Strings, integers and booleans; a secret is `{secret: name}`. Android: intent extras on the launcher activity; iOS simulators: launch arguments. The app is stopped first, as in Maestro. Fahis cannot name another activity. Not in `setup`: use `setup.launch: false` and a first `launch` step. |
| `clearState` | `clear_state: {}` (or `appId`) | Android only. `setup.reset: clear_data` does the same before a test. |
| `stopApp` | `terminate: {appId: "$app"}` | |
| `openLink: "scheme://path"` | `open_link: {url: "…"}` | Opens in `appId` (default `$app`). `file`, `content`, `javascript`, `intent` and `data` schemes are refused. |
| `pressKey: Home` / `Enter` / `Back` | `press_key: {key: home}` / `enter` / `back` | Also `backspace`, `tab`, `search`. Volume, power and remote keys are not available. On iOS simulators `back` and `search` are unsupported. |
| `hideKeyboard` | `hide_keyboard: {}` | Never presses Back without a keyboard on screen. |
| `back` | `press_key: {key: back}` | Android only. |
| `eraseText: 5` | `erase_text: {target: …, chars: 5}` | Fahis needs a target field. Without `chars` the field is cleared. |
| `inputText: "..."` | `fill: {target: …, text: "..."}` | Arabic text goes through the Fahis keyboard (`inputMode: auto`), see [Unicode Input](unicode-input.md). |
| `copyTextFrom: {id: x}` then `${maestro.copiedText}` | `copy_text: {target: …, from: text, into: name}` then `${name}` | Declare `captures: [name]`. A sensitive element is never read. The value is recorded in `run.json`. |
| `assertTrue: ${output.a != output.b}` | `copy_text` into a capture, then `assert` `kind: text` with `expected: "${a}"` and `negate: true` | "Different from what I saw earlier". See the example. |
| `assertTrue: ${js}` (other expressions) | no equivalent | See "Scripts" below. |
| `evalScript` / `runScript` | no equivalent | See "Scripts" below. |
| `addMedia: [photo.jpg]` | `add_media: {files: [fixtures/photo.jpg]}` | Paths are inside the test's folder; the files must exist when the test is validated. |
| `takeScreenshot: name` | no step | A failed step gets a masked screenshot automatically ([Negative Tests](negative-tests.md#the-failure-screenshot)); `visual_match` compares against baselines ([Visual Baselines](baselines.md)); MCP `capture_screenshot` follows `privacy.screenshots`. |
| A flow that must fail | `expect: {result: failed, step: …, errorCode: …}` | Maestro has no flag; see [Negative Tests](negative-tests.md#the-expect-block). |
| App crash seen as the next command's timeout | `PRECONDITION_FAILED` after 3 s | The foreground guard, `defaults.foregroundGuardMs` ([Negative Tests](negative-tests.md#the-foreground-guard)). |
| Env `${ID}` in selectors | `${name}` in `resourceId`, `accessibilityId`, the ID regexes, `contains`, `regex` and `value` | Variables are declared under `variables` and overridden by `--var`. |

## Scripts: Why There Is No `evalScript` or `runScript`

A script would make the replay depend on code that cannot be checked before it runs. Fahis validates a test statically, never calls a model during replay, and never runs arbitrary JavaScript, shell commands or driver URLs ([SPEC §2.2](../../SPEC.md)). Most scripts in real flows compute one of four things, and each has a Fahis form:

| What the script did | Use |
|---|---|
| Check a text against a pattern or list | `kind: text` with `regex`, `contains` or `expected`, and `negate: true` for "does not match" |
| Remember a value and compare it later | `copy_text` into a `captures` name, then `${name}` in a later `text` check |
| Check which numeral system is shown | `kind: digits` |
| Choose a branch | `run_flow` with `when`, or `repeat` with `while` |

If your script does something else, such as arithmetic on a captured number or an API call, keep that step in the harness that starts `fahis run` and pass the result in with `--var`.

## The No-Latin-Digits Subflow, Before and After

The Maestro subflow checks that no text on screen contains a Latin digit. A negative lookahead plus a hand-kept list of strings that belong to the system (the status bar clock, the battery text, Wi-Fi bars) keeps it from failing on those:

```yaml
appId: ${APP_ID}
---
- assertNotVisible:
    text: "^(?![01]$)(?!.*(${typeof EXCEPT === 'undefined' ? 'NO_EXCEPTION' : EXCEPT}|[0-9].?[AP]M|Wi-Fi bars|battery power|^[0-9][0-9]?:[0-9][0-9]|Battery [0-9]+ percent|^[2-5]G$|Android System notification)).*[0-9].*$"
```

In Fahis it is one step:

```yaml fahis
schemaVersion: 1
name: Onboarding shows Arabic-Indic digits only
status: validated
platforms: [android]
app:
  android: com.example.closet
steps:
  - id: step-one-visible
    wait:
      predicate:
        kind: visible
        selector:
          text:
            contains: "١ من ٣"

  - id: no-latin-digits
    assert:
      predicate:
        kind: digits
        expected: arabic_indic
        except:
          - regex: "CC BY 4\\.0"
            match: exact
```

- `kind: digits` with `expected: arabic_indic` fails when any checked text or name contains `U+0030`–`U+0039` or `U+06F0`–`U+06F9`; `expected: latin` is the reverse.
- It only looks at elements of an allowed app. On Android the status bar, the clock, the battery and the notification shade belong to other packages, so **there is no system-string list to maintain** and no false failure from the clock. On iOS simulators, where no package is reported, list the system strings in `except` or give the check a `selector`.
- `except` is a list of text matches (`value`, `contains` or `regex`) for allowed text, such as a licence line. A matching element is skipped.
- A failure lists up to five offending elements with the digit and its position, for example `U+0031 DIGIT ONE`.
- Used as a flow file, the exception can be a parameter: `params: {except: {default: "NO_EXCEPTION"}}` and `except: [{regex: "${except}"}]`, called with `run_flow` from every screen.

## Swipe Until Visible (Element-Based)

Maestro's coordinate swipes depend on the screen: a status bar of another height, or a different density, makes the same percentages land elsewhere, and an element that is already at the end of its list is swiped blind. Fahis swipes an element's own scroll container and stops by looking:

```yaml fahis
schemaVersion: 1
name: Occasion chips scroll to the end
status: validated
platforms: [android]
app:
  android: com.example.closet
steps:
  - id: chips-to-sport
    swipe:
      direction: left
      distance: 0.9
      durationMs: 400
      target:
        selector:
          resourceId: occ-work
      until:
        selector:
          resourceId: occ-sport
        fully: true
      maxSwipes: 6

  - id: sport-in-view
    assert:
      predicate:
        kind: visible
        selector:
          resourceId: occ-sport
```

- The surface is the nearest `scroll_container` above `occ-work`; here the chip row, not the whole screen. Without a `target`, the viewport is swiped.
- After every swipe the screen is observed. The step passes as soon as `occ-sport` is one visible element fully inside the viewport (`fully: true`, the default).
- If a swipe changes nothing, the list has ended: the step fails with `reached the end after N swipes; … not found` and the nearest elements, instead of swiping on. After `maxSwipes` (default 10, up to 50) it fails with `not visible after N swipes`.
- `direction` is the physical direction of the finger.

For a plain `scrollUntilVisible` of a list item, use `target` for the list (or omit it for the page) and put the item in `until`. See [Waits and Assertions](waits-assertions.md#swipe-until-visible).

## What Fahis Does Not Do (and Why)

- **Scripts and expressions.** Replay must be checkable before it runs ([above](#scripts-why-there-is-no-evalscript-or-runscript)).
- **Coordinate taps and swipes, and `index`.** They break on another screen size; Fahis needs a unique element.
- **Unbounded loops.** `repeat.times` is 1 to 100, and a run executes at most 10 000 steps.
- **Lookahead and backreferences in patterns.** RE2 has none; rewrite with `absent`, `negate` or `digits`.
- **Hidden retries.** An action is dispatched once. A step whose outcome is unknown is never repeated; use `repeat` with a visible condition when a repetition is what you want.

## Covered By: Every Construct the Port Could Not Carry

The port of the four journeys marked each Maestro line `same`, `narrowed`, `not portable`, `harness`, `retry dropped`, `fixed scroll` or `dropped`. Every mark other than `same` now has a Fahis form:

- [x] **not portable**, `assertNotVisible` of a text or ID regex (`guest|skip`, `birth|عمرك كام`, `email|password`, `يفتح لك|…`, `(gap|mult|view)-.*`, number patterns): `kind: absent` with `text.regex` or `resourceIdRegex`.
- [x] **not portable**, `assertVisible` of a text regex (`.*١ من ٣.*`, `.*كلاسيك رايق.*`, `.*الرياض.*`): `kind: exists` with `text.contains` or `text.regex`.
- [x] **not portable**, `assert-no-latin-digits` (three times in the onboarding journey): `kind: digits`, one step, no system-string list.
- [x] **not portable**, `assertTrue ${output.reasoningOk}` (the sentence changes between runs): `kind: text` with a `regex` such as `.*\p{Arabic}.*`; a script that checks anything a pattern cannot say stays in the harness.
- [x] **not portable**, `assertTrue ${output.a != output.b}` (sport outfit differs from work outfit): `copy_text` and `kind: text` with `negate: true`.
- [x] **not portable**, `assertVisible` of an ID regex with `index` and `rightOf` (`tile-.*` right of `tile-.*`, index 0): the regex part is `resourceIdRegex`; `index` has no equivalent, so use unique selectors and `kind: relation`.
- [x] **not portable**, an ID that the accessibility tree does not expose (`reasoning`): a platform limit, not a Fahis one; assert the visible text instead ([Accessibility Limits](accessibility-limits.md)).
- [x] **narrowed**, `assertVisible` with an ID alternative list (`sign-in-apple|weather-pill|…`, `piece-base|piece-top`): `resourceIdRegex` with the whole list, not one chosen alternative.
- [x] **narrowed**, `assertNotVisible` of `a|b|c` split into one literal absent per alternative: one `absent` with `text.regex`.
- [x] **narrowed**, an optional tap (`tapOn … optional`: Cancel, Allow, clear): `skipIfAbsent: true`.
- [x] **narrowed**, an ID plus a text regex (`id: x, text: .*y.*`) with the regex dropped: one selector with `resourceId` and `text.contains` or `text.regex`.
- [x] **narrowed**, a wait on a text regex (`الرياض · [٠-٩]+° .+`): a `wait` with `text.regex`.
- [x] **narrowed**, `occ-.*` and `mood-.*` reduced to one ID: `resourceIdRegex`.
- [x] **narrowed**, an ID that is not in the Android tree replaced by its text (`combos-empty`): the same platform limit; assert the visible text.
- [x] **narrowed**, `when visible` / `when notVisible` branches of `runFlow` that were ported as the branch the run takes: `run_flow` with `when: {visible: …}` or `{absent: …}`, so the branch is chosen at run time.
- [x] **narrowed**, `${ITEM_…}` and `${CITY_KEY}` in an ID (`tile-${ITEM}`, `like-${ITEM}`, `city-${CITY_KEY}`) ported as a visible name or a literal ID: `${name}` now works in `resourceId`, `accessibilityId`, the ID regexes, `contains` and `regex`.
- [x] **narrowed**, scrolls that were not needed, branches that never ran, regex answers that dropped the text: covered by `swipe … until`, `run_flow when` and `text.regex`; a branch that never runs in a given build is simply skipped, with its reason in the results.
- [x] **harness**, `clearState`, `stopApp`, `openLink`, `pressKey Home` / `Enter`, `launchApp` with `clearState`, permissions and `arguments`: `clear_state`, `terminate`, `open_link`, `press_key`, `launch` with `clearState`, `permissions` and `arguments`. (`addMedia`: `add_media`.)
- [x] **retry dropped**, `repeat while notVisible` around tab and tile taps (and the watch that "shows at once"): `repeat` with `while: {kind: absent, …}`.
- [x] **fixed scroll**, `scrollUntilVisible` ported as three or four fixed swipes, because the plain swipes overshot or fell short: `swipe` with `until`, which stops when the element is visible or the list ends.
- [x] **dropped**, `takeScreenshot`: no step; failure screenshots, `visual_match`, MCP `capture_screenshot` (see the table).
- [x] **`${}` only in text and name** (the reason a tile ID could not be used): `${}` in IDs and regexes, `--var` on the command line.
