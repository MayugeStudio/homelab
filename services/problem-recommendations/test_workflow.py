from contextlib import closing, redirect_stdout
from datetime import datetime
import json
from io import StringIO
from pathlib import Path
import sqlite3
import tempfile
import unittest
from unittest.mock import patch

from catalog import Catalog, available_problems, read_catalog
from conversations import JST, read_conversations
from pages import week_page
from publish import DeliveryError, deliver_next, discord_message, run
from workflow import confirm_delivery, open_state, publish_archive


NOW = datetime(2026, 12, 14, 8, tzinfo=JST)
LAST_WEEK = "2026-12-07"
SOURCE_SCHEMA = """
CREATE TABLE projection_projects (project_id TEXT, deleted_at TEXT);
CREATE TABLE orchestration_v2_projection_threads (thread_id TEXT, project_id TEXT, deleted_at TEXT);
CREATE TABLE orchestration_v2_projection_subagents (child_thread_id TEXT);
CREATE TABLE orchestration_v2_projection_messages (
    message_id TEXT, thread_id TEXT, role TEXT, created_at TEXT, streaming INT, payload_json TEXT
);
INSERT INTO projection_projects VALUES ('lab', NULL), ('other', NULL);
INSERT INTO orchestration_v2_projection_threads VALUES
    ('main', 'lab', NULL), ('elsewhere', 'other', NULL),
    ('child', 'lab', NULL), ('deleted', 'lab', '2026-12-10T00:00:00Z');
INSERT INTO orchestration_v2_projection_subagents VALUES ('child');
"""
DEFENSIVE = {
    "id": "introtologanalysis", "provider": "TryHackMe", "topics": ["logs"], "level": "intro",
    "title": "Intro to Log Analysis", "url": "https://tryhackme.com/room/introtologanalysis",
    "difficulty": "入門", "access": "free", "verified_on": "2026-12-11",
}
TOPICS = {"logs": "ログ分析"}


def insert_message(database, identity, thread, role, stamp, text, streaming=0):
    with closing(sqlite3.connect(database)) as source, source:
        source.execute("INSERT INTO orchestration_v2_projection_messages VALUES (?, ?, ?, ?, ?, ?)",
                       (identity, thread, role, stamp, streaming, json.dumps({"text": text})))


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
        self.source = self.path / "source.sqlite3"
        with closing(sqlite3.connect(self.source)) as db:
            db.executescript(SOURCE_SCHEMA)
        self.catalog = self.path / "catalog.json"
        self.catalog.write_text(json.dumps({"topics": TOPICS, "problems": [DEFENSIVE]}), encoding="utf-8")
        self.config = {
            "state_dir": self.path / "state", "project_id": "lab", "conversation_db": self.source,
            "catalog": self.catalog, "ollama_model": "model", "site_url": "https://example.com/",
        }

    def test_project_time_window_and_private_summary(self):
        for identity, thread, role, time in (
            ("first", "main", "user", "2026-12-06T15:00:00.000Z"),
            ("before", "main", "user", "2026-12-06T14:59:59.999Z"),
            ("tool", "main", "tool", "2026-12-08T01:01:00.000Z"),
            ("elsewhere", "elsewhere", "user", "2026-12-08T01:01:00.000Z"),
            ("child", "child", "assistant", "2026-12-08T01:01:00.000Z"),
            ("deleted", "deleted", "assistant", "2026-12-08T01:01:00.000Z"),
            ("future", "main", "user", "2026-12-13T23:00:00.000Z"),
        ):
            insert_message(self.source, identity, thread, role, time, identity)
        groups, _ = read_conversations(self.source, "lab", datetime(2026, 12, 7, tzinfo=JST), NOW)
        self.assertEqual([message["id"] for group in groups.values() for message in group], ["first"])

        def model(url, payload, **options):
            if url.endswith("/api/show"):
                return {"model_info": {"fixture": True}}
            user_input = json.loads(payload["messages"][-1]["content"])
            self.assertEqual(user_input["messages"], [{"ref": "1", "role": "user", "text": "first"}])
            return {"message": {"content": json.dumps({"items": [
                {"kind": "question", "topic": "logs", "level": "interest", "ref": "1",
                 "text": "合成した振り返り <private>"},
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
        self.assertIn("Intro to Log Analysis", files[week_page(LAST_WEEK)])
        self.assertNotIn("<private>", discord.call_args.args[1]["content"])
        self.assertIn(week_page(LAST_WEEK), discord.call_args.args[1]["content"])

    def test_problem_extracting_this_week_keeps_last_week_available(self):
        insert_message(self.source, "previous", "main", "assistant", "2026-12-12T01:00:00Z", "以前の週")
        insert_message(self.source, "current", "main", "user", "2026-12-14T01:00:00+09:00", "今週の追加")

        def model(url, payload, **options):
            if url.endswith("/api/show"):
                return {"model_info": {"fixture": True}}
            if "今週の追加" in payload["messages"][1]["content"]:
                raise TimeoutError()
            return {"message": {"content": json.dumps({"items": [
                {"kind": "done", "topic": "", "level": "practiced", "ref": "1", "text": "作業した"},
            ]})}}

        with (patch("publish.request_json", side_effect=model),
              patch("publish.upload_site") as upload,
              patch("publish.configured_discord", side_effect=DeliveryError("pending", "設定待ち"))):
            with self.assertRaises(DeliveryError):
                run(self.config, NOW)
        self.assertIn(week_page(LAST_WEEK), upload.call_args.args[1])
        with open_state(self.config["state_dir"], "lab") as state:
            self.assertEqual(state.execute("SELECT delivery FROM weekly").fetchone()[0], "pending")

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
