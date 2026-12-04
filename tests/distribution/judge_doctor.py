#!/usr/bin/env python3
"""Judge a `fahis doctor --json` report for the distribution matrix.

Usage: python3 -I judge_doctor.py <doctor.json> [--require-pass <check id>]...
Exit 0 = ok. Exit 1 = bad, with one reason line on stdout. Doctor's own exit code is not judged.
"""
import json
import sys

STATUSES = ("pass", "warn", "fail", "not_applicable")


def judge(path, required):
    try:
        with open(path, encoding="utf-8") as f:
            d = json.load(f)
    except (OSError, ValueError):
        return "doctor: not JSON"
    if not isinstance(d, dict):
        return "doctor: not JSON"
    checks = d.get("checks")
    if not isinstance(checks, list) or not checks:
        return "doctor: no checks"
    for i, c in enumerate(checks):
        if (
            not isinstance(c, dict)
            or not isinstance(c.get("id"), str)
            or not c["id"]
            or c.get("status") not in STATUSES
            or ("fix" in c and not isinstance(c["fix"], str))
        ):
            return "doctor: bad check entry %d" % i
    for c in checks:
        if c["status"] == "fail" and not c.get("fix", "").strip():
            return "doctor: failing check without fix: %s" % c["id"]
    for rid in required:
        found = [c for c in checks if c["id"] == rid]
        if len(found) != 1:
            return "doctor: required check %s missing" % rid
        if found[0]["status"] != "pass":
            return "doctor: required check %s is %s" % (rid, found[0]["status"])
    return None


def main(argv):
    if len(argv) < 2:
        print("usage: judge_doctor.py <doctor.json> [--require-pass <id>]...")
        return 1
    required = []
    rest = argv[2:]
    while rest:
        if rest[0] == "--require-pass" and len(rest) >= 2:
            required.append(rest[1])
            rest = rest[2:]
        else:
            print("doctor: bad arguments")
            return 1
    reason = judge(argv[1], required)
    if reason:
        print(reason)
        return 1
    return 0


if __name__ == "__main__":
    sys.exit(main(sys.argv))
