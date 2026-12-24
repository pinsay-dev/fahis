# TV speed demo (tv-speed)

A static page whose `?mode=` picks a known behaviour for measuring TV response times and layer counts.

| Mode | On a move |
|---|---|
| `class` (default) | moves the class `on` (orange background) to the new card |
| `focus` | calls `card.focus()`; only a `:focus` rule changes the look |
| `transform` | moves the class `big` (`transform: scale(1.1)`) to the new card |
| `scroll` | sets `#list.scrollTop` to card number × 40 |
| `canvas` | fills `#canvas` with red or green, in turn |
| `shadow` | writes the card number in the shadow root's `<p>` |
| `delay` | as `class`, after `ms` milliseconds (query, default 100) |
| `work` | runs script for `ms` milliseconds measured with `performance.now()`, then as `class` |
| `dead` | nothing |
| `dead-left` | ArrowRight as `class`; ArrowLeft nothing |

| Extra | Effect |
|---|---|
| `clock=1` | writes `Date.now()` in `#clock` every 100 ms |
| `gridclock=1` | writes `Date.now()` in `#card-59` every 100 ms |
| `spin=1` | shows `#spinner` turning by CSS animation |
| `raised=1` | gives every card `will-change: transform` |
