"""Persist extraction progress, weekly summaries, and confirmed delivery."""

from contextlib import closing, contextmanager
from datetime import date, datetime, time, timedelta
import json
from pathlib import Path
import sqlite3

from catalog import available_problems, recommend
from conversations import JST, KINDS, LEVELS, batches, extract, fingerprint, read_conversations, validate_local_model
from pages import render_site


SCHEMA = """
CREATE TABLE IF NOT EXISTS settings (key TEXT PRIMARY KEY, value TEXT NOT NULL);
CREATE TABLE IF NOT EXISTS extraction (
    day TEXT NOT NULL,
    thread TEXT NOT NULL,
    fingerprint TEXT NOT NULL,
    facts TEXT NOT NULL,
    PRIMARY KEY(day, thread)
);
CREATE TABLE IF NOT EXISTS weekly (
    week TEXT PRIMARY KEY,
    report TEXT,
    delivery TEXT NOT NULL,
    message_id TEXT,
    delivery_week TEXT
);
"""
EXTRACTION_ERRORS = (OSError, ValueError, TypeError, KeyError, AttributeError)


@contextmanager
def open_state(directory, project_id):
    directory = Path(directory)
    directory.mkdir(parents=True, exist_ok=True, mode=0o700)
    with closing(sqlite3.connect(directory / "job.sqlite3", timeout=0)) as lock:
        lock.execute("BEGIN EXCLUSIVE")
        with closing(sqlite3.connect(directory / "state.sqlite3")) as state:
            state.executescript(SCHEMA)
            owner = state.execute("SELECT value FROM settings WHERE key = 'project'").fetchone()
            if owner and owner[0] != project_id:
                raise ValueError("保存先には別のプロジェクトの記録があります。")
            with state:
                state.execute("INSERT OR IGNORE INTO settings VALUES ('project', ?)", (project_id,))
            yield state


def week_start(day):
    return day - timedelta(days=day.weekday())


def oldest_unfinished_week(state, today, start_week):
    initial = date.fromisoformat(start_week) if start_week else week_start(today) - timedelta(days=7)
    if initial.weekday() != 0 or initial > week_start(today):
        raise ValueError("取り込みの開始日は今週以前の月曜日を指定してください。")
    with state:
        state.execute("INSERT OR IGNORE INTO settings VALUES ('start', ?)", (initial.isoformat(),))
    latest = state.execute("SELECT MAX(week) FROM weekly").fetchone()[0]
    if latest:
        return date.fromisoformat(latest) + timedelta(days=7)
    return date.fromisoformat(state.execute("SELECT value FROM settings WHERE key = 'start'").fetchone()[0])


def refresh_extractions(state, config, start, now, catalog, inference):
    groups, streaming = read_conversations(
        config["conversation_db"], config["project_id"], datetime.combine(start, time.min, JST), now
    )
    cached = {
        (date.fromisoformat(day), thread): digest
        for day, thread, digest in state.execute(
            "SELECT day, thread, fingerprint FROM extraction WHERE day >= ?", (start.isoformat(),)
        )
    }
    model = config["ollama_model"]
    remaining = {
        key: fingerprint(messages, catalog.topics, model) for key, messages in groups.items()
    }
    changed = [key for key, digest in remaining.items() if cached.get(key) != digest]
    failed = set()
    if changed:
        try:
            validate_local_model(inference, model)
        except EXTRACTION_ERRORS:
            return streaming, {day for day, _ in changed}
    for key in changed:
        day, thread = key
        facts = []
        try:
            for batch in batches(groups[key]):
                facts.extend(extract(inference, model, catalog.topics, batch))
        except EXTRACTION_ERRORS:
            failed.add(day)
            continue
        with state:
            state.execute("INSERT OR REPLACE INTO extraction VALUES (?, ?, ?, ?)",
                          (day.isoformat(), thread, remaining[key], json.dumps(facts, ensure_ascii=False)))
    with state:
        state.executemany("DELETE FROM extraction WHERE day = ? AND thread = ?",
                          [(day.isoformat(), thread) for day, thread in cached.keys() - remaining.keys()])
    return streaming, failed


