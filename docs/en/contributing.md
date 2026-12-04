---
topic: contributing
title: Contributing
---

# Contributing

This page is a short pointer. The full guide is [CONTRIBUTING.en.md](../../CONTRIBUTING.en.md), which covers reporting bugs, proposing changes, development setup, code rules and commit messages.

- Run `sh scripts/check.sh` before you open a change. It checks formatting, runs `go vet` and `staticcheck`, and runs the tests.
- Put each test next to the code it tests.
- Fahis is licensed under the Apache License 2.0, and your contributions are licensed under the same license.
- Every commit needs a Developer Certificate of Origin sign-off. Add it with `git commit -s`, as the full guide describes.
- A documentation change updates both `docs/en/` and `docs/ar/` in the same pull request.
