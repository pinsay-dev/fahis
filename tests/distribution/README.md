# Distribution tests

Scripts that check Fahis installs through every channel and reports the right version.

## Clean-host matrix

```sh
sh tests/distribution/matrix.sh <out dir>
```

Run from the repo root on macOS. It builds a GoReleaser snapshot (`--skip=sbom` when `syft` is absent; `build.json`
and the log say which), signs the manifest with the development key (`$FAHIS_DEV_SIGNING_KEY`, default
`~/tmp/fahis-dev-signing.key`) as `scripts/install_test.sh` does, builds the npm tarballs, renders the Scoop, Winget and
cask manifests with the local server as base URL, serves them (`python3 -m http.server`, free port, stopped on exit)
and runs every cell:

| File | Cells |
|---|---|
| `matrix-mac.sh` | macOS: `install.sh`, `npm`, `homebrew` (local tap, always uninstalled and untapped) |
| `matrix-linux.sh <image> <platform>` | `debian:12`, `alpine:3.20` (`install.sh`), `node:22-bookworm`, `node:22-alpine` (`npm`) on `linux/amd64` and `linux/arm64`, as a non-root user in Docker |
| `matrix-windows.ps1` | Windows VM (`FAHIS_WIN_HOST`, `FAHIS_WIN_KEY`): `install.ps1` arm64 and amd64, `npm`, `scoop`, `winget` |

A cell passes only when `fahis version` contains the snapshot version and `fahis doctor --json` parses with a `fix` on
every failing check. Each cell appends one line to `<out>/matrix.jsonl`:
`{"host","arch","channel","result":"pass|fail|skip","version","reason","doctor":"ok|bad"}`. 16 lines are expected
(3 macOS, 8 Linux, 5 Windows). `matrix_render.py` turns them into `<out>/distribution-matrix.en.md` and `.ar.md`
(front matter `topic: distribution-matrix`); `sh tests/distribution/matrix_render_test.sh` checks the renderer and `sh tests/distribution/judge_doctor_test.sh` checks the shared doctor judge (`judge_doctor.py`).

Notes:

- `install.sh` and `install.ps1` accept plain HTTP only for loopback. Linux cells bridge the container's loopback to the
  Mac with `socat`; the Windows cells use an ssh reverse tunnel. Scoop and Winget manifests point at `192.168.64.1`.
- The Linux `install.sh` images also get `openssl` and `socat` (installer needs OpenSSL with Ed25519 support).
- Windows cells without `node`, `scoop` or `winget` on the VM are `skip` with a reason; Winget installs only when
  `LocalManifestFiles` is enabled, otherwise the cell is `pass` with reason `validate only`.
- `install.sh --version` takes the snapshot version, e.g. `0.0.0-SNAPSHOT-<sha>`.

## Packaged install on Android

```sh
sh tests/distribution/packaged-android.sh <dir>
```

Runs only on GitHub Actions (`.github/workflows/packaged-android.yml`): it drives the runner's own `emulator-5554`. The
workflow packs the npm packages of the commit, and a second job with no checkout, Go or Java installs them with `npm`
and runs the script, which replays `native-login-ar` (a password typed through the Fahis keyboard) with an installed
`fahis`. `<dir>` holds `fahis-native-demo.apk`, `fahis.config.json` and the trace with its params. The script fails when
`$HOME/.fahis` or `FAHIS_HOME` exists before the first run, when the keyboard is already on the device, when the replay
does not pass, or when the keyboard was not installed afterwards. Run the workflow by hand with `npm_version=0.1.9` (a release without the keyboard): it must fail with `no keyboard in this package`; any other failure proves nothing.
