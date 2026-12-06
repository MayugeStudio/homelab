from pathlib import Path
import os
import shutil
import subprocess
import sys
from unittest.mock import Mock

import pytest

from tools import export_diagrams
from tools.labdata import ROOT


def git(root: Path, *args: str) -> bytes:
    return subprocess.run(["git", *args], cwd=root, check=True, capture_output=True).stdout


def test_binary_search_order(tmp_path: Path, monkeypatch: pytest.MonkeyPatch) -> None:
    found = Mock(side_effect=lambda name: "/bin/draw.io" if name == "draw.io" else None)
    monkeypatch.setattr(export_diagrams.shutil, "which", found)
    monkeypatch.delenv("DRAWIO_BIN", raising=False)
    assert export_diagrams.find_drawio() == "/bin/draw.io"
    monkeypatch.delenv("ProgramFiles", raising=False)
    monkeypatch.setenv("LOCALAPPDATA", str(tmp_path))
    found.side_effect = None
    found.return_value = None
    local = tmp_path / "Programs/draw.io/draw.io.exe"
    local.parent.mkdir(parents=True)
    local.touch()
    assert export_diagrams.find_drawio() == str(local)
    override = tmp_path / "override"
    override.touch()
    monkeypatch.setenv("DRAWIO_BIN", str(override))
    assert export_diagrams.find_drawio() == str(override.resolve())


def test_export_multiple_pages(tmp_path: Path, monkeypatch: pytest.MonkeyPatch) -> None:
    folder = tmp_path / "diagrams"
    folder.mkdir()
    source = folder / "example.drawio"
    source.write_text('<mxfile><diagram><mxGraphModel value="image=data:xyz"/></diagram>'
                      '<diagram><mxGraphModel/></diagram></mxfile>', encoding="utf-8")
    diagram = export_diagrams.read_diagram(source)
    assert diagram.pages == 2
    assert diagram.output(1) == folder / "exports/example.svg"
    assert diagram.output(2) == folder / "exports/example-p2.svg"
    assert export_diagrams.Diagram(tmp_path / "s.drawio", 1, False).output(1) == tmp_path / "s.svg"
    assert export_diagrams.main(["--check", str(source)], root=tmp_path) == 1
    commands = []

    def run(command: list[str], *, check: bool, timeout: int) -> None:
        commands.append(command)
        Path(command[command.index("-o") + 1]).touch()

    monkeypatch.setattr(export_diagrams, "find_drawio", lambda: "drawio")
    monkeypatch.setattr(export_diagrams.subprocess, "run", run)
    assert export_diagrams.main([str(source)], root=tmp_path) == 0
    assert export_diagrams.main(["--check", str(source)], root=tmp_path) == 0
    assert commands[0][:8] == ["drawio", "-x", "-f", "svg", "--border", "16", "--theme", "light"]
    assert "--embed-svg-images" in commands[0]
    assert commands[1][commands[1].index("--page-index") + 1] == "2"


def test_staged_diagram_requires_all_staged_exports(tmp_path: Path) -> None:
    git(tmp_path, "init")
    source = tmp_path / "diagrams/example.drawio"
    source.parent.mkdir()
    source.write_text("<mxfile><diagram/><diagram/></mxfile>", encoding="utf-8")
    git(tmp_path, "add", "diagrams/example.drawio")
    source.write_text("<mxfile><diagram/></mxfile>", encoding="utf-8")
    exports = source.parent / "exports"
    exports.mkdir()
    for name in ("example.svg", "example-p2.svg"):
        (exports / name).write_text("<svg/>", encoding="utf-8")
    assert export_diagrams.main(["--staged"], root=tmp_path) == 1
    git(tmp_path, "add", "diagrams/exports/example.svg")
    assert export_diagrams.main(["--staged"], root=tmp_path) == 1
    git(tmp_path, "add", "diagrams/exports/example-p2.svg")
    assert export_diagrams.main(["--staged"], root=tmp_path) == 0


def test_hook_refuses_fresh_worktree_with_stale_index(tmp_path: Path) -> None:
    git(tmp_path, "init")
    shutil.copyfile(ROOT / ".gitattributes", tmp_path / ".gitattributes")
    hook = tmp_path / ".githooks/pre-commit"
    generated = tmp_path / "docs/generated/example.md"
    tools = tmp_path / "tools"
    hook.parent.mkdir()
    generated.parent.mkdir(parents=True)
    tools.mkdir()
    shutil.copyfile(ROOT / ".githooks/pre-commit", hook)
    for module in ("privacy_check", "export_diagrams"):
        (tools / f"{module}.py").touch()
    (tools / "gen_docs.py").write_text(
        "from pathlib import Path\n"
        "assert Path('docs/generated/example.md').read_bytes() == b'fresh\\n'\n",
        encoding="utf-8",
    )
    generated.write_bytes(b"stale\r\n")
    git(tmp_path, "-c", "core.autocrlf=true", "add", ".gitattributes", "docs/generated/example.md")
    assert git(tmp_path, "show", ":docs/generated/example.md") == b"stale\n"
    generated.write_bytes(b"fresh\n")

    env = os.environ.copy()
    env["PATH"] = os.pathsep.join([str(Path(sys.executable).parent), env["PATH"]])
    command = ["git", "-c", "alias.check-public=!sh .githooks/pre-commit", "check-public"]
    assert subprocess.run(command, cwd=tmp_path, env=env, capture_output=True).returncode == 1
    git(tmp_path, "add", "docs/generated/example.md")
    assert subprocess.run(command, cwd=tmp_path, env=env, capture_output=True).returncode == 0
