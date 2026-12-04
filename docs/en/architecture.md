---
topic: architecture
title: Architecture
---

# Architecture

Fahis separates platform-specific transport and device lifecycle from common automation semantics (observation distillation, redaction, snapshot references, selectors, assertions, replay, and reporting). The Phase 3 packages (`orchestrator`, `healer`, `artifact`, and the HTML reporter) are delivered on the integration branch and are not released.

## Component Diagram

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

## Go Packages

| Package | Responsibility |
|---|---|
| `cmd/fahis` | Process entry |
| `internal/cli` | Cobra commands and exit handling |
| `internal/config` | Strict loading and precedence |
| `internal/errcode` | Error catalog and exit-code aggregation |
| `internal/strictjson` | Strict JSON decoding (duplicate/case-confusable rejection) |
| `internal/session` | Leases, serialization, recovery |
| `internal/orchestrator` | Admission and resource scheduling (Phase 3) |
| `internal/driver` | Driver interfaces and capability types |
| `internal/driver/android` | `adb`, UIA2, and IME adapter |
| `internal/driver/apple` | WDA, Xcode tools, forwarding (Phase 4) |
| `internal/driver/webtv` | Shared CDP and DOM extraction (Phase 5) |
| `internal/driver/tizen` | Tizen lifecycle and debug discovery (Phase 5) |
| `internal/driver/webos` | webOS lifecycle and debug discovery (Phase 5) |
| `internal/distiller` | Tree conversion and pruning |
| `internal/snapshot` | References, paging, lineage, diffs |
| `internal/selector` | Strict matching and cardinality |
| `internal/arabic` | Matching profiles and bidi diagnostics |
| `internal/action` | Canonical actions |
| `internal/assertion` | Predicates and visual comparison (Phase 2–3) |
| `internal/testspec` | YAML and canonical test IR (Phase 2) |
| `internal/compiler` | Journal export (Phase 2) |
| `internal/runner` | Replay (Phase 2) |
| `internal/healer` | Repair evidence and patches (Phase 3) |
| `internal/mcp` | Tools, resources, transports (Phase 2) |
| `internal/worker` | Worker service and client (Phase 4) |
| `internal/doctor` | Checks and Android installer |
| `internal/artifact` | Storage and retention (Phase 3) |
| `internal/redact` | Text, logs, tree, image policy |
| `internal/reporter` | JSON, JUnit, HTML (Phase 2–3) |
| `internal/download` | Bounded verified downloads |
| `internal/trust` | Authentication and signatures |
| `internal/i18n` | Arabic and English messages |
| `internal/buildinfo` | Version and dependency data |
| `pkg/client` | Stable public Go client types when released |

Vendor TV packages import `webtv`; `webtv` does not import vendor packages. Imports remain acyclic, and there is no general-purpose `utils` package.
