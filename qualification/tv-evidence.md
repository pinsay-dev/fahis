# Evidence: the page's console in a failed run's report

## What it shows

On a browser TV target, a failed `fahis run` records the page's console when `privacy.failureConsole` is `errors` or
`all`: the console lines and page load times in one timeline with the sent keys, masked before they are stored, within
the stated limits. A passing run sends the browser nothing new.

## What it does not show

- No television; browser TV targets only.
- One Chromium 63 build; other old engines and TV browser builds were not run.
- On Chromium 63 the page crashes when it logs one line of 70 MB, with the setting off and on.

## Run 2026-12-28, the repeated lines after the review, the code of e54fdcd2

After the run below, Markdown chooses its 10 rows by the last line of each, and a run's secrets are replaced before a line is
cut. All 71 `TestTizen…`, `TestSpeed…` and `TestEvidence…` tests pass on Chrome 159.0.8154.113 (1169 s) and on Chromium
63.0.3239.0 (1345 s). On both, the page with five missing images has its repeating errors among Markdown's 10 rows, each at its
first time. The 1,000 lines with 200 private values: 1.50 s and 1.55 s more, every line masked in time.

After it only the order in which lines are masked changed (160bfaee: the newest 100, then older errors, then the rest). The 34
`TestEvidence…` tests ran again on that code and pass on Chrome 159 (361 s) and Chromium 63 (497 s); the 1,000 lines: 1.46 s and
1.58 s more.

## Run 2026-12-28, repeated console lines, the code of 6fd5b20e

Equal console lines are one row since this code. On Chrome 159.0.8154.113 all 34 `TestEvidence…` tests pass (374 s). On
Chromium 63.0.3239.0 the 15 console tests that this can change ran, the 3 new ones among them, and pass (139 s); the others
did not run there again. A page that asks for five missing images in turn for 60 s, with 54 other lines and 11 keys: on both
browsers 5 rows of 30 lines from the page, 5 of 30 from the browser, and every other line in a row of its own. 1,000 lines of
5,000 characters with 200 private values: 1.46 s and 1.51 s more than with the setting off, every line masked in time.

## Run 2026-12-28, the code of 961a798c

The masking, the reading of errors and the end of a cancelled read were changed after the run below. The same 31 tests ran
again on the same two browsers, on the same computer, with the same commands: 31 of 31 pass on Chrome 159.0.8154.113
(311 s) and on Chromium 63.0.3239.0 (426 s). Time added by the setting on a hung page: 1.20 s and 1.20 s (median of
3 pairs); by 5,000 debug lines: 26 ms and 88 ms.

## Run 2026-12-25, the code of 4c00dac3

- Browsers: Google Chrome 159.0.8154.113, headless, macOS; Chromium 63.0.3239.0, headless, in a Linux container
  (amd64, emulated) ([tizen-browser-chromium63.md](tizen-browser-chromium63.md)).
- What ran: the 31 `TestEvidence…` tests in `tests/e2e`, 18 for the console and 13 for the keys.
- The first run on Chromium 63 at 4c00dac3 had 30 of 31: one test expected an error's later name in the line, and
  Chromium 63 keeps the name the error was made with. No secret was in any file. The test was corrected, the product was
  not changed, and all 31 were run again on both browsers.

```sh
FAHIS_CHROME="/Applications/Google Chrome.app/Contents/MacOS/Google Chrome" \
  go test -tags e2e ./tests/e2e -run TestEvidence -count=1 -v
FAHIS_CHROME="$PWD/qualification/tizen-browser-chromium63/chrome63-wrapper.sh" \
  go test -tags e2e ./tests/e2e -run TestEvidence -count=1 -v
```

| | Chrome 159.0.8154.113, headless, macOS | Chromium 63.0.3239.0, headless, Linux container (amd64, emulated) |
|---|---|---|
| Result | 31 of 31 pass, 279 s | 31 of 31 pass, 408 s |
| Page times against Fahis's | within 2 ms in all 13 reads that log it | within 2 ms in all 12 reads that log it |
| Hung page, no `finally`, 3 pairs, time added by the setting | 1.20 s (median) on 13.0 s | 1.20 s (median) on 13.0 s |
| 5,000 debug lines, time added | 18 ms | 105 ms |
| Test after a hung page, same run | passes with the setting off and on | passes with the setting off and on |
| One line of 70 MB | counted, not read; the attempt takes 0.68 s instead of 0.22 s; the next test passes off and on | the page dies when it logs it, off and on; the next test is an infrastructure error off and on; 36.3 s instead of 35.1 s |
| WebSockets | 1 on a passing run (`errors`, `all`) and with the default; 2 on a failing run with it on | the same |

On Chrome 159 one of the three hung-page runs with the setting on ended after 9.2 s instead of 14.2 s, with the same
result. Ten more pairs all added 1.20 s. The cause of the shorter run is not known.

## Limits

- No television was driven; the evidence is for browser TV targets only.
- One Chromium 63 build was run. Chromium versions between 63 and current Chrome were not run one by one.
- On Chromium 63 the page crashes when it logs one line of 70 MB, with the setting off and on; the test after it cannot
  pass there. On Chrome 159 such a line is counted and not read, and the next test passes off and on.
