"""Render declared data into deterministic Markdown."""

import argparse
from collections.abc import Iterable
from pathlib import Path
import sys
from typing import Any

from tools.labdata import ROOT, DataError, configure_console, load_data

STATUSES = {"active": "稼働中", "planned": "導入予定", "retired": "引退"}


def cell(value: object) -> str:
    if value is None:
        return "—"
    if value == "unknown":
        return "要確認"
    if isinstance(value, bool):
        return "ラボ内" if value else "ラボ外"
    text = str(value).replace("&", "&amp;").replace("<", "&lt;").replace(">", "&gt;")
    return text.replace("\\", "\\\\").replace("|", "\\|").replace("\r\n", "\n").replace("\n", "<br>").replace("\r", "<br>")


def table(headers: list[str], rows: Iterable[Iterable[object]]) -> str:
    lines = [headers, ["---"] * len(headers), *rows]
    return "\n".join("| " + " | ".join(map(cell, row)) + " |" for row in lines)


def render_hbom(devices: list[dict[str, Any]]) -> str:
    fields = ("name", "role", "category", "vendor", "model", "cpu", "memory", "storage", "os", "in_lab", "notes")
    headers = ["名前", "役割", "分類", "メーカー", "型番", "CPU", "メモリ", "ストレージ", "OS", "ラボ内外", "メモ"]
    counts = {status: sum(item["status"] == status for item in devices) for status in STATUSES}
    unknown = sum(value == "unknown" for item in devices for value in item.values())
    breakdown = "、".join(f"{label} {counts[status]} 台" for status, label in STATUSES.items())
    sections = [
        "> 自動生成。編集は data/hardware.yml へ",
        "# ハードウェア部品表",
        f"**{len(devices)} 台**（{breakdown}）。要確認 **{unknown} 件**（表に表示しない項目も含む）。",
    ]
    for status, label in STATUSES.items():
        sections.append(f"## {label}")
        sections.append(table(headers, ([item.get(key) for key in fields] for item in devices if item["status"] == status)))
    return "\n\n".join(sections) + "\n"


def render_ip_plan(data: dict[str, Any]) -> str:
    names = {item["id"]: item["name"] for item in data["hardware"]["devices"]}
    networks, addresses = (data["network"][key] for key in ("networks", "addresses"))
    sections = [
        "> 自動生成。編集は data/network.yml へ",
        "# IP アドレス計画",
        "## ネットワーク",
        table(
            ["名前", "CIDR", "VLAN", "ゲートウェイ", "DHCP", "ラボ内外", "メモ"],
            (
                [item["name"], item["cidr"], item["vlan"], item["gateway"],
                 names.get(item["dhcp_server"], item["dhcp_server"]), item["in_lab"], item.get("notes")]
                for item in networks
            ),
        ),
    ]
    for network in networks:
        sections.append(f"## {cell(network['name'])}（{network['cidr']}）")
        sections.append(table(
            ["機器", "IP アドレス", "メモ"],
            ([names[item["device"]], item["ip"], item.get("notes")]
             for item in addresses if item["network"] == network["id"]),
        ))
    return "\n\n".join(sections) + "\n"


def generate(root: Path = ROOT, *, check: bool = False) -> list[str]:
    """Write the documents or return the paths whose bytes differ."""
    data = load_data(root)
    output = {
        "hbom.md": render_hbom(data["hardware"]["devices"]),
        "ip-plan.md": render_ip_plan(data),
    }
    differences = []
    for name, content in output.items():
        path = root / "docs/generated" / name
        expected = content.encode("utf-8")
        if check:
            if not path.is_file() or path.read_bytes() != expected:
                differences.append(path.relative_to(root).as_posix())
        else:
            path.parent.mkdir(parents=True, exist_ok=True)
            path.write_bytes(expected)
    return differences


def main(argv: list[str] | None = None) -> int:
    parser = argparse.ArgumentParser(description="正本から Markdown を生成する")
    parser.add_argument("--check", action="store_true", help="生成済みのファイルとの差分を調べる")
    args = parser.parse_args(argv)
    try:
        differences = generate(check=args.check)
    except (DataError, OSError) as exc:
        print(exc, file=sys.stderr)
        return 1
    for path in differences:
        print(f"生成結果と異なります: {path}", file=sys.stderr)
    return int(bool(differences))


if __name__ == "__main__":
    configure_console()
    raise SystemExit(main())
