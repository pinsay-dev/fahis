# Evidence: Tizen browser targets on a Chromium 63 engine

What it shows: the same tests as [tizen-browser-headless.md](tizen-browser-headless.md) (a `tizen` target with
`devtools` driven through the built `fahis` binary with `fahis run` and `fahis mcp`, against `examples/demo-web`),
this time on Chromium 63, the engine class of older Samsung TVs. It does not show anything about a television: a TV
build of the same engine version may still differ (fonts, focus, input, key codes).

## The browser

- Official Chromium build-archive snapshot, branch base position 508578 (the Chromium 63 branch point), Linux_x64:
  `https://commondatastorage.googleapis.com/chromium-browser-snapshots/Linux_x64/508578/chrome-linux.zip`
  (SHA-256 `da0bbeb0e28b4bc1a92af44f62c996deebcac7ee933d7e7c75582e4d889586b2`). `chrome --version`:
  `Chromium 63.0.3239.0`. `/json/version` Browser: `HeadlessChrome/63.0.3239.0` (Protocol-Version 1.2, V8 6.3.292).
- It started on the first try, so no older or newer build was needed.
- Container: [tizen-browser-chromium63/Dockerfile](tizen-browser-chromium63/Dockerfile), `debian:bullseye-slim`
  (11.11) `linux/amd64`, run under emulation on macOS 27.2.1 arm64 (Docker 29.8.2). Image
  `sha256:bb4a32cbea73822e369f8e6b59d261b9b87c21a9f78788c0d93d3a3bd86d3d06`. Chromium runs headless as a non-root user
  with `--no-sandbox` inside the container.

## No network

A 2017 browser has known security holes, so it runs on a Docker `--internal` network (`fahis-c63-int`): no DNS and no
route out (`getent hosts deb.debian.org` finds nothing; a connection to 1.1.1.1:443 fails with "Network is
unreachable"). It loads only `examples/demo-web`, mounted read-only. `--network none` was not used because a container
on it cannot publish a port; instead a relay container from the same image (socat) joins the internal network and
publishes Chromium's DevTools port on host loopback only (`127.0.0.1:<port>`). Chromium's page WebSocket URLs then name
`ws://127.0.0.1:<port>/…`, which Fahis accepts as loopback.

[tizen-browser-chromium63/chrome63-wrapper.sh](tizen-browser-chromium63/chrome63-wrapper.sh) does this and stands in
for Chrome in the tests (`FAHIS_CHROME`): it starts both containers, writes `DevToolsActivePort` the way Chrome does,
and removes the containers when the test stops it. The tests themselves are unchanged.

## Run 2026-12-20, task/tizen-1a at c6f0e33

Commands (three runs each; the image built from the Dockerfile and the snapshot as `fahis-c63:508578`):

```sh
FAHIS_CHROME="$PWD/qualification/tizen-browser-chromium63/chrome63-wrapper.sh" \
  go test -tags e2e ./tests/e2e -run TestTizenBrowser -count=3 -v
FAHIS_CHROME="$PWD/qualification/tizen-browser-chromium63/chrome63-wrapper.sh" \
  go test ./internal/driver/webtv ./internal/target -run Live -count=3 -v
```

Result lines (each test passed in all three runs; 30 passes, 0 failures):

```text
--- PASS: TestTizenBrowserRunRTL (3.12s)
--- PASS: TestTizenBrowserMediaKeys (2.12s)
--- PASS: TestTizenBrowserRefusals (3.02s)
--- PASS: TestTizenBrowserNoSuchPage (1.86s)
--- PASS: TestTizenBrowserAmbiguousPage (1.91s)
--- PASS: TestTizenBrowserLTROverflowAndScreenshot (2.18s)
--- PASS: TestTizenBrowserMCP (3.63s)
(the same seven tests twice more)
PASS
ok  	github.com/pinsay-dev/fahis/tests/e2e	54.568s
--- PASS: TestLiveRTL (1.08s)
--- PASS: TestLiveLTROverflow (0.98s)
(the same two tests twice more)
PASS
ok  	github.com/pinsay-dev/fahis/internal/driver/webtv	6.603s
--- PASS: TestLiveTizenOpener (0.99s)
(the same test twice more)
PASS
ok  	github.com/pinsay-dev/fahis/internal/target	3.233s
```

A manual `fahis run --report json` against the same container (focus, a D-pad move and `MEDIA_PLAY`) passed, and its
`run.json` device names `mode: devtools`, `engine: HeadlessChrome/63.0.3239.0`. `fahis doctor --platform tizen` gave
`[pass] tizen.devtools.tv` and `[not applicable] tizen.tools`.

## Limits

- No television was driven; this is the desktop Linux build of Chromium 63, headless, under x86_64 emulation.
- One Chromium 63 build was run. Chromium versions between 63 and current Chrome were not run one by one.
- Every check in the suite passed on this engine; none had to be listed as failing on it.
