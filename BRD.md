# PRD & Technical Architecture: Fahis (فاحِص)
**Tagline:** Arabic-First, AI-Native Mobile & Smart TV Test Automation Framework

## 1. Executive Summary & Vision
Fahis (`fahis`) is a high-performance, open-source, AI-native E2E test automation framework for Mobile (Android, iOS) and Smart TVs (Android TV, Apple TV, Samsung Tizen, LG webOS). Unlike legacy tools (Appium) or JVM-heavy runners (Maestro), Fahis is built around a zero-dependency Go Core Engine that talks directly to device protocols, manages host resources intelligently, runs headless by default, and exposes a token-optimized MCP Server so AI coding agents (Claude Code, Cursor…) can explore apps, generate test plans, compile deterministic test scripts, and self-heal failures with minimal token use.

## 2. Core Design Principles
1. Go-First Orchestrator: single binary, sub-second cold start, ~20MB RAM, goroutines.
2. AI-Native & Token-Minimalist: MCP server distills XML/DOM trees into compact indexed JSON/YAML (~300 tokens vs 20,000), diff-only screen updates, batched actions, compiles successful AI sessions into deterministic zero-token code.
3. Headless by default (-no-window / simctl), optional --headed.
4. Resource-aware scheduling: inspect free RAM and CPU cores, decide safe parallel workers or fall back to sequential.
5. Arabic-first: RTL gesture inversion, Arabic text normalization (Hamza/Alef/Ta-Marbuta), bilingual CLI, reports and agent skills.
6. Cross-platform: Windows, macOS, Linux; local Android/TV; local or remote macOS for iOS/tvOS.

## 3. Architecture
[AI Agents: Claude / Cursor] & [Developer SDK: TypeScript / YAML] → (MCP via stdio/SSE or gRPC/IPC) → FAHIS CORE ENGINE (Go):
- MCP Server & Tools (mcp-go)
- Resource-Aware Orchestrator (gopsutil RAM/CPU scheduler)
- Smart UI Distiller (diff + indexing + Arabic normalizer)
- AI-to-Code Compiler & Cache (deterministic replay + local self-healer)
- Unified Driver Abstraction Layer → Android/Android TV (gadb / UIAutomator2), iOS/tvOS (go-ios / WDA), Samsung & LG TVs (chromedp / CDP)

Libraries: spf13/cobra; mark3labs/mcp-go; shirou/gopsutil; electricbubble/gadb + UIAutomator2 server over TCP; danielpaulus/go-ios + WebDriverAgent HTTP client + xcrun simctl; chromedp for Tizen/webOS web apps.

## 4. Functional Requirements
FR-1 Smart Resource & Lifecycle Orchestrator: pre-flight free RAM/CPU check; auto-scaling workers (reserve 2.5GB per Android emulator, 2GB per iOS sim), warn if workers exceed capacity, throttle or go sequential under 3GB free; headless lifecycle (emulator -avd X -no-window -no-audio -no-boot-anim; simctl boot; Simulator.app only with --headed); screenshots/video from memory (adb exec-out screencap / simctl io screenshot).
FR-2 Unified Driver: Go Driver interface: Tap(id), Fill(id,text), Swipe(dir), LongPress(id); TV PressKey(DPAD_UP/DOWN/LEFT/RIGHT/SELECT/BACK/HOME), GetFocusedElement(). Remote macOS worker nodes in fahis.config.json so Windows/Linux hosts run iOS tests over HTTP/gRPC.
FR-3 Smart UI Distiller: strip non-interactive wrappers; keep interactive controls, visible text, inputs, TV focus; sequential numeric IDs [1],[2]… so AI uses tap(1); get_screen_diff returns only changed nodes (~85–95% token cut); execute_batch runs an array of commands in one call and returns final state.
FR-4 AI-to-Code & Local Self-Healing: after an AI completes a flow via MCP, export a deterministic test (TypeScript SDK or YAML) with multi-attribute fingerprints (text, ID, bounds, role); fahis run replays with zero LLM calls; on broken locator, local fuzzy matcher (normalized AR/EN text, sibling position, coordinates) heals and updates the script locally before escalating to an LLM.
FR-5 Arabic-First: normalization (أ/إ/آ→ا, ة→ه, ى→ي, strip tashkeel); RTL-aware swipeNext()/swipeBack() invert horizontal vectors for ar/he/ur locales; fahis init --lang ar|en generates localized agent skills (.cursor/rules/fahis.mdc, CLAUDE.md, .github/copilot-instructions.md) and AR/EN HTML/JSON reports.

## 5. Roadmap
Phase 1 (weeks 1–3): Go module + cobra (init, doctor, run, mcp); ResourceOrchestrator + headless Android emulator; gadb + UIAutomator2 (tree, Tap, Fill, Swipe, DPAD); UIDistiller (pruning, indexing, Arabic normalizer, diffing).
Phase 2 (weeks 4–5): mcp-go server tools start_session, get_screen, get_screen_diff, execute_batch, press_dpad, save_test; fahis init agent skills (planner, generator, healer) for Claude Code and Cursor; YAML/TS exporter + zero-token replay runner.
Phase 3 (weeks 6–8): go-ios + WDA for iOS/tvOS; headless simctl; remote worker mode (fahis worker).
Phase 4 (weeks 9–10): chromedp driver for Tizen/webOS mapped to same distilled format; local fuzzy healer; bilingual HTML reporter with failure screenshots/videos.

