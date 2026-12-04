# Evidence: TV web driver in headless Chrome

What it shows: the Tizen and webOS web-app driver (Chrome DevTools Protocol) drives `examples/demo-web` in headless
Chrome, in Arabic (right-to-left) and in English (left-to-right, overflow case). It does not show anything about a
Samsung or LG television.

## Run 2026-12-04, task/fahis-p6 at f31de66

Command (macOS arm64, Google Chrome, headless):

```sh
FAHIS_CHROME="/Applications/Google Chrome.app/Contents/MacOS/Google Chrome" \
  go test ./internal/driver/webtv -run Live -count=1 -v
```

Result lines:

```text
--- PASS: TestLiveRTL (6.06s)
--- PASS: TestLiveLTROverflow (0.37s)
PASS
ok  	github.com/pinsay-dev/fahis/internal/driver/webtv	6.865s
```

## Earlier runs

- 2026-12-03, `-count=10` on the accepted driver: `ok 10.722s`, no valid Chrome reply classified as malformed.
- 2026-12-03, on main after the TV merge (7288151): TestLiveRTL and TestLiveLTROverflow, 6 of 6 pass.
