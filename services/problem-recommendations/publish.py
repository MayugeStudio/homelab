"""Build and publish the weekly learning summary from a local T3 Code project."""

import argparse
from datetime import date, datetime, timezone
from functools import partial
import json
import os
from pathlib import Path
import re
import sqlite3
import subprocess
import sys
from urllib.error import HTTPError
from urllib.parse import urlsplit
from urllib.request import HTTPRedirectHandler, ProxyHandler, Request, build_opener

from catalog import DEFAULT_CATALOG, read_catalog
from learning_records import JST
from pages import render_site, week_label, week_page
from workflow import (
    EXTRACTION_ERRORS, close_weeks, confirm_delivery, oldest_unfinished_week, open_state, publish_archive,
    read_reports, recover_interrupted_delivery, refresh_extractions, update_delivery, week_start,
)


class NoRedirect(HTTPRedirectHandler):
    def redirect_request(self, *args, **kwargs):
        return None


HTTP = build_opener(ProxyHandler({}), NoRedirect())
LOCAL_OLLAMA = "http://127.0.0.1:11434"
WEBHOOK = re.compile(r"https://discord\.com/api/webhooks/[0-9]+/[A-Za-z0-9_-]+")
NO_WINDOW = getattr(subprocess, "CREATE_NO_WINDOW", 0)


class DeliveryError(Exception):
    def __init__(self, delivery, detail):
        super().__init__(detail)
        self.delivery = delivery


def load_config(path):
    config = json.loads(path.read_text(encoding="utf-8-sig"))
    for field in ("state_dir", "learning_records_dir", "ssh_key", "discord_webhook_file", "catalog"):
        if field in config:
            config[field] = path.parent / Path(config[field])
    return config


def archive_url(config):
    site = urlsplit(config["site_url"])
    if (site.scheme != "https" or not site.hostname or site.username or site.password
            or site.path not in ("", "/") or site.query or site.fragment
            or site.geturl() != config["site_url"] or len(config["site_url"]) > 120
            or not re.fullmatch(r"[A-Za-z0-9.-]+(?::[0-9]+)?", site.netloc)):
        raise ValueError("閲覧サイトの HTTPS URL を指定してください。")
    return config["site_url"].rstrip("/")


def request_json(url, payload=None, timeout=30, limit=32 * 1024 * 1024):
    body = None if payload is None else json.dumps(payload, ensure_ascii=False).encode("utf-8")
    request = Request(url, data=body, headers={
        "Content-Type": "application/json", "User-Agent": "homelab-problem-recommendations",
    })
    with HTTP.open(request, timeout=timeout) as response:
        data = response.read(limit + 1)
    if len(data) > limit:
        raise ValueError("外部応答のサイズが上限を超えました。")
    return json.loads(data)


def upload_site(config, files):
    if not re.fullmatch(r"problem-recommendations@[A-Za-z0-9][A-Za-z0-9.:-]*", config["ssh_target"]):
        raise ValueError("週次ページの受け取り専用の SSH 接続先を設定してください。")
    payload = json.dumps({
        "project_id": config["project_id"],
        "captured_at": datetime.now(timezone.utc).isoformat(),
        "files": files,
    }, ensure_ascii=False).encode("utf-8")
    command = [
        config.get("ssh", "ssh"), "-T", "-o", "BatchMode=yes", "-o", "IdentitiesOnly=yes",
        "-o", "StrictHostKeyChecking=yes", "-o", "ConnectTimeout=10", "-i", str(config["ssh_key"]),
        "--", config["ssh_target"], "publish",
    ]
    subprocess.run(command, input=payload, capture_output=True, timeout=90, check=True, creationflags=NO_WINDOW)


def discord_text(value, limit):
    parts = []
    length = 0
    for letter in " ".join(value.split()):
        part = "\\" + letter if letter in "\\`*_~|[]<>" else letter
        length += len(part.encode("utf-16-le")) // 2
        if length > limit:
            break
        parts.append(part)
    return "".join(parts)


def discord_message(report, site):
    lines = [f'**週の振り返り｜{week_label(report["week"])}**']
    topics = "、".join(discord_text(topic, 26) for topic in report["topics"][:3])
    lines.append(f'今週触れた技術は {topics} です。' if topics else "今週の振り返りを保存しました。")
    for problem in report["problems"]:
        name = discord_text(problem["title"], 64)
        tags = " · ".join(discord_text(problem[key], 24) for key in ("provider", "difficulty", "access_label"))
        reason = discord_text(problem["reason"], 58)
        lines.append(f'• {name}（{tags}）\n  {reason} <{problem["url"]}>')
    if not report["problems"]:
        lines.append("今週の学びに合う問題は見つかりませんでした。")
    if report["unavailable"]:
        lines.append(f'取得できなかった問題情報：{discord_text("、".join(report["unavailable"]), 60)}')
    lines.append(f'[今週のまとめを開く](<{site}/{week_page(report["week"])}>)')
    content = "\n".join(lines)
    if len(content.encode("utf-16-le")) // 2 > 2000:
        raise ValueError("Discord の本文が長すぎます。問題名や URL の長さを確認してください。")
    return {"content": content, "allowed_mentions": {"parse": []}, "flags": 4}


def send_discord(webhook, payload):
    try:
        response = request_json(webhook + "?wait=true", payload, limit=64 * 1024)
        message_id = response["id"]
        if not isinstance(message_id, str) or not message_id.isascii() or not message_id.isdecimal():
            raise ValueError()
    except HTTPError as error:
        error.close()
        if error.code in (400, 401, 403, 404, 413, 429):
            retryable = error.code in (401, 403, 404, 429)
            raise DeliveryError("pending" if retryable else "rejected",
                                f"Discord の投稿が受理されませんでした（HTTP {error.code}）。") from None
        raise DeliveryError("unknown", "Discord の応答で送信結果を確認できませんでした。") from None
    except (OSError, KeyError, TypeError, ValueError):
        raise DeliveryError("unknown", "Discord の応答で送信結果を確認できませんでした。") from None
    return message_id


