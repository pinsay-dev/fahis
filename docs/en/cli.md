---
topic: cli
title: CLI Reference
---

# CLI Reference

Machine field names, enum values, and error codes are always English. Human-readable output defaults to Arabic (`--lang ar`) and can be switched to English (`--lang en`).

The commands documented here are those of Fahis 0.1.0. Commands and flags planned for later releases return an explicit `UNAVAILABLE_FEATURE` diagnostic (exit code `3`).

## Global Flags

| Flag | Default |
|---|---|
| `--config PATH` | Discovered |
| `--lang ar\|en` | Configuration, otherwise `ar` |
| `--log-level error\|warn\|info\|debug` | `info` |
| `--no-color` | `false` |
| `--json` | `false` |
| `--help`, `-h` | Help |
| `--version` | Version |

Durations on the CLI use Go syntax (for example `120s`, `2m`, `168h`). API and YAML durations use integer milliseconds. `--json` is rejected for stdio MCP.

## Commands

| Command | Status | Key Flags |
|---|---|---|
| `fahis init [DIR]` | Available | `--platform`, `--agents`, `--force` |
| `fahis doctor` | Available; `--fix` installs the managed Android SDK ([doctor --fix](doctor-licenses.md)); with `--platform ios` it builds WebDriverAgent ([Apple Setup](apple-setup.md)) | `--platform`, `--device`, `--fix`, `--yes`, `--accept-license`, `--sdk-root`, `--offline`, `--image`, `--avd` (the last two need `--fix`) |
| `fahis devices` | Available | `--platform`, `--all`, `--worker NAME` ([Remote Workers](workers.md)) |
| `fahis device start NAME` | Available | `--platform` (required), `--headed`, `--timeout` (`--worker`: Not in this version) |
| `fahis device stop ID` | Available | `--force` (stop an emulator Fahis did not start) (`--worker`: Not in this version) |
| `fahis app install PATH` | Available | `--target` (required), `--replace` |
| `fahis app launch APP_ID` | Available | `--target` (required) |
| `fahis app stop APP_ID` | Available | `--target` (required) |
| `fahis mcp` | Available ([MCP Server](mcp.md)) | `--transport`, `--listen`, `--token-file`, `--tls-cert`, `--tls-key`, `--allowed-origin`, `--target`, `--read-only` |
| `fahis save SESSION_ID` | Available ([YAML Tests](yaml-tests.md)); `--format typescript` writes a `.fahis.ts` file ([TypeScript SDK](typescript.md)) | `--out` (required), `--name`, `--format yaml` or `typescript`, `--overwrite` |
| `fahis validate PATH...` | Available | `--strict=true` |
| `fahis run PATH...` | Available | `--target`, `--timeout`, `--retries`, `--report` (`json`, `junit`, `html`), `--output`, `--allow-optional`, `--fail-fast`, `--tag`, `--var` (below), `--workers` ([Scheduling](scheduling.md)), `--healing` ([Repair](repair.md)), `--record-baselines` ([Visual Baselines](baselines.md)) (`--headed`: later phases) |
| `fahis report RUN_ID` | Available for `json`, `junit` and `html` ([Reports](reports.md)); `--open` later | `--format` (default `html`), `--out` (required), `--output` |
| `fahis heal propose RUN_ID` | Available ([Repair](repair.md)) | `--out` (required), `--test`, `--output` |
| `fahis heal apply PATCH` | Available ([Repair](repair.md)) | `--check`, `--choose STEP=N` |
| `fahis worker serve` | Available ([Remote Workers](workers.md)) | `--listen`, `--tls-cert` (required), `--tls-key` (required), `--client-ca` (required), `--policy` (required), `--max-sessions` |
| `fahis worker check NAME` | Available ([Remote Workers](workers.md)) | `--timeout` |
| `fahis cache list` | Available ([Privacy](privacy.md)) | `--older-than` |
| `fahis cache prune` | Available ([Privacy](privacy.md)) | `--older-than`, `--dry-run` |
| `fahis version` | Available | `--dependencies` |
| `fahis completion SHELL` | Available | `bash`, `zsh`, `fish`, `powershell` |

`fahis validate` and `fahis run` search directory arguments recursively for `*.fahis.yaml` and `*.fahis.yml`. Flow files (`*.fahis-flow.yaml`, called with `run_flow`) are never collected as tests ([YAML Tests](yaml-tests.md#flows-run_flow)).

### `fahis run --var`

`--var name=value` (repeatable) replaces the value of a variable that a test declares under `variables`, without editing the file:

```sh
fahis run tests/ --target android-dev --var city=riyadh --var userName="مستخدم تجريبي"
```

- The name must match `[A-Za-z_][A-Za-z0-9_]*`. A variable's value applies to every selected test that declares it.
- A name that no selected test declares as a variable (a secret name does not count) fails the run with `INVALID_INPUT` before any device is touched: `--var city: no selected test declares it`.
- A value replaces only the declared one; it goes through the same single-pass `${name}` expansion, so it may appear in fill text, selector values, `resourceId`, `accessibilityId`, the ID regexes, `contains`, `regex`, `url`, `appId` and `files` ([YAML Tests](yaml-tests.md#variables-and-secrets)). `--var` cannot set a secret, a capture or a flow parameter.

On macOS, `--platform ios` also covers iOS simulators: `fahis devices` lists the available simulators (including ones Fahis does not own, which it never changes), `fahis device start NAME` creates and boots a simulator whose name starts with `fahis-`, `fahis app install PATH` takes a `.app` directory for an `ios` target, and `fahis app launch` and `fahis app stop` act on the target's booted simulator. See [Apple Setup](apple-setup.md).

## Exit Codes

| Code | Meaning |
|---|---|
| `0` | Successful command or all required tests passed |
| `1` | Test failure, flaky result, missing baseline, incomplete coverage |
| `2` | Invalid input, configuration, or schema |
| `3` | Missing prerequisite or unsupported capability |
| `4` | Device, worker, transport, or infrastructure failure |
| `5` | Security policy or license refusal |
| `130` | Cancellation |

Aggregate precedence (highest to lowest): `130` (cancellation), `5` (security), `2` (invalid input), `4` (infrastructure), `3` (prerequisites), `1` (test failure), `0` (success).
