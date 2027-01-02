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
| `fahis init [DIR]` | Available; writes `fahis.config.json`, and per agent (`--agents`, empty: only the config) its instructions, MCP entry and, for Claude Code, skills ([MCP Server](mcp.md#what-fahis-init-writes)) | `--platform`, `--agents`, `--force` |
| `fahis docs [TOPIC]` | Available; prints the documentation and the agent skills ([below](#fahis-docs)) | `--lang` (global) |
| `fahis target add NAME` | Available ([below](#fahis-target-add)) | `--apk`, `--app`, `--device`, `--avd`, `--devtools`, `--page`, `--focus-class`, `--init-script`, `--platform`, `--force` |
| `fahis doctor` | Available; `--fix` installs the managed Android SDK ([doctor --fix](doctor-licenses.md)); with `--platform ios` it builds WebDriverAgent ([Apple Setup](apple-setup.md)) | `--platform`, `--device`, `--fix`, `--yes`, `--accept-license`, `--sdk-root`, `--offline`, `--image`, `--avd` (the last two need `--fix`) |
| `fahis doctor --testingbot` | Available; also checks the TestingBot credentials, the account's minutes and that each TestingBot target matches a catalog device; read-only, no session ([TestingBot Real Devices](testingbot.md#3-quickstart)) | `--testingbot` (also runs when the config has a TestingBot target) |
| `fahis devices` | Available | `--platform`, `--all`, `--worker NAME` ([Remote Workers](workers.md)) |
| `fahis devices --testingbot` | Available; lists TestingBot's real devices, no SDK and no session ([TestingBot Real Devices](testingbot.md#3-quickstart)) | `--platform android\|ios`, `--available` (only devices free now), `--json` |
| `fahis device start NAME` | Available | `--platform` (required), `--headed`, `--timeout` (`--worker`: Not in this version) |
| `fahis device stop ID` | Available | `--platform`, `--force` (stop an emulator Fahis did not start) (`--worker`: Not in this version) |
| `fahis app install PATH` | Available | `--target` (required), `--replace` |
| `fahis app launch APP_ID` | Available | `--target` (required) |
| `fahis app stop APP_ID` | Available | `--target` (required) |
| `fahis mcp` | Available ([MCP Server](mcp.md)) | `--transport`, `--listen`, `--token-file`, `--tls-cert`, `--tls-key`, `--allowed-origin`, `--target`, `--read-only` |
| `fahis save SESSION_ID` | Available ([YAML Tests](yaml-tests.md)); `--format typescript` writes a `.fahis.ts` file ([TypeScript SDK](typescript.md)) | `--out` (required), `--name`, `--format yaml` or `typescript`, `--overwrite` |
| `fahis validate PATH...` | Available ([below](#fahis-validate---promote)) | `--strict=true`, `--promote` |
| `fahis run PATH...` | Available | `--target`, `--timeout`, `--retries`, `--report` (`json`, `junit`, `html`, `md`; default `json,junit,html`), `--output`, `--allow-optional`, `--fail-fast`, `--tag` and `--var` (below), `--workers` ([Scheduling](scheduling.md)), `--healing` ([Repair](repair.md)), `--record-baselines` ([Visual Baselines](baselines.md)) (`--headed`: later phases) |
| `fahis report RUN_ID` | Available for `json`, `junit`, `html` and `md` ([Reports](reports.md)); `--open` later | `--format` (`html` default, `md`, `json` or `junit`), `--out` (required), `--output` |
| `fahis heal propose RUN_ID` | Available ([Repair](repair.md)) | `--out` (required), `--test`, `--output` |
| `fahis heal apply PATCH` | Available ([Repair](repair.md)) | `--check`, `--choose STEP=N` |
| `fahis worker serve` | Available ([Remote Workers](workers.md)) | `--listen`, `--tls-cert` (required), `--tls-key` (required), `--client-ca` (required), `--policy` (required), `--max-sessions` |
| `fahis worker check NAME` | Available ([Remote Workers](workers.md)) | `--timeout` |
| `fahis ecr compile TRACE...` | Available ([below](#fahis-ecr)); turns Explore-Compile-Replay traces into Fahis tests ([Replay Explore-Compile-Replay Traces](ecr-replay.md)) | `--out`, `--platform`, `--app-android`, `--app-ios`, `--match`, `--locale` |
| `fahis ecr replay TRACE` | Available ([below](#fahis-ecr)); compiles a trace and replays it on a target with no model | `--target` (required), `--params`, `--out`, `--output`, `--timeout`, `--report`, and the compile flags |
| `fahis cache list` | Available ([Privacy](privacy.md)) | `--older-than` |
| `fahis cache prune` | Available ([Privacy](privacy.md)) | `--older-than`, `--dry-run` |
| `fahis version` | Available | `--dependencies` |
| `fahis completion SHELL` | Available | `bash`, `zsh`, `fish`, `powershell` |

`fahis validate` and `fahis run` search directory arguments recursively for `*.fahis.yaml` and `*.fahis.yml`. Flow files (`*.fahis-flow.yaml`, called with `run_flow`) are never collected as tests ([YAML Tests](yaml-tests.md#flows-run_flow)).

### `fahis docs`

`fahis docs` lists the topics: the three agent skills (`fahis-planner`, `fahis-generator`, `fahis-healer`) and every documentation page. `fahis docs TOPIC` prints one of them, for example `fahis docs yaml-tests`, `fahis docs mcp` or `fahis docs quick-start`. The text is built into the binary, so it matches the installed version and needs no network. The language is `--lang ar` (default) or `--lang en`. An agent reads the same pages through the MCP tool `get_docs` ([MCP Server](mcp.md#reading-the-docs-get_docs)).

### `fahis target add`

`fahis target add NAME` adds the app under test to `fahis.config.json` as a target and lists its package in `allowedApps`; it changes nothing else in the file.

```sh
fahis target add android-dev --apk ./app-debug.apk --avd fahis-api-35
fahis target add android-dev --app com.example.shop --device emulator-5554 --force
fahis target add tv --platform tizen --app FahisDemo0.demoweb --devtools http://127.0.0.1:9222 --page demo-web
```

| Flag | Meaning |
|---|---|
| `--apk FILE` | An APK file; its package becomes the app ID (Android platforms). |
| `--app ID` | The app ID, instead of `--apk`. |
| `--avd NAME` | An AVD name. Fahis finds the running emulator of that AVD each time a session starts, so a restarted emulator with a new serial (`emulator-5556`) still works. If the emulator is not running: `PREREQUISITE_MISSING`, "start it with `fahis device start NAME`". Android platforms only. |
| `--device SERIAL` | A fixed device serial (or simulator name), instead of `--avd`. |
| `--devtools URL` | With `--platform tizen`: the loopback DevTools endpoint of a browser (`http://127.0.0.1:PORT`). It makes the target a browser target, instead of `--device`. |
| `--page MATCH` | With `--platform tizen`: picks the browser page, a path segment or an http(s) URL prefix. |
| `--focus-class NAME` | With `--devtools`: the CSS class of the app's focused element, without the dot. |
| `--init-script FILE` | With `--devtools`: a `.js` file that runs before the app's own scripts. A relative path resolves against the config file's folder. |
| `--platform` | `android` (default), `android-tv`, `ios`, `tvos` or `tizen` (with `--devtools`: a browser target, see [TV Setup](tv-setup.md#samsung-tizen-in-a-browser)). |
| `--force` | Replace an existing target of the same name. |

Set `--device` or `--avd`, not both and not neither (`INVALID_INPUT`); a `tizen` target sets `--devtools` instead. `fahis app install|launch|stop` refuse a browser target (`UNSUPPORTED_CAPABILITY`). On success it prints `added target NAME (platform app)` and the next command, `fahis app install NAME` (for a browser target, no next command).

### `fahis validate --promote`

`fahis validate` fails a draft test under `--strict` (the default), and `fahis run` refuses it. `fahis validate --promote PATH...` changes the `status: draft` line to `status: validated` in each draft file that has no finding (no error and no warning) and prints `promoted: <file>`; it changes nothing else in the file, and a file with findings or with no top-level `status: draft` line is left as it is. Review the assertions before you promote; see [YAML Tests](yaml-tests.md#draft-and-validated).

### `fahis run --report` and `fahis report`

`fahis run` writes `json` and `junit` and `html` by default and prints `report: <path>` for the HTML page, `.fahis/runs/<runId>/report.html`. `--report json,junit,html,md` also writes `report.md`, a short summary, and prints `summary: <path>`. `fahis report RUN_ID --format md --out summary.md` renders it later ([Reports](reports.md)).

`--report` chooses which reports are written next to `run.json`; `run.json` itself (`.fahis/runs/<runId>/run.json`, its path is on the summary line) is always written, even with `--report html`. `--report` does not switch the terminal between text and JSON: the terminal shows the text summary (with the `report:` or `summary:` line above when `html` or `md` is chosen). To get the JSON on standard output, use `fahis run tests/ --json`: it prints the same record as `run.json` instead of the text summary.

### `fahis run --tag`

`--tag TAG` (repeatable, one tag per flag: `--tag smoke --tag login`; `--tag smoke,login` is the one tag `smoke,login`) runs only the tests that have any of the tags. A run where no test has any of them fails with `INVALID_INPUT` (exit code `2`) before any device is touched, and writes no run record, like a run with no test files; the message names the tags the files have (the first 20): `no test has --tag "smok" (12 test files, tags in them: login, smoke)`. When one tag selects tests and another selects none, the run goes on and prints `warning: no test has --tag "<tag>"` on stderr.

### `fahis run --var`

`--var name=value` (repeatable) replaces the value of a variable that a test declares under `variables`, without editing the file:

```sh
fahis run tests/ --target android-dev --var city=riyadh --var userName="مستخدم تجريبي"
```

- The name must match `[A-Za-z_][A-Za-z0-9_]*`. A variable's value applies to every selected test that declares it.
- A name that no selected test declares as a variable (a secret name does not count) fails the run with `INVALID_INPUT` before any device is touched: `--var city: no selected test declares it`. With `--tag`, only the tests that the tags select count.
- A value replaces only the declared one; it goes through the same single-pass `${name}` expansion, so it may appear in fill text, selector values, `resourceId`, `accessibilityId`, the ID regexes, `contains`, `regex`, `url`, `appId` and `files` ([YAML Tests](yaml-tests.md#variables-and-secrets)). `--var` cannot set a secret, a capture or a flow parameter.

### `fahis ecr`

```sh
fahis ecr compile TRACE... [--out DIR] [--platform android,ios] [--app-android ID] [--app-ios ID] [--match PROFILE] [--locale TAG]
fahis ecr replay TRACE --target NAME [--params FILE] [--out DIR] [--output DIR] [--timeout DURATION] [--report FILE] [compile flags]
```

`compile` turns [Explore-Compile-Replay](https://github.com/pierridotite/explore-compile-replay) traces into `*.fahis.yaml` tests with a source map. `replay` compiles one trace and runs it once on a target, then prints `pass`, `bug`, `fixed` or `FAIL` like `ecr replay` does. Flags, parameters, results and what is refused: [Replay Explore-Compile-Replay Traces](ecr-replay.md).

`fahis device stop` takes `--platform` like `fahis device start` does, to name the platform of the device ID.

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
