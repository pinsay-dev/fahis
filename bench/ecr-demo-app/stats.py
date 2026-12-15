#!/usr/bin/env python3
"""Rows of runs.tsv -> summary.md and summary.json.

Usage: stats.py <runs.tsv> <compile.tsv> <spec.json> <expected.tsv> --out <dir>

Per platform x engine x trace: attempts, passes, verdict counts, agreements with the expected verdict,
and the median, minimum and maximum of wall_s, host_cpu_s and peak_rss_mb (over all attempts, failed
ones included, and over the attempts that agree with the expected verdict), plus the median load1.
Then the same for each platform x engine over all its traces. Median = statistics.median.
Python 3 standard library only.
"""
import argparse
import csv
import json
import statistics
import sys
from collections import Counter, OrderedDict
from pathlib import Path

LIMITS = (
    "One demo app (mobile-agent-testers' Tiny Todo at the pinned commit), GitHub-hosted runners (shared hardware; "
    "numbers move between runs and runner images), one emulator profile and one simulator. Host memory and CPU are "
    "the measured command's process tree on the runner (for Maestro that includes its JVM; GNU/BSD time reports the "
    "largest single process's resident memory, not a sum). Work done on the device is not measured. Maestro is not "
    "measured on iOS because mobile-agent-testers replays only on Android. Fahis is made by the people who run this "
    "measurement."
)
METRICS = ("wall_s", "host_cpu_s", "peak_rss_mb")
ENGINE_ORDER = {"fahis": 0, "maestro": 1}


def read_tsv(path):
    with open(path, newline="", encoding="utf-8") as f:
        return list(csv.DictReader(f, delimiter="\t"))


def number(text):
    """A float, or None when the cell is empty, NA or not a number."""
    try:
        return float(text)
    except (TypeError, ValueError):
        return None


def spread(values):
    """{'median', 'min', 'max', 'n'} of the numbers in values, or None when there are none."""
    nums = [v for v in (number(x) for x in values) if v is not None]
    if not nums:
        return None
    return {"median": statistics.median(nums), "min": min(nums), "max": max(nums), "n": len(nums)}


def summarize(rows):
    """The numbers for one group of rows."""
    agreeing = [r for r in rows if r.get("agree") == "yes"]
    applicable = [r for r in rows if r.get("agree") in ("yes", "no")]
    load = spread([r.get("load1") for r in rows])
    return {
        "n": len(rows),
        "pass": sum(1 for r in rows if r.get("verdict") == "pass"),
        "verdicts": dict(sorted(Counter(r.get("verdict", "") for r in rows).items())),
        "agree": len(agreeing),
        "agree_of": len(applicable),
        "metrics": {
            m: {"all": spread([r.get(m) for r in rows]), "agreeing": spread([r.get(m) for r in agreeing])}
            for m in METRICS
        },
        "load1_median": load["median"] if load else None,
    }


def sort_key(key):
    """(platform, engine, ...) -> platform first, Fahis before Maestro, then the rest."""
    return (key[0], ENGINE_ORDER.get(key[1], 9), key[1]) + tuple(key[2:])


def aggregate(rows):
    by_trace = OrderedDict()
    by_engine = OrderedDict()
    for r in rows:
        by_trace.setdefault((r["platform"], r["engine"], r["trace"]), []).append(r)
        by_engine.setdefault((r["platform"], r["engine"]), []).append(r)
    groups = [dict(platform=k[0], engine=k[1], trace=k[2], **summarize(v)) for k, v in sorted(by_trace.items(), key=lambda kv: sort_key(kv[0]))]
    overall = [dict(platform=k[0], engine=k[1], **summarize(v)) for k, v in sorted(by_engine.items(), key=lambda kv: sort_key(kv[0]))]
    return groups, overall


def compile_summary(rows):
    by = OrderedDict()
    for r in rows:
        by.setdefault((r["engine"], r["trace"]), []).append(r.get("wall_s"))
    out = []
    for (engine, trace), values in sorted(by.items(), key=lambda kv: (ENGINE_ORDER.get(kv[0][0], 9), kv[0][1])):
        s = spread(values)
        out.append({"engine": engine, "trace": trace, "n": s["n"] if s else 0, "wall_s": s})
    return out


def fmt(value, digits=2):
    return "-" if value is None else f"{value:.{digits}f}"


def cell(s, digits):
    """median (min-max) of a spread, or -."""
    if not s:
        return "-"
    return f"{s['median']:.{digits}f} ({s['min']:.{digits}f}-{s['max']:.{digits}f})"


