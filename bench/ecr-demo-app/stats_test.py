import json
import sys
import tempfile
import unittest
from pathlib import Path

HERE = Path(__file__).resolve().parent
sys.path.insert(0, str(HERE))
import stats  # noqa: E402

SAMPLE = HERE / "testdata" / "runs-sample.tsv"
SPEC = {
    "platform": "android",
    "ImageOS": "ubuntu24",
    "fahis_commit": "abc123",
    "traces": ["tiny-todo-first-task", "tiny-todo-one-tasks"],
    "skipped_no_oracle": ["raw-path"],
}
EXPECTED = [
    {"trace": "tiny-todo-first-task", "expected": "pass", "bug_ref": "-"},
    {"trace": "tiny-todo-one-tasks", "expected": "bug", "bug_ref": "Bug #8"},
]
COMPILE = [
    {"engine": "fahis", "trace": "tiny-todo-first-task", "n": "1", "wall_s": "0.10"},
    {"engine": "fahis", "trace": "tiny-todo-first-task", "n": "2", "wall_s": "0.30"},
    {"engine": "fahis", "trace": "tiny-todo-first-task", "n": "3", "wall_s": "0.20"},
    {"engine": "maestro", "trace": "tiny-todo-first-task", "n": "1", "wall_s": "2.00"},
]


class StatsTest(unittest.TestCase):
    def setUp(self):
        self.rows = stats.read_tsv(SAMPLE)
        self.groups, self.overall = stats.aggregate(self.rows)

    def group(self, platform, engine, trace):
        return next(g for g in self.groups if (g["platform"], g["engine"], g["trace"]) == (platform, engine, trace))

    def test_sample_has_twelve_rows_and_one_fail(self):
        self.assertEqual(len(self.rows), 12)
        self.assertEqual([r["verdict"] for r in self.rows].count("FAIL"), 1)

    def test_maestro_first_task_counts_and_medians(self):
        g = self.group("android", "maestro", "tiny-todo-first-task")
        self.assertEqual((g["n"], g["pass"], g["agree"], g["agree_of"]), (2, 1, 1, 2))
        self.assertEqual(g["verdicts"], {"FAIL": 1, "pass": 1})
        wall = g["metrics"]["wall_s"]
        self.assertAlmostEqual(wall["all"]["median"], (48.10 + 52.30) / 2)
        self.assertEqual((wall["all"]["min"], wall["all"]["max"]), (48.10, 52.30))
        self.assertAlmostEqual(wall["agreeing"]["median"], 48.10)
        self.assertAlmostEqual(g["load1_median"], 2.10)

    def test_fahis_overall_android(self):
        g = next(o for o in self.overall if (o["platform"], o["engine"]) == ("android", "fahis"))
        self.assertEqual((g["n"], g["pass"], g["agree"]), (4, 2, 4))
        self.assertAlmostEqual(g["metrics"]["wall_s"]["all"]["median"], (20.20 + 21.40) / 2)
        self.assertAlmostEqual(g["metrics"]["peak_rss_mb"]["all"]["median"], (57.9 + 58.2) / 2)

    def test_ios_has_no_maestro_group(self):
        self.assertEqual({o["engine"] for o in self.overall if o["platform"] == "ios"}, {"fahis"})

    def test_missing_numbers_and_no_agreeing_attempts(self):
        rows = [{"platform": "p", "engine": "e", "trace": "t", "verdict": "error", "agree": "no",
                 "wall_s": "NA", "host_cpu_s": "", "peak_rss_mb": "NA", "load1": "NA"}]
        g = stats.summarize(rows)
        self.assertIsNone(g["metrics"]["wall_s"]["all"])
        self.assertIsNone(g["metrics"]["wall_s"]["agreeing"])
        self.assertIsNone(g["load1_median"])

    def test_unknown_expected_is_not_applicable(self):
        g = stats.summarize([{"verdict": "pass", "agree": "n/a", "wall_s": "1", "host_cpu_s": "1", "peak_rss_mb": "1", "load1": "1"}])
        self.assertEqual(g["agree_of"], 0)

    def test_compile_median(self):
        c = stats.compile_summary(COMPILE)
        self.assertEqual([(x["engine"], x["n"]) for x in c], [("fahis", 3), ("maestro", 1)])
        self.assertAlmostEqual(c[0]["wall_s"]["median"], 0.20)

    def test_main_writes_summary_files(self):
        with tempfile.TemporaryDirectory() as tmp:
            tmp = Path(tmp)
            (tmp / "spec.json").write_text(json.dumps(SPEC))
            (tmp / "compile.tsv").write_text("engine\ttrace\tn\twall_s\n" + "".join(
                f"{c['engine']}\t{c['trace']}\t{c['n']}\t{c['wall_s']}\n" for c in COMPILE))
            (tmp / "expected.tsv").write_text("trace\texpected\tbug_ref\n" + "".join(
                f"{e['trace']}\t{e['expected']}\t{e['bug_ref']}\n" for e in EXPECTED))
            out = tmp / "out"
            self.assertEqual(stats.main([str(SAMPLE), str(tmp / "compile.tsv"), str(tmp / "spec.json"),
                                         str(tmp / "expected.tsv"), "--out", str(out)]), 0)
            md = (out / "summary.md").read_text()
            data = json.loads((out / "summary.json").read_text())
        self.assertIn(stats.LIMITS, md)
        self.assertIn("raw-path: skipped: no oracle (Fahis replays only a test that checks something)", md)
        self.assertIn("Bug #8", md)
        self.assertEqual(data["limits"], stats.LIMITS)
        self.assertEqual(len(data["per_trace"]), 6)
        self.assertEqual(len(data["overall"]), 3)


if __name__ == "__main__":
    unittest.main()
