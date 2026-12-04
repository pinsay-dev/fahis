---
topic: distribution-matrix
title: Distribution Matrix
---


# Distribution matrix

Version: 0.0.0-SNAPSHOT-bf2e4b2

| Host | Arch | install.sh | install.ps1 | npm | homebrew | scoop | winget |
|---|---|---|---|---|---|---|---|
| macos | arm64 | pass | - | pass | pass | - | - |
| debian:12 | amd64 | pass | - | - | - | - | - |
| alpine:3.20 | amd64 | pass | - | - | - | - | - |
| node:22-bookworm | amd64 | - | - | pass | - | - | - |
| node:22-alpine | amd64 | - | - | pass | - | - | - |
| debian:12 | arm64 | pass | - | - | - | - | - |
| alpine:3.20 | arm64 | pass | - | - | - | - | - |
| node:22-bookworm | arm64 | - | - | pass | - | - | - |
| node:22-alpine | arm64 | - | - | pass | - | - | - |
| windows | arm64 | - | pass | pass | - | pass | pass [1] |
| windows | amd64 | - | pass | - | - | - | - |

Notes:

1. windows arm64 winget: validate only

Evidence: `tests/distribution/results/2026-12-04/` (matrix.jsonl, build.json, logs), Phase 6 run L69 on 2026-12-04.
