# Upstream ECR traces (test fixtures only)

Copied byte for byte for qa's acceptance tests (`tests/qa/ecr`). Not part of the Fahis binary.

| File here | Source | Commit | License |
|---|---|---|---|
| `mat-tiny-todo-first-task.trace.json`, `mat-tiny-todo-first-task.params.json` | `pierridotite/mobile-agent-testers` `traces/demo-app/malik/tiny-todo-first-task.*` | `9c921cbf3fcb0012d61cb6aa94cc4f94e1714cac` | MIT |
| `mat-tiny-todo-one-tasks.trace.json`, `mat-tiny-todo-one-tasks.params.json` | `pierridotite/mobile-agent-testers` `traces/demo-app/malik/tiny-todo-one-tasks.*` | `9c921cbf3fcb0012d61cb6aa94cc4f94e1714cac` | MIT |
| `ecr-tiny-todo-first-task.trace.json` | `pierridotite/explore-compile-replay` `packages/adapter-maestro/device/tiny-todo-first-task.trace.json` | `96b41f0072a1e8ad55e4cb2f32a51b197e20f845` | Apache-2.0 |
| `ecr-anna-first-item-mobile.trace.json`, `ecr-anna-renames-an-item-mobile.trace.json` | `pierridotite/explore-compile-replay` `packages/adapter-maestro/examples/` | `96b41f0072a1e8ad55e4cb2f32a51b197e20f845` | Apache-2.0 |

The params files hold a throwaway test password (`only-for-this-test`), not a credential; the tests check that it never
appears in Fahis output.

## mobile-agent-testers (MIT)

```
MIT License

Copyright (c) 2026 Pierre Raffalli

Permission is hereby granted, free of charge, to any person obtaining a copy
of this software and associated documentation files (the "Software"), to deal
in the Software without restriction, including without limitation the rights
to use, copy, modify, merge, publish, distribute, sublicense, and/or sell
copies of the Software, and to permit persons to whom the Software is
furnished to do so, subject to the following conditions:

The above copyright notice and this permission notice shall be included in all
copies or substantial portions of the Software.

THE SOFTWARE IS PROVIDED "AS IS", WITHOUT WARRANTY OF ANY KIND, EXPRESS OR
IMPLIED, INCLUDING BUT NOT LIMITED TO THE WARRANTIES OF MERCHANTABILITY,
FITNESS FOR A PARTICULAR PURPOSE AND NONINFRINGEMENT. IN NO EVENT SHALL THE
AUTHORS OR COPYRIGHT HOLDERS BE LIABLE FOR ANY CLAIM, DAMAGES OR OTHER
LIABILITY, WHETHER IN AN ACTION OF CONTRACT, TORT OR OTHERWISE, ARISING FROM,
OUT OF OR IN CONNECTION WITH THE SOFTWARE OR THE USE OR OTHER DEALINGS IN THE
SOFTWARE.
```

## Explore-Compile-Replay (Apache-2.0)

```
Explore-Compile-Replay (ECR)
Copyright 2026 Pierre Raffalli
https://github.com/pierridotite/explore-compile-replay
```

Licensed under the Apache License, Version 2.0: https://www.apache.org/licenses/LICENSE-2.0
