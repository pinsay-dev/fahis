# TV evidence demo (tv-evidence)

A static page whose `?mode=` picks what the page logs or does on SELECT, for checking what Fahis sees before a step fails.

Three cards `card-0`, `card-1` and `card-2` in a row; `card-0` is focused at load. LEFT and RIGHT move the focus and prevent the default action. SELECT runs the mode and then writes `done` in `#status` (before: `ready`). The page also has an input `#name`.

| Query | Meaning |
|---|---|
| `mode` | The mode (default `plain`) |
| `s` | A text the mode uses (default `demo`) |
| `n` | A number the mode uses |
| `show` | `1` shows `s` in the element `#shown` (empty otherwise) |

| Mode | On SELECT |
|---|---|
| `plain` (default) | nothing more |
| `busy` | the script is busy `n` milliseconds (default 800) inside the key handler |
| `frame` | at load an iframe (`srcdoc` with an input) takes the focus; the page counts the keys its own listener sees in `#seen` (starts at `0`) |
| `hang` | 500 ms after `done`, the script is busy `n` milliseconds (default 20000) |
| `silent` | nothing; the page never logs |
| `secrets` | logs `s` plain, `encodeURIComponent(s)`, `JSON.stringify({v:s})`, an object holding it, `new Error('E '+s)`, an image from `missing.png?token=`+s and from `https://user:`+s+`@127.0.0.1:1/x.png`, `token=`+s, an uncaught error and a rejection each with it, then `someone@example.com`, `+966 50 123 4567`, `Bearer abc.def` and a JWT-shaped text. Each line starts with its own marker `L1 `, `L2 `, … |
| `cut` | for every i from 470 to 505: a `console.error` line that starts with `C<i> `, is filled with `x` up to character i, then `s` and ` end` |
| `flood` | `console.error('BEFORE FLOOD')`, then `n` (default 5000) `console.debug` lines |
| `long` | one `console.log` line of `n` MB (default 70) |
| `reload` | logs `BEFORE RELOAD`, reloads once (`sessionStorage`), and after the load logs `AFTER RELOAD` and writes `done` |
| `markup` | logs `<img src=x onerror=alert(1)>`, three backticks and `# x`, ESC + `[31m`, U+202E + `abc` |
| `fakedate` | replaces `Date` and `Date.now` by a clock in 1999, then logs `FAKE` |
| `echo` | the key handler logs `key <name>` for every key, from the load on |
| `form` | on the Samsung TV keyboard's Done key (code 65376) the page keeps the text of `#name` and shows it in `#shown`; on Cancel (65385) it puts the kept text back. `#seen` counts both |

After a failed step, Fahis reads the page's console when `privacy.failureConsole` is `errors` or `all` (off by default; see [Reports](../../docs/en/reports.md#before-the-failure)). The modes from `silent` to `echo` that log lines are the pages for those tests.
