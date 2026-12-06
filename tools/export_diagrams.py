"""Export Draw.io pages to SVG with the desktop command-line interface."""

import argparse
import binascii
from dataclasses import dataclass
from html import unescape
import os
from pathlib import Path
import shutil
import subprocess
import sys
import xml.etree.ElementTree as ET
import zlib

from tools.labdata import ROOT, configure_console
from tools.privacy_check import diagram_pages, git, git_paths


@dataclass(frozen=True)
class Diagram:
    path: Path
    pages: int
    embedded_images: bool

    def output(self, page: int) -> Path:
        folder = self.path.parent
        if folder.name == "diagrams":
            folder = folder / "exports"
        suffix = f"-p{page}" if page > 1 else ""
        return folder / f"{self.path.stem}{suffix}.svg"


def find_drawio() -> str | None:
    override = os.environ.get("DRAWIO_BIN")
    if override:
        if binary := shutil.which(override):
            return binary
        if Path(override).is_file():
            return str(Path(override).resolve())
    for name in ("drawio", "draw.io"):
        if binary := shutil.which(name):
            return binary
    candidates = [Path("/Applications/draw.io.app/Contents/MacOS/draw.io")]
    if folder := os.environ.get("ProgramFiles"):
        candidates.insert(0, Path(folder) / "draw.io/draw.io.exe")
    if folder := os.environ.get("LOCALAPPDATA"):
        candidates.insert(0, Path(folder) / "Programs/draw.io/draw.io.exe")
    return next((str(path) for path in candidates if path.is_file()), None)


def read_diagram(path: Path, text: str | None = None) -> Diagram:
    if text is None:
        text = path.read_text(encoding="utf-8-sig")
    xml = ET.fromstring(text)
    pages = len(xml.findall("diagram")) if xml.tag == "mxfile" else 1
    if pages == 0:
        raise ValueError("ページがありません")
    embedded = "image=data:" in unescape(text) or any(
        "image=data:" in unescape(page) for _, page in diagram_pages(text)
    )
    return Diagram(path, pages, embedded)


def check_staged(root: Path) -> bool:
    staged = set(git_paths(root, staged=True))
    missing = set()
    for label in sorted(staged):
        if not label.lower().endswith(".drawio"):
            continue
        diagram = read_diagram(Path(label), git(root, "show", f":{label}").decode("utf-8-sig"))
        missing.update(diagram.output(page).as_posix() for page in range(1, diagram.pages + 1)
                       if diagram.output(page).as_posix() not in staged)
    for label in sorted(missing):
        print(f"SVG がステージされていません: {label}", file=sys.stderr)
    return not missing


def export(binary: str, diagram: Diagram, page: int) -> None:
    output = diagram.output(page)
    output.parent.mkdir(parents=True, exist_ok=True)
    command = [binary, "-x", "-f", "svg", "--border", "16", "--theme", "light"]
    if page > 1:
        command.extend(["--page-index", str(page)])
    if diagram.embedded_images:
        command.append("--embed-svg-images")
    subprocess.run([*command, "-o", str(output), str(diagram.path)], check=True, timeout=60)
    if not output.is_file():
        raise OSError("SVG was not created")


def main(argv: list[str] | None = None, *, root: Path = ROOT) -> int:
    parser = argparse.ArgumentParser(description="Draw.io の図を SVG に書き出す")
    mode = parser.add_mutually_exclusive_group()
    mode.add_argument("--check", action="store_true", help="全ページの SVG が存在するか調べる")
    mode.add_argument("--staged", action="store_true", help="ステージ済みの図と SVG を調べる")
    parser.add_argument("paths", metavar="drawio", type=Path, nargs="*")
    args = parser.parse_args(argv)
    if args.staged and args.paths:
        parser.error("--staged ではファイルを指定できません")
    try:
        if args.staged:
            return int(not check_staged(root))
        sources = args.paths or [root / name for name in git_paths(root, staged=False)
                                 if name.lower().endswith(".drawio") and (root / name).is_file()]
        diagrams = [read_diagram(path.resolve()) for path in sources]
        if not diagrams:
            return 0
        binary = None if args.check else find_drawio()
        if not args.check and binary is None:
            print("Draw.io CLI が見つかりません。DRAWIO_BIN に実行ファイルを指定してください", file=sys.stderr)
            return 1
        missing = False
        for diagram in diagrams:
            for page in range(1, diagram.pages + 1):
                if binary is not None:
                    export(binary, diagram, page)
                elif not diagram.output(page).is_file():
                    path = diagram.output(page)
                    label = path.relative_to(root).as_posix() if path.is_relative_to(root) else path.name
                    print(f"SVG がありません: {label}", file=sys.stderr)
                    missing = True
        return int(missing)
    except (OSError, ValueError, ET.ParseError, binascii.Error, zlib.error, subprocess.SubprocessError):
        print("図の読み込みまたは SVG の書き出しに失敗しました", file=sys.stderr)
        return 1


if __name__ == "__main__":
    configure_console()
    raise SystemExit(main())
