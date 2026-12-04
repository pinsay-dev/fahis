---
topic: distribution-matrix
title: مصفوفة التوزيع
---


# مصفوفة التوزيع

الإصدار: 0.0.0-SNAPSHOT-bf2e4b2

| المضيف | المعمارية | install.sh | install.ps1 | npm | homebrew | scoop | winget |
|---|---|---|---|---|---|---|---|
| macos | arm64 | ناجح | - | ناجح | ناجح | - | - |
| debian:12 | amd64 | ناجح | - | - | - | - | - |
| alpine:3.20 | amd64 | ناجح | - | - | - | - | - |
| node:22-bookworm | amd64 | - | - | ناجح | - | - | - |
| node:22-alpine | amd64 | - | - | ناجح | - | - | - |
| debian:12 | arm64 | ناجح | - | - | - | - | - |
| alpine:3.20 | arm64 | ناجح | - | - | - | - | - |
| node:22-bookworm | arm64 | - | - | ناجح | - | - | - |
| node:22-alpine | arm64 | - | - | ناجح | - | - | - |
| windows | arm64 | - | ناجح | ناجح | - | ناجح | ناجح [1] |
| windows | amd64 | - | ناجح | - | - | - | - |

ملاحظات:

1. windows arm64 winget: validate only

الدليل: `tests/distribution/results/2026-12-04/` (matrix.jsonl و build.json والسجلات)، تشغيل المرحلة 6 L69 بتاريخ 2026-12-04.
