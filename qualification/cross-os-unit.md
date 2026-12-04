# Evidence: cross-OS unit tests

What it shows: the unit tests on Linux (amd64 and arm64, in containers) and on Windows (arm64 and amd64, on an ARM64
virtual machine). The Windows result is a failure on three packages; this file records it as it is.

## Run 2026-12-04, task/fahis-p6 at f31de66

Command:

```sh
sh scripts/test-crossos.sh unit
```

Summary printed by the script:

```text
Cross-OS Unit Test Summary
--------------------------
TARGET           RESULT
linux/amd64      ok
linux/arm64      ok
windows/arm64    FAIL (37/40 passed, 3 failed)
windows/amd64    FAIL (37/40 passed, 3 failed)
```

The three failing Windows packages are the same on both architectures:

- `internal/driver/android`: `TestVideoStopOrderAndMode`
- `internal/driver/apple`: `TestVideoRefusesForeignSimulatorBeforeExec`, `TestVideoRejectsBadNameAndBadUDID`
  (`UNSUPPORTED_CAPABILITY: Apple simulator video runs on macOS only` where the test expects another error)
- `tests/bench/report`: `TestReportGolden` (`open testdata/sample.jsonl: The system cannot find the path specified.`)

These failures are in code and tests that the T72b change does not touch, and they predate it. They are open
findings for the lead; the support matrix makes no Windows-unit claim.
