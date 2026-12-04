---
topic: cli
title: CLI Reference
---

# CLI Reference

Machine field names, enum values, and error codes are always English. Human-readable output defaults to Arabic (`--lang ar`) and can be switched to English (`--lang en`).

Commands of Phases 1–3 are implemented on the integration branch (no release is published yet). Commands and flags planned for later phases return an explicit `UNAVAILABLE_FEATURE` diagnostic (exit code `3`) until delivered.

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
| `fahis doctor` | Available; `--fix` installs the managed Android SDK ([doctor --fix](doctor-licenses.md)) | `--platform`, `--device`, `--fix`, `--yes`, `--accept-license`, `--sdk-root`, `--offline`, `--image`, `--avd` (the last two need `--fix`) |
| `fahis devices` | Available | `--platform`, `--all`, `--worker NAME` ([Remote Workers](workers.md)) |
| `fahis device start NAME` | Available | `--platform` (required), `--headed`, `--timeout` (`--worker`: Not in this version) |
| `fahis device stop ID` | Available | `--force` (stop an emulator Fahis did not start) (`--worker`: Not in this version) |
| `fahis app install PATH` | Available | `--target` (required), `--replace` |
| `fahis app launch APP_ID` | Available | `--target` (required) |
| `fahis app stop APP_ID` | Available | `--target` (required) |
| `fahis mcp` | Available ([MCP Server](mcp.md)) | `--transport`, `--listen`, `--token-file`, `--tls-cert`, `--tls-key`, `--allowed-origin`, `--target`, `--read-only` |
| `fahis save SESSION_ID` | Available ([YAML Tests](yaml-tests.md)); `--format typescript` writes a `.fahis.ts` file ([TypeScript SDK](typescript.md)) | `--out` (required), `--name`, `--format yaml` or `typescript`, `--overwrite` |
| `fahis validate PATH...` | Available | `--strict=true` |
| `fahis run PATH...` | Available | `--target`, `--timeout`, `--retries`, `--report` (`json`, `junit`, `html`), `--output`, `--allow-optional`, `--fail-fast`, `--tag`, `--workers` ([Scheduling](scheduling.md)), `--healing` ([Repair](repair.md)), `--record-baselines` ([Visual Baselines](baselines.md)) (`--headed`: later phases) |
| `fahis report RUN_ID` | Available for `json`, `junit` and `html` ([Reports](reports.md)); `--open` later | `--format` (default `html`), `--out` (required), `--output` |
| `fahis heal propose RUN_ID` | Available ([Repair](repair.md)) | `--out` (required), `--test`, `--output` |
| `fahis heal apply PATCH` | Available ([Repair](repair.md)) | `--check`, `--choose STEP=N` |
| `fahis worker serve` | Available ([Remote Workers](workers.md)) | `--listen`, `--tls-cert` (required), `--tls-key` (required), `--client-ca` (required), `--policy` (required), `--max-sessions` |
| `fahis worker check NAME` | Available ([Remote Workers](workers.md)) | `--timeout` |
| `fahis cache list` | Available ([Privacy](privacy.md)) | `--older-than` |
| `fahis cache prune` | Available ([Privacy](privacy.md)) | `--older-than`, `--dry-run` |
| `fahis version` | Available | `--dependencies` |
| `fahis completion SHELL` | Available | `bash`, `zsh`, `fish`, `powershell` |

`fahis validate` and `fahis run` search directory arguments recursively for `*.fahis.yaml` and `*.fahis.yml`.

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