def table(headers, body):
    lines = ["| " + " | ".join(headers) + " |", "|" + "|".join("---" for _ in headers) + "|"]
    lines += ["| " + " | ".join(str(c) for c in row) + " |" for row in body]
    return lines


def verdicts_text(verdicts):
    return ", ".join(f"{k or '?'} {v}" for k, v in verdicts.items()) or "-"


def stat_rows(items, with_trace):
    body = []
    for g in items:
        m = g["metrics"]
        row = [g["engine"]]
        if with_trace:
            row.append(g["trace"])
        row += [
            g["n"], g["pass"], verdicts_text(g["verdicts"]),
            "n/a" if g["agree_of"] == 0 else f"{g['agree']} of {g['agree_of']}",
            cell(m["wall_s"]["all"], 2), cell(m["wall_s"]["agreeing"], 2),
            cell(m["host_cpu_s"]["all"], 2), cell(m["host_cpu_s"]["agreeing"], 2),
            cell(m["peak_rss_mb"]["all"], 1), cell(m["peak_rss_mb"]["agreeing"], 1),
            fmt(g["load1_median"], 2),
        ]
        body.append(row)
    return body


def stat_headers(with_trace):
    head = ["engine"] + (["trace"] if with_trace else [])
    return head + [
        "n", "pass", "verdicts", "agree",
        "wall s, all: median (min-max)", "wall s, agreeing",
        "host CPU s, all", "host CPU s, agreeing",
        "peak RSS MB, all", "peak RSS MB, agreeing",
        "load1 median",
    ]


def render(spec, expected, groups, overall, compiles):
    md = ["# Maestro vs Fahis: replay of mobile-agent-testers' demo-app traces", ""]
    md += ["## Run spec", ""]
    spec_rows = [(k, spec[k]) for k in spec if k not in ("traces", "skipped_no_oracle")]
    md += table(["key", "value"], [(k, v if v != "" else "-") for k, v in spec_rows])
    md += ["", "## Traces", ""]
    md += table(
        ["trace", "expected verdict", "bug"],
        [(e["trace"], e["expected"], e.get("bug_ref") or "-") for e in expected],
    )
    unknown = [e["trace"] for e in expected if e["expected"] == "unknown"]
    if unknown:
        md += ["", "Expected verdict unknown (agreement is n/a): " + ", ".join(unknown) + "."]
    skipped = spec.get("skipped_no_oracle") or []
    md += ["", "Skipped traces:", ""]
    if skipped:
        md += [f"- {name}: skipped: no oracle (Fahis replays only a test that checks something)" for name in skipped]
    else:
        md += ["- none"]
    platforms = sorted({g["platform"] for g in groups})
    for platform in platforms:
        md += ["", f"## {platform}: per trace", ""]
        md += table(stat_headers(True), stat_rows([g for g in groups if g["platform"] == platform], True))
        md += ["", f"## {platform}: overall (all traces together)", ""]
        md += table(stat_headers(False), stat_rows([g for g in overall if g["platform"] == platform], False))
    if "ios" in platforms:
        md += ["", "Maestro has no iOS row: mobile-agent-testers replays only on Android."]
    md += ["", "## Compile only (wall s, median of n)", ""]
    md += table(
        ["engine", "trace", "n", "wall s median (min-max)"],
        [(c["engine"], c["trace"], c["n"], cell(c["wall_s"], 2)) for c in compiles],
    )
    md += ["", "End-to-end times include compiling the trace; the table above shows how long that part takes alone."]
    md += ["", "## Limits", "", LIMITS, ""]
    return "\n".join(md)


def main(argv=None):
    p = argparse.ArgumentParser(description=__doc__.split("\n")[0])
    p.add_argument("runs")
    p.add_argument("compile")
    p.add_argument("spec")
    p.add_argument("expected")
    p.add_argument("--out", required=True)
    args = p.parse_args(argv)

    rows = read_tsv(args.runs)
    compiles = compile_summary(read_tsv(args.compile))
    spec = json.loads(Path(args.spec).read_text(encoding="utf-8"))
    expected = read_tsv(args.expected)
    groups, overall = aggregate(rows)

    out = Path(args.out)
    out.mkdir(parents=True, exist_ok=True)
    (out / "summary.md").write_text(render(spec, expected, groups, overall, compiles), encoding="utf-8")
    doc = {
        "spec": spec,
        "limits": LIMITS,
        "expected": expected,
        "skipped_no_oracle": spec.get("skipped_no_oracle", []),
        "per_trace": groups,
        "overall": overall,
        "compile": compiles,
    }
    (out / "summary.json").write_text(json.dumps(doc, indent=2) + "\n", encoding="utf-8")
    return 0


if __name__ == "__main__":
    sys.exit(main())