## 6. Repo structure
cmd/fahis/; internal/{orchestrator, driver/{android,ios,webtv}, distiller, mcp, compiler, healer, reporter}; skills/; sdk/typescript/; go.mod; README.md.

## 7. First prompt for next session
"Act as a Principal Systems & Test Automation Architect… start Phase 1: init Go project, internal/orchestrator (gopsutil, headless Android emulator by default), internal/distiller with unit tests for XML pruning, element indexing, Arabic normalization."

## 8. Self-Testing & Verification Strategy
1. **Unit & fixture tests (`testdata/`):** real Arabic and English Android (UIAutomator2) and iOS (WDA) XML dumps, plus mocked `gopsutil` telemetry, test `UIDistiller` (pruning, indexing, diffing), the Arabic normalizer and `ResourceOrchestrator` (worker count, sequential fallback under 3GB free) without booting any emulator. Golden files hold the expected distilled output, and each fixture records its token count so the token claim is measured, not assumed.
2. **Kitchen-sink demo app (`examples/demo-app/`):** a small Flutter app with a login form, long scrollable lists, IDs that change between builds (to test the healer), an Arabic/English (RTL/LTR) toggle, and D-Pad-focusable cards. It is the deterministic E2E benchmark in CI.
   - Flutter covers Android, Android TV and iOS. It does not officially cover tvOS or LG webOS, and Samsung Tizen needs the separate `flutter-tizen` toolchain. The TV web drivers (Phase 4) therefore need a small web build of the same screens (`examples/demo-web/`).
   - Flutter apps expose their UI to UIAutomator2/WDA only through the accessibility tree (`Semantics`), so the demo app sets semantics labels/identifiers on every control. This also checks that Fahis works on Flutter apps.

## 9. Zero-Dependency Distribution & Setup (`fahis doctor`)
1. **Single binary:** one self-contained binary (~15–25MB) per OS/arch, built and released with GoReleaser. No Node.js, Python or Java is needed for core, YAML replay or MCP.
   - Channels: Homebrew tap, Scoop and Winget, `curl … | sh` and a PowerShell install script, GitHub Releases with checksums.
   - **npm/npx** (`npx fahis init`, `npm i -D fahis`): GoReleaser publishes one npm package per platform holding only the binary (`@fahis/darwin-arm64`, `@fahis/darwin-x64`, `@fahis/linux-x64`, `@fahis/linux-arm64`, `@fahis/win32-x64`), each with `os`/`cpu` fields, as `optionalDependencies` of a thin `@fahis/cli` wrapper whose `bin` script finds the installed platform package and runs the Go binary. The unscoped `fahis` package re-exports `@fahis/cli` so `npx fahis` works. Node is needed only for this channel, never for Fahis itself. Pin all versions to the same release.
   - Names (checked 2026-12-03): `fahis` and `@fahis/cli` are not published on npm; the `@fahis` org still has to be registered.
2. **`fahis doctor` and `--fix`:** checks host RAM/CPU/disk, `adb` and the emulator, an AVD and hardware acceleration (HVF on macOS, KVM on Linux, WHPX/AEHD on Windows), and on macOS Xcode, `xcrun simctl` and WDA. Each failed check prints the exact fix, in Arabic or English.
   - `--fix` installs the Android command-line pieces (`platform-tools`, `emulator`, one system image, an AVD) under `~/.fahis/android-sdk` when Android Studio is not installed, after showing the size and asking (or `--yes`).
   - Google's `sdkmanager` needs a Java runtime. To keep "no Java", Fahis reads Google's SDK repository manifest and downloads and unpacks the packages itself in Go, and shows the Android SDK licence for the user to accept. It never accepts the licence silently.
   - `--fix` never installs Xcode. It only prints the steps.

## 10. Roadmap and repo changes from §8–9
- Phase 1 adds `testdata/` fixtures and golden files, the first cut of `examples/demo-app/` (login, list, RTL toggle), `fahis doctor` (checks only), and GoReleaser with Homebrew, curl and GitHub Releases.
- Phase 2 adds the npm channel (`@fahis/cli` + platform packages), Scoop/Winget, `doctor --fix` for Android, and CI E2E against the demo app on a headless Android emulator.
- Phase 3 adds iOS to the demo-app CI job (macOS runner) and the doctor's Xcode/simctl/WDA checks.
- Phase 4 adds `examples/demo-web/` for Tizen/webOS, D-Pad cards and the changing-ID screens for the healer benchmark.
- Repo: add `testdata/`, `examples/demo-app/`, `examples/demo-web/`, `npm/` (wrapper + platform package templates), `.goreleaser.yaml`, `scripts/install.sh`, `scripts/install.ps1`, `internal/doctor/`.
