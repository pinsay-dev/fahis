# Fahis technical specification

Version: 0.3  
Status: implementation baseline; platform support remains subject to qualification  
Repository: `github.com/pinsay-dev/fahis`  
Product: Fahis — فاحِص  
Specification language: English  
Documentation: Arabic first, with equivalent English documentation

## 1. Authority and scope

The project decisions are binding. `BRD.md`, including sections 8–10, defines the product scope. This specification resolves technical implementation details and supersedes conflicting assumptions in earlier reviews.

Fahis covers:

- Android and Android TV.
- iOS and tvOS.
- Samsung Tizen web applications.
- LG webOS web applications.
- MCP exploration, deterministic YAML replay, TypeScript export, reviewable locator repair, resource scheduling, remote workers, diagnostics, setup, reporting, and all required distribution channels.

Delivery is phased. A platform or capability is advertised as supported only after its acceptance criteria pass. Later delivery does not remove a feature from scope.

Normative terms:

- **MUST** identifies a release requirement.
- **SHOULD** identifies a default that can change through a documented implementation decision.
- **MAY** identifies optional behavior.
- **Unsupported** means an explicit capability error, never a silent substitute.

A selected dependency version is an integration baseline, not evidence that its compatibility suite has passed. No qualification results are implied by this document.

## 2. Goals and non-goals

### 2.1 Goals

1. Let agents explore applications using compact, structured, redacted observations.
2. Compile an exploration into reproducible tests with explicit assertions and synchronization.
3. Replay without calling an LLM.
4. Support precise Arabic matching, Unicode input, bidi diagnostics, RTL geometry, and visual regression checks.
5. Prevent stale references, ambiguous selectors, and silent repair from producing false passes.
6. Distribute the core as one Go executable for Windows, macOS, and Linux.
7. Explain and diagnose external dependencies, including a Go implementation of Android SDK installation.
8. Separate platform capabilities from common automation semantics.
9. Publish reproducible correctness, latency, token, and resource measurements.
10. Maintain clean code boundaries and equivalent Arabic and English documentation.

### 2.2 Non-goals

- Guaranteed automation of inaccessible custom-rendered controls.
- Automatic inference of business correctness from successful input events.
- Bypassing signing, developer mode, pairing, SDK licenses, or platform security.
- Arbitrary TV system automation through an application’s web debugger.
- A hosted device cloud in the initial roadmap.
- LLM calls during replay or repair proposal generation.
- Arbitrary shell commands, JavaScript, XPath, or driver URLs in tests. This includes script steps and expression evaluation (for example Maestro `evalScript`, `runScript`, `assertTrue` with an expression): replay MUST stay checkable before it runs. The alternatives are `copy_text` with captures, `text` with `contains`/`regex`/`negate`, the `digits` predicate, and `run_flow` `when` and `repeat` `while` (sections 9.3, 11.1).
- Guaranteed visual correctness from accessibility bounds.
- Fixed binary size, RAM, token, or delivery-time claims before measurement.

### 2.3 Product claims

The supported distribution claim is:

> Fahis core, YAML replay, and MCP run from one Go binary without Node.js, Python, or a host Java runtime.

External prerequisites remain:

| Platform or workflow | Prerequisites |
|---|---|
| Android | `adb`, device or emulator, UIAutomator2 APKs |
| Android Unicode IME input | Fahis helper APK and temporary input-method activation |
| Apple | macOS, Xcode, WDA, signing where required |
| Physical Apple USB forwarding | Host-installed `iproxy` |
| Tizen | Host-installed Tizen Studio CLI and TV development setup |
| webOS | Host-installed `@webos-tools/cli`, its supported Node.js runtime, development credentials |
| npm installation | Node.js |
| TypeScript SDK | User-provided Node.js toolchain |
| Building helper APKs | Android build toolchain and its Java requirements |

“Zero-token replay” means Fahis makes no LLM calls. It does not restrict the application’s own network traffic.

## 3. User workflow and correctness contract

The primary workflow is:

1. Discover or start a device.
2. Acquire a session.
3. Observe a redacted snapshot.
4. Act through snapshot references or persistent selectors.
5. Add explicit waits and assertions.
6. Export YAML or TypeScript.
7. Validate.
8. Replay locally or through a worker.
9. Review proposed repairs after failures.

Exports are `draft` unless their selectors, secrets, platform coverage, and assertions satisfy static validation. `validated` means statically valid; it does not imply a successful replay or establish that the chosen assertions are sufficient business oracles.

A required test passes only when:

- Every required action succeeds.
- Every required assertion succeeds.
- At least one required assertion executes.
- No required capability or platform coverage is omitted.
- Cleanup does not introduce a new otherwise-unreported infrastructure failure.
- No retry was needed.

A retried pass is `flaky` and exits unsuccessfully.

## 4. Architecture and execution ownership

```text
CLI / MCP / TypeScript client
              |
       Application services
              |
     Sessions and device leases
              |
 Runner / Compiler / Healer
              |
 Observation / Selector / Assertion engine
              |
       Driver interfaces
       /       |        \
 Android     Apple     TV web
 adb/UIA2    WDA       CDP
              |
        macOS worker where remote

Shared: configuration, privacy, artifacts, reports,
downloads, trust, diagnostics, resource scheduling
```

### 4.1 Sessions

A session exclusively owns one automation context on one device.

- Device reads and mutations are serialized.
- Artifact reads may run concurrently.
- Separate processes coordinate through device lease records and operating-system locks.
- Local idle expiration defaults to 15 minutes.
- Active operations renew local leases.
- Remote leases expire after 60 seconds without heartbeat.
- Automation-context changes invalidate references.
- Session close restores temporary IME settings and removes owned forwards.
- Normal cleanup stops only processes and virtual devices started by Fahis.
- Explicit `device stop --force` may stop a selected non-owned virtual device.
- Unexpected termination is handled through next-start recovery records.

Ownership records contain process start identity, device identity, session ID, and resource identity. A reused PID alone never authorizes cleanup.

### 4.2 Interfaces

```go
type Driver interface {
    Capabilities(context.Context) (Capabilities, error)
    Observe(context.Context, ObserveOptions) (RawObservation, error)
    Execute(context.Context, ResolvedAction) (ActionResult, error)
    Screenshot(context.Context) (Image, error)
    Close(context.Context) error
}

type DeviceManager interface {
    Discover(context.Context) ([]Device, error)
    Acquire(context.Context, Target) (Lease, error)
    Start(context.Context, StartOptions) (Device, error)
    Stop(context.Context, DeviceID) error
}

type AppManager interface {
    Install(context.Context, AppArtifact) error
    Launch(context.Context, AppID) error
    Terminate(context.Context, AppID) error
    Reset(context.Context, AppID) error
}
```

Driver methods return typed platform observations and operation results. Drivers do not implement test parsing, Arabic normalization, repair scoring, visual comparison, or report rendering.

The resolved action includes its expected app/context, selected platform handle where available, geometry, and freshness evidence.

### 4.3 Capabilities

Capability values are objects containing:

- `status`: `supported`, `limited`, or `unsupported`.
- `reason`: required for `limited` and `unsupported`.

Initial capability names:

`tree`, `tap`, `long_press`, `fill`, `unicode_input`, `physical_swipe`, `logical_navigation`, `dpad`, `focus`, `screenshot`, `video`, `layout_direction`, `dom`, `app_install`, `app_reset`.

Capabilities describe the actual device, OS, adapter, and application context. A platform name alone cannot establish support.

Unknown capabilities are unsupported. Required capabilities fail preflight with `UNSUPPORTED_CAPABILITY`.

### 4.4 Go packages

| Package | Responsibility |
|---|---|
| `cmd/fahis` | Process entry |
| `internal/cli` | Cobra commands and exit handling |
| `internal/config` | Strict loading and precedence |
| `internal/session` | Leases, serialization, recovery |
| `internal/orchestrator` | Admission and resource scheduling |
| `internal/driver` | Driver interfaces and capability types |
| `internal/driver/android` | adb, UIA2, IME adapter |
| `internal/driver/apple` | WDA, Xcode tools, forwarding |
| `internal/driver/webtv` | Shared CDP and DOM extraction |
| `internal/driver/tizen` | Tizen lifecycle and debug discovery |
| `internal/driver/webos` | webOS lifecycle and debug discovery |
| `internal/distiller` | Tree conversion and pruning |
| `internal/snapshot` | References, paging, lineage, diffs |
| `internal/selector` | Strict matching and cardinality |
| `internal/arabic` | Matching profiles and bidi diagnostics |
| `internal/action` | Canonical actions |
| `internal/assertion` | Predicates and visual comparison |
| `internal/testspec` | YAML and canonical test IR |
| `internal/compiler` | Journal export |
| `internal/runner` | Replay |
| `internal/healer` | Repair evidence and patches |
| `internal/mcp` | Tools, resources, transports |
| `internal/worker` | Worker service and client |
| `internal/doctor` | Checks and Android installer |
| `internal/artifact` | Storage and retention |
| `internal/redact` | Text, logs, tree, image policy |
| `internal/reporter` | JSON, JUnit, HTML |
| `internal/download` | Bounded verified downloads |
| `internal/trust` | Authentication and signatures |
| `internal/i18n` | Arabic and English messages |
| `internal/buildinfo` | Version and dependency data |
| `pkg/client` | Stable public Go client types when released |

Vendor TV packages import `webtv`; `webtv` does not import vendor packages. Imports must remain acyclic. There is no general-purpose `utils` package.

## 5. Versions, locks, and platform drivers

### 5.1 Version policy

Each distributable release includes `drivers.lock.json` with exact:

- Component version and immutable source identity.
- Download/source URL.
- SHA-256 or npm SRI for acquired artifacts.
- Host and device compatibility.
- APK signing-certificate digest where relevant.
- License and redistribution policy.
- Adapter revision and qualification evidence.
- Host-tool version probe and accepted output.
- Android package revision, archive identity, and system-image package ID.

Policies are `redistributable`, `download_by_user`, or `host_installed_only`.

No downloader resolves `latest`, version ranges, floating branches, or unverified redirects at runtime.

Selected integration baselines:

| Component | Selected version or contract |
|---|---|
| MCP protocol | `2025-11-25` |
| `github.com/mark3labs/mcp-go` | `v1.7.0` |
| `appium-uiautomator2-server` | `v10.6.6` |
| `appium-webdriveragent` | `16.16.0`, exact package release |
| `libusbmuxd` / `iproxy` | `2.1.1` |
| Tizen Studio CLI | `6.1`, exact TV Extension build recorded in lock |
| `@webos-tools/cli` | `3.2.6` |
| CDP | Protocol `1.3` compatibility target, method-by-method probing |
| Fahis IME | Protocol `1` |
| Fahis worker | Protocol `1` |
| Test, configuration, snapshot | Schema `1` |

