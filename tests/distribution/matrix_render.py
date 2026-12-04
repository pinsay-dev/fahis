"""Renders the distribution matrix (matrix.jsonl) as a Markdown table.

Usage: python3 -I matrix_render.py <matrix.jsonl> <lang en|ar>

Rows are host/arch pairs in order of first appearance, columns are the channels present, cells are pass, fail or
skip; a cell with a reason (or a failing doctor check) carries a footnote marker.
"""
import json
import sys

CHANNELS = ["install.sh", "install.ps1", "npm", "homebrew", "scoop", "winget"]

WORDS = {
    "en": {
        "title": "Distribution matrix",
        "version": "Version",
        "host": "Host",
        "arch": "Arch",
        "notes": "Notes",
        "doctor_bad": "fahis doctor --json failed the check",
        "pass": "pass",
        "fail": "fail",
        "skip": "skip",
        "none": "-",
    },
    "ar": {
        "title": "مصفوفة التوزيع",
        "version": "الإصدار",
        "host": "المضيف",
        "arch": "المعمارية",
        "notes": "ملاحظات",
        "doctor_bad": "فشل فحص fahis doctor --json",
        "pass": "ناجح",
        "fail": "فاشل",
        "skip": "لم يُشغَّل",
        "none": "-",
    },
}


def one_line(text):
    return " ".join(str(text).split())


def render(lines, lang):
    w = WORDS[lang]
    cells = {}
    rows = []
    channels = set()
    version = ""
    for line in lines:
        line = line.strip()
        if not line:
            continue
        rec = json.loads(line)
        key = (rec["host"], rec["arch"])
        if key not in rows:
            rows.append(key)
        channels.add(rec["channel"])
        cells[(key, rec["channel"])] = rec
        if not version and rec.get("version"):
            version = rec["version"]
    cols = [c for c in CHANNELS if c in channels] + sorted(channels - set(CHANNELS))

    notes = []
    out = ["---", "topic: distribution-matrix", "lang: " + lang, "---", "", "# " + w["title"], ""]
    out.append("%s: %s" % (w["version"], version or w["none"]))
    out.append("")
    out.append("| " + " | ".join([w["host"], w["arch"]] + cols) + " |")
    out.append("|" + "|".join(["---"] * (2 + len(cols))) + "|")
    for key in rows:
        parts = [key[0], key[1]]
        for col in cols:
            rec = cells.get((key, col))
            if rec is None:
                parts.append(w["none"])
                continue
            text = w[rec["result"]]
            reason = one_line(rec.get("reason", ""))
            if rec.get("doctor") == "bad":
                reason = (reason + " " if reason else "") + w["doctor_bad"]
            if reason:
                notes.append("%s %s %s: %s" % (key[0], key[1], col, reason))
                text += " [%d]" % len(notes)
            parts.append(text)
        out.append("| " + " | ".join(parts) + " |")
    if notes:
        out.append("")
        out.append(w["notes"] + ":")
        out.append("")
        for i, note in enumerate(notes, 1):
            out.append("%d. %s" % (i, note))
    return "\n".join(out) + "\n"


def main():
    if len(sys.argv) != 3 or sys.argv[2] not in WORDS:
        sys.stderr.write("usage: python3 -I matrix_render.py <matrix.jsonl> <lang en|ar>\n")
        return 2
    with open(sys.argv[1], encoding="utf-8") as f:
        sys.stdout.write(render(f.readlines(), sys.argv[2]))
    return 0


if __name__ == "__main__":
    sys.exit(main())
