#!/usr/bin/env python3
"""Count tokens of every raw XML and distilled payload file a fahis-bench run wrote.

Usage: tokens.py <out dir>
Writes <out dir>/tokens.jsonl (one JSON object per line).
"""
import json
import os
import sys

import tiktoken


def main():
    if len(sys.argv) != 2:
        print("usage: tokens.py <out dir>", file=sys.stderr)
        return 2
    out = sys.argv[1]
    enc = tiktoken.get_encoding("o200k_base")
    files = []
    for sub, ext in (("raw", ".xml"), ("distilled", ".json")):
        base = os.path.join(out, sub)
        for root, _, names in os.walk(base):
            for name in names:
                if name.endswith(ext):
                    files.append(os.path.relpath(os.path.join(root, name), out))
    files.sort()
    with open(os.path.join(out, "tokens.jsonl"), "w", encoding="utf-8") as f:
        env = {"Tokenizer": "o200k_base", "TokenizerVersion": tiktoken.__version__}
        f.write(json.dumps({"kind": "env", "env": env}) + "\n")
        for rel in files:
            with open(os.path.join(out, rel), encoding="utf-8", errors="replace") as src:
                text = src.read()
            n = len(enc.encode(text, disallowed_special=()))
            f.write(json.dumps({"kind": "tokens", "tokens": {"File": rel.replace(os.sep, "/"), "Tokens": n}}) + "\n")
    return 0


if __name__ == "__main__":
    sys.exit(main())
