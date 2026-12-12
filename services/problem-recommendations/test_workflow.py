from contextlib import redirect_stderr, redirect_stdout
from datetime import date, datetime
import json
from io import StringIO
from pathlib import Path
import tempfile
import unittest
from unittest.mock import patch

from catalog import Catalog, available_problems, read_catalog
from learning_records import JST, read_learning_records
from pages import week_page
from publish import DeliveryError, deliver_next, discord_message, run
from workflow import confirm_delivery, open_state, publish_archive


NOW = datetime(2026, 12, 14, 8, tzinfo=JST)
LAST_WEEK = "2026-12-07"
DEFENSIVE = {
    "id": "introtologanalysis", "provider": "TryHackMe", "topics": ["logs"], "level": "intro",
    "title": "Intro to Log Analysis", "url": "https://tryhackme.com/room/introtologanalysis",
    "difficulty": "入門", "access": "free", "verified_on": "2026-12-11",
}
TOPICS = {"logs": "ログ分析"}


def write_record(root, name, text):
    path = root / name
    path.parent.mkdir(parents=True, exist_ok=True)
    path.write_text(text, encoding="utf-8")


def put_report(state, week, status="pending"):
    report = {"week": week, "topics": ["ログ分析"], "notes": {}, "problems": [], "unavailable": []}
    with state:
        state.execute("INSERT INTO weekly (week, report, delivery) VALUES (?, ?, ?)",
                      (week, json.dumps(report), status))
    return report