def make_report(week, facts, catalog, available, unavailable, seen):
    grouped = {kind: {} for kind in KINDS}
    levels = {}
    for fact in facts:
        topic = fact["topic"]
        items = grouped[fact["kind"]].setdefault(topic, [])
        if fact["text"] not in items:
            items.append(fact["text"])
        if topic and (topic not in levels or LEVELS[fact["level"]] > LEVELS[levels[topic]]):
            levels[topic] = fact["level"]
    topics = sorted(levels, key = lambda topic: -LEVELS[levels[topic]])
    notes = {
        kind: [{"topic": catalog.topics.get(topic, ""), "items": items}
               for topic, items in groups.items()]
        for kind, groups in grouped.items()
    }
    problems = recommend(available, catalog.topics, levels, seen)
    return dict(week=week.isoformat(), notes=notes, topics=[catalog.topics[topic] for topic in topics],
                problems=problems, unavailable=unavailable)


def read_reports(state):
    return [json.loads(report) for report, in state.execute(
        "SELECT report FROM weekly WHERE report IS NOT NULL ORDER BY week DESC"
    )]


def close_weeks(state, start, now, waiting_days, catalog, get_json, plans):
    due = week_start(now.date())
    seen = {(item["provider"], item["id"]) for report in read_reports(state) for item in report["problems"]}
    catalog_result = None
    for week_offset in range((due - start).days // 7):
        week = start + timedelta(weeks=week_offset)
        end = week + timedelta(days=7)
        if any(week <= day < end for day in waiting_days):
            break
        rows = state.execute("SELECT facts FROM extraction WHERE day >= ? AND day < ? ORDER BY day, thread",
                             (week.isoformat(), end.isoformat())).fetchall()
        body, delivery = None, "skip"
        if rows:
            facts = [fact for row, in rows for fact in json.loads(row)]
            if catalog_result is None and any(fact["topic"] for fact in facts):
                catalog_result = available_problems(catalog, now, get_json, plans)
            report = make_report(week, facts, catalog, *(catalog_result or ([], [])), seen)
            seen.update((item["provider"], item["id"]) for item in report["problems"])
            body, delivery = json.dumps(report, ensure_ascii=False), "pending"
        with state:
            state.execute("INSERT INTO weekly (week, report, delivery) VALUES (?, ?, ?)",
                          (week.isoformat(), body, delivery))


def publish_archive(state, reports, upload):
    latest = reports[0]["week"] if reports else ""
    published = state.execute("SELECT value FROM settings WHERE key = 'published'").fetchone()
    if not published or published[0] != latest:
        files = render_site(reports)
        upload(files)
        with state:
            state.execute("INSERT OR REPLACE INTO settings VALUES ('published', ?)", (latest,))


def update_delivery(state, week, delivery, delivery_week=None, message_id=None):
    with state:
        state.execute("UPDATE weekly SET delivery = ?, message_id = ?, delivery_week = ? WHERE week = ?",
                      (delivery, message_id, delivery_week, week))


def recover_interrupted_delivery(state):
    with state:
        state.execute("UPDATE weekly SET delivery = 'unknown' WHERE delivery = 'sending'")


def confirm_delivery(state, week, decision):
    recover_interrupted_delivery(state)
    current = state.execute("SELECT delivery, delivery_week FROM weekly WHERE week = ?", (week,)).fetchone()
    if not current or current[0] not in ("unknown", "rejected"):
        raise ValueError("送信結果が未確認の週を指定してください。")
    if decision == "sent" and current[0] != "unknown":
        raise ValueError("Discord が受理しなかった投稿は、再送だけを指定できます。")
    update_delivery(state, week, "sent" if decision == "sent" else "pending",
                    current[1] if decision == "sent" else None)
