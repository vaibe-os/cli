import json
import unittest
from main import elapsed, kodik, codex, aggregate


class Metrics(unittest.TestCase):
    def test_intervals(self):
        self.assertEqual(elapsed([(1, 4), (2, 3), (3, 5), (9, 10)]), 5)
        self.assertEqual(aggregate([{"t": t} for t in (15, 2, 4)]), {"t": 4})

    def test_kodik(self):
        sample = "**Пользователь**\n\n[Использование инструмента: shell]\nСтатус: Ошибка\nЦель: private\n---\n"
        report = kodik(sample * 3, 2, 3)
        self.assertEqual((report["tools"], report["repeated"], report["errors"]), (2, 1, 2))
        self.assertNotIn("private", str(report))
        self.assertIsNone(report["turn_seconds"])

    def test_codex(self):
        kinds = ["task_started", "custom_tool_call", "custom_tool_call_output", "raw_response_completed", "task_complete"]
        sample = "\n".join(json.dumps(dict(timestamp=f"2026-12-22T00:00:0{i}Z", payload=dict(
            type=k, name="exec", call_id="A", input="tools.exec_command(private)"))) for i,k in enumerate(kinds))
        r = codex(sample, 1, None)
        self.assertEqual((r["turn_seconds"], r["tool_seconds"], r["model_responses"], r["shell_sites"]), (4,1,1,1))
        self.assertNotIn("private", str(r))
