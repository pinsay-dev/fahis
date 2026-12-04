# Evidence: benchmarks

The report is [docs/en/benchmarks.md](../docs/en/benchmarks.md) (Arabic: [docs/ar/benchmarks.md](../docs/ar/benchmarks.md));
the raw data and the generated report are in `tests/bench/results/2026-12-04/`.

- Date: 2026-12-04 (run L68), Android emulator `emulator-5580` (`Medium_Phone_API_37.0`), commit ebf05bd.
- Apps: native demo, Flutter demo, native demo WebView, Markor, Catima. React Native is not benchmarked.
- Replays (`fahis run`, 100 per app), from `tests/bench/results/2026-12-04/replays/*.json`:

```text
catima  100/100 passed, ambiguous 0/1200, stale 0/1200, unicode exact 100/100
flutter 100/100 passed, ambiguous 0/800,  stale 0/800,  unicode exact 100/100
markor  100/100 passed, ambiguous 0/1700, stale 0/1700, unicode exact 100/100
native  100/100 passed, ambiguous 0/600,  stale 0/600,  unicode exact 100/100
webview 100/100 passed, ambiguous 0/700,  stale 0/700,  unicode exact 100/100
```

- Target not met, published as measured: the median token reduction of the distilled screen against the raw tree is
  between -1.5 % and 36.6 %, below the 70 % target for all five apps.
