from datetime import datetime, timezone
import json
import os
from pathlib import Path
import tempfile
import unittest

if os.name == "posix":
    from receive import install_archive


@unittest.skipUnless(os.name == "posix", "The archive receiver runs on Linux")
class ReceiveTests(unittest.TestCase):
    def test_archive_switch_ignores_outdated_and_wrong_project_uploads(self):
        with tempfile.TemporaryDirectory() as directory:
            root = Path(directory)
            files = {"index.html": "first", "style.css": ""}

            def archive(day, project="lab"):
                return json.dumps({
                    "project_id": project,
                    "captured_at": datetime(2026, 12, day, tzinfo=timezone.utc).isoformat(),
                    "files": files,
                })

            install_archive(root, "lab", archive(11))
            previous = (root / "current").readlink()
            files["index.html"] = "second"
            install_archive(root, "lab", archive(12))
            self.assertNotEqual((root / "current").readlink(), previous)
            self.assertTrue((root / previous).is_dir())
            self.assertEqual((root / "current/index.html").read_text(), "second")
            files["index.html"] = "outdated"
            install_archive(root, "lab", archive(11))
            self.assertEqual((root / "current/index.html").read_text(), "second")
            with self.assertRaises(ValueError):
                install_archive(root, "lab", archive(13, "other"))
            files["../escape.html"] = "outside"
            with self.assertRaises(ValueError):
                install_archive(root, "lab", archive(13))
            self.assertEqual((root / "current/index.html").read_text(), "second")
