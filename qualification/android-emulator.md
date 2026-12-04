# Evidence: Android emulator

What it shows: the live end-to-end suite passes on an Android emulator for the native, Flutter and WebView demo
surfaces, with Arabic input through the Fahis IME, and the seeded false-pass, crash-recovery, video and no-LLM replay
tests pass. It is emulator evidence only: no physical phone or television was driven.

Emulator: `emulator-5580`, AVD `Medium_Phone_API_37.0` (Android 17, API 37, arm64), headless. The AVD name was
checked with `adb -s emulator-5580 emu avd name` before the run, and the run held the device lock.

## Run 2026-12-04, task/fahis-p6 at f31de66 (plus the new `tests/e2e/nollm_e2e_test.go`)

Command:

```sh
FAHIS_E2E_SERIAL=emulator-5580 go test -tags e2e ./tests/e2e -count=1 -v -timeout 25m \
  -run 'TestReplayWithoutLLM|TestPhase1|TestFalsePassLive|TestCrashRecovery|TestVideoRecording'
```

Result lines:

```text
--- PASS: TestFalsePassLive (24.23s)
    --- PASS: TestFalsePassLive/fp02_renamed_id (10.41s)
    --- PASS: TestFalsePassLive/fp03_assert_text_on_wrong_element (6.36s)
    --- PASS: TestFalsePassLive/fp04_diacritics_exact (7.38s)
--- PASS: TestReplayWithoutLLM (19.45s)
--- PASS: TestPhase1ArabicRoundTripNative (5.13s)
--- PASS: TestPhase1ArabicRoundTripFlutter (8.22s)
--- PASS: TestPhase1ArabicRoundTripWebView (8.18s)
--- PASS: TestPhase1IMERejectsWrongToken (2.62s)
--- PASS: TestPhase1IMERejectsReplayedOldToken (3.74s)
--- PASS: TestPhase1UnsafeReplacementFails (6.43s)
--- PASS: TestPhase1DriftIsStale (6.45s)
--- PASS: TestPhase1 (9.03s)
    --- PASS: TestPhase1/DriftWithoutMutation (9.03s)
--- PASS: TestPhase1AmbiguityNoDispatch (6.12s)
--- PASS: TestPhase1SensitiveAbsent (4.74s)
--- PASS: TestPhase1SecretEnvRedacted (5.10s)
--- PASS: TestCrashRecovery (14.40s)
--- PASS: TestCrashRecoveryDoctor (11.00s)
--- PASS: TestVideoRecording (38.25s)
PASS
ok  	github.com/pinsay-dev/fahis/tests/e2e	173.293s
```

`TestReplayWithoutLLM` runs the Flutter demo flow with `fahis run` in a process with every `*_API_KEY`, `OPENAI*`
and `ANTHROPIC*` variable removed and `HTTP_PROXY`, `HTTPS_PROXY` and `ALL_PROXY` pointing at the closed port
`127.0.0.1:9`; it exits 0 with the test passed.

## Replay repeatability

- 2026-12-04, benchmark run L68 at ebf05bd: 100 of 100 `fahis run` replays pass for each of five apps (native,
  Flutter, WebView, Markor, Catima); see [benchmarks.md](benchmarks.md).
- 2026-12-03 08:33, smoke run on the Phase 1 integration branch (head 21a8537 at the time), same emulator:
  `sh scripts/smoke-100.sh` printed `smoke: 100/100` and exited 0. Not re-run on the final commit.

## Android TV (API 34 TV image)

- 2026-12-03, accepted with the TV driver (commit d3574f2 on `task/fahis-p2-tv`): AVD `fahis-tv-34` started with
  `fahis device start`, `TestTVFocusContracts -count=3` passed, and the emulator was stopped after its AVD name was
  checked. Not re-run on the final commit; run `FAHIS_E2E_TV_SERIAL=<serial> go test -tags e2e ./tests/e2e -run TestTVFocusContracts`
  on a `fahis-tv-34` emulator to refresh it.

## Earlier run, same suite

2026-12-03 20:17, task/fahis-p6 after the Phase A merges (before the security fixes): the same `TestPhase1*`,
`TestFalsePassLive` and `TestVideoRecording` tests passed (`ok ... tests/e2e 140.956s`). In that run `TestCrashRecovery`
was skipped with a recorded finding (the killed process's `adb forward` entries were not removed); the finding was
fixed (T70d, cf21c82) and the test passes above without the skip.
