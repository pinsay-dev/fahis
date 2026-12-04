# Evidence: remote workers

What it shows: a controller on macOS, on Linux (container) and on Windows (virtual machine) ran a YAML test through
`fahis worker serve` on a Mac, with mutual TLS and a worker-only secret, against an Android emulator. It is Android
evidence only: Apple simulators are not yet reachable through a worker.

## Run 2026-12-03, task/fahis-p4 at 8964deb (the approved head)

Setup: `fahis worker serve` on the Mac, policy allowing one emulator (`emulator-5580`) and one app, a throwaway
OpenSSL PKI (three listed client certificates, one unlisted), a secret set only in the worker's environment.

| Controller | Commands | Result |
|---|---|---|
| macOS (loopback) | `worker check`, `devices --worker`, `run --target remote` | exit 0, 0, 0 |
| Linux container (arm64) | `worker check`, `run --target remote` | exit 0, 0 |
| Windows VM (arm64) | `devices --worker`, `run --target remote` | exit 0, 0 |
| Windows VM | `worker check` | exit 4 `WORKER_ERROR`: the VM clock is 7.3 s off and the 5 s skew check refuses it by design |
| Unlisted client certificate | `worker check` | exit 5 `POLICY_DENIED` |
| App the worker does not allow | `run --target remote` | exit 5, setup `POLICY_DENIED` |

The secret value is absent from every controller report (macOS, Linux, Windows).

Earlier runs of the same acceptance on 2026-12-03 (task/fahis-p4 at the worker merge and at 2e31030) gave the same
results. The worker code has changed since only by the Phase 6 fixes (HTTP read deadlines, file confinement); this
file is not a re-run on task/fahis-p6.
