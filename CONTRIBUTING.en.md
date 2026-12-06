# Contributing to Fahis

[اقرأ بالعربية](CONTRIBUTING.md)

We welcome contributions to **Fahis**, including bug reports, feature proposals, code changes, and documentation updates.
This guide describes our workflow and quality standards to keep contributions clear and easy to review.

## Reporting a Bug

Before opening a new issue, please follow these steps:

1. Search existing open and closed issues first to avoid duplicates.
2. Open a new issue using the **Bug Report** form on GitHub.
3. Include the output of `fahis version --dependencies` so we know your Fahis and tool versions.
4. Include the output of `fahis doctor --json` to show your environment and device state.
5. Specify your operating system and its version accurately.
6. Specify the target platform (`android`, `android-tv`, `ios`, `tvos`, `tizen`, or `webos`).
7. Provide clear, sequential reproduction steps.
8. Describe both the expected behavior and the actual behavior.
9. Remove all secrets, tokens, keys, and personal data before submitting.
10. Do not report security vulnerabilities in public issues; see [SECURITY.md](SECURITY.md) for private reporting instructions.

## Proposing a Change

If you want to add a new feature or change existing behavior:

1. Open a **Feature Request** issue to discuss the idea before writing large amounts of code.
2. Explain the problem being solved and why existing options are insufficient.
3. Describe the proposed behavior and any expected impact on CLI flags, protocols, or backwards compatibility.
4. List any alternatives you considered and why you prefer the proposed approach.
5. For small, self-contained improvements (such as clear bug fixes or documentation edits), you may open a pull request directly.

## Development Setup

To set up your local development environment and verify your changes:

1. Install **Go 1.27** (or the version specified in `go.mod`).
2. Clone the repository locally:
   ```sh
   git clone https://github.com/pinsay-dev/fahis.git
   cd fahis
   ```
3. Create a new branch for each task or fix instead of working directly on `main`.
4. Run the local verification script before opening any pull request:
   ```sh
   sh scripts/check.sh
   ```
5. To verify cross-OS compatibility when relevant, run:
   ```sh
   sh scripts/test-crossos.sh
   ```
6. Make sure all checks and tests pass locally, as GitHub Actions CI minutes are currently off.

## Code Rules

All code in Fahis follows these rules:

- **Formatting:** All Go files must be formatted with `gofmt`.
- **Static analysis:** Code must pass `go vet ./...` and `go tool staticcheck ./...` with no warnings or errors.
- **Tests next to code:** Write unit tests in `*_test.go` files inside the same package next to the code they test.
- **Test fixtures (`testdata/`):** All fixtures under `testdata/` must be synthetic or consented with documented provenance.
- **Data protection:** Never commit real user data, secrets, keys, or access tokens anywhere in the repository.
- **No `utils` package:** Do not create generic `utils`, `common`, or `helpers` packages; place functions in the package that owns their domain responsibility.
- **New dependencies:** Do not add any new external dependency without prior discussion with the maintainers.
- **Dependency notices:** Every approved external dependency must include a corresponding row in [THIRD_PARTY_NOTICES.md](THIRD_PARTY_NOTICES.md).
- **Focused changes:** Keep each pull request scoped to one clear change without unrelated refactoring.

## Commit Messages

Use the `<area>: <what>` format to state the affected area and the change concisely.
Examples of acceptable commit messages:

- `distiller: strip duplicate whitespace from accessibility tree`
- `android: handle offline device state during doctor check`
- `docs: add troubleshooting section for ADB authorization`

Write commit messages in concise imperative English describing only what changed.
Avoid vague messages such as `fix bug` or `update code`.

## Documentation Rule

Fahis documentation is bilingual from day one, with Arabic and English treated equally.
Every documentation change must update both languages together in the same pull request:

- Arabic documentation under `docs/ar/`
- English documentation under `docs/en/`

Updates to only one language will not be accepted, and both versions must convey the same meaning accurately.

## License and DCO Sign-Off

Fahis is licensed under the **Apache License 2.0** (see [LICENSE](LICENSE)).
By contributing to this repository, you agree that your contributions are licensed under Apache-2.0.

Every commit must include a Developer Certificate of Origin (DCO) sign-off using `git commit -s`:

```sh
git commit -s -m "docs: update contributing guide"
```

This appends a `Signed-off-by: Your Name <your@email>` trailer to the commit message.
This sign-off certifies that you have the legal right to submit the contribution under the project's license.

## Code of Conduct

All participants in this project are expected to follow the [CODE_OF_CONDUCT.md](CODE_OF_CONDUCT.md).
We are committed to maintaining a respectful, welcoming, and safe environment for all contributors and users.

## Benchmark site

The benchmark page (https://pinsay-dev.github.io/fahis/) is generated from `docs/benchmark/`. How to update it:
[docs/benchmark/README.md](docs/benchmark/README.md).
