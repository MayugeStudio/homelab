"""Read the tagged problem list and enrich AtCoder tasks with public metadata."""

from dataclasses import dataclass
from datetime import date, timedelta
import json
import math
from pathlib import Path
import re
import time
from urllib.parse import urlsplit


ATCODER_DATA = "https://kenkoooo.com/atcoder/resources/"
PROVIDER_HOSTS = {
    "AtCoder": {"atcoder.jp"},
    "AlpacaHack": {"alpacahack.com"},
    "Hack The Box": {"app.hackthebox.com", "academy.hackthebox.com"},
    "TryHackMe": {"tryhackme.com"},
}
DEFAULT_CATALOG = Path(__file__).with_name("catalog.json")
identifier = re.compile(r"[a-z0-9][a-z0-9_-]{0,79}")
public_path = re.compile(r"/[A-Za-z0-9._~/-]+")


@dataclass
class Catalog:
    topics: dict
    problems: list
    solved: set


def read_catalog(path):
    source = json.loads(Path(path).read_text(encoding="utf-8-sig"))
    topics = source["topics"]
    if not topics or any(not identifier.fullmatch(key) or not isinstance(label, str)
                         or not 1 <= len(label.strip()) <= 50 for key, label in topics.items()):
        raise ValueError("技術の分類を確認してください。")
    problems = source["problems"]
    seen = set()
    for problem in problems:
        provider = problem["provider"]
        key = problem["id"]
        if (not identifier.fullmatch(key) or (provider, key) in seen or provider not in PROVIDER_HOSTS
                or not problem["topics"] or not all(topic in topics for topic in problem["topics"])
                or problem["level"] not in ("intro", "practice")):
            raise ValueError("問題一覧の分類を確認してください。")
        seen.add((provider, key))
        if provider != "AtCoder":
            link = urlsplit(problem["url"])
            if (link.scheme != "https" or link.netloc not in PROVIDER_HOSTS[provider]
                    or not public_path.fullmatch(link.path) or link.geturl() != problem["url"]
                    or link.query or link.fragment
                    or not all(isinstance(problem[field], str) and 1 <= len(problem[field].strip()) <= limit
                               for field, limit in (("title", 130), ("difficulty", 50)))
                    or len(problem["url"]) > 280 or problem["access"] not in ("free", "paid")
                    or (problem["access"] == "paid" and not 1 <= len(problem["plan"].strip()) <= 50)):
                raise ValueError("個別に登録した問題のリンクや利用条件を確認してください。")
            date.fromisoformat(problem["verified_on"])
    return Catalog(topics, problems, set(source.get("solved", [])))


def fetch_atcoder(get_json):
    resources = {}
    for file in ("problems.json", "contests.json", "problem-models.json"):
        if resources:
            time.sleep(1.1)
        resources[file] = get_json(ATCODER_DATA + file)
    tasks = {item["id"]: item for item in resources["problems.json"]}
    contests = {item["id"]: item["start_epoch_second"] + item["duration_second"]
                for item in resources["contests.json"]}
    models = resources["problem-models.json"]
    if not tasks or not contests or not isinstance(models, dict):
        raise ValueError("AtCoder の問題情報を確認できませんでした。")
    return tasks, contests, models


def atcoder_problem(problem, metadata, now):
    tasks, contests, models = metadata
    key = problem["id"]
    task = tasks.get(key)
    if task is None:
        return None
    contest = task["contest_id"]
    if contest not in contests or contests[contest] > now.timestamp() or not identifier.fullmatch(contest):
        return None
    model = models.get(key)
    estimate = model.get("difficulty") if isinstance(model, dict) else None
    difficulty = "推定値なし"
    if isinstance(estimate, int) and not isinstance(estimate, bool):
        displayed = round(400 * math.exp((estimate - 400) / 400)) if estimate < 400 else estimate
        difficulty = f"推定 {displayed}"
    title = task["title"]
    if not isinstance(title, str) or not title.strip():
        raise ValueError("AtCoder の問題名を確認できませんでした。")
    return dict(problem, title=title, difficulty=difficulty, access_label="無料",
                url=f"https://atcoder.jp/contests/{contest}/tasks/{key}")


def available_problems(catalog, now, get_json, plans):
    unavailable = []
    atcoder = [item for item in catalog.problems if item["provider"] == "AtCoder"]
    available = []
    if atcoder:
        try:
            metadata = fetch_atcoder(get_json)
            tasks = [atcoder_problem(item, metadata, now) for item in atcoder]
            available.extend(task for task in tasks if task)
        except (OSError, ValueError, TypeError, KeyError, AttributeError):
            unavailable.append("AtCoder")
    for problem in catalog.problems:
        provider = problem["provider"]
        if provider == "AtCoder":
            continue
        checked = date.fromisoformat(problem["verified_on"])
        if not now.date() - timedelta(days=30) <= checked <= now.date():
            continue
        if problem["access"] == "free":
            available.append(dict(problem, access_label="無料"))
        elif problem["plan"] in plans.get(provider, []):
            available.append(dict(problem, access_label=f'有料（{problem["plan"]}）'))
    return [item for item in available if f'{item["provider"]}:{item["id"]}' not in catalog.solved], unavailable


def recommend(available, topics, levels, seen):
    ranked = []
    for problem in available:
        if (problem["provider"], problem["id"]) in seen:
            continue
        matches = [topic for topic in problem["topics"] if topic in levels]
        if not matches:
            continue
        fits = [topic for topic in matches if problem["level"] == (
            "intro" if levels[topic] == "interest" else "practice"
        )]
        if not fits:
            continue
        topic = fits[0]
        reason = (f'{topics[topic]}の基礎を練習できます。' if problem["level"] == "intro"
                  else f'今週触れた{topics[topic]}を別の題材で試せます。')
        score = (int(levels[topic] != "interest"), len(fits), len(matches))
        ranked.append((score, dict(problem, reason=reason)))
    return [item for _, item in sorted(ranked, key = lambda entry: entry[0], reverse=True)[:3]]