class PipelineTests(unittest.TestCase):
    def setUp(self):
        temporary = tempfile.TemporaryDirectory()
        self.addCleanup(temporary.cleanup)
        self.path = Path(temporary.name)
        self.source = self.path / "explainers"
        self.source.mkdir()
        self.catalog = self.path / "catalog.json"
        self.catalog.write_text(json.dumps({"topics": TOPICS, "problems": [DEFENSIVE]}), encoding="utf-8")
        self.config = {
            "state_dir": self.path / "state", "project_id": "lab", "learning_records_dir": self.source,
            "catalog": self.catalog, "ollama_model": "model", "site_url": "https://example.com/",
        }

    def test_reads_dated_question_and_answer_without_sending_the_text_to_discord(self):
        record = "# 何を比べるか\n\n## 質問\nログのどこを見るか\n\n## 答え\n時刻を比較する"
        write_record(self.source, "2026-12-07-first/index.md", record)
        write_record(self.source, "2026-12-06-before.md", "対象より前")
        write_record(self.source, "2026-12-15-future.md", "対象より後")
        write_record(self.source, "README.md", "日付のない案内")
        write_record(self.source, "2026-12-07-first/other.md", "図解の補助ファイル")
        write_record(self.path, "2026-12-07-other.md", "指定外のファイル")
        records = read_learning_records(self.source, date(2026, 12, 7), NOW.date())
        self.assertEqual(list(records.values()), [record])

        def model(url, payload, **options):
            if url.endswith("/api/show"):
                return {"model_info": {"fixture": True}}
            user_input = json.loads(payload["messages"][-1]["content"])
            self.assertEqual(user_input["record"], record)
            return {"message": {"content": json.dumps({"items": [
                {"kind": "question", "topic": "logs", "level": "interest",
                 "text": "合成した振り返り <private>"},
                {"kind": "learning", "topic": "logs", "level": "interest", "text": "時刻を比較する"},
            ]})}}

        with (patch("publish.request_json", side_effect=model) as inference,
              patch("publish.upload_site") as upload,
              patch("publish.configured_discord", return_value="123") as discord,
              redirect_stdout(StringIO())):
            self.assertEqual(run(self.config, NOW), 0)
            self.assertEqual(run(self.config, NOW), 0)
        self.assertEqual(inference.call_count, 2)
        upload.assert_called_once()
        discord.assert_called_once()
        files = upload.call_args.args[1]
        self.assertIn("合成した振り返り &lt;private&gt;", files[week_page(LAST_WEEK)])
        self.assertIn("時刻を比較する", files[week_page(LAST_WEEK)])
        self.assertIn("Intro to Log Analysis", files[week_page(LAST_WEEK)])
        self.assertNotIn("<private>", discord.call_args.args[1]["content"])
        self.assertNotIn("時刻を比較する", discord.call_args.args[1]["content"])
        self.assertIn(week_page(LAST_WEEK), discord.call_args.args[1]["content"])

    def test_problem_extracting_this_week_keeps_last_week_available(self):
        write_record(self.source, "2026-12-12-previous.md", "以前の週")
        write_record(self.source, "2026-12-14-current.md", "今週の追加")

        def model(url, payload, **options):
            if url.endswith("/api/show"):
                return {"model_info": {"fixture": True}}
            if "今週の追加" in payload["messages"][1]["content"]:
                raise TimeoutError()
            return {"message": {"content": json.dumps({"items": [
                {"kind": "done", "topic": "", "level": "practiced", "text": "作業した"},
            ]})}}

        with (patch("publish.request_json", side_effect=model),
              patch("publish.upload_site") as upload,
              patch("publish.configured_discord", side_effect=DeliveryError("pending", "設定待ち"))):
            with self.assertRaises(DeliveryError):
                run(self.config, NOW)
        self.assertIn(week_page(LAST_WEEK), upload.call_args.args[1])
        with open_state(self.config["state_dir"], "lab") as state:
            self.assertEqual(state.execute("SELECT delivery FROM weekly").fetchone()[0], "pending")

    def test_a_configuration_for_the_old_source_is_rejected(self):
        config = dict(self.config)
        config["conversation_db"] = self.path / "unused.sqlite3"
        config.pop("learning_records_dir")
        with patch("publish.request_json") as request, redirect_stderr(StringIO()) as output:
            self.assertEqual(run(config, NOW), 1)
        self.assertIn("learning_records_dir", output.getvalue())
        request.assert_not_called()
        self.assertFalse(config["state_dir"].exists())

    def test_one_message_per_week_and_unknown_needs_confirmation(self):
        states = self.config["state_dir"]
        with open_state(states, "lab") as state:
            put_report(state, "2026-11-30")
            put_report(state, LAST_WEEK)
            calls = []

            def unsure(payload):
                calls.append(payload)
                raise DeliveryError("unknown", "応答なし")

            site = lambda: "https://example.com"
            with self.assertRaises(DeliveryError):
                deliver_next(state, NOW, site, unsure)
            deliver_next(state, NOW, site, unsure)
            self.assertEqual(len(calls), 1)
            self.assertEqual(dict(state.execute("SELECT week, delivery FROM weekly")),
                             {"2026-11-30": "stored", LAST_WEEK: "unknown"})
            confirm_delivery(state, LAST_WEEK, "retry")
            deliver_next(state, NOW, site, lambda payload: "123")
            deliver_next(state, NOW, site, unsure)
            self.assertEqual(len(calls), 1)
            self.assertEqual(state.execute("SELECT delivery FROM weekly WHERE week = ?", (LAST_WEEK,)).fetchone(),
                             ("sent",))
        with self.assertRaises(ValueError):
            with open_state(states, "other"):
                self.fail("別プロジェクトの保存先を開きました")

    def test_upload_before_send_and_repeat_after_failure(self):
        with open_state(self.config["state_dir"], "lab") as state:
            report = put_report(state, LAST_WEEK)
            self.assertNotIn("解法", discord_message(report, "https://example.com")["content"])
            with self.assertRaises(OSError):
                publish_archive(state, [report], lambda files: self.fail_upload())
            self.assertIsNone(state.execute("SELECT value FROM settings WHERE key = 'published'").fetchone())
            published = []
            publish_archive(state, [report], published.append)
            publish_archive(state, [report], published.append)
            self.assertEqual(len(published), 1)

    def fail_upload(self):
        raise OSError()

    def test_manual_candidate_survives_invalid_atcoder_response(self):
        catalog = Catalog(TOPICS, [DEFENSIVE, {"provider": "AtCoder", "id": "abc001_a"}], set())
        sample = {
            "problems.json": [{"id": "abc001_a", "contest_id": "abc001"}],
            "contests.json": [{"id": "abc001", "start_epoch_second": 0, "duration_second": 100}],
            "problem-models.json": {"abc001_a": None},
        }
        with patch("catalog.time.sleep"):
            available, unavailable = available_problems(catalog, NOW, lambda url: sample[url.split("/")[-1]], {})
        self.assertEqual([problem["id"] for problem in available], [DEFENSIVE["id"]])
        self.assertEqual(unavailable, ["AtCoder"])
        bad = dict(DEFENSIVE, url=DEFENSIVE["url"] + "?extra=example")
        self.catalog.write_text(json.dumps({"topics": TOPICS, "problems": [bad]}), encoding="utf-8")
        with self.assertRaises(ValueError):
            read_catalog(self.catalog)


if __name__ == "__main__":
    unittest.main()