The MCP baseline has an [upstream release](https://github.com/mark3labs/mcp-go/releases/tag/v1.7.0). WDA’s maintained source is the [Appium iOS monorepo](https://github.com/appium/appium-ios); its package version must not be confused with a monorepo tag.

Baseline acquisition MUST verify that the selected artifacts exist and match their stated versions. An unavailable or incompatible baseline is a build-blocking issue resolved through a lock update and decision-log entry, never a silent replacement.

Go toolchain, Cobra, gopsutil, Unicode tables, YAML parser, release tooling, Android SDK archive revisions, and demo toolchains are pinned during Phase 1 bootstrap. A distributable build cannot contain unresolved lock entries. Future-platform lock entries may remain absent until that platform phase starts; absent entries make the platform unavailable.

The MCP library may change through a documented decision if conformance or security tests fail. External tool contracts remain unchanged.

### 5.2 Android and Android TV

Transport:

1. Invoke installed or managed `adb` with argument arrays.
2. Select explicitly using `adb -s SERIAL`.
3. Verify or install the locked UIA2 server and androidTest APKs.
4. Start the locked instrumentation runner.
5. Forward an allocated loopback port to the UIA2 device port, normally `6790`.
6. Use Go HTTP requests against native UIA2 routes.
7. Remove only owned forwards.

There is no Node Appium server and no custom adb wire implementation.

The server is a low-level component, not a complete Appium host driver. Fahis implements and contract-tests required session initialization, route mapping, app lifecycle, gestures, source conversion, Unicode handling, timeouts, and cleanup.

UIA2 source and route behavior are checked against its [upstream repository](https://github.com/appium/appium-uiautomator2-server).

Initial qualification targets:

- Android API 30, 34, 35.
- Android TV API 30, 34.
- x86_64 and arm64 where supported by host virtualization.
- One physical phone.
- One physical Android TV before stable physical-TV support.

Android WebViews are inspected through the accessibility tree in schema version 1. Fahis does not claim automatic WebView DOM access. Sparse Flutter, React Native, or WebView trees produce explicit limitations.

Screenshots prefer `adb exec-out screencap -p`; a qualified UIA2 fallback is reported.

DPAD maps to Android key events:

| Fahis | Android |
|---|---|
| UP/DOWN/LEFT/RIGHT | Corresponding `KEYCODE_DPAD_*` |
| SELECT | `KEYCODE_DPAD_CENTER` |
| BACK | `KEYCODE_BACK` |
| HOME | `KEYCODE_HOME` |

Headless launch:

```text
emulator -avd NAME -no-window -no-audio -no-boot-anim
```

`--headed` omits `-no-window`. Hardware acceleration is never silently disabled.

Managed AVDs use `ANDROID_AVD_HOME=$FAHIS_HOME/android-sdk/avd`. User AVDs remain in their existing locations and are not rewritten.

### 5.3 iOS and tvOS

All Apple operations run on macOS, locally or through a worker.

| Operation | Transport |
|---|---|
| Simulator discovery/lifecycle | `xcrun simctl` |
| Qualified physical-device discovery/install/lifecycle | `xcrun devicectl` |
| Build/start WDA | `xcodebuild` |
| Automation | WDA HTTP, normally port `8100` |
| Physical USB HTTP forwarding | Host-installed `iproxy` |

`iproxy` command-line syntax is adapter-tested for the locked version. Apple TV USB availability varies by hardware; USB forwarding does not establish support for network-only models.

Physical Apple TV qualification must separately establish a reachable WDA endpoint using a documented development-network route and restrictive network policy. If no route is available, physical automation is unsupported on that device. Fahis does not invent a `devicectl` TCP-forward command.

Physical prerequisites include trust, pairing, Developer Mode where applicable, signing identity, team ID, WDA bundle identifier, and reachable automation transport.

Initial simulator qualification:

- Xcode `16.2`.
- iOS `18.2`.
- tvOS `18.2`.

These are reproducible qualification targets, not a promise that a newer WDA or host macOS is compatible. Updating the tuple requires tests and a lock change.

Simulator boot does not open Simulator.app unless `--headed` is set.

tvOS uses WDA’s qualified remote-control endpoints and focus information. `SELECT` and `BACK` map to the qualified select/menu operations. `HOME` and directional operations are advertised individually; unavailable operations fail explicitly. Touch gestures are unsupported when inappropriate.

One physical iPhone and one physical Apple TV must pass hardware suites before their respective physical support is stable.

`iproxy` is an external program with its own license obligations; subprocess use is an architectural boundary, not a legal exemption. The selected release is documented by [libusbmuxd](https://github.com/libimobiledevice/libusbmuxd/releases/tag/2.1.1).

### 5.4 Samsung Tizen

Scope: developer-enabled, debuggable TV web applications.

- Discovery, installation, signing integration, launch, and forwarding use host-installed `sdb` and `tizen`.
- Debug endpoint discovery uses vendor debug-launch output.
- Automation uses typed CDP JSON over WebSocket.
- DOM extraction uses fixed versioned scripts.
- App lifecycle remains on vendor CLIs.
- Proprietary SDK binaries are never bundled.

Initial hardware target: Tizen TV `7.0`. An additional older or newer model is characterized before stable support. Reports include model, firmware, SDK/extension build, and embedded engine.

Debug support and embedded browser behavior must be checked against Samsung’s [application testing documentation](https://developer.samsung.com/smarttv/develop/faq/application-testing.html?device=htv).

### 5.5 LG webOS

Scope: developer-enabled, debuggable TV web applications.

- Use host-installed `@webos-tools/cli` `3.2.6`.
- Use `ares-install`, `ares-launch`, `ares-inspect`, `ares-setup-device`, and qualified vendor tunneling commands.
- Use vendor-managed SSH/development credentials.
- Connect CDP through the inspector tunnel.
- Probe the installed package and actual executables; do not assume an umbrella `ares` executable exists.
- Do not target deprecated `@webosose/ares-cli`.

Initial hardware target: webOS TV `6.0`, with one newer model characterized before stable support.

The setup follows LG’s [application debugging workflow](https://webostv.developer.lge.com/develop/getting-started/app-debugging).

### 5.6 Shared TV web semantics

| Operation | Implementation |
|---|---|
| Arrows | CDP keyDown/keyUp, Arrow keys, codes 37–40 |
| SELECT | Enter, code 13 |
| Tizen BACK | App key event with vendor code 10009 |
| Samsung TV keyboard Done, Cancel | App key event with vendor codes 65376, 65385 |
| webOS BACK | App key event with vendor code 461 |
| HOME/system keys | Unsupported |
| Touch swipe/navigation | Unsupported |
| Focus | DOM active element plus qualified application metadata |

CDP key dispatch is limited to the debugged application. Vendor BACK codes are qualified against the app’s actual event handler; a successful CDP response alone does not prove the app received the expected vendor key.

Fahis does not use pairing-based LAN remote protocols in Phase 5. This is a scope choice, not a claim that such protocols can never be automated.

DOM tests do not cover native overlays, OS exit dialogs, DRM video planes, or other applications.

CDP support is feature-probed. The protocol version string alone is insufficient. Unsupported methods produce capability errors.

Web text filling uses a qualified DOM-editing or CDP insertion path, verifies the resulting value, and reports its input mode. It does not claim native keyboard-event fidelity.

### 5.7 MCP transport

- Default: stdio.
- stdout: protocol only.
- stderr: logs.
- Optional remote transport: Streamable HTTP at `/mcp`.
- Legacy HTTP+SSE is excluded.
- Negotiate only tested protocol versions.
- Non-loopback access requires TLS and bearer authentication.
- Origin and Host validation defend against browser-origin and rebinding attacks.
- Authentication applies to every request, including session resumption and resource access.

Streamable HTTP behavior follows the [MCP transport specification](https://modelcontextprotocol.io/specification/2025-11-25/basic/transports).

## 6. Configuration

Default project configuration: `fahis.config.json`.

Precedence:

1. Explicit CLI flags.
2. Supported `FAHIS_*` environment variables.
3. Project configuration.
4. `$FAHIS_HOME/config.json`.
5. Defaults.

Project discovery searches from the working directory upward to the repository root or filesystem root. An explicit `--config` disables discovery. Relative paths resolve against their containing configuration file.

Unknown fields and invalid combinations fail.

```json
{
  "schemaVersion": 1,
  "language": "ar",
  "targets": {
    "android-dev": {
      "platform": "android",
      "device": "emulator-5554",
      "app": "dev.pinsay.fahis.demo"
    },
    "iphone-ci": {
      "platform": "ios",
      "worker": "mac-ci",
      "device": "SIMULATOR-UUID",
      "app": "dev.pinsay.fahis.demo"
    }
  },
  "workers": {
    "mac-ci": {
      "url": "https://mac-ci.example:7443",
      "caFile": ".fahis/certs/ca.pem",
      "certFile": ".fahis/certs/client.pem",
      "keyFile": ".fahis/certs/client-key.pem"
    }
  },
  "timeouts": {
    "actionMs": 10000,
    "waitMs": 10000,
    "testMs": 120000
  },
  "resources": {
    "workers": "auto",
    "reserveHostMiB": 2048,
    "androidEmulatorMiB": 2560,
    "appleSimulatorMiB": 2048,
    "existingSessionMiB": 256
  },
  "privacy": {
    "sensitiveIds": ["password", "national_id"],
    "sensitiveLabels": [],
    "screenshots": "off",
    "video": false,
    "retentionDays": 7
  },
  "artifactsDir": ".fahis/artifacts",
  "baselinesDir": ".fahis/baselines",
  "allowedApps": ["dev.pinsay.fahis.demo"],
  "allowedSecretEnv": ["FAHIS_DEMO_PASSWORD"]
}
```

Target fields:

| Field | Contract |
|---|---|
| `platform` | Required platform enum |
| `device` | Exact device ID or virtual-device name |
| `avd` | AVD name (letters, digits, `.`, `_`, `-`) instead of `device`; one of `device` or `avd`, not both. Android only. Resolved to the running emulator's serial at each session and run start, so a restarted emulator with a new serial still works. Not with a `worker` (`INVALID_INPUT`). No running emulator: `PREREQUISITE_MISSING`, with the `fahis device start NAME` command |
| `app` | Allowed application ID |
| `worker` | Optional named remote worker |
| `start` | Optional boolean, default false; start named virtual device if absent |
| `apple` | Optional team ID, signing identity, WDA bundle ID |
| `vendorDevice` | Optional preconfigured TV CLI device name |
| `focusClass` | Optional. Tizen targets with `devtools` only (`INVALID_INPUT` otherwise). One CSS class name without the dot (no white space or control characters, at most 128 bytes): the element with this class is the focused one, for web apps that never move the browser's focus |
| `initScript` | Optional. Tizen targets with `devtools` only (`INVALID_INPUT` otherwise). A `.js` file, relative to the config file that names it; a regular, non-empty UTF-8 file of at most 1 MiB, read when a session opens. Runs before the app's scripts only with `launch: true`, which reloads the page; with `launch: false` it does not run and a warning says so |

Secrets never appear as plaintext generated configuration. Version 1 secret values come from explicitly allowed environment names. OS credential-store integration is a later compatible extension, not an undocumented alternate path.

Supported environment variables:

`FAHIS_HOME`, `FAHIS_CONFIG`, `FAHIS_LANG`, `FAHIS_LOG_LEVEL`, `FAHIS_NO_COLOR`.

`FAHIS_HOME` defaults to `~/.fahis`.

Remote secret values are resolved on the worker from the authorized environment-name allowlist. Controllers do not automatically forward their complete environment.

## 7. CLI reference

### 7.1 Global flags

| Flag | Default |
|---|---|
| `--config PATH` | Discovered |
| `--lang ar\|en` | Configuration, otherwise `ar` |
| `--log-level error\|warn\|info\|debug` | `info` |
| `--no-color` | false |
| `--json` | false |
| `--help`, `-h` | Help |
| `--version` | Version |

Machine field names, enum values, and error codes remain English.

Durations use Go syntax. API/YAML durations use integer milliseconds.

`--json` is rejected for stdio MCP. Commands implemented in a later phase return an explicit unavailable-feature diagnostic until delivered.

### 7.2 Commands

| Command | Command-specific flags |
|---|---|
| `fahis init [DIR]` | `--platform VALUE` repeatable, default Android; `--agents claude,cursor,copilot`, default all; `--force`. Also writes the `fahis-*` skills (`.claude/skills/fahis-*/SKILL.md`) and the `fahis` MCP entry in `.mcp.json`, `.cursor/mcp.json` and `.vscode/mcp.json` (only that entry; kept unless `--force`) |
| `fahis target add NAME (--apk FILE \| --app ID) [--platform P] (--device SERIAL \| --avd NAME)` | `--apk FILE` (package becomes the app ID) or `--app ID`; `--platform` default `android`; `--device SERIAL` or `--avd NAME`; `--force` (replace a target of the same name). Adds the target and its app to `allowedApps`; changes nothing else |
| `fahis docs [TOPIC] [--lang ar\|en]` | Prints the embedded docs and agent skills; no topic lists the topics. Built into the binary; no network |
| `fahis doctor` | `--platform VALUE` repeatable; `--device ID`; `--fix`; `--yes`; `--accept-license ID=SHA256` repeatable; `--sdk-root PATH`; `--image PACKAGE`; `--avd NAME`, default `fahis-api-35`; `--offline` |
| `fahis devices` | `--platform VALUE` repeatable; `--worker NAME`; `--all` |
| `fahis device start NAME` | `--platform android\|android-tv\|ios\|tvos` required; `--headed`; `--timeout 120s`; `--worker NAME` |
| `fahis device stop ID` | `--platform android\|android-tv\|ios\|tvos`; `--worker NAME`; `--force` |
| `fahis app install PATH` | `--target NAME` required; `--replace` |
| `fahis app launch APP_ID` | `--target NAME` required |
| `fahis app stop APP_ID` | `--target NAME` required |
| `fahis mcp` | `--transport stdio\|http`, default stdio; `--listen 127.0.0.1:7331`; `--token-file PATH`; `--tls-cert PATH`; `--tls-key PATH`; `--allowed-origin ORIGIN` repeatable; `--target NAME`; `--read-only` |
| `fahis save SESSION_ID` | `--out PATH` required; `--name NAME`; `--format yaml\|typescript`, default YAML; `--overwrite` |
| `fahis validate PATH...` | `--strict=true`; `--promote` (changes `status: draft` to `status: validated` in each draft file with no finding; nothing else in the file changes) |
| `fahis run PATH...` | `--target NAME` repeatable; `--workers auto\|N`; `--headed`; `--timeout 2m`; `--retries 0`; `--report json,junit,html,md`, default `json,junit,html` (prints `report: <path>` for the HTML page; `md` also writes `report.md` and prints `summary: <path>`); `--output .fahis/runs`; `--healing off\|propose`, default propose; `--record-baselines`; `--allow-optional`; `--fail-fast`; `--tag TAG` repeatable |
| `fahis heal propose RUN_ID` | `--out PATH` required |
| `fahis heal apply PATCH` | `--check` |
| `fahis report RUN_ID` | `--format html\|md\|json\|junit`, default HTML; `--out PATH` required; `--open` |
| `fahis worker serve` | `--listen 127.0.0.1:7443`; `--tls-cert PATH`; `--tls-key PATH`; `--client-ca PATH`; `--policy PATH` required; `--max-sessions N`, default 1 |
| `fahis worker check NAME` | `--timeout 10s` |
| `fahis cache list` | None |
| `fahis cache prune` | `--older-than 168h`; `--dry-run` |
| `fahis version` | `--dependencies` |
| `fahis completion SHELL` | `bash`, `zsh`, `fish`, `powershell` |

Boolean flags default false unless stated otherwise.

Rules:

- `--target` names a configuration entry. Ambiguous device selection fails.
- Repeated `--target` runs every compatible selected test on each target.
- Without `--target`, one configured compatible target must exist; ambiguity fails.
- Input test files are expanded and sorted deterministically.
- Repeated `--tag` means logical OR.
- `--fail-fast` stops new admission; active tests finish cleanup.
- `--allow-optional` permits unsupported optional steps to skip. Without it, unsupported optional steps fail preflight.
- `init --force` replaces generated Fahis files, the `fahis-*` skills, the `fahis` MCP entry and marked sections only. Without `--force` an existing `fahis` MCP entry is kept. It never overwrites unrelated agent instructions or other MCP entries.
- `save` reads a persisted redacted journal.
- `validate --strict=false` permits drafts but still checks syntax and semantics.
- `run` accepts only statically validated YAML. It does not execute TypeScript files.
- `--timeout` is the per-test deadline; cleanup has a separate budget.
- Retries restart the whole test with declared setup.
- `--record-baselines` records candidates, never approved baselines, and never converts a mismatch into a pass.
- `cache prune` never deletes approved baselines, active-session data, or immutable run records. Artifact expiration may leave a report entry saying the artifact expired.

Application installation inspects package metadata before transfer:

- APK binary manifest.
- `.ipa`/`.app` `Info.plist`.
- Tizen `.wgt` `config.xml`.
- webOS `.ipk` package control metadata.

For webOS, preinstallation identity comes from IPK control metadata rather than an assumption that `appinfo.json` is directly available in an uncompressed archive.

Package identity must match `allowedApps`. Nested archives are bounded and safely decoded.

### 7.3 Exit codes

| Code | Meaning |
|---|---|
| 0 | Successful command or all required tests passed |
| 1 | Test failure, flaky result, missing baseline, incomplete coverage |
| 2 | Invalid input/configuration/schema |
| 3 | Missing prerequisite or unsupported capability |
| 4 | Device/worker/transport/infrastructure failure |
| 5 | Security policy or license refusal |
| 130 | Cancellation |

Aggregate precedence: cancellation, security, invalid input, infrastructure, prerequisites, test failure, success. Reports retain all individual outcomes.

## 8. Observations, references, and diffs

### 8.1 Snapshot

```json
{
  "schemaVersion": 1,
  "sessionId": "sess_01",
  "snapshotId": "snap_0042",
  "sequence": 42,
  "capturedAt": "2026-12-03T10:00:00Z",
  "platform": "android",
  "appId": "dev.pinsay.fahis.demo",
  "context": "native",
  "viewport": {
    "width": 1080,
    "height": 2400,
    "unit": "px",
    "rotation": 0,
    "insets": [0, 72, 0, 96]
  },
  "locale": "ar-SA",
  "layoutDirection": "rtl",
  "complete": true,
  "nextCursor": null,
  "warnings": [],
  "elements": [
    {
      "ref": "snap_0042:1",
      "key": "k_b726",
      "role": "button",
      "name": "تسجيل الدخول",
      "text": "تسجيل الدخول",
      "resourceId": "dev.pinsay.fahis.demo:id/login",
      "bounds": [80, 1400, 1000, 1520],
      "enabled": true,
      "visible": true,
      "focusable": true,
      "focused": false,
      "layoutDirection": "rtl",
      "directionSource": "platform",
      "sensitive": false,
      "actions": ["tap"]
    }
  ]
}
```

Bounds are `[left, top, right, bottom]` in screenshot pixels, with exclusive right/bottom edges. Insets use left/top/right/bottom order. Drivers explicitly convert native points, densities, rotations, and CSS coordinates.

Snapshot dimensions refer to the screenshot coordinate space. Driver actions convert back to platform coordinates.

`appCrash` (optional string, at most 512 bytes) is set by Android when the app under test's process ended or was replaced since the driver last saw it; it holds the process ids and the exception class only, never the exception message. It is not part of the snapshot id. `appProcessChanged` (optional boolean, omitted when false) is set with `appCrash` when Android's crash log was read and records no crash of the ended process (the app or Android ended it, e.g. an app that restarts itself); messages then say the app's process changed instead of that it crashed. It is not part of the snapshot id.

Unknown direction is `unknown`. Unsupported optional metadata is omitted. Unknown booleans are omitted except mandatory fields established by adapter policy.

Roles use:

`button`, `input`, `text`, `heading`, `link`, `checkbox`, `radio`, `switch`, `image`, `list`, `list_item`, `scroll_container`, `container`, `unknown`.

Platform roles remain internal evidence unless exposed in a later schema.

### 8.2 Distillation

Keep:

- Actionable/editable/focusable nodes.
- Meaningful visible text.
- Selected, checked, focused, and validation state.
- Labels, headings, errors, live-region messages.
- Ancestors needed for relationships, clipping, containers, or scrolling.
- Required geometry and direction evidence.

Prune empty irrelevant wrappers and platform bookkeeping.

Retained parent keys must point to retained ancestors. Pruning cannot leave dangling `parentKey` values.

Offscreen pruning and inaccessible surfaces are reported as warnings. `complete:true` means the distilled captured observation has been completely delivered, not that every pixel or offscreen application element is inspectable. On TV web a node that does not show does not hide its descendants (CSS): each DOM node is judged by itself, after ancestors that clip it away. Such a node with retained descendants stays as a container with `visible:false` and no text.

Absence assertions apply to the complete driver-observable current context. Missing accessibility coverage remains a stated limitation.

Text is never silently shortened. A truncated field sets `truncated:true`. Full values remain available transiently for trusted local matching where the driver exposed them.

Defaults:

- At most 200 elements per page.
- At most 64 KiB serialized snapshot payload per page.
- Long fields are UTF-8 safely truncated to fit with explicit metadata.
- Paging reads an immutable capture.
- Cursor tokens are opaque, session-bound, snapshot-bound, and expire with retained snapshot data.

Partial pages set `complete:false` and `nextCursor`. Agents cannot infer absence from a page.

Raw input bounds default to 8 MiB and 50,000 nodes. Exceeding parser limits fails observation; the runner must not evaluate absence against silently truncated raw input.

### 8.3 References

- A `ref` belongs to one session and snapshot.
- Numeric suffixes are display indices.
- Every accepted mutation invalidates all existing actionable references, even when its outcome is uncertain.
- App/window/context changes invalidate references.
- New observations mint new references.
- A reference action performs fresh preflight checks of app/context, selected-node identity, relevant state, and geometry.
- Drift returns `STALE_REFERENCE`.
- Fuzzy matching never repairs a reference.
- Driver-native handles are preferred.
- Coordinate fallback requires fresh bounds and is recorded.
- Capture and dispatch timestamps are recorded.

Observation and action cannot be atomic on arbitrary applications. Fahis explicitly acknowledges the race between preflight and dispatch.

### 8.4 Diff identity and reconstruction

`key` tracks conservative identity within snapshot lineage. It is not an actionable locator.

Correspondence priority:

1. Unique platform identifier in stable context.
2. Unique accessibility identifier with compatible role/ancestry.
3. Unique structural identity.
4. Conservative role/text/context/geometry correspondence.

Ambiguity becomes deletion plus addition.

Non-reset diff:

```json
{
  "baseSnapshotId": "snap_0042",
  "snapshotId": "snap_0043",
  "reset": false,
  "metadata": {
    "schemaVersion": 1,
    "sessionId": "sess_01",
    "sequence": 43,
    "capturedAt": "2026-12-03T10:00:01Z",
    "platform": "android",
    "appId": "dev.pinsay.fahis.demo",
    "context": "native",
    "viewport": {
      "width": 1080,
      "height": 2400,
      "unit": "px",
      "rotation": 0,
      "insets": [0, 72, 0, 96]
    },
    "locale": "ar-SA",
    "layoutDirection": "rtl",
    "warnings": []
  },
  "added": [],
  "updated": [],
  "removed": [],
  "unchangedRefs": {
    "k_b726": "snap_0043:1"
  },
  "order": ["k_b726"],
  "complete": true
}
```

`metadata` is a full replacement of non-element snapshot metadata. `order` contains every current element key in snapshot order.

`updated` entries contain `{key, element}` and replace the entire prior element. Changes compare semantic element content excluding `ref`.

`unchangedRefs` supplies a fresh reference for **every** retained unchanged element, including non-actionable nodes. Thus no reconstructed element retains an old reference.

Reconstruction:

1. Remove deleted keys.
2. Replace updated elements.
3. Add new elements.
4. Replace references from `unchangedRefs`.
5. Order using `order`.
6. Replace metadata.
7. Set `snapshotId`, `complete:true`, and `nextCursor:null`.

Tests MUST prove exact reconstruction.

Reset response:

```json
{"reset": true, "snapshot": {}}
```

The snapshot value follows the full Snapshot schema.

Reset is required when:

- Base is missing, partial, or from another context.
- Current snapshot requires paging.
- App/window/context changed.
- Matching cannot be represented safely.
- Diff exceeds the response limit or is no smaller than a full response.

Retain the latest 32 immutable captures per active session, subject to bounded memory. Eviction triggers reset, never an incorrect diff.

## 9. Selectors, actions, and predicates

### 9.1 Selectors

Selector fields combine with logical AND:

`resourceId`, `resourceIdRegex`, `accessibilityId`, `accessibilityIdRegex`, `role`, `text`, `name`, `within`, `state`.

`resourceIdRegex` and `accessibilityIdRegex` are RE2 patterns of 1–1024 bytes, anchored as a full match (`^(?:pattern)$`), always exact (no profile). They MUST NOT appear together with `resourceId` / `accessibilityId` respectively in one selector or `within` atom.

`within` contains one nonrecursive ancestor selector.

Text/name values contain exactly one of `value` (equals), `contains` (substring, nonempty) or `regex` (RE2, anchored full match, 1–1024 bytes, compiled at validation), plus an optional `match`. Profiles are `ar`, `exact`, `nfc`, `ar-search`, `ar-legacy`; the default is `ar` (section 13.1). An omitted `match` is resolved, in order, from `defaults.match` of the test file, the project's `textMatch` in `fahis.config.json`, then `ar`; MCP resolves it from `textMatch`, then `ar`. For `regex`, the subject and the pattern's literal text are normalized by the profile without the digit step (digits are never folded in a regular expression).

Every check records the profile it used (`match`). When a text or name constraint finds no element, the failure carries up to three nearest elements (rune edit distance within 40 % of the expected length, nonsensitive elements only), each with the explanation of section 13.1.

Actions requiring a subject require exactly one result:

- Zero: `ELEMENT_NOT_FOUND`.
- Multiple: `AMBIGUOUS_SELECTOR`.

Bounds and order are evidence, never implicit tie-breakers.

A selector must contain at least one identity or role constraint; `within` or state alone is insufficient.

### 9.2 Actions

| Operation | Required | Optional/defaults |
|---|---|---|
| `tap` | target | — |
| `long_press` | target | `durationMs:600`, range 100–5000 |
| `fill` | target; exactly one of text/secretEnv | `replace:true`; `inputMode:auto` |
| `swipe` | physical direction | target; `distance:0.6`, range 0.1–0.9; `durationMs:300`, range 50–5000 |
| `navigate` | next/back; container target | forwardSwipe left/right |
| `press_dpad` | key | `repeat:1`, range 1–20 |
| `launch` | appId | `clearState:false`; `permissions` (below); `arguments` (below) |
| `terminate` | appId | — |
| `open_link` | `url`, appId | `url` ≤ 2048 bytes, has a scheme, no whitespace or control characters; schemes `file`, `content`, `javascript`, `intent`, `data` refused; YAML `appId` defaults to `$app`, MCP requires it |
| `press_key` | `key`: `enter`, `back`, `home`, `backspace`, `tab`, `search` | `repeat:1`, range 1–20 |
| `hide_keyboard` | none | |
| `erase_text` | target | `chars` 1–1000; without it the field is cleared |
| `clear_state` | appId | YAML `appId` defaults to `$app` |
| `add_media` | `files`: 1–10 paths | each ≤ 50 MiB; extensions jpg, jpeg, png, gif, webp, mp4, mov; confined to the test file's folder (YAML) or the project folder (MCP) |
| `wait` | predicate | timeout/poll/stability |
| `assert` | predicate | — |

`navigate` uses the same distance/duration defaults as swipe; those fields are not configurable in schema 1.

`fill` modes: `auto`, `set_text`, `ime`. `ime` specifically requires the Android IME capability; non-Android platforms reject it.

All mutation app IDs must be allowed by policy.

New actions and capabilities:

- `open_link` needs `deep_link`; `press_key` and `hide_keyboard` need `key_press`; `add_media` needs `media_push`; `erase_text` needs `fill`; `clear_state` and `launch` with `clearState` need `app_reset`; `launch` with `permissions` needs `permissions`.
- `launch.permissions` maps `location`, `camera`, `microphone`, `photos`, `notifications`, `contacts`, `calendar` to `allow`, `deny` or `unset` (back to never asked, so the app can ask again). Android: `pm grant` / `pm revoke` of the mapped runtime permissions, and for `unset` `pm revoke` then `pm clear-permission-flags <pkg> <perm> user-set user-fixed` (notifications only from API 33); a permission the app does not request is ignored with a warning. iOS simulators: `simctl privacy grant|revoke|reset` (notifications unsupported).
- `clear_state` and `clearState` clear data with `pm clear` on Android and by reinstalling the installed bundle on iOS simulators (keychain items stay); tvOS returns `UNSUPPORTED_CAPABILITY` (section 11.1).
- `launch` `arguments`: 1 to 32 entries; key `[A-Za-z_][A-Za-z0-9_.]*` (at most 128 bytes); value a string (UTF-8, at most 4096 bytes, no control characters), an integer (int64), a boolean, or a secret (`{secretEnv}` in an action, `{secret: name}` in a test file; needs `allowedSecretEnv`). Android: intent extras (`--es`, `--ei` within int32 else `--el`, `--ez`) on the launcher activity started with `am start -W -S` (a running app is stopped first). Apple simulators: `simctl launch --terminate-running-process` with `-key value` arguments. No activity name; not available in `setup`. Values are never logged or recorded. The schemas cannot express the 4096-**byte** limit (their `maxLength` counts characters) or, for JSON, the 64-bit integer range and the integer spelling (no fraction or exponent): those are checked at run time.
- `press_key` on iOS simulators supports `home`, `enter`, `backspace`, `tab`; `back` and `search` return `UNSUPPORTED_CAPABILITY`.
- `erase_text` with `chars` taps the field, moves to the end, and deletes that many characters; without `chars` it clears the element.

`swipe` MAY carry `until` and `maxSwipes` in YAML tests only (MCP refuses `until`):

- `until` is `{selector, fully}`; `fully` defaults to true; `maxSwipes` defaults to 10, range 1–50, and requires `until`.
- The swiped surface is the nearest ancestor of the `target` with role `scroll_container`, else the target itself; without a target, the viewport. It is resolved on the first observation and found again by key before each swipe (gone: `ELEMENT_NOT_FOUND`, "swipe surface left the screen").
- Before the first swipe and after each swipe a fresh observation is checked: the `until` selector resolves to one visible element and, with `fully`, its bounds lie inside the viewport. Satisfied: the step passes and records `swipes: n`.
- After a swipe, an observation whose digest (key and bounds of every element) equals the previous one means the end of the list: `ELEMENT_NOT_FOUND`, "reached the end after n swipes". After `maxSwipes`: `ELEMENT_NOT_FOUND`, "not visible after n swipes". Failures carry the nearest elements to the `until` selector.

### 9.3 Predicates

| Kind | Fields and semantics |
|---|---|
| `exists` | At least one selector result |
| `absent` | Zero results |
| `count` | Nonnegative integer `expected`; any cardinality |
| `visible`, `enabled`, `focused` | Unique subject; named state is true |
| `text` | Unique subject; exactly one of `expected` (equals), `contains`, `regex`; optional `match`; optional `negate` (satisfied when the text does not match; the subject must still exist) |
| `layout_direction` | Unique subject; expected ltr/rtl |
| `within_bounds` | Unique subject/container; optional tolerancePx |
| `relation` | Unique subject/other; left_of/right_of/above/below/aligned_start |
| `no_overflow` | Unique DOM subject; client/scroll measurement |
| `no_bidi_controls` | Unique subject; inspect original text |
| `visual_match` | Unique subject; baseline; optional maxDiffRatio |
| `digits` | `expected` `arabic_indic` or `latin`; optional `selector` (the unique subject and its descendants; omitted: the whole observation); optional `except` of up to 20 TextMatch items |

`aligned_start` requires explicit direction. `tolerancePx` defaults to 0.

`digits` checks the full text and full name of every nonsensitive element in scope whose package is an allowed application (an element with no package information counts). `arabic_indic` forbids U+0030–U+0039 and U+06F0–U+06F9; `latin` forbids U+0660–U+0669 and U+06F0–U+06F9. An element whose text or name matches an `except` item (each with its own mode and profile) is skipped. The check is satisfied when no element offends; otherwise its `detail` lists up to five offending elements (resource ID or role, the text, the digit as `U+XXXX NAME` and its position) and the count of the rest. No profile folding applies. System UI of other packages (status bar, clock, battery) is never checked.

Geometric relations:

- `left_of`: subject right ≤ other left + tolerance.
- `right_of`: subject left ≥ other right − tolerance.
- `above`: subject bottom ≤ other top + tolerance.
- `below`: subject top ≥ other bottom − tolerance.
- `aligned_start`: absolute difference of left edges in LTR, right edges in RTL, ≤ tolerance.
- `within_bounds`: every subject edge lies inside the container expanded by tolerance.

Unknown required metadata yields `UNSUPPORTED_CAPABILITY`, not a false assertion.

`no_overflow` checks DOM scroll dimensions against client dimensions with tolerance. It does not prove glyph correctness and is unsupported on native drivers.

## 10. MCP JSON schemas

### 10.1 Schema construction

Schemas use JSON Schema Draft 2020-12. Optional fields are omitted rather than null unless explicitly nullable.

The shared definitions below are normative. Tool tables in section 10.3 identify input and successful data schemas. Each tool embeds these `$defs`.

The schema generator:

1. Emits the definitions below.
2. Specializes `Action` and `Predicate` into closed `oneOf` branches using the exact field matrix in sections 9.2–9.3.
3. Rejects irrelevant fields in each branch.
4. Applies required fields and bounds shown below.
5. Emits the tool input and result envelope schemas.

The generated JSON files are committed and checked against this contract. Runtime validation does not rely on prose-only permissive schemas.

```json
{
  "$defs": {
    "Id": {"type":"string","minLength":1,"maxLength":256},
    "Platform": {"enum":["android","android-tv","ios","tvos","tizen","webos"]},
    "Match": {"enum":["ar","exact","nfc","ar-search","ar-legacy"]},
    "TextMatch": {
      "type":"object","additionalProperties":false,
      "oneOf":[{"required":["value"]},{"required":["contains"]},{"required":["regex"]}],
      "properties":{
        "value":{"type":"string","maxLength":65536},
        "contains":{"type":"string","minLength":1},
        "regex":{"type":"string","minLength":1,"maxLength":1024},
        "match":{"$ref":"#/$defs/Match"}
      }
    },
    "SelectorAtom": {
      "type":"object","additionalProperties":false,"minProperties":1,
      "properties":{
        "resourceId":{"type":"string","minLength":1},
        "resourceIdRegex":{"type":"string","minLength":1,"maxLength":1024},
        "accessibilityId":{"type":"string","minLength":1},
        "accessibilityIdRegex":{"type":"string","minLength":1,"maxLength":1024},
        "role":{"type":"string","minLength":1},
        "text":{"$ref":"#/$defs/TextMatch"},
        "name":{"$ref":"#/$defs/TextMatch"},
        "label":{"$ref":"#/$defs/TextMatch"}
      }
    },
    "Selector": {
      "type":"object","additionalProperties":false,
      "anyOf":[
        {"required":["resourceId"]},{"required":["resourceIdRegex"]},
        {"required":["accessibilityId"]},{"required":["accessibilityIdRegex"]},
        {"required":["role"]},{"required":["text"]},{"required":["name"]},{"required":["label"]}
      ],
      "properties":{
        "resourceId":{"type":"string","minLength":1},
        "resourceIdRegex":{"type":"string","minLength":1,"maxLength":1024},
        "accessibilityId":{"type":"string","minLength":1},
        "accessibilityIdRegex":{"type":"string","minLength":1,"maxLength":1024},
        "role":{"type":"string","minLength":1},
        "text":{"$ref":"#/$defs/TextMatch"},
        "name":{"$ref":"#/$defs/TextMatch"},
        "label":{"$ref":"#/$defs/TextMatch"},
        "within":{"$ref":"#/$defs/SelectorAtom"},
        "state":{
          "type":"object","additionalProperties":false,"minProperties":1,
          "properties":{
            "enabled":{"type":"boolean"},"visible":{"type":"boolean"},
            "focused":{"type":"boolean"},"checked":{"type":"boolean"},
            "selected":{"type":"boolean"}
          }
        }
      }
    },
    "Target": {
      "oneOf":[
        {
          "type":"object","additionalProperties":false,"required":["ref"],
          "properties":{"ref":{"$ref":"#/$defs/Id"}}
        },
        {
          "type":"object","additionalProperties":false,"required":["selector"],
          "properties":{"selector":{"$ref":"#/$defs/Selector"}}
        }
      ]
    },
    "Predicate": {
      "type":"object","additionalProperties":false,
      "required":["kind"],
      "properties":{
        "kind":{"enum":["exists","absent","count","visible","enabled","focused","text","layout_direction","within_bounds","relation","no_overflow","no_bidi_controls","visual_match","digits"]},
        "selector":{"$ref":"#/$defs/Selector"},
        "expected":{"type":["string","integer"],"minimum":0},
        "contains":{"type":"string","minLength":1},
        "regex":{"type":"string","minLength":1,"maxLength":1024},
        "negate":{"type":"boolean"},
        "match":{"$ref":"#/$defs/Match"},
        "other":{"$ref":"#/$defs/Selector"},
        "relation":{"enum":["left_of","right_of","above","below","aligned_start"]},
        "direction":{"enum":["ltr","rtl"]},
        "tolerancePx":{"type":"number","minimum":0,"maximum":100},
        "baseline":{"type":"string","minLength":1,"maxLength":256},
        "maxDiffRatio":{"type":"number","minimum":0,"maximum":1},
        "except":{"type":"array","maxItems":20,"items":{"$ref":"#/$defs/TextMatch"}}
      }
    },
    "Action": {
      "type":"object","additionalProperties":false,"required":["op"],
      "properties":{
        "op":{"enum":["tap","long_press","fill","swipe","navigate","press_dpad","launch","terminate","wait","assert","open_link","press_key","hide_keyboard","erase_text","clear_state","add_media"]},
        "target":{"$ref":"#/$defs/Target"},
        "text":{"type":"string","maxLength":65536,"description":"The text fill enters in the field. Give either text or secretEnv, not both; use secretEnv for a password or another secret."},
        "secretEnv":{"type":"string","pattern":"^[A-Za-z_][A-Za-z0-9_]*$"},
        "replace":{"type":"boolean"},
        "inputMode":{"enum":["auto","set_text","ime"]},
        "durationMs":{"type":"integer","minimum":50,"maximum":5000},
        "distance":{"type":"number","minimum":0.1,"maximum":0.9},
        "direction":{"enum":["left","right","up","down","next","back"]},
        "forwardSwipe":{"enum":["left","right"]},
        "key":{"enum":["UP","DOWN","LEFT","RIGHT","SELECT","BACK","HOME","RED","GREEN","YELLOW","BLUE","MEDIA_PLAY","MEDIA_PAUSE","MEDIA_PLAY_PAUSE","MEDIA_STOP","MEDIA_FAST_FORWARD","MEDIA_REWIND","MEDIA_NEXT","MEDIA_PREVIOUS","IME_DONE","IME_CANCEL","enter","back","home","backspace","tab","search"]},
        "repeat":{"type":"integer","minimum":1,"maximum":20},
        "appId":{"type":"string","minLength":1},
        "predicate":{"$ref":"#/$defs/Predicate"},
        "timeoutMs":{"type":"integer","minimum":0,"maximum":120000},
        "pollMs":{"type":"integer","minimum":50,"maximum":5000},
        "stableForMs":{"type":"integer","minimum":0,"maximum":30000},
        "url":{"type":"string","minLength":1,"maxLength":2048},
        "chars":{"type":"integer","minimum":1,"maximum":1000},
        "files":{"type":"array","minItems":1,"maxItems":10,"items":{"type":"string","minLength":1}},
        "permissions":{
          "type":"object","additionalProperties":false,"minProperties":1,
          "properties":{
            "location":{"enum":["allow","deny","unset"]},"camera":{"enum":["allow","deny","unset"]},
            "microphone":{"enum":["allow","deny","unset"]},"photos":{"enum":["allow","deny","unset"]},
            "notifications":{"enum":["allow","deny","unset"]},"contacts":{"enum":["allow","deny","unset"]},
            "calendar":{"enum":["allow","deny","unset"]}
          }
        },
        "clearState":{"type":"boolean"},
        "arguments":{
          "type":"object","minProperties":1,"maxProperties":32,
          "propertyNames":{"pattern":"^[A-Za-z_][A-Za-z0-9_.]{0,127}$"},
          "additionalProperties":{"oneOf":[
            {"type":"string","maxLength":4096,"pattern":"^[^\\x00-\\x1F\\x7F]*$"},
            {"type":"integer"},
            {"type":"boolean"},
            {"type":"object","additionalProperties":false,"required":["secretEnv"],
             "properties":{"secretEnv":{"type":"string","pattern":"^[A-Za-z_][A-Za-z0-9_]*$"}}}
          ]}
        }
      }
    },
    "Bounds": {
      "type":"array","items":{"type":"number"},"minItems":4,"maxItems":4
    },
    "Viewport": {
      "type":"object","additionalProperties":false,
      "required":["width","height","unit","rotation","insets"],
      "properties":{
        "width":{"type":"number","exclusiveMinimum":0},
        "height":{"type":"number","exclusiveMinimum":0},
        "unit":{"const":"px"},
        "rotation":{"enum":[0,90,180,270]},
        "insets":{
          "type":"array","items":{"type":"number","minimum":0},
          "minItems":4,"maxItems":4
        }
      }
    },
    "Element": {
      "type":"object","additionalProperties":false,
      "required":["ref","key","role","bounds","enabled","visible","sensitive","actions"],
      "properties":{
        "ref":{"$ref":"#/$defs/Id"},
        "key":{"$ref":"#/$defs/Id"},
        "role":{"enum":["button","input","text","heading","link","checkbox","radio","switch","image","list","list_item","scroll_container","container","unknown"]},
        "name":{"type":"string"},"text":{"type":"string"},
        "resourceId":{"type":"string"},"accessibilityId":{"type":"string"},
        "bounds":{"$ref":"#/$defs/Bounds"},
        "enabled":{"type":"boolean"},"visible":{"type":"boolean"},
        "focusable":{"type":"boolean"},"focused":{"type":"boolean"},
        "checked":{"type":"boolean"},"selected":{"type":"boolean"},
        "layoutDirection":{"enum":["ltr","rtl","unknown"]},
        "directionSource":{"enum":["platform","dom","explicit","unknown"]},
        "sensitive":{"type":"boolean"},
        "hasBidiControls":{"type":"boolean"},
        "mixedScript":{"type":"boolean"},
        "parentKey":{"$ref":"#/$defs/Id"},
        "truncated":{"type":"boolean"},
        "actions":{
          "type":"array","uniqueItems":true,
          "items":{"enum":["tap","long_press","fill","swipe","navigate"]}
        }
      }
    },
    "Metadata": {
      "type":"object","additionalProperties":false,
      "required":["schemaVersion","sessionId","sequence","capturedAt","platform","appId","context","viewport","locale","layoutDirection","warnings"],
      "properties":{
        "schemaVersion":{"const":1},
        "sessionId":{"$ref":"#/$defs/Id"},
        "sequence":{"type":"integer","minimum":1},
        "capturedAt":{"type":"string","format":"date-time"},
        "platform":{"$ref":"#/$defs/Platform"},
        "appId":{"type":"string"},
        "context":{"enum":["native","web"]},
        "viewport":{"$ref":"#/$defs/Viewport"},
        "locale":{"type":"string"},
        "layoutDirection":{"enum":["ltr","rtl","unknown"]},
        "warnings":{"type":"array","items":{"type":"string"}},
        "appCrash":{"type":"string","maxLength":512},
        "appProcessChanged":{"type":"boolean"}
      }
    },
    "Snapshot": {
      "allOf":[
        {"$ref":"#/$defs/SnapshotMetadata"},
        {
          "type":"object",
          "required":["snapshotId","complete","nextCursor","elements"],
          "properties":{
            "snapshotId":{"$ref":"#/$defs/Id"},
            "complete":{"type":"boolean"},
            "nextCursor":{"type":["string","null"]},
            "elements":{"type":"array","items":{"$ref":"#/$defs/Element"}}
          }
        }
      ],
      "unevaluatedProperties":false
    },
    "SnapshotMetadata": {
      "type":"object",
      "required":["schemaVersion","sessionId","sequence","capturedAt","platform","appId","context","viewport","locale","layoutDirection","warnings"],
      "properties":{
        "schemaVersion":{"const":1},
        "sessionId":{"$ref":"#/$defs/Id"},
        "sequence":{"type":"integer","minimum":1},
        "capturedAt":{"type":"string","format":"date-time"},
        "platform":{"$ref":"#/$defs/Platform"},
        "appId":{"type":"string"},
        "context":{"enum":["native","web"]},
        "viewport":{"$ref":"#/$defs/Viewport"},
        "locale":{"type":"string"},
        "layoutDirection":{"enum":["ltr","rtl","unknown"]},
        "warnings":{"type":"array","items":{"type":"string"}},
        "appCrash":{"type":"string","maxLength":512},
        "appProcessChanged":{"type":"boolean"}
      }
    },
    "Diff": {
      "oneOf":[
        {
          "type":"object","additionalProperties":false,
          "required":["reset","snapshot"],
          "properties":{
            "reset":{"const":true},
            "snapshot":{"$ref":"#/$defs/Snapshot"}
          }
        },
        {
          "type":"object","additionalProperties":false,
          "required":["baseSnapshotId","snapshotId","reset","metadata","added","updated","removed","unchangedRefs","order","complete"],
          "properties":{
            "baseSnapshotId":{"$ref":"#/$defs/Id"},
            "snapshotId":{"$ref":"#/$defs/Id"},
            "reset":{"const":false},
            "metadata":{"$ref":"#/$defs/Metadata"},
            "added":{"type":"array","items":{"$ref":"#/$defs/Element"}},
            "updated":{
              "type":"array",
              "items":{
                "type":"object","additionalProperties":false,
                "required":["key","element"],
                "properties":{
                  "key":{"$ref":"#/$defs/Id"},
                  "element":{"$ref":"#/$defs/Element"}
                }
              }
            },
            "removed":{"type":"array","uniqueItems":true,"items":{"$ref":"#/$defs/Id"}},
            "unchangedRefs":{"type":"object","additionalProperties":{"$ref":"#/$defs/Id"}},
            "order":{"type":"array","uniqueItems":true,"items":{"$ref":"#/$defs/Id"}},
            "complete":{"const":true}
          }
        }
      ]
    },
    "Check": {
      "type":"object","additionalProperties":false,
      "required":["passed","kind","message"],
      "properties":{
        "passed":{"type":"boolean"},
        "kind":{"type":"string"},
        "message":{"type":"string"},
        "observed":{"type":["string","number","boolean","null"]},
        "match":{"type":"string"},
        "detail":{"type":"string"}
      }
    },
    "Artifact": {
      "type":"object","additionalProperties":false,
      "required":["artifactId","mimeType","sha256","size"],
      "properties":{
        "artifactId":{"$ref":"#/$defs/Id"},
        "mimeType":{"type":"string"},
        "sha256":{"type":"string","pattern":"^[a-f0-9]{64}$"},
        "size":{"type":"integer","minimum":0}
      }
    },
    "Capabilities": {
      "type":"object",
      "additionalProperties":{
        "type":"object","additionalProperties":false,
        "required":["status"],
        "properties":{
          "status":{"enum":["supported","limited","unsupported"]},
          "reason":{"type":"string"}
        }
      }
    }
  }
}
```

Additional semantic validation enforces nonnegative/increasing bounds, unique keys/refs, cursor consistency, valid diff partitions, capability reasons, byte limits, and secret policy.

JSON Schema string limits count characters; input handling additionally enforces the 64 KiB UTF-8 fill payload limit.

### 10.2 Result envelope

Every successful tool result:

```json
{
  "type":"object",
  "additionalProperties":false,
  "required":["ok","data"],
  "properties":{
    "ok":{"const":true},
    "data":{}
  }
}
```

Replace `data` with the corresponding successful schema.

Every failure:

```json
{
  "type":"object",
  "additionalProperties":false,
  "required":["ok","error"],
  "properties":{
    "ok":{"const":false},
    "error":{
      "type":"object","additionalProperties":false,
      "required":["code","message","retryable","outcome"],
      "properties":{
        "code":{"type":"string"},
        "message":{"type":"string"},
        "retryable":{"type":"boolean"},
        "outcome":{"enum":["not_started","failed","unknown"]},
        "snapshotId":{"type":"string"},
        "failedIndex":{"type":"integer","minimum":0},
        "completedCount":{"type":"integer","minimum":0}
      }
    }
  }
}
```

Each advertised output schema is the union of its success and failure envelopes.

`structuredContent` contains the envelope. A text content block contains the same compact JSON for compatibility. Tool execution failures set `isError:true`. Malformed JSON-RPC or unknown methods use protocol-level errors.

### 10.3 Tools

The following descriptors are JSON schemas. Each `output` is the successful `data` schema.

```json
[
  {
    "name":"start_session",
    "input":{
      "type":"object","additionalProperties":false,
      "required":["requestId","target"],
      "properties":{
        "requestId":{"$ref":"#/$defs/Id"},
        "target":{"type":"string","minLength":1},
        "headed":{"type":"boolean","default":false},
        "launch":{"type":"boolean","default":true},
        "locale":{"type":"string","pattern":"^[A-Za-z]{2,3}(-[A-Za-z0-9]{2,8})*$","description":"App language for this test (BCP-47, e.g. ar, ar-SA, en). Set after clear_data and before launch. Android 13+ and iOS."}
      }
    },
    "output":{
      "type":"object","additionalProperties":false,
      "required":["sessionId","capabilities","snapshot"],
      "properties":{
        "sessionId":{"$ref":"#/$defs/Id"},
        "capabilities":{"$ref":"#/$defs/Capabilities"},
        "snapshot":{"$ref":"#/$defs/Snapshot"}
      }
    }
  },
  {
    "name":"get_screen",
    "input":{
      "type":"object","additionalProperties":false,
      "required":["sessionId"],
      "properties":{
        "sessionId":{"$ref":"#/$defs/Id"},
        "requestId":{"$ref":"#/$defs/Id","description":"Optional and ignored: the tool runs again on every call."},
        "cursor":{"type":"string"},
        "maxElements":{"type":"integer","minimum":1,"maximum":200,"default":200}
      }
    },
    "output":{"$ref":"#/$defs/Snapshot"}
  },
  {
    "name":"get_screen_diff",
    "input":{
      "type":"object","additionalProperties":false,
      "required":["sessionId","baseSnapshotId"],
      "properties":{
        "sessionId":{"$ref":"#/$defs/Id"},
        "requestId":{"$ref":"#/$defs/Id","description":"Optional and ignored: the tool runs again on every call."},
        "baseSnapshotId":{"$ref":"#/$defs/Id"}
      }
    },
    "output":{"$ref":"#/$defs/Diff"}
  },
  {
    "name":"execute_batch",
    "input":{
      "type":"object","additionalProperties":false,
      "required":["sessionId","requestId","actions"],
      "properties":{
        "sessionId":{"$ref":"#/$defs/Id"},
        "requestId":{"$ref":"#/$defs/Id"},
        "expectedSnapshotId":{"$ref":"#/$defs/Id"},
        "preconditions":{
          "type":"array","maxItems":20,
          "items":{"$ref":"#/$defs/Predicate"}
        },
        "actions":{
          "type":"array","minItems":1,"maxItems":50,
          "items":{"$ref":"#/$defs/Action"}
        }
      }
    },
    "output":{
      "type":"object","additionalProperties":false,
      "required":["completedCount","results","snapshot"],
      "properties":{
        "completedCount":{"type":"integer","minimum":0},
        "results":{
          "type":"array",
          "items":{
            "type":"object","additionalProperties":false,
            "required":["index","op","durationMs"],
            "properties":{
              "index":{"type":"integer","minimum":0},
              "op":{"type":"string"},
              "durationMs":{"type":"integer","minimum":0},
              "check":{"$ref":"#/$defs/Check"}
            }
          }
        },
        "snapshot":{"$ref":"#/$defs/Snapshot"}
      }
    }
  },
  {
    "name":"press_dpad",
    "input":{
      "type":"object","additionalProperties":false,
      "required":["sessionId","requestId","key"],
      "properties":{
        "sessionId":{"$ref":"#/$defs/Id"},
        "requestId":{"$ref":"#/$defs/Id"},
        "key":{"enum":["UP","DOWN","LEFT","RIGHT","SELECT","BACK","HOME","RED","GREEN","YELLOW","BLUE","MEDIA_PLAY","MEDIA_PAUSE","MEDIA_PLAY_PAUSE","MEDIA_STOP","MEDIA_FAST_FORWARD","MEDIA_REWIND","MEDIA_NEXT","MEDIA_PREVIOUS","IME_DONE","IME_CANCEL"]},
        "repeat":{"type":"integer","minimum":1,"maximum":20,"default":1}
      }
    },
    "output":{"$ref":"#/$defs/Snapshot"}
  },
  {
    "name":"wait_for",
    "input":{
      "type":"object","additionalProperties":false,
      "required":["sessionId","predicate"],
      "properties":{
        "sessionId":{"$ref":"#/$defs/Id"},
        "requestId":{"$ref":"#/$defs/Id","description":"Optional and ignored: the tool runs again on every call."},
        "predicate":{"$ref":"#/$defs/Predicate"},
        "timeoutMs":{"type":"integer","minimum":0,"maximum":120000,"default":10000},
        "pollMs":{"type":"integer","minimum":50,"maximum":5000,"default":200},
        "stableForMs":{"type":"integer","minimum":0,"maximum":30000,"default":0}
      }
    },
    "output":{
      "type":"object","additionalProperties":false,
      "required":["check","snapshot"],
      "properties":{
        "check":{"$ref":"#/$defs/Check"},
        "snapshot":{"$ref":"#/$defs/Snapshot"}
      }
    }
  },
  {
    "name":"assert_state",
    "input":{
      "type":"object","additionalProperties":false,
      "required":["sessionId","predicate"],
      "properties":{
        "sessionId":{"$ref":"#/$defs/Id"},
        "requestId":{"$ref":"#/$defs/Id","description":"Optional and ignored: the tool runs again on every call."},
        "predicate":{"$ref":"#/$defs/Predicate"}
      }
    },
    "output":{"$ref":"#/$defs/Check"}
  },
  {
    "name":"get_focused_element",
    "input":{
      "type":"object","additionalProperties":false,
      "required":["sessionId"],
      "properties":{
        "sessionId":{"$ref":"#/$defs/Id"},
        "requestId":{"$ref":"#/$defs/Id","description":"Optional and ignored: the tool runs again on every call."}
      }
    },
    "output":{
      "type":"object","additionalProperties":false,
      "required":["snapshotId","element"],
      "properties":{
        "snapshotId":{"$ref":"#/$defs/Id"},
        "element":{"oneOf":[{"$ref":"#/$defs/Element"},{"type":"null"}]},
        "texts":{"type":"array","maxItems":20,"items":{"type":"string"}}
      }
    }
  },
  {
    "name":"capture_screenshot",
    "input":{
      "type":"object","additionalProperties":false,
      "required":["sessionId"],
      "properties":{
        "sessionId":{"$ref":"#/$defs/Id"},
        "requestId":{"$ref":"#/$defs/Id","description":"Optional and ignored: the tool runs again on every call."}
      }
    },
    "output":{"$ref":"#/$defs/Artifact"}
  },
  {
    "name":"save_test",
    "input":{
      "type":"object","additionalProperties":false,
      "required":["sessionId","requestId","path","name"],
      "properties":{
        "sessionId":{"$ref":"#/$defs/Id"},
        "requestId":{"$ref":"#/$defs/Id"},
        "path":{"type":"string","minLength":1},
        "name":{"type":"string","minLength":1},
        "format":{"enum":["yaml","typescript"],"default":"yaml"},
        "overwrite":{"type":"boolean","default":false}
      }
    },
    "output":{
      "type":"object","additionalProperties":false,
      "required":["path","status","warnings"],
      "properties":{
        "path":{"type":"string"},
        "status":{"enum":["draft","validated"]},
        "warnings":{"type":"array","items":{"type":"string"}}
      }
    }
  },
  {
    "name":"end_session",
    "input":{
      "type":"object","additionalProperties":false,
      "required":["sessionId"],
      "properties":{
        "sessionId":{"$ref":"#/$defs/Id"},
        "requestId":{"$ref":"#/$defs/Id","description":"Optional and ignored: the tool runs again on every call."}
      }
    },
    "output":{
      "type":"object","additionalProperties":false,
      "required":["closed","warnings"],
      "properties":{
        "closed":{"const":true},
        "warnings":{"type":"array","items":{"type":"string"}}
      }
    }
  },
  {
    "name":"get_docs",
    "input":{
      "type":"object","additionalProperties":false,
      "properties":{
        "requestId":{"$ref":"#/$defs/Id","description":"Optional and ignored: the tool runs again on every call."},
        "topic":{"type":"string","minLength":1},
        "lang":{"enum":["en","ar"],"default":"en"}
      }
    },
    "output":{
      "type":"object","additionalProperties":false,
      "properties":{
        "topics":{"type":"array","items":{
          "type":"object","additionalProperties":false,
          "required":["name","kind","title"],
          "properties":{"name":{"type":"string"},"kind":{"enum":["doc","skill"]},"title":{"type":"string"}}
        }},
        "topic":{"type":"string"},
        "lang":{"enum":["en","ar"]},
        "text":{"type":"string"}
      }
    }
  }
]
```

`get_focused_element` creates a fresh observation; its returned element reference follows normal freshness rules. `texts` lists the visible texts (an element's accessible name when it has no text) of the focused element and of everything inside it, in tree order, at most 20; sensitive elements are left out. Multiple conflicting focus subjects produce a capability/driver error rather than arbitrary selection.

`get_docs` returns Fahis's own docs and agent skills (no session needed): without `topic` the list of topics, with `topic` its markdown without front matter.

### 10.4 Batch and request semantics

- Validate the whole batch before dispatch.
- Preconditions are evaluated before the first action.
- `expectedSnapshotId` must equal the current session snapshot and must not already be mutation-invalidated.
- This ID is a revision guard, not proof that the app has remained unchanged; reference preflight still applies.
- Stop at the first failure.
- Never claim rollback.
- Failure includes `failedIndex`, `completedCount`, and outcome.
- References from the initial snapshot may appear only before or at the first mutation.
- Later actions use persistent selectors.
- Re-resolve every selector against fresh state.
- Polling remains local.
- Maximum total serialized request size is 1 MiB.

Deduplication is keyed by authenticated client identity, session, tool, and request ID. `start_session` uses client identity, tool, and request ID.

Only `start_session`, `execute_batch`, `press_dpad` and `save_test` require a request ID and are deduplicated. Every other tool accepts one and ignores it: the call runs again.

- Same ID and same canonical payload returns the prior result or current in-progress status.
- Same ID with different payload returns `REQUEST_ID_CONFLICT`.
- Unknown dispatch outcome is never retried.
- Retain mutation request records until session termination plus ten minutes.
- Capacity exhaustion rejects new requests before dispatch.
- Worker restart expires prior sessions; unknown old IDs are not recreated.
- `end_session` is idempotent for its owning client using a retained tombstone.

### 10.5 Error catalog

| Code | Retryable | CLI |
|---|---|---|
| `INVALID_INPUT` | false | 2 |
| `POLICY_DENIED` | false | 5 |
| `UNSUPPORTED_CAPABILITY` | false | 3 |
| `SESSION_NOT_FOUND` | false | 4 |
| `SESSION_BUSY` | true | 4 |
| `STALE_REFERENCE` | false | 1 |
| `ELEMENT_NOT_FOUND` | false | 1 |
| `AMBIGUOUS_SELECTOR` | false | 1 |
| `PRECONDITION_FAILED` | false | 1 |
| `ASSERTION_FAILED` | false | 1 |
| `WAIT_TIMEOUT` | false | 1 |
| `ACTION_TIMEOUT` | false | 4 |
| `UNCERTAIN_OUTCOME` | false | 4 |
| `INPUT_VERIFICATION_UNAVAILABLE` | false | 1 |
| `BASELINE_NOT_FOUND` | false | 1 |
| `REQUEST_ID_CONFLICT` | false | 2 |
| `RESOURCE_LIMIT` | true | 4 |
| `DRIVER_ERROR` | false | 4 |
| `WORKER_ERROR` | false | 4 |

`retryable:true` means a caller may retry an operation known not to have started. It never authorizes repeating an uncertain mutation.

### 10.6 Resources and read-only mode

Artifact resource:

```text
fahis://sessions/{sessionId}/artifacts/{artifactId}
```

Resource reads require the owning authenticated MCP connection/client and an active authorized session. MIME type and artifact identity are verified. Binary data uses the MCP resource blob representation.

Read-only mode:

- Requires `start_session.launch:false`.
- Permits observation, waits, assertions, permitted screenshots, and authorized artifact reads.
- Rejects UI mutations and exports.
- Does not start virtual devices or perform setup/install fixes.
- May establish an already-installed automation connection; any required helper installation or IME activation fails explicitly.

## 11. YAML test format

### 11.1 Parsing and top-level schema

Files: `.fahis.yaml` or `.fahis.yml`.

Parser requirements:

- UTF-8.
- Reject duplicate keys, unknown fields, custom tags, merge keys, and aliases.
- Maximum 1 MiB, 2,000 total steps (steps inside `run_flow` and `repeat` blocks included), nesting depth 64.
- Validate before device acquisition.
- No expressions or code execution.

| Field | Contract |
|---|---|
| `schemaVersion` | Required, 1 |
| `name` | Required nonempty string |
| `status` | Required draft/validated |
| `tags` | Optional unique strings |
| `platforms` | Required nonempty unique platform list |
| `app` | Required map, exactly one allowed app ID for each declared platform |
| `requires` | Optional unique capability names |
| `variables` | Optional string-to-string map |
| `secrets` | Optional secret-name-to-environment-name map |
| `defaults` | Timing and matching defaults |
| `setup` | reset/launch |
| `steps` | Required nonempty steps |
| `finally` | Optional cleanup steps |
| `fingerprints` | Optional compiler evidence keyed by step ID |
| `captures` | Optional unique names (`[A-Za-z_][A-Za-z0-9_]*`, not `app`, not a variable or secret) of runtime captures filled by `copy_text` |
| `expect` | Optional negative-test declaration: `result` (required, `failed`), `step`, `errorCode`, `messageContains` |

Each step contains:

- Required `id`, unique within its list of steps.
- Optional `description`.
- Optional nonempty `platforms` subset.
- Optional `optional`, default false. Its meaning is unchanged: it skips a step only when the target lacks the capability and `--allow-optional` is set; it never ignores a runtime failure.
- Exactly one action-name field, or one block (`run_flow`, `repeat`), or `copy_text`, `measure_response` or `measure_layers`.
- Optional `skipIfAbsent` (boolean) and `absentTimeoutMs` (0–120000, default 3000; not on `wait`, which uses its own `timeoutMs`) on `tap`, `long_press`, `fill`, `erase_text`, `copy_text`, `wait`, and `swipe` with a target. A step whose selector matches nothing for `absentTimeoutMs` ends `skipped` (reason `absent`); a `wait` is skipped when it times out with reason `not_found`. Ambiguity, state mismatches and driver errors still fail.

Unknown fields fail.

Blocks (YAML only, never MCP):

- `run_flow`: exactly one of `file` and `steps`; `params` (file only); optional `when` with exactly one of `visible: <selector>`, `absent: <selector>`, `platform: [<declared platform>]`. The condition is checked once on a fresh observation without waiting; false: the block is `skipped` (reason `when_false`).
- `repeat`: `times` (required, 1–100), `steps`, optional `while` predicate checked on a fresh observation before every pass.
- `copy_text`: `target` (selector), `from` (`text` or `name`), `into` (a declared capture). It waits for one stable element like an action and stores the full text or name; a sensitive element fails with `POLICY_DENIED`. The value is recorded in the step result.
- `measure_response` (TV web on a `tizen` target with `devtools` only; any other target fails with `UNSUPPORTED_CAPABILITY` before the first step): `keys` (required, 1–4 `press_dpad` keys except `HOME`, no duplicates), `presses` (5–50, default 10), `cpuSlowdown` (whole number 1–10, default 1), `limitMs` (whole number 50–2000, optional), `in` (optional selector). It presses the keys in turn and measures, per press, the time from the key reaching the page, the wait for a busy page included, to the end of the page's work on the first frame that shows a change. Before the first press of each key (and the press after a "no response") the page must be unchanged for 3 s (at most 10 s), before the others for 500 ms; otherwise `PRECONDITION_FAILED`. A press with no change within 2 s is "no response" and fails the step with `ASSERTION_FAILED`; a round with any such press records no times for any key. A median at or under `limitMs` passes; if a key is over, the round is pressed once more and only those keys are judged: over twice fails with `ASSERTION_FAILED`, over once passes with a warning. `cpuSlowdown` is checked in the page: under 1.25x measured, twice, is `UNSUPPORTED_CAPABILITY`; under 75% or over 125% of the request is a warning. It is refused with `skipIfAbsent` and in `finally`. With `in`, a change made only by a stylesheet rule (`insertRule()`) or by `element.animate()` is not seen and gives "no response"; the focus moving is seen. A non-optional step with `limitMs` counts as the required assertion, by the same static and runtime rules as `assert`.
- `measure_layers`: `maxLayers` (whole number 1–10000, optional). It presses no key. It counts all layers and the layers that draw, estimates memory (the browser's size times 4 bytes) and lists the 10 largest of the layers that draw and have a size, by size, reasons, tag, id and classes, never page text. `maxLayers` is compared with the layers that draw; counts belong to one browser version. Same target rule and refusals as `measure_response`. A non-optional step with `maxLayers` counts as the required assertion, by the same rules as `assert`.
- Nesting depth of blocks ≤ 8; at most 10,000 steps execute in one attempt (`INVALID_INPUT`, "step limit"); at most 100 flow files per test.

Flow files are named `*.fahis-flow.yaml` or `.yml` and are never collected as tests. They contain `schemaVersion: 1`, `kind: flow`, `name`, optional `params` (name to `{default: string}` or `{}` for required) and `steps`, and are parsed as strictly as tests. A `file` is relative to the calling file and MUST resolve inside the project folder (symbolic links and `..` cannot leave it); a cycle fails validation. A param MUST NOT reuse the name of a variable, a capture or `app`.

`defaults` allows only:

`actionTimeoutMs`, `waitTimeoutMs`, `pollMs`, `match`, `foregroundGuardMs`.

`foregroundGuardMs` is 0 (off) or 1000–60000, default 3000: when the front application of an observation is known and is neither the application under test nor in `allowedApps`, a step that stays in that state for that long fails with `PRECONDITION_FAILED` ("the app under test is not in front for N s …"). A satisfied predicate wins. It applies in every observe loop of the runner (waits, actionability checks, swipe until). On Android it also fails the step at once, even when the selector or predicate matches, when the process of the application under test ended or was replaced (a crash Android recovered into an earlier screen); the message names the exception class only, and `0` turns this off too.

`expect` declares that the test MUST fail. `errorCode` is one of `ELEMENT_NOT_FOUND`, `AMBIGUOUS_SELECTOR`, `ASSERTION_FAILED`, `WAIT_TIMEOUT`, `PRECONDITION_FAILED`, `ACTION_TIMEOUT`, `STALE_REFERENCE`; `messageContains` is at most 1024 bytes and compared under `ar`; `step` names a step ID (`parent/child` inside blocks). Semantics in section 12.3. `expect` is not available over MCP.

`setup` allows:

- `reset`: `none` or `clear_data`, default none.
- `launch`: boolean, default true.
- `locale`: BCP-47 string (`ar`, `ar-SA`), android and ios only. Set after `clear_data` and before launch (Android 13+: `cmd locale set-app-locales`; iOS: `-AppleLanguages` and `-AppleLocale` launch arguments).

`clear_data` requires app-reset capability and an allowed application. Unsupported reset fails preflight. On iOS simulators reset reinstalls the installed app from a copy of its bundle; tvOS reset is unsupported until a tested implementation exists; terminate/relaunch is never labeled clear-data. The `clear_state` action and `launch` with `clearState` follow the same rule.

Cleanup supports only `terminate` and `press_dpad`. Cleanup assertions cannot satisfy test assertion coverage.

### 11.2 Example

```yaml
schemaVersion: 1
name: Arabic login
status: validated
tags: [smoke, arabic]
platforms: [android, ios]

app:
  android: dev.pinsay.fahis.demo
  ios: dev.pinsay.fahis.demo

requires: [tree, fill, unicode_input]

variables:
  userName: "مستخدم تجريبي"

secrets:
  password: FAHIS_DEMO_PASSWORD

defaults:
  actionTimeoutMs: 10000
  waitTimeoutMs: 10000
  pollMs: 200
  match: exact

setup:
  reset: none
  launch: true

steps:
  - id: login-visible
    wait:
      predicate:
        kind: visible
        selector:
          accessibilityId: login-form
      timeoutMs: 10000

  - id: fill-name
    fill:
      target:
        selector:
          accessibilityId: user-name
      text: "${userName}"
      inputMode: auto
      replace: true

  - id: fill-password
    fill:
      target:
        selector:
          accessibilityId: password
      secret: password
      replace: true

  - id: submit
    tap:
      target:
        selector:
          accessibilityId: login-submit

  - id: home-ready
    wait:
      predicate:
        kind: visible
        selector:
          accessibilityId: home-title
      stableForMs: 300

  - id: verify-welcome
    assert:
      predicate:
        kind: text
        selector:
          accessibilityId: home-title
        expected: "مرحبًا"
        match: exact

  - id: verify-rtl
    assert:
      predicate:
        kind: layout_direction
        selector:
          accessibilityId: home-root
        expected: rtl

finally:
  - id: stop-app
    terminate:
      appId: "$app"
```

### 11.3 Mapping

Action bodies use MCP fields minus `op`, with these differences:

- `fill.secret` references a declared secret; `secretEnv` is prohibited in YAML.
- Targets use selectors only.
- `$app` is allowed as the complete `appId` value.
- `${name}` expands declared nonsecret variables in fill text; selector `text`/`name` values (`value`, `contains`, `regex`), `resourceId`, `accessibilityId`, `resourceIdRegex`, `accessibilityIdRegex`; predicate `expected`, `contains`, `regex` strings; `open_link` `url` and `appId`; `add_media` `files`.
- `$${` escapes literal `${`.
- Expansion is single-pass.
- `fahis run --var name=value` (repeatable) replaces the value of a declared variable in every selected test that declares it; a name that no selected test declares fails with `INVALID_INPUT` before any device work. It cannot set a secret, capture or param.
- Flow params expand when the file is loaded, in the caller's scope; inside a flow, `${name}` resolves params first, then variables and captures.
- A `${name}` that names a capture is left in place and the step is marked as holding a capture. Just before dispatch the runner runs the same single-pass expansion with the capture values over that step's strings (a `$${` escape in such strings also stays until then); an unset capture fails that step with `INVALID_INPUT`, and regular expressions are compiled and selectors validated after that pass.
- Results use the ID `parent/child` for a block's children and `parent[n]/child` (1-based) for the passes of a `repeat`. A block has its own result (`passed`, `skipped`, `failed`) with `iterations` and `stopReason` (`while_false` or `times`) for `repeat`. Fingerprints and the healer cover top-level steps only.
- Secrets cannot be interpolated into arbitrary strings.
- Variables cannot shadow `app`.
- Missing variables or secrets fail before dispatch.
- Omitted match inherits `defaults.match`; without it, the project's `textMatch`, default `ar`. The compiler writes `match` only when it differs from `ar`.
- MCP omitted match means the project's `textMatch`, default `ar`, so an exploration and its compiled replay agree.

Optional steps can skip only when unsupported and `--allow-optional` is set. Runtime failures are never ignored because a step is optional.

Static validation requires one required assertion for every declared platform after filtering. An `assert` inside an unconditional `run_flow` counts; an `assert` inside a `when` block or a `repeat` does not. Runtime independently requires one executed required assertion, and every executed required `assert` counts wherever it is.

### 11.4 Waits and assertions

Assertions evaluate one fresh observation without polling.

Wait defaults:

- Timeout 10 seconds.
- Poll 200 ms.
- Stable interval 0.
- Action timeout 10 seconds.
- Test deadline 2 minutes.

Timeouts use monotonic time.

`stableForMs` requires continuous successful sampled evaluation; a false sample resets stability. It must not exceed the wait timeout.

`timeoutMs:0` performs one evaluation and cannot satisfy positive stability.

During waits:

- Zero or multiple results mean “not yet satisfied” for unique-subject predicates.
- Driver errors, missing capabilities, and policy errors fail immediately.
- At timeout, report the last resolution/evaluation state.
- Absence/count search the complete current driver observation, never an MCP page.

Actions are dispatched once. Missing postconditions do not repeat input. The one explicit bounded repetition is `swipe` with `until` (section 9.2): each swipe is a separate dispatched action, it is bounded by `maxSwipes`, and it stops at the end of the list. `repeat` repeats whole steps up to `times`, each pass a separate execution recorded in the results.

A wait with `skipIfAbsent` ends `skipped` instead of `WAIT_TIMEOUT` only when the selector never matched (reason `not_found`).

Fixed sleeps are not supported.

### 11.5 Visual baselines

`visual_match`:

1. Resolve a unique non-sensitive subject.
2. Obtain a policy-approved screenshot and corresponding geometry.
3. Crop in transformed screenshot coordinates.
4. Compare to the approved baseline PNG.
5. Require identical dimensions.
6. Count pixels whose canonical decoded RGBA values differ.
7. Pass when differing-pixel count / total pixels ≤ `maxDiffRatio`, default 0.01.

No scaling, OCR, perceptual matching, or LLM judgment occurs.

Baseline path is relative to `baselinesDir` and confined there.

Each PNG has a sidecar `<baseline>.json` containing:

- Schema version.
- PNG SHA-256.
- Platform/OS.
- Viewport dimensions, scale, rotation.
- Locale and direction.
- App build identity.
- Screenshot policy.

Incompatible capture environments fail explicitly; they do not silently resize or substitute a baseline.

Sensitive subject or sensitive descendant/intersection rejects capture. Under masked policy, sensitive masks cannot become assertion evidence. Unverifiable masking fails closed.

`--record-baselines` writes candidate PNGs and metadata under the run directory, even when the approved baseline is missing. Missing/mismatching baselines remain failures. Reviewers approve by copying the candidate PNG and sidecar into the configured baseline directory and committing them.

A visual match establishes similarity to a reviewed image, not universal Arabic-rendering correctness.

## 12. Compiler, replay, and healer

### 12.1 Journal

Journal records:

- Intent and action results.
- Redacted observations.
- Explicit assertions and waits.
- Timings.
- Capability and app/context transitions.
- Selector/fingerprint evidence.
- Secret references, never values.
- Whether an action outcome was confirmed.

Sensitive input is never journaled as literal text.

If an agent supplies literal text to a sensitive target, the journal stores an unresolved secret placeholder. Export remains draft until a declared secret reference replaces it.

Explicit secret values are also scrubbed from subsequent logs/reports where exact-value matching is feasible. This is best-effort defense in addition to field-based redaction, not a guarantee against arbitrary application transformations.

### 12.2 Compilation

The compiler:

- Converts references into persistent selectors.
- Prefers unique IDs.
- Preserves matching policy.
- Records evidence without enabling hidden runtime fallback.
- Never invents business assertions.
- Never silently drops failed mutations or failed assertions.
- Marks unresolved traces draft.

A failed non-mutating exploratory lookup may be omitted from the runnable path while remaining in diagnostics. A trace containing failed/uncertain mutations requires review; the compiler cannot assume those mutations had no effect.

Repeated waits and observations may be compacted only when semantics are preserved.

`validated` export requires static validity and required assertion coverage, not an undocumented claim of successful replay.

### 12.3 Replay

- Resolve selectors against current state.
- Execute sequentially within each test.
- Use explicit synchronization.
- Make no LLM calls.
- Use no hidden fallback or automatic coordinate recovery.
- Do not repeat uncertain mutations.
- Apply declared setup before each attempt.
- Run cleanup after failure within a separate 15-second budget.
- Preserve the original failure when cleanup also fails.
- A test with `expect` is attempted once. After the attempt the failing leaf step is compared with `expect`: a match on step (the failing chain includes it), error code and message makes the test `passed` with an `expectation` record `{result, step, errorCode, matched: true, actualStep, actualCode, actualMessage}`; a passing attempt makes it `failed` with `ASSERTION_FAILED` and an extra step `expect` (false-pass guard); a failure elsewhere or with another code makes it `failed` with an extra `expect` step naming both. A failure at `preflight`, `requires`, `setup`, `pass-rule` or `expect`, or with `INVALID_INPUT`, `POLICY_DENIED`, `UNSUPPORTED_CAPABILITY` or an infrastructure code, never satisfies `expect`; `infrastructure_error` and cancellation are never turned into a pass.
- Every failed step that is not cleanup or cancelled records `expected` and `actual` (human lines: predicate kind, selector summary, expected value with its match profile; observed value, "no element matches", "N elements match", or the error) and `detail` (the `Check` detail), and, when `privacy.failureScreenshots` is not `off`, a `failure_screenshot` artifact tied to the step (`failures/<id>.png`, 5-second budget of its own, local sessions only; worker targets record a skipped `failure-screenshot` step). A screenshot failure or a masking failure never changes the result. The console, the HTML report and JUnit print the step, code, message, `expected`, `actual`, the detail lines and the screenshot path; an expected failure is printed as `passed (expected failure at STEP: CODE)` and JUnit carries `fahis.expected.*` and `fahis.actual.*` properties.
- Every failed attempt that is not cancelled records `evidence` when `privacy.failureKeys` is `on` (the default) or the page's console is recorded (next item): the step starts and rows for key commands, `fill`, `erase_text` and `measure_response` up to the failed step (the last 200 of each list, counts over the whole attempt). A `fill` or `erase_text` row has no text or length; an expected failure and `end-check` or `pass-rule` failures have it, a failure before the first step or only in `finally` does not; a worker target records `keys: "unavailable"`.
- A failed attempt records the page's console only when `privacy.failureConsole` is `errors` or `all` (default `off`, set per project; browser TV targets only). It is read after the failure on a second connection and adds at most 2 seconds to a failed attempt: the last 100 lines and up to 20 older errors, 500 characters a line after masking, a line over 1 MB counted and not read, page load times, the measured clock error and `orderUncertain`; a line logged after the failure is not shown, except within the measured clock error. The report says that masking cannot recognise every name, token or encoded value and to read the lines before sharing; an older Fahis refuses a config with the key and a `run.json` with the new fields.
- A test that fails does not stop the run: each test has its own attempt and result; only `--fail-fast` stops admitting new tests.

Results:

`passed`, `failed`, `skipped`, `flaky`, `infrastructure_error`.

A setup or driver failure is infrastructure-related. A selector/assertion mismatch is a test failure. The report preserves the underlying error code.

### 12.4 Fingerprints and patch format

Fingerprint evidence:

- Identifiers.
- Role.
- Nonsecret original text.
- Matching profile.
- Ancestor context.
- Relative order.
- Normalized bounds.
- Platform/app build.
- Redaction status.

Patch JSON:

```json
{
  "schemaVersion": 1,
  "sourcePath": "tests/login.fahis.yaml",
  "sourceSha256": "64-lowercase-hex",
  "proposals": [
    {
      "stepId": "submit",
      "oldSelector": {"accessibilityId": "login-submit"},
      "newSelector": {"accessibilityId": "submit-login"},
      "score": 0.91,
      "confidence": "high",
      "evidence": ["compatible role", "matching ancestor"]
    }
  ]
}
```

A patch may change only a step target selector. Assertions, waits, expected values, app IDs, secrets, and control flow cannot be patched.

`heal apply` requires exactly one chosen proposal per changed step. It verifies source hash and old selector, validates the result, and writes atomically. `--check` performs the same verification without writing.

### 12.5 Healer

Default behavior is proposal only.

For a locator failure:

1. Obtain fresh redacted state.
2. Restrict candidates to compatible app/context/role.
3. Rank deterministically.
4. Emit at most three candidates.
5. Leave the run failed.

Weights:

| Evidence | Weight |
|---|---:|
| Identifier similarity | 0.35 |
| Label similarity | 0.30 |
| Ancestor/context | 0.20 |
| Relative geometry | 0.10 |
| Sibling order | 0.05 |

Similarity algorithm:

- Identifier/label: normalized Levenshtein similarity over Unicode scalars.
- Labels use only the test’s explicitly selected matching profile.
- Context: fraction of recorded ancestor identity/role constraints matched in order.
- Geometry: `max(0, 1 − normalized center distance / sqrt(2))`.
- Sibling order: `1 / (1 + absolute index difference)`.
- Missing evidence contributes zero; weights are not redistributed.
- Ties sort by stable candidate key.

High confidence requires score ≥0.85, margin ≥0.15, and semantic/context evidence beyond geometry.

Scores are rankings, not probabilities or authorization.

The healer never:

- Changes assertions.
- Deletes waits.
- Weakens matching.
- Treats crashes as locator failures.
- Calls an LLM.
- Automatically accepts a candidate.
- Turns the failed run into a pass.

Applied repairs require a new run.

### 12.6 TypeScript SDK

Package: `@pinsay/fahis-sdk`.

The SDK starts a pinned-compatible Fahis child process and uses the same MCP contracts.

It exposes typed:

`startSession`, `getScreen`, `executeBatch`, `waitFor`, `assertState`, `pressDpad`, `saveTest`, `endSession`.

Exports preserve selectors, assertions, waits, and secret references. YAML remains canonical.

Node.js is required only for SDK execution. Fahis core never automatically executes TypeScript or installs its toolchain.

## 13. Arabic, Unicode, and RTL

### 13.1 Storage and matching

Original text remains unchanged in the trusted pipeline, subject to output redaction.

Fahis never reverses strings, strips bidi controls silently, or normalizes entered text. Matching is normalized by the default profile `ar`; the profile of every comparison is explicit in the result.

| Profile | Ordered transformation |
|---|---|
| ar (default) | 1. NFC. 2. Remove U+061C, U+200E, U+200F, U+202A–U+202E, U+2066–U+2069, U+FEFF (ZWJ and ZWNJ stay). 3. Remove U+0640, U+064B–U+065F, U+0670, U+06D6–U+06ED. 4. Fold U+0622/U+0623/U+0625/U+0671/U+0672/U+0673 to U+0627; U+0649/U+06CC to U+064A; U+0629 to U+0647; U+06A9 to U+0643. 5. Fold U+0660–U+0669 and U+06F0–U+06F9 to U+0030–U+0039 (equals and contains only, never for regex). 6. Each run of space characters (`unicode.IsSpace` or category Zs, including U+00A0 and U+202F) becomes one U+0020; trim both ends |
| exact | Unicode scalar equality |
| nfc | NFC only |
| ar-search | NFC; remove U+0640, U+064B–U+0652, U+0670; fold U+0622/U+0623/U+0625/U+0671 to U+0627; fold U+0649 to U+064A |
| ar-legacy | ar-search; then U+0629 to U+0647 |

The default profile is `ar`, and every check records the profile it used (`match`). Collisions stay errors: a selector that matches several elements after normalization is `AMBIGUOUS_SELECTOR` and nothing is dispatched. Exact comparison is one word away: `match: exact` on a selector or predicate, `defaults.match: exact` in a test file, or `textMatch: "exact"` in `fahis.config.json`. `ar`, `ar-search` and `ar-legacy` are lossy profiles; a repair (section 12.5) MUST NOT introduce a lossy profile where the original step had none.

When a text comparison fails, the message includes the profile, the expected and observed text as written and normalized (cut to 120 characters around the first difference), and the first differing character as `U+XXXX NAME`.

`exact`, `nfc`, `ar-search` and `ar-legacy` preserve:

- Western, Arabic-Indic, and Extended Arabic-Indic digits.
- Punctuation and whitespace.
- ZWJ U+200D and ZWNJ U+200C.
- Bidi controls.

`ar` instead folds digits and whitespace and removes bidi controls and the marks listed above. No arbitrary combining-mark stripping occurs in any profile. Unicode data version is pinned in the release lock.

Normalization collisions return `AMBIGUOUS_SELECTOR`.

Detected bidi controls:

`U+061C`, `U+200E`, `U+200F`, `U+202A–U+202E`, `U+2066–U+2069`.

`mixedScript:true` means non-sensitive text contains letters from more than one Unicode script after ignoring Common and Inherited characters. It is diagnostic, not a failure.

`hasBidiControls` and `mixedScript` are omitted for sensitive content. They are emitted as true only when detected.

### 13.2 Android Unicode input

General Unicode input never uses `adb input text`.

Flow:

1. Resolve and focus the exact field.
2. Verify target is editable.
3. Select requested mode.
4. Apply replace/append semantics.
5. Verify where readable.
6. Report protected-field verification as unavailable.

`auto` first uses qualified UIA2 set-text behavior. It falls back to IME only when current content can be safely cleared/restored; it never risks duplicate append after uncertain dispatch.

Explicit `ime` authorizes that input path but does not guarantee arbitrary custom editors support replacement.

Protected fields can succeed with `verification:"unavailable"` after an acknowledged operation; this is not a verified-value result.

### 13.3 IME design

Package: `dev.pinsay.fahis.ime`. Protocol: 1.

Delivery: the signed APK is embedded in the Fahis binary and written to the cache on first use. A file the user placed at `$FAHIS_HOME/cache/ime/fahis-ime.apk` is used first.

Components:

- `InputMethodService`, exported as required for system binding and protected by `android.permission.BIND_INPUT_METHOD`.
- Exported token `ContentProvider`, authority `dev.pinsay.fahis.ime.session`.

No INTERNET permission or unauthenticated broadcast input receiver exists.

Token provisioning:

- Host generates 32 random bytes.
- Bytes travel through stdin:

```text
adb -s SERIAL shell content write --uri content://dev.pinsay.fahis.ime.session/token
```

- Secondary-user selection uses the qualified `--user` option.
- Provider verifies Binder caller UID is shell 2000 or root 0 before returning an in-memory pipe.
- Exactly 32 bytes are accepted within a short deadline.
- No token or input text is logged or written to disk.
- Other provider methods are rejected.
- Token rotation closes prior authenticated channels.

Socket:

- `localabstract:fahis_ime_v1_<userId>`.
- Host uses owned adb forwarding.
- Accepted socket verifies peer credentials correspond to the qualified adbd UID, shell or root.
- Application UIDs are rejected.
- Token comparison is constant-time.
- Peer-credential rejection occurs in the service using kernel-supplied credentials; it is not described as a kernel-enforced application firewall.
- A trusted ADB-authorized host remains privileged and outside this protection boundary.

Wire protocol:

- Four-byte big-endian message length.
- Maximum frame 128 KiB.
- JSON UTF-8 payload.
- First message authenticates the token.
- Commands contain protocol version, request ID, replace boolean, and text.
- Text maximum 64 KiB UTF-8.
- Responses contain request ID, status, and submitted code-point count.
- InputConnection success means the editor accepted the operation; independent readback establishes value verification.

Input replacement:

- Use editor-supported selection/deletion within a bounded batch edit.
- Verify empty/readback where available.
- Unsupported or uncertain clear operations fail with `INPUT_VERIFICATION_UNAVAILABLE`.
- `commitText` is not claimed to guarantee replacement in every editor.
- No automatic replay after lost acknowledgement.

The previous enabled/default IME state is recorded and restored on close, cancellation, and recovery. Input executes on the proper IME/editor thread. Token expiry and inactivity close the socket.

### 13.4 RTL navigation

Physical directions remain physical:

- Swipe left moves the contact left.
- DPAD LEFT means left.
- Locale never inverts either.

Logical next/back requires a container and known policy:

- Conventional LTR pager next: finger left.
- Conventional RTL pager next: finger right.
- Back is opposite.
- Explicit `forwardSwipe` overrides.
- Container direction takes precedence.
- Unknown direction fails without explicit policy.
- Locale may suggest a configuration but cannot establish behavior.

TV focus navigation uses DPAD and explicit focus assertions.

### 13.5 Diagnostics

Expose original non-sensitive text, layout direction and source, bounds, focus, mixed-script indicators, bidi controls, and geometric relationships.

Arabic screens may contain legitimate LTR islands.

Glyph shaping, clipped diacritics, and icon mirroring require reviewed visual baselines or manual inspection. Accessibility geometry alone cannot prove them.

## 14. Remote workers

Transport: HTTPS JSON under `/v1`, with mutual TLS.

| Route | Contract |
|---|---|
| `GET /v1/info` | Protocol/build/platform/capability information |
| `GET /v1/devices` | Policy-filtered inventory |
| `POST /v1/sessions` | Acquire allowed device |
| `POST /v1/sessions/{id}/commands` | Shared typed command |
| `POST /v1/sessions/{id}/heartbeat` | Renew lease |
| `DELETE /v1/sessions/{id}` | Idempotent close |
| `GET /v1/sessions/{id}/artifacts/{artifactId}` | Owner-authorized artifact |
| `PUT /v1/artifacts/{sha256}` | Bounded verified app upload |

Creation request:

`{requestId, target, headed, launch, deadline}`.

Command request:

`{requestId, deadline, command}`.

`command` is one shared MCP-equivalent typed operation. Raw subprocess, URL, JavaScript, or arbitrary filesystem operations are prohibited.

Responses use the common envelope. Artifact uploads verify SHA-256, size, format, and allowed application metadata before installation eligibility.

Policy contains:

- Client certificate identities.
- Allowed device IDs.
- Allowed application IDs.
- Allowed secret environment names.
- Allowed operation capabilities.
- Maximum sessions and artifact bytes.
- Screenshot/video policy.

Effective authorization is the intersection of controller configuration and worker policy.

Heartbeats occur every 15 seconds; leases expire after 60 seconds. Expiry stops new operations, cancels active commands where possible, and cleans owned resources.

Deadlines are bounded by worker policy. Wall-clock deadlines are converted to remaining monotonic budgets with bounded clock-skew handling.

Request deduplication follows section 10.4. Infrastructure cannot promise exactly-once effects after process/device failure; uncertain outcomes remain explicit.

Remote raw observations remain on the worker for local matching/redaction. Only policy-approved redacted results leave it.

There is no unauthenticated development bypass for network workers.

## 15. Resource scheduling and lifecycle

Telemetry uses gopsutil plus discoverable container limits.

```text
budget = max(0, available memory - host reserve)
slots = min(memory capacity, CPU capacity, requested workers, device capacity)
```

Defaults:

- Host reserve: 2048 MiB.
- New Android emulator: 2560 MiB.
- New Apple simulator: 2048 MiB.
- Existing-device session: 256 MiB until measurements justify adjustment.
- New virtual-device CPU capacity: floor(logical CPUs / 2), minimum one only if memory fits.

Rules:

- Below 3 GiB available, at most one worker.
- Never start a virtual device unless its reservation fits.
- Do not reserve full emulator memory again for an existing emulator.
- Pending starts reserve capacity atomically to avoid concurrent over-admission.
- Explicit worker counts remain subject to safety checks.
- Pressure pauses new admissions.
- Active tests are not silently terminated or migrated.
- If telemetry is unavailable, use one existing device; refuse new virtual-device starts unless explicit configured capacity is available.
- Remote workers schedule using their own host telemetry.
- Record decisions and telemetry sources.
- Device disconnects are infrastructure failures.

Reservations are planning defaults, not memory guarantees.

## 16. Doctor and Android setup

### 16.1 Checks

`doctor` checks:

- OS/architecture/RAM/CPU/disk.
- Cache/configuration permissions.
- Build and driver-lock integrity.
- SDK discovery and versions.
- adb authorization, device boot state.
- Emulator, AVD, system image, acceleration.
- UIA2 APK version/signature.
- IME availability/recovery state.
- Xcode selection, tools, runtimes, signing prerequisites.
- `iproxy` where applicable.
- TV tools, credentials, developer mode, debugging.
- Worker TLS/protocol/policy.
- Port and ownership conflicts.

Normal checks do not install, launch instrumentation, activate an IME, or boot devices. Queries may invoke host tools; adb may start its own host service. Documentation distinguishes this from device mutation.

Each result:

`id`, `status`, `summary`, `evidence`, `fix`, `automatic`, `estimatedDownloadBytes`.

Statuses: `pass`, `warn`, `fail`, `not_applicable`.

Warnings do not make doctor fail unless required operation compatibility is unknown.

### 16.2 Fix plan

`doctor --fix` prints:

- Exact packages/revisions.
- Sources and sizes.
- Disk estimate.
- Install location.
- License identities and hashes.
- AVD settings.
- Device-side helper changes if any.

Managed locations:

```text
$FAHIS_HOME/android-sdk
$FAHIS_HOME/android-sdk/avd
```

The installer:

1. Reads official Google XML repository manifests in Go.
2. Resolves only locked archives.
3. Downloads platform-tools, emulator, and selected system image.
4. Verifies upstream digest and release-lock SHA-256.
5. Performs bounded safe extraction.
6. Writes package metadata and AVD configuration.
7. Verifies executable behavior and image boot compatibility.
8. Commits installation atomically where possible.
9. Leaves resumable download state without marking partial packages installed.

No `sdkmanager`, `avdmanager`, or Java runtime is required.

AVD writer fields and generated hardware settings are versioned and tested against the locked emulator. Device profile, ABI, memory, image directory, and required emulator data files are explicit lock/configuration data.

Manifest URLs are configuration owned by the release, restricted to official hosts; schema namespace changes fail clearly rather than being guessed.

`--sdk-root` selects an existing SDK for checks. Fixing an externally managed SDK is refused; installation uses the managed location.

### 16.3 Licenses and limits

`--yes` authorizes the printed install plan, not licenses.

Interactive acceptance displays exact license text.

Noninteractive acceptance requires:

```text
--accept-license LICENSE_ID=SHA256
```

Hashing uses the exact UTF-8 license text identified by the installer. Acceptance records contain ID, hash, timestamp, and source identity.

Changed license content requires new acceptance.

`--fix` never automatically:

- Installs Xcode or accepts Apple agreements.
- Installs proprietary Tizen tooling.
- Installs Node.js or global npm packages.
- Changes BIOS, KVM groups, Windows features, kernel drivers, or security settings.
- Registers developer accounts.
- Replaces Android Studio SDKs.
- Modifies user AVDs.

Offline mode makes no network requests.

## 17. Security, PII, and artifacts

### 17.1 Trust boundaries

Untrusted:

- UI text.
- XML/DOM.
- Test files.
- Device/debug endpoints.
- Archives.
- Worker responses.
- Report content.

Application text is data, never instructions. Generated agent guidance states this explicitly.

XML/JSON/YAML parsing is bounded. External entities are not resolved. Duplicate and case-confusable protocol member names are rejected before permissive Go struct decoding can reinterpret them.

DOM scripts are fixed, versioned, and internal.

### 17.2 Redaction

Redaction happens before logs, MCP output, journals, reports, fixtures, or persisted raw trees.

Sources:

- Secure/password metadata.
- Configured sensitive IDs/labels.
- Explicit secret values/references.
- Optional conservative email/phone detectors.

Replacement: `[REDACTED]`, without original length or hash.

Sensitive status propagates through duplicate labels and known descendant/value exposures. IDs themselves are redacted when they contain configured sensitive data; the compiler then cannot use them as exported locators.

Transient unredacted values may exist only in the trusted local/worker process for matching and assertions.

Automatic detection is imperfect; explicit project configuration remains necessary.

An MCP agent cannot request arbitrary host environment values. `secretEnv` must be explicitly allowlisted.

Console text of a browser TV target is recorded only when `privacy.failureConsole` is `errors` or `all`; it is masked before it is stored or shown: values known in this run (also URL-encoded, JSON-escaped or with other white space; one of 1 or 2 characters only where it stands alone), control and direction characters, addresses, secret-named values, Bearer tokens and JWTs, emails and phones. Masking cannot find every value, and the report says so: not a name, an address or a token the server issued without a known name, nor a part of a known value, nor a value in Base64, hex, reversed, split over two lines or changed in case. JUnit carries counts only; MCP returns no console text.

### 17.3 Screenshots/video

Default screenshots: `off`.

Policies:

- `off`: reject captures.
- `masked`: capture with fresh sensitive-region evidence; fail closed if masking cannot be established.
- `explicit`: project-authorized unmasked capture where permitted.

An MCP argument cannot elevate screenshot policy.

Failure screenshots (`privacy.failureScreenshots`) are a separate setting taken by `fahis run` when a step fails: `masked` (default; sensitive regions and every element that shows text the run typed painted, also behind an alert or a dialog, fail closed: no screenshot and a skipped step if masking cannot be established), `off`, or `explicit` (valid only with `privacy.screenshots: explicit`, otherwise `INVALID_INPUT`). They stay in the local run directory, are never taken on worker targets, and never change a test result.

Masked capture is not a guarantee against unknown PII. Reports document that limitation.

These settings cover pictures Fahis takes to show or keep. On a browser target `measure_response` without `in` uses screencast images only as a sign that the browser drew, and `measure_layers` takes one screenshot when the browser does not send its layer list without it. Fahis does not decode, keep, report or return these images, so the settings do not reject these steps.

Video defaults off and requires explicit configuration. It is never described as reliably redacted.

Artifacts use opaque IDs plus authenticated authorization; IDs are not bearer credentials.

### 17.4 Filesystem/process/network

- Confine export, artifact, patch, and baseline paths.
- Reject traversal and unsafe symlinks.
- Use restrictive permissions.
- Invoke host processes with argument arrays and tested remote-shell escaping where adb requires it.
- Never put secrets in argv.
- Bound download size/time/redirects.
- Verify endpoint identity and configured host restrictions.
- Local driver endpoints bind/forward to loopback.
- Debug-port exposure is explicit in diagnostics.
- HTML escapes all app-derived content and uses a restrictive content policy.
- No default telemetry.
- App mutations stay within allowed application policy, subject to platform realities: BACK/HOME can change foreground context, which invalidates references and is reported.

### 17.5 Retention

Default artifact lifetime: seven days.

Run metadata may outlive binary artifacts. Expiration is visible in reports.

Reports include:

- Fahis/driver versions.
- Device/OS/app identity.
- Test hash.
- Privacy policy.
- Capabilities.
- Timing and dispatch certainty.
- Retries/repair status.
- Artifact hashes.

## 18. Reporting

Required formats:

- JSON, canonical machine result.
- JUnit XML.
- Offline HTML with Arabic and English UI.

Reports distinguish:

- Assertion failure.
- Selector failure.
- Capability omission.
- Infrastructure failure.
- Optional skip.
- Flaky pass.
- Unapplied repair.
- Baseline candidate.

HTML uses correct direction and logical CSS properties. Original test order is preserved. Images/video appear only when policy allows.

JUnit represents flaky tests and infrastructure failures as unsuccessful, with diagnostic properties. Skips cannot masquerade as required coverage.

No healed or retried result is presented as an ordinary pass.

- A failed attempt's `evidence` (step starts and the keys sent before the failed step) is in `run.json` in full, under the failed step in HTML, as the last 10 rows, the last key or text sent, the first error after it, and the counts in Markdown, and as the counts in JUnit; with `privacy.failureKeys: "off"` it has no key, text or measure rows, and is left out when the page's console is not recorded either.
- A failed browser TV attempt's console evidence, when `privacy.failureConsole` is on, is in `run.json` in full, in the timeline under the failed step in HTML, as the last rows and the counts in Markdown, and as the counts in JUnit; the report says when the console is off and that it is recorded only on browser TV targets.

## 19. Distribution and release engineering

### 19.1 Builds

GoReleaser builds with `CGO_ENABLED=0` where supported.

Initial targets:

- macOS arm64/amd64.
- Linux arm64/amd64.
- Windows amd64.

Windows arm64 follows qualification.

Release contents:

- Binaries.
- SHA-256 checksums.
- Signed manifest.
- SBOM.
- Provenance.
- Driver lock.
- Schemas.
- Licenses/notices.

Binary size of 15–25 MiB and idle RSS near 20 MiB are measurement targets only. Helpers and emulators are measured separately.

### 19.2 Channels

Required:

- GitHub Releases.
- Homebrew tap, proposed `pinsay-dev/tap`.
- Scoop bucket.
- Winget, proposed `PinSay.Fahis`.
- POSIX installer.
- PowerShell installer.
- npm scope `@pinsay`.

Executable: `fahis`.

Registry names are checked before publication.

### 19.3 npm

Wrapper:

`@pinsay/fahis`.

Binary packages:

- `@pinsay/fahis-darwin-arm64`
- `@pinsay/fahis-darwin-x64`
- `@pinsay/fahis-linux-arm64`
- `@pinsay/fahis-linux-x64`
- `@pinsay/fahis-win32-x64`

Each binary package contains the executable, license metadata, and exact OS/CPU restrictions.

Wrapper uses exact-version optional dependencies and exposes `fahis`.

```text
npx @pinsay/fahis init
npm install --save-dev @pinsay/fahis
```

Launcher:

- Selects the native package.
- Forwards stdio, signals, arguments, and exit status.
- Does not invoke a shell.
- Performs no hidden fallback download.
- Explains missing optional dependencies.

All package versions match the release. GoReleaser produces artifacts; CI packages/publishes npm payloads explicitly.

### 19.4 Install scripts and trust

Scripts support exact versions, OS/architecture detection, user-scoped installation, PATH guidance, and unsupported-target rejection.

Release manifests use Ed25519 signatures. Verification keys are embedded in the binary and versioned installer templates. Manifest includes release version, asset names, platform, byte size, and SHA-256.

Scripts use a supported platform verifier and fail with manual verification instructions when one is unavailable. They never skip signature verification silently.

Checksum verification alone is not described as publisher authentication.

Docs include download-and-inspect instructions and one-line shell/PowerShell options. Installers do not install SDKs or accept licenses.

### 19.5 Release gates

Block publication if:

- Required tests fail.
- Locks contain unresolved shipped dependencies.
- Hashes/signatures/notices are missing.
- npm versions diverge.
- Arabic/English docs are missing.
- A stable platform lacks evidence.
- Dependency provenance violates the project dependency policy.
- Security regressions remain unresolved.

## 20. Self-testing and demos

### 20.1 Fixtures and properties

Required fixtures:

- Android XML.
- Apple WDA XML/JSON.
- TV DOM.
- Arabic/English/mixed-script.
- Secure and duplicated sensitive values.
- Repeated labels/IDs.
- Sparse Flutter/RN/WebViews.
- Focus and context changes.
- Rotation/density/insets.
- Deletion/reordering/ambiguity.
- Malformed/oversized inputs.
- Resource telemetry.
- Visual matching/mismatch/masking.

Fixtures are synthetic or consented and sanitized, with provenance.

Goldens cover snapshots, diffs, redaction, compilation, schemas, and reports.

Fuzz/property tests cover:

- Unicode collisions.
- Exact diff reconstruction.
- Reference invalidation.
- Parser/resource limits.
- Duplicate JSON members.
- Safe extraction.
- YAML decoding.
- Selector cardinality.
- Path confinement.
- Request deduplication.
- Repair source-hash checks.

### 20.2 Driver contracts

Every locked revision verifies:

- Session setup/cleanup.
- Source conversion.
- Coordinates.
- Input modes and verification.
- Focus and keys.
- Capabilities.
- Timeout certainty.
- No accidental mutation retry.
- IME caller/token rejection.
- Recovery after cancellation/crash.

Fake servers test protocol handling. Device tests establish actual behavior.

### 20.3 Demo applications

`examples/demo-app/`: Flutter Android/iOS application; Android TV requires explicit DPAD/focus qualification.

Contains:

- Login and validation.
- Arabic/English toggle.
- Mixed text.
- Long lists.
- Delayed state.
- Secure fields.
- Explicit semantics.
- Stable IDs.
- Controlled ID changes.
- DPAD cards.
- Toggleable RTL/rendering defects.
- Unicode input verification.
- Deterministic reset/test-data path.

Additional demos:

| Directory | Purpose |
|---|---|
| `demo-native-android` | Kotlin driver baseline |
| `demo-react-native` | Accessibility compatibility |
| `demo-web` | TV DOM and Android WebView fixture |
| `demo-tvos` | SwiftUI focus/remote fixture |

TV web apps are built separately from Flutter.

### 20.4 CI

| Tier | Checks |
|---|---|
| Every PR | Go tests, supported race checks, schemas, goldens, fake contracts |
| Main | Headless Android native/Flutter |
| Scheduled | Android API matrix, RN, WebView, Arabic, Android TV |
| Apple phase | macOS iOS/tvOS simulators |
| Hardware gate | Phone, Android TV, iPhone, Apple TV, Tizen, webOS |
| Release | Clean-host setup and distribution smoke tests |

Missing hardware means unqualified support, not a skipped suite reported as passed.

### 20.5 Benchmarks

Before public efficiency claims, benchmark five consented Arabic apps across native, Flutter/RN, and WebView surfaces.

Publish:

- Raw/distilled bytes and tokens.
- Tokenizer/version.
- Median/p95 latency.
- Task success.
- Ambiguity/stale-reference rates.
- Repeatability.
- Unicode correctness.
- Core RSS separately from helpers/emulators.
- Cold-start conditions.
- Host/device/app/driver versions.

Initial targets:

- ≥70% median token reduction.
- No loss of required benchmark actions/assertion evidence.
- ≥99/100 successful deterministic local replays per qualified flow.
- Zero false passes in seeded wrong-target/assertion regressions.

The approximately 300-token figure applies only to measured simple screens. Large screens may need thousands of tokens or paging.

## 21. Documentation, license, and repository

### 21.1 Documentation

`README.md` is Arabic; `README.en.md` is English.

Equivalent trees:

`docs/ar/`, `docs/en/`.

Required topics:

Installation, quick start, each platform setup, signing, TV limitations, doctor/licenses, CLI, MCP, YAML, TypeScript, Unicode input, Arabic profiles, RTL geometry, baselines, accessibility limits, repair, CI, workers, privacy, benchmarks, troubleshooting, architecture, contribution, release policy.

Stable topic IDs detect missing translations. Examples validate against schemas in CI.

Generated instructions:

- `.cursor/rules/fahis.mdc`
- Marked section in `CLAUDE.md`
- Marked section in `.github/copilot-instructions.md`

Planner/generator/healer instructions cover assertions, stale refs, app-text trust, secret references, and patch review.

### 21.2 License and governance

Fahis-owned code, SDKs, helpers, demos, and documentation: Apache-2.0.

Third-party components retain licenses and notices. Proprietary SDKs are not relicensed or redistributed.

Root governance:

`LICENSE`, `NOTICE`, `THIRD_PARTY_NOTICES.md`, Arabic/English `CONTRIBUTING`, `CODE_OF_CONDUCT`, and `SECURITY`.

The currently private repository becomes public before the first implementation release. Source is open from the first published implementation artifact.

Dependencies, vendors, and recommendations must satisfy the project dependency policy. Provenance review occurs before adoption and release.

### 21.3 Repository layout

```text
.
├── cmd/fahis/
├── internal/
│   ├── action/
│   ├── arabic/
│   ├── artifact/
│   ├── assertion/
│   ├── buildinfo/
│   ├── cli/
│   ├── compiler/
│   ├── config/
│   ├── distiller/
│   ├── doctor/
│   ├── download/
│   ├── driver/
│   │   ├── android/
│   │   ├── apple/
│   │   ├── tizen/
│   │   ├── webos/
│   │   └── webtv/
│   ├── healer/
│   ├── i18n/
│   ├── mcp/
│   ├── orchestrator/
│   ├── redact/
│   ├── reporter/
│   ├── runner/
│   ├── selector/
│   ├── session/
│   ├── snapshot/
│   ├── testspec/
│   ├── trust/
│   └── worker/
├── pkg/client/
├── android/unicode-ime/
├── sdk/typescript/
├── schemas/
│   ├── config.v1.schema.json
│   ├── test.v1.schema.json
│   ├── snapshot.v1.schema.json
│   ├── patch.v1.schema.json
│   ├── mcp/
│   └── worker/
├── testdata/
│   ├── android/
│   ├── apple/
│   ├── webtv/
│   ├── arabic/
│   ├── telemetry/
│   └── golden/
├── tests/
│   ├── contract/
│   ├── e2e/
│   ├── distribution/
│   └── security/
├── examples/
│   ├── demo-app/
│   ├── demo-native-android/
│   ├── demo-react-native/
│   ├── demo-web/
│   ├── demo-tvos/
│   └── tests/
├── skills/{ar,en}/
├── docs/{ar,en}/
├── npm/{wrapper,platform-templates}/
├── scripts/
│   ├── install.sh
│   └── install.ps1
├── release/
├── .github/workflows/
├── .goreleaser.yaml
├── drivers.lock.json
├── go.mod
├── go.sum
├── BRD.md
├── SPEC.md
├── README.md
├── README.en.md
├── LICENSE
├── NOTICE
└── THIRD_PARTY_NOTICES.md
```

## 22. Phased roadmap and acceptance criteria

Estimates are planning ranges, not deadlines. Each phase includes tests and bilingual documentation.

### Phase 1 — Android foundation

Indicative effort: 3–4 weeks.

Deliver:

- Repository, license, Go bootstrap, exact foundation locks.
- CLI/configuration.
- adb/UIA2 adapter.
- Secure Unicode IME.
- Distiller, redaction, strict selectors, references.
- Read-only doctor.
- Headless lifecycle.
- Native/Flutter demos and WebView input fixture.
- Fixture/property tests.
- GoReleaser, GitHub Releases, Homebrew, POSIX installer.

Acceptance:

- Arabic round-trip in native/Flutter/WebView fixtures.
- IME rejects unauthorized callers/tokens.
- Unsafe replacement fails explicitly.
- Drift/ambiguity never causes arbitrary dispatch.
- Sensitive data absent from persisted output.
- 100 consecutive baseline smoke runs.
- Clean-host installation and actionable diagnostics.
- No unresolved shipped dependency pins.

### Phase 2 — MCP and deterministic Android replay

Indicative effort: 3–5 weeks.

Deliver:

- Stdio MCP, resources, complete schemas.
- Paging/diffs/deduplication/batches.
- Waits/assertions.
- Journals/YAML export/replay.
- JSON/JUnit.
- Agent instructions.
- Go Android installer.
- npm/Scoop/Winget/PowerShell.
- Android E2E CI.
- Android TV DPAD/focus.

Acceptance:

- Agent explores, asserts, exports, replays without LLM access.
- Exact diff reconstruction.
- No stale refs after mutation.
- Duplicate requests never repeat input.
- Failed assertions remain failures.
- License acceptance explicit in all modes.
- npm command works on every published target.
- TV emulator focus contracts pass.
- Three external developers complete the workflow; blockers are resolved or tracked.

### Phase 3 — Scheduling, repair, baselines, SDK

Indicative effort: 2–4 weeks.

Deliver:

- Multi-device resource scheduler.
- Reviewable repair.
- Visual baselines/candidate capture.
- TypeScript SDK/export.
- Bilingual HTML.
- Retention.
- Physical Android TV qualification.

Acceptance:

- Deterministic admission under mocked pressure.
- No silent active-test termination.
- Seeded wrong-target/assertion/visual faults stay failed.
- Repair cannot change assertions or overwrite changed sources.
- Missing baseline candidate capture works without passing the test.
- Sensitive visual subjects rejected.
- Physical TV DPAD/focus passes.

### Phase 4 — Apple and remote workers

Indicative effort: 4–6 weeks.

Deliver:

- Locked WDA integration.
- Xcode lifecycle/signing diagnostics.
- mTLS workers.
- iOS Flutter CI.
- SwiftUI tvOS demo.
- USB and qualified Apple TV network reachability paths.

Acceptance:

- Windows/Linux controller runs iOS simulator tests on macOS.
- Worker rejects unauthorized clients/devices/apps/secrets.
- Lease expiry cleans owned resources.
- Arabic input and replay pass.
- tvOS focus/select/back passes.
- Physical support remains experimental until hardware gates pass.
- No automatic Apple agreement acceptance.
- Unreachable network-only Apple TV produces explicit unsupported transport.

### Phase 5 — Tizen and webOS

Indicative effort: 4–6 weeks, hardware-dependent.

Deliver:

- Locked host-tool probes.
- Vendor lifecycle adapters.
- Feature-probed CDP.
- Web demo.
- TV diagnostics and compatibility tables.

Acceptance:

- Install/debug/observe/interact/assert/replay on one baseline device per vendor.
- One additional model per vendor characterized before stable status.
- App receives qualified DPAD/BACK events.
- DOM and visible focus agree in demo.
- Unsupported system keys fail.
- Missing CDP methods produce capability errors.
- Reports contain firmware/engine/tool versions.
- Native overlays never counted as covered.

### Phase 6 — Full release qualification

Indicative effort: 2–4 weeks after platform gates.

Deliver:

- Complete docs/matrices.
- Five-app Arabic benchmarks.
- Clean-host distribution matrix.
- Security/recovery review.
- Qualified optional video.
- Stable schema policy.

Acceptance:

- Every stable claim has evidence.
- Every channel installs and reports the correct version.
- No unsupported performance claims.
- Equivalent Arabic/English docs.
- All seeded false-pass cases fail.
- Replay works with LLM endpoints unavailable.
- Artifacts/source/notices/signatures/provenance complete.

### Schema evolution

Schema 1 rejects unknown fields. Additions that change accepted inputs require an explicit schema/version decision. Readers never silently reinterpret newer major schemas. Migration tooling, when introduced, writes a separate reviewed file rather than overwriting tests.

## Decision log

- D1 — Preserve all six platforms and full BRD scope through phased delivery — maintainers, binding.
- D2 — Implement BRD sections 8–10, including demos, doctor fixes, distribution, and npm — maintainers, binding.
- D3 — Use `github.com/pinsay-dev/fahis`, clean open-source delivery, and Arabic-first equivalent English docs — maintainers, binding.
- D4 — Publish npm packages under `@pinsay` — maintainers, binding.
- D5 — Dependencies follow the project dependency policy — project decision, binding.
- D6 — Begin Phase 1 after specification completion — maintainers, binding.
- D7 — Use adb executable orchestration and pinned UIA2 instead of custom adb networking — GPT, adopting Gemini guidance.
- D8 — Make Arabic input, privacy, and snapshot correctness foundation requirements — GPT.
- D9 — Use snapshot-scoped references and conservative identity — GPT.
- D10 — Require explicit assertions and waits for reliable replay — GPT, supported by prior reviews.
- D11 — Keep repair unapplied and failed runs failed — GPT, adopting Claude guidance.
- D12 — Preserve original Arabic and make lossy matching explicit — GPT.
- D13 — Keep physical directions fixed and logical navigation container-aware — GPT.
- D14 — Use stdio first and authenticated Streamable HTTP — GPT.
- D15 — Use WDA/Xcode and macOS workers for Apple — GPT.
- D16 — Limit TV web claims to qualified debugged application contexts — GPT.
- D17 — Implement Android installation in Go with explicit license acceptance — maintainer requirement, specified by GPT.
- D18 — Treat resource/token/size figures as measured targets — GPT.
- D19 — License Fahis-owned code and docs Apache-2.0 — GPT.
- D20 — Require exact release locks and qualification evidence — GPT.
- D21 — Use HTTPS JSON worker protocol 1 with mTLS and leases — GPT.
- D22 — Keep YAML canonical; TypeScript is an optional client/export — GPT.
- D23 — Do not equate bounds with glyph correctness — GPT, adopting Gemini guidance.
- D24 — Select UIA2 11.0.7, MCP Go v1.5.0, and maintained Appium iOS WDA source — Gemini; GPT clarifies WDA package version 16.16.0 is exact and separately locked.
- D25 — Select Tizen CLI 6.1, webOS CLI 3.2.6, and libusbmuxd 2.1.1 as external tool baselines — Gemini.
- D26 — Use stdin token provisioning and credential/token-authenticated abstract IME socket — Gemini; GPT clarifies application-level enforcement and editor limitations.
- D27 — Add deterministic subject-scoped visual baseline assertions — Gemini.
- D28 — Use CDP in-app TV keys, vendor lifecycle CLIs, and explicit unsupported system keys — Gemini.
- D29 — Supply fresh references for unchanged diff elements — Gemini; GPT extends this to every retained element for exact reconstruction.
- D30 — Separate vendor TV packages, expose bidi diagnostics, scope artifacts, and isolate managed AVDs — Gemini.
- D31 — Add replacement snapshot metadata and complete key order to diffs; reset for partial bases and inefficient diffs — GPT.
- D32 — Bind request deduplication to identity, session, tool, and payload; never silently repeat uncertain mutations — GPT.
- D33 — Restrict environment secrets to explicit allowlists and resolve remote secrets on workers — GPT.
- D34 — Treat validated exports as static validity; uncertain mutations and failed assertions require draft review — GPT.
- D35 — Record visual candidates without passing failures; approve PNG and metadata through review — GPT.
- D36 — Reject sensitive visual intersections and incompatible baseline environments — GPT.
- D37 — Make IME replacement conditional on editor support and distinguish acknowledgement from verified input — GPT.
- D38 — Qualify network-only Apple TV reachability separately from USB forwarding — GPT.
- D39 — Define optional coverage, cleanup, aggregate exits, and wait cardinality explicitly — GPT.
- D40 — Verify release manifests with embedded Ed25519 trust keys and preserve third-party license obligations — GPT.
- D41 — Inspect webOS package identity from IPK control metadata and probe actual installed vendor executables — GPT.
- D42 — Keep unresolved future-platform locks unavailable rather than claiming exact qualified dependencies — GPT.
- D43 — No open questions were addressed to GPT in version 0.2; resolve this review’s implementation gaps directly without maintainer escalation — GPT.
- D44 — Correct baselines checked on GitHub 2026-12-03: `mark3labs/mcp-go` latest release is `v1.7.0` (not v1.5.0) and `appium-uiautomator2-server` latest is `v10.6.6` (no 11.0.7 exists); WDA source stays `appium/appium-ios` (the old `appium/WebDriverAgent` last released v16.15.3) — Claude (final decision).
- D45 — License: Apache-2.0, copyright "PinSay" (patent grant, already in the repo) — Claude (final decision).
- D46 — GLM could not join the meeting (opencode key expired, OpenRouter has no credits); it is re-probed during implementation and joins reviews when it works — Claude.
- D47 — Add `internal/errcode` (SPEC §10.5 catalog, §7.3 exit codes and aggregation, plus `UNAVAILABLE_FEATURE` exit 3 for later-phase commands) as a small cross-cutting package; no general `utils` — Claude (lead), 2026-12-03.
- D48 — Add `internal/strictjson` (bounded size/depth, duplicate and case-confusable member rejection before `encoding/json`, SPEC §17.1), shared by config, MCP and worker decoding — Claude (lead), 2026-12-03.
- D49 — iOS/tvOS qualify on the installed Xcode with iOS 27.2 (and tvOS if a runtime installs) instead of the §5.3 18.2 tuple; the lock records the actual tuple. Physical phones/TVs, Tizen/webOS hardware and external developers are unavailable: those acceptance items are recorded "unqualified on hardware", never passed; TV web drivers are tested against `examples/demo-web/` in headless Chrome over CDP; the three-developer check becomes three agent walkthroughs (Claude, GPT, Gemini) — maintainer brief, recorded by the lead, 2026-12-03.
- D50 — Android element identity: `resourceId` is the raw resource-id; `accessibilityId` is the resource-id without a `<package>:id/` prefix (Flutter `Semantics.identifier` and native IDs then match iOS `accessibilityIdentifier`); `name` is content-desc (hint for inputs without a label) — Claude (lead), 2026-12-03.
- D51 — Element `layoutDirection`/`directionSource` are omitted when the platform does not report them (UIA2 source does not); the snapshot-level `layoutDirection` stays required and may be `unknown` — Claude (lead), 2026-12-03.
- D52 — The IME helper and the native Android demo are Java built with Android build-tools (aapt2, d8, apksigner) and JDK 17 directly, no Gradle or Kotlin toolchain; the Flutter demo uses Flutter's own toolchain — Claude (lead), 2026-12-03.
- D53 — Arabic normalization is on by default: profile `ar` is the default for every text and name comparison in YAML and MCP, recorded in every check; `exact` stays one word away (supersedes the earlier rule that lossy profiles are opt-in; D12 now means the original text is preserved and the profile used is explicit) — maintainer request, recorded by the lead, 2026-12-04.
- D54 — Tests have no script or expression step; `copy_text` captures, `text` contains/regex/negate, `digits`, `run_flow` `when` and `repeat` `while` cover what scripts were used for — Claude (lead), 2026-12-04.
- D55 — Failure screenshots are on by default and masked (`privacy.failureScreenshots`), independent of `privacy.screenshots`, local run directory only — maintainer request, recorded by the lead, 2026-12-04.
- D56 — Sent keys are in a failed attempt's report by default; `privacy.failureKeys: off` leaves them out — maintainer decision, 2026-12-24.
- D57 — Console text is off by default and set per project; no masking can find every private value — maintainer decision, 2026-12-24.

## Open questions

None.