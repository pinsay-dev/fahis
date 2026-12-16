# Release checklist

Run `sh scripts/release-readiness.sh --dist dist` on the release commit after `goreleaser release --snapshot` or the
real build. It prints `PASS`, `FAIL` or `SKIP` per gate and exits 1 if any gate fails. A release is blocked while any
line says `FAIL` (SPEC section 19.5). Run it in a full clone: a shallow checkout fails the `repo` gate because the history gates need full history (`git fetch --unshallow`). Arabic version: [CHECKLIST.ar.md](CHECKLIST.ar.md).

## Gates (SPEC section 19.5)

| Gate | Check | Readiness line or manual step |
|---|---|---|
| Required tests fail | Go tests and the docs tests pass | `PASS go-test`, `PASS docs-test` |
| Required tests fail | Race, vet and staticcheck pass; Linux and Windows unit tests pass | Manual: `sh scripts/check.sh`, then `sh scripts/test-crossos.sh unit` |
| Required tests fail | Live Android suite passes on the emulator, including the no-LLM replay | Manual: `go test -tags e2e ./tests/e2e` with `FAHIS_E2E_SERIAL` on the Fahis emulator; see `qualification/android-emulator.md` |
| Locks contain unresolved shipped dependencies | No empty `sha256` in `drivers.lock.json` | `PASS locks-hashes` |
| Hashes, signatures or notices are missing | `LICENSE`, `NOTICE`, `THIRD_PARTY_NOTICES.md`, `SECURITY.md`, contributing files and code of conduct exist | `PASS legal-files` |
| Hashes, signatures or notices are missing | The signed manifest verifies against the release key | `PASS manifest-signature` (needs `--dist`; `SKIP` is not a pass) |
| Hashes, signatures or notices are missing | SBOM produced and provenance attached | Manual (devops): `syft` on the release host |
| The Android keyboard is missing | `internal/imeapk/apk/fahis-ime.apk` is committed, signed with the release certificate (not a debug one), built from the current source, and inside the binaries of all six npm packages and all six GitHub archives | `PASS ime-apk` (packages and archives are checked only with `--dist`; needs Android build-tools 36.0.0) |
| The Android keyboard is missing | A clean install types a password on Android | Manual, after publishing: run the `packaged-android` workflow with `npm_version` set to the release |
| npm versions diverge | Wrapper, every optional dependency and every packed package carry one version | `PASS npm-versions` (with `--dist`, it also reads the packed tarballs) |
| Arabic or English docs are missing | Every required topic exists in both languages | `PASS docs-test` |
| A stable platform lacks evidence | Every `qualified` row of both support matrices links an existing file in `qualification/` | `PASS docs-test` (`TestSupportMatrixClaimsHaveEvidence`) |
| Dependency provenance violates the policy | No module on the deny list; no tracked `.apk`, `.ipa` or `.mp4` except the signed Android keyboard | `PASS deny-vendors`, `PASS no-binary-media` |
| Security regressions remain unresolved | The security review's findings are fixed and its fix pass is approved | Manual: `REVIEW-p6-fix-gpt.md` and the reviewer's verdict on the release commit |

## Release steps

Each step marked "maintainer approval" needs an explicit yes from a maintainer before it runs: publishing, public
changes, new services and history rewrites.

1. Generate the release Ed25519 key, put its public key in the binary and the installer templates, keep the private
   key off the repository, and re-sign the manifest. The key is a secret: never print, log or commit it.
2. Install `syft` on the release host, produce the SBOM and the provenance, and re-run the readiness script with
   `--dist`.
3. Create the Homebrew tap, the Scoop bucket and the Winget submission. **maintainer approval** (new services and public).
4. Push the repository, create the tag and the GitHub Release. **maintainer approval** (pushing release tags).
5. Publish `@pinsay/fahis` and the six platform packages to npm, all at the same version. **maintainer approval**
   (publishing packages).
6. Make the repository public. **maintainer approval** (public).

macOS signing/notarization: off (no Apple Developer account); set MACOS_SIGN_P12, MACOS_SIGN_PASSWORD, MACOS_NOTARY_ISSUER_ID, MACOS_NOTARY_KEY_ID, MACOS_NOTARY_KEY to turn it on.
