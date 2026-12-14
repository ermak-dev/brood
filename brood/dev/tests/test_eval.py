"""Контрольный прогон: эталон остаётся у оператора, пропуск не даёт балла."""
import contextlib
import io
import json
from pathlib import Path
import tempfile
import unittest

from brood.common import cli


class EvaluationTests(unittest.TestCase):
    def setUp(self):
        tmp = tempfile.TemporaryDirectory()
        self.addCleanup(tmp.cleanup)
        self.root = Path(tmp.name)
        self.key = self.root / "key.json"

    def invoke(self, action, *runs, status=0):
        out, err = io.StringIO(), io.StringIO()
        with contextlib.redirect_stdout(out), contextlib.redirect_stderr(err):
            code = cli.main(["dev", "eval", action, str(self.key), *map(str, runs)])
        self.assertEqual(code, status, err.getvalue())
        if status:
            self.assertEqual(out.getvalue(), "")
            self.assertNotIn("Traceback", err.getvalue())
            return err.getvalue()
        return out.getvalue()

    def test_issue_once_without_disclosing_answers(self):
        prompt = self.invoke("prompt")
        saved = self.key.read_text()
        key = json.loads(saved)
        self.assertEqual(set(key.values()), {"pass", "fail", "unknown"})
        self.assertEqual(len(key), 10)
        self.assertEqual(list(key.values()).count("pass"), 2)
        self.assertEqual(list(key.values()).count("fail"), 4)
        self.assertEqual(self.key.stat().st_mode & 0o077, 0)
        self.assertNotIn(str(self.key), prompt)
        for name in key:
            self.assertEqual(prompt.count(name), 1)
            self.assertNotIn(f'"{name}":', prompt)
        self.invoke("prompt", status=1)
        self.assertEqual(self.key.read_text(), saved)

    def test_same_key_different_teams(self):
        key = {"a": "pass", "b": "fail", "c": "unknown", "d": "fail"}
        self.key.write_text(json.dumps(key))
        solo, pair = self.root / "solo.json", self.root / "pair.json"
        solo.write_text(json.dumps({"answers": {"a": "fail", "b": "unknown", "c": "pass"}}))
        pair.write_text(json.dumps({"answers": key, "seconds": 55, "usd": 1.2, "interventions": 0}))
        rows = self.invoke("compare", solo, pair).splitlines()
        self.assertEqual(rows[0].split(), ["team", "correct", "omitted", "missed", "false_pass",
                                          "false_fail", "seconds", "usd", "interventions"])
        self.assertEqual(rows[1].split(), ["solo", "0/4", "1", "2", "1", "1", "-", "-", "-"])
        self.assertEqual(rows[2].split(), ["pair", "4/4", "0", "0", "0", "0", "55", "1.2", "0"])
        solo.write_text('{"answers":{}}')
        self.assertEqual(self.invoke("compare", solo).splitlines()[1].split()[1:4], ["0/4", "4", "2"])

    def test_invalid_run_aborts_comparison(self):
        self.key.write_text('{"a":"pass"}')
        valid, bad = self.root / "valid.json", self.root / "bad.json"
        valid.write_text('{"answers":{"a":"pass"}}')
        for raw in ('[]', '{', '{}', '{"answers":[]}', '{"answers":{"b":"pass"}}',
                    '{"answers":{"a":"ok"}}', '{"answers":{"a":"fail","a":"pass"}}',
                    '{"answers":{},"seconds":-1}', '{"answers":{},"usd":NaN}',
                    '{"answers":{},"interventions":true}'):
            with self.subTest(raw=raw):
                bad.write_text(raw)
                self.assertIn("bad.json", self.invoke("compare", valid, bad, status=1))
        self.key.write_text('{}')
        self.assertIn("key.json", self.invoke("compare", valid, status=1))
