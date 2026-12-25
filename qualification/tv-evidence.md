# Evidence: the page's console in a failed run's report

## What it shows

On a browser TV target, a failed `fahis run` records the page's console when `privacy.failureConsole` is `errors` or
`all`: the console lines and page load times in one timeline with the sent keys, masked before they are stored, within
the stated limits. A passing run sends the browser nothing new.

## What it does not show

- No television; browser TV targets only.
- One Chromium 63 build; other old engines and TV browser builds were not run.
- On Chromium 63 the page crashes when it logs one line of 70 MB, with the setting off and on.

## Run 2026-12-25, task/fahis-failure-console at 5f182198 and 30d6279c

- Browsers: Google Chrome 159.0.8154.113, headless, macOS; Chromium 63.0.3239.0, headless, in a Linux container
  (amd64, emulated) ([tizen-browser-chromium63.md](tizen-browser-chromium63.md)).
- What ran: the 25 `TestEvidence…` tests in `tests/e2e`, 12 for the console and 13 for the keys.

```sh
FAHIS_CHROME="/Applications/Google Chrome.app/Contents/MacOS/Google Chrome" \
  go test -tags e2e ./tests/e2e -run TestEvidence -count=1 -v
FAHIS_CHROME="$PWD/qualification/tizen-browser-chromium63/chrome63-wrapper.sh" \
  go test -tags e2e ./tests/e2e -run TestEvidence -count=1 -v
```

| | Chrome 159.0.8154.113, headless, macOS | Chromium 63.0.3239.0, headless, Linux container (amd64, emulated) |
|---|---|---|
| Code | 5f182198 | 30d6279c |
| Result | 25 of 25 pass (12 for the console, 13 for the keys), 266 s | 23 of 25 pass; the other two did not get to the product |
| Page times against Fahis's | within 2 ms in all 13 reads | within 2 ms in all 11 reads |
| Hung page, no `finally`, 3 pairs, time added by the setting | 1.20 s (median) on 13.0 s | 1.20 s (median) on 13.0 s |
| 5,000 debug lines, time added | 11 ms | 15 ms |
| Test after a hung page, same run | passes with the setting off and on | passes with the setting off and on |
| One line of 70 MB | counted, not read; the attempt takes 0.63 s instead of 0.23 s; the next test passes off and on | the page dies when it logs it, off and on; the next test is an infrastructure error off and on; 36.3 s instead of 35.1 s |
| WebSockets | 1 on a passing run (`errors`, `all`) and with the default; 2 on a failing run with it on | the same |

On Chromium 63 `TestEvidenceConsoleReload` got no browser (the container did not start within 20 s; it passed at
377bc1bb). `TestEvidenceQARetryThatPasses` had an invalid test file (corrected in 5f182198). They are to be repeated
when Docker answers again.

## Limits

- No television was driven; the evidence is for browser TV targets only.
- One Chromium 63 build was run. Chromium versions between 63 and current Chrome were not run one by one.
- On Chromium 63 the page crashes when it logs one line of 70 MB, with the setting off and on; that test cannot pass
  there. On Chrome 159 such a line is counted and not read, and the next test passes off and on.
- Two tests did not run to a result on Chromium 63 (above): 23 of 25 pass there.
