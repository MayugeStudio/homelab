"""Receive the archive pages on the lab host through a dedicated SSH key."""

import argparse
from datetime import datetime, timezone
import fcntl
import json
import os
from pathlib import Path
import re
import shutil
import sys
import tempfile


MAX_BYTES = 64 * 1024 * 1024
PAGE_NAME = re.compile(r"(?:index\.html|style\.css|[a-f0-9]{64}\.html)")
GENERATION = re.compile(r"weeks-([0-9]{20})-[a-z0-9_]+")


def install_archive(root, project_id, payload):
    archive = json.loads(payload)
    if not isinstance(archive, dict) or archive.get("project_id") != project_id:
        raise ValueError("Unexpected project")
    captured = datetime.fromisoformat(archive["captured_at"])
    if captured.utcoffset() is None:
        raise ValueError("Expected an offset in the capture time")
    version = captured.astimezone(timezone.utc).strftime("%Y%m%d%H%M%S%f")
    files = archive["files"]
    if (not isinstance(files, dict) or not {"index.html", "style.css"} <= files.keys()
            or not all(PAGE_NAME.fullmatch(name) and isinstance(body, str)
                       for name, body in files.items())):
        raise ValueError("Unexpected archive pages")

    with (root / ".archive.lock").open("a") as lock:
        fcntl.flock(lock, fcntl.LOCK_EX)
        current = root / "current"
        previous = current.readlink().name if current.is_symlink() else ""
        parsed = GENERATION.fullmatch(previous)
        if parsed and parsed[1] >= version:
            return

        generation = Path(tempfile.mkdtemp(prefix=f"weeks-{version}-", dir=root))
        pending = root / ".next"
        try:
            for name, body in files.items():
                target = generation / name
                target.write_text(body, encoding="utf-8")
                target.chmod(0o640)
            generation.chmod(0o2750)
            pending.unlink(missing_ok=True)
            pending.symlink_to(generation.name, target_is_directory=True)
            pending.replace(current)
        except (OSError, ValueError):
            pending.unlink(missing_ok=True)
            shutil.rmtree(generation)
            raise

        for old in root.glob("weeks-*"):
            if (GENERATION.fullmatch(old.name) and old.name not in (generation.name, previous)
                    and not old.is_symlink() and old.is_dir()):
                shutil.rmtree(old, ignore_errors=True)


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("archive_directory", type=Path)
    parser.add_argument("project_id")
    args = parser.parse_args()
    if os.environ.get("SSH_ORIGINAL_COMMAND") != "publish":
        return 1
    os.umask(0o027)
    try:
        payload = sys.stdin.buffer.read(MAX_BYTES + 1)
        if len(payload) > MAX_BYTES:
            raise ValueError("Archive payload is too large")
        install_archive(args.archive_directory, args.project_id, payload)
    except (OSError, KeyError, TypeError, ValueError):
        print("週のまとめを受け取れませんでした。", file=sys.stderr)
        return 1
    return 0


if __name__ == "__main__":
    sys.exit(main())
