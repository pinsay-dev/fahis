# Evidence: Tizen browser targets in headless Chrome

What it shows: a `tizen` target with `devtools` (a browser DevTools port, no television) driven through the built
`fahis` binary, with `fahis run` and `fahis mcp`, against `examples/demo-web` in headless Chrome. The tests cover
right-to-left navigation, `fill` and `erase_text`, the media keys on `press_dpad`, page selection (no page, two
pages), refusals (`fahis app`, keys and options a browser target does not have, the `sdb` path), `no_overflow` with a
masked failure screenshot, and an MCP session that saves a test. The fake `sdb` and `tizen` on `PATH` are never
called. It does not show anything about a Samsung television, its engine, its remote or the `sdb` path.

## Run 2026-12-20, task/tizen-1a at c6f0e33

Host: macOS 27.2.1 (arm64), Go 1.27.5, Google Chrome 159.0.8154.108 started with `--headless=new`
(`/json/version` Browser: `Chrome/159.0.8154.108`).

Commands (three runs each):

```sh
FAHIS_CHROME="/Applications/Google Chrome.app/Contents/MacOS/Google Chrome" \
  go test -tags e2e ./tests/e2e -run TestTizenBrowser -count=3 -v
FAHIS_CHROME="/Applications/Google Chrome.app/Contents/MacOS/Google Chrome" \
  go test ./internal/driver/webtv ./internal/target -run Live -count=3 -v
```

Result lines (each test passed in all three runs; 30 passes, 0 failures):

```text
--- PASS: TestTizenBrowserRunRTL (2.88s)
--- PASS: TestTizenBrowserMediaKeys (1.59s)
--- PASS: TestTizenBrowserRefusals (1.92s)
--- PASS: TestTizenBrowserNoSuchPage (1.45s)
--- PASS: TestTizenBrowserAmbiguousPage (1.46s)
--- PASS: TestTizenBrowserLTROverflowAndScreenshot (1.52s)
--- PASS: TestTizenBrowserMCP (2.39s)
(the same seven lines twice more)
PASS
ok  	github.com/pinsay-dev/fahis/tests/e2e	39.275s
--- PASS: TestLiveRTL (0.53s)
--- PASS: TestLiveLTROverflow (0.46s)
(the same two lines twice more)
PASS
ok  	github.com/pinsay-dev/fahis/internal/driver/webtv	3.268s
--- PASS: TestLiveTizenOpener (0.47s)
(the same line twice more)
PASS
ok  	github.com/pinsay-dev/fahis/internal/target	2.099s
```

## Limits

- No television was driven. A TV's engine, fonts, focus behaviour, remote and key codes may differ from Chrome's.
- Only macOS arm64 with a current Chrome ran here; an old engine is in
  [tizen-browser-chromium63.md](tizen-browser-chromium63.md). Other operating systems and browsers were not run.
- A `tizen` target with `device` (a TV through `sdb`) is refused: that path is not wired yet.
- `.wgt` install, launch and stop, `clear_data`, the locale option, `HOME` and `SEARCH`, and the color and number keys
  are not available on a browser target.