def configured_discord(config, payload):
    try:
        webhook = config["discord_webhook_file"].read_text(encoding="utf-8-sig").strip()
    except (OSError, KeyError):
        raise DeliveryError("pending", "Discord の Webhook 設定ファイルを確認してください。") from None
    if not WEBHOOK.fullmatch(webhook):
        raise DeliveryError("pending", "Discord の Webhook URL を確認してください。")
    return send_discord(webhook, payload)


def deliver_next(state, now, site, send):
    delivery_week = week_start(now.date()).isoformat()
    already_attempted = state.execute(
        "SELECT 1 FROM weekly WHERE delivery_week = ? AND delivery IN ('sent', 'sending', 'unknown')",
        (delivery_week,),
    ).fetchone()
    if already_attempted:
        return
    pending = state.execute("SELECT week, report FROM weekly WHERE delivery = 'pending' ORDER BY week DESC LIMIT 1").fetchone()
    if not pending:
        return
    week, report = pending
    payload = discord_message(json.loads(report), site())
    with state:
        state.execute("UPDATE weekly SET delivery = 'stored' WHERE delivery = 'pending' AND week < ?", (week,))
        state.execute("UPDATE weekly SET delivery = 'sending', delivery_week = ? WHERE week = ?",
                      (delivery_week, week))
    try:
        message_id = send(payload)
    except DeliveryError as error:
        update_delivery(state, week, error.delivery, delivery_week if error.delivery == "unknown" else None)
        raise
    update_delivery(state, week, "sent", delivery_week, message_id)


def run(config, now):
    if "learning_records_dir" not in config:
        print("設定の learning_records_dir に、学習の記録を置いたフォルダを指定してください。", file=sys.stderr)
        return 1
    catalog = read_catalog(config.get("catalog", DEFAULT_CATALOG))
    with open_state(config["state_dir"], config["project_id"]) as state:
        recover_interrupted_delivery(state)
        start = oldest_unfinished_week(state, now.date(), config.get("start_week"))

        def inference(path, payload):
            return request_json(LOCAL_OLLAMA + path, payload, timeout=240, limit=1024 * 1024)

        extraction_problem = ""
        try:
            failed = refresh_extractions(state, config, start, now, catalog, inference)
        except (*EXTRACTION_ERRORS, sqlite3.Error):
            extraction_problem = "学習の記録を置いたフォルダとローカルモデルの設定を確認してください。"
        else:
            close_weeks(state, start, now, failed, catalog, request_json, config.get("plans", {}))
            if failed:
                days = "、".join(day.isoformat() for day in sorted(failed))
                extraction_problem = f"一部の学習記録を次回取り直します。対象日：{days}"
        reports = read_reports(state)
        publish_archive(state, reports, partial(upload_site, config))
        deliver_next(state, now, partial(archive_url, config), partial(configured_discord, config))
        unconfirmed = state.execute("SELECT week FROM weekly WHERE delivery = 'unknown' ORDER BY week").fetchall()
        if unconfirmed:
            weeks = "、".join(week for week, in unconfirmed)
            raise DeliveryError("unknown", f"Discord で投稿の有無を確認してください。対象週：{weeks}")
        if extraction_problem:
            print(extraction_problem, file=sys.stderr)
            return 1
    print(f"週次の処理が完了しました。保存済みのまとめは {len(reports)} 件です。")
    return 0


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("config", type=Path)
    action = parser.add_mutually_exclusive_group()
    action.add_argument("--status", action="store_true", help="週ごとの送信状態を表示する")
    action.add_argument("--confirm", nargs=2, metavar=("WEEK", "DECISION"),
                        help="Discord で確認済みの送信結果を記録する（sent または retry）")
    action.add_argument("--render", type=Path, help="保存済みのまとめを空のローカルフォルダに書き出す")
    args = parser.parse_args()
    try:
        config = load_config(args.config)
        if not (args.status or args.confirm or args.render):
            return run(config, datetime.now(JST))
        with open_state(config["state_dir"], config["project_id"]) as state:
            if args.status:
                recover_interrupted_delivery(state)
                for week, delivery in state.execute("SELECT week, delivery FROM weekly ORDER BY week DESC"):
                    print(week, delivery)
            if args.confirm:
                week, decision = args.confirm
                if decision not in ("sent", "retry"):
                    raise ValueError("Discord の確認結果は sent または retry を指定してください。")
                confirm_delivery(state, date.fromisoformat(week).isoformat(), decision)
            if args.render:
                args.render.mkdir(parents=True, exist_ok=True, mode=0o700)
                if any(args.render.iterdir()):
                    raise ValueError("書き出し先には空のフォルダを指定してください。")
                for name, body in render_site(read_reports(state)).items():
                    (args.render / name).write_text(body, encoding="utf-8")
    except DeliveryError as error:
        print(error, file=sys.stderr)
        return 1
    except (OSError, TypeError, ValueError, KeyError, AttributeError, sqlite3.Error, subprocess.SubprocessError) as error:
        print(f"週次の処理を完了できませんでした（{type(error).__name__}）。", file=sys.stderr)
        return 1
    return 0


if __name__ == "__main__":
    os.umask(0o077)
    for stream in (sys.stdout, sys.stderr):
        if stream is not None:
            stream.reconfigure(encoding="utf-8")
    sys.exit(main())
