# Upstream test fixtures

Every file in this folder is a trace copied unchanged from a public repository. They are test data for
`internal/ecr` and are not part of Fahis's own work. Each hash recorded in `hash_test.go` is the `# Trace hash`
line of the trace's compiled `.flow.yaml` in the ECR repository.

## mobile-agent-testers

- Repository: https://github.com/pierridotite/mobile-agent-testers
- Commit: 9c921cbf3fcb0012d61cb6aa94cc4f94e1714cac
- Licence: MIT
- Copyright (c) 2026 Pierre Raffalli

| File here | Original path | Status |
|---|---|---|
| `mat-tiny-todo-first-task.trace.json` | `traces/demo-app/malik/tiny-todo-first-task.trace.json` | copied unchanged |
| `mat-tiny-todo-one-tasks.trace.json` | `traces/demo-app/malik/tiny-todo-one-tasks.trace.json` | copied unchanged |

## explore-compile-replay

- Repository: https://github.com/pierridotite/explore-compile-replay
- Commit: 96b41f0072a1e8ad55e4cb2f32a51b197e20f845
- Licence: Apache-2.0
- Copyright 2026 Pierre Raffalli

| File here | Original path | Status |
|---|---|---|
| `ecr-device-tiny-todo-first-task.trace.json` | `packages/adapter-maestro/device/tiny-todo-first-task.trace.json` | copied unchanged |
| `ecr-device-tiny-todo-one-tasks.trace.json` | `packages/adapter-maestro/device/tiny-todo-one-tasks.trace.json` | copied unchanged |
| `ecr-anna-first-item-mobile.trace.json` | `packages/adapter-maestro/examples/anna-first-item-mobile.trace.json` | copied unchanged |
| `ecr-anna-renames-an-item-mobile.trace.json` | `packages/adapter-maestro/examples/anna-renames-an-item-mobile.trace.json` | copied unchanged |
