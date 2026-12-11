"""Render the saved weekly summaries as private static pages."""

from datetime import date, timedelta
from hashlib import sha256
from html import escape
from pathlib import Path


def week_page(week):
    return sha256(week.encode("ascii")).hexdigest() + ".html"


def week_label(week):
    start = date.fromisoformat(week)
    end = start + timedelta(days=6)
    end_label = f"{end.year}年" if start.year != end.year else ""
    return f"{start.year}年{start.month}月{start.day}日〜{end_label}{end.month}月{end.day}日"


def layout(title, main):
    return f"""<!doctype html>
<html lang="ja">
<head>
  <meta charset="utf-8">
  <meta name="viewport" content="width=device-width, initial-scale=1">
  <title>{escape(title)}</title>
  <link rel="stylesheet" href="style.css">
</head>
<body>
  <main>{main}</main>
</body>
</html>
"""


def render_index(reports):
    rows = []
    for report in reports:
        week = report["week"]
        topics = "、".join(report["topics"][:4])
        count = len(report["problems"])
        rows.append(
            f'<li><a href="{week_page(week)}"><span>'
            f'<strong>{week_label(week)}</strong>'
            f'<small>{escape(topics or "学びの振り返り")}</small></span>'
            f'<span class="count">おすすめ {count} 問 <span aria-hidden="true">›</span></span>'
            '</a></li>'
        )
    listing = '<ul class="weeks">' + "".join(rows) + "</ul>" if rows else (
        '<p class="empty">保存された週のまとめはまだありません。</p>'
    )
    return layout("週の振り返り", f"<h1>週の振り返り</h1>{listing}")


def render_report(report):
    label = week_label(report["week"])
    sections = []
    for kind, heading in (
        ("done", "やったこと"),
        ("question", "質問したこと"),
        ("learning", "触れた技術"),
        ("open", "未解決のこと"),
    ):
        groups = report["notes"].get(kind, [])
        if groups:
            rendered = []
            for group in groups:
                topic = f'<h3>{escape(group["topic"])}</h3>' if group["topic"] else ""
                items = "".join(f"<li>{escape(fact)}</li>" for fact in group["items"])
                rendered.append(f'<div class="notes">{topic}<ul>{items}</ul></div>')
            sections.append(f"<section><h2>{heading}</h2>{''.join(rendered)}</section>")
    if not sections:
        sections.append('<p class="empty">今週の振り返りにまとめる項目はありませんでした。</p>')
    problems = []
    for problem in report["problems"]:
        meta = " · ".join((problem["provider"], problem["difficulty"], problem["access_label"]))
        problems.append(
            f'<li><h3><a href="{escape(problem["url"], quote=True)}" rel="noreferrer">'
            f'{escape(problem["title"])}</a></h3><p class="meta">{escape(meta)}</p>'
            f'<p>{escape(problem["reason"])}</p></li>'
        )
    listing = '<ol class="problems">' + "".join(problems) + "</ol>" if problems else (
        '<p class="empty">今週の学びに合う問題は見つかりませんでした。</p>'
    )
    unavailable = ""
    if report["unavailable"]:
        names = escape("、".join(report["unavailable"]))
        unavailable = f'<p class="notice">{names}の問題情報を取得できませんでした。</p>'
    jump = (f'<p class="jump"><a href="#problems">おすすめ {len(problems)} 問へ</a></p>'
            if problems else "")
    return layout(label + "｜週の振り返り", (
        f'<nav><a href="index.html">‹ すべての週</a></nav><h1>{label}</h1>{jump}'
        f'{"".join(sections)}<section id="problems"><h2>おすすめ問題</h2>{unavailable}{listing}</section>'
    ))


def render_site(reports):
    ordered = sorted(reports, key = lambda report: report["week"], reverse=True)
    return {
        "index.html": render_index(ordered),
        "style.css": Path(__file__).with_name("style.css").read_text(encoding="utf-8"),
        **{week_page(report["week"]): render_report(report) for report in ordered},
    }
