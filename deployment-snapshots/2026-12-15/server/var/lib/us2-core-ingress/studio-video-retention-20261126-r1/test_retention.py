import os
from pathlib import Path
import tempfile
import time
import unittest
from unittest.mock import patch

import retention


class RetentionTest(unittest.TestCase):
    def setUp(self):
        directory = tempfile.TemporaryDirectory()
        self.addCleanup(directory.cleanup)
        self.base = Path(directory.name).resolve()
        self.root = self.base / "video-studio"
        self.root.mkdir()
        self.cutoff = time.time_ns() - retention.RETENTION_NS

    def make_file(self, path, when):
        path.parent.mkdir(parents=True, exist_ok=True)
        path.write_bytes(b"fixture")
        os.utime(path, ns=(when, when))
        return path

    def test_preview_and_cleanup_touch_only_expired_final_videos(self):
        old_job = self.root / ("studio_" + "1" * 32)
        old = self.make_file(old_job / "video", self.cutoff - 1)
        boundary = self.make_file(self.root / ("studio_" + "2" * 32) / "video", self.cutoff)
        recent = self.root / ("studio_" + "3" * 32)
        keep = [
            self.make_file(old_job / "input", self.cutoff - 1),
            self.make_file(old_job / "image-0", self.cutoff - 1),
            self.make_file(old_job / "result.json", self.cutoff - 1),
            self.make_file(old_job / ".video-assembly", self.cutoff - 1),
            self.make_file(old_job / "nested" / "video", self.cutoff - 1),
            self.make_file(self.root / "workspace" / "video", self.cutoff - 1),
            self.make_file(recent / "video", self.cutoff + 1),
            self.make_file(self.root / "video", self.cutoff - 1),
        ]
        preview = retention.expire_videos(self.root, self.cutoff)
        self.assertEqual(preview, {"video_files": 3, "eligible_files": 2, "eligible_bytes": 14, "deleted_files": 0})
        self.assertTrue(old.is_file() and boundary.is_file())
        self.assertEqual(retention.expire_videos(self.root, self.cutoff, apply=True), {**preview, "deleted_files": 2})
        self.assertFalse(old.exists() or boundary.exists())
        self.assertTrue(all(file.read_bytes() == b"fixture" for file in keep))
        self.assertEqual(retention.expire_videos(self.root, self.cutoff, apply=True)["deleted_files"], 0)

    def test_skips_symlinks_and_hardlinked_files(self):
        outside = self.make_file(self.base / "outside" / "video", self.cutoff - 1)
        (self.root / ("studio_" + "a" * 32)).symlink_to(outside.parent, target_is_directory=True)
        for letter, link in [("b", lambda path: path.symlink_to(outside)), ("c", lambda path: os.link(outside, path))]:
            job = self.root / ("studio_" + letter * 32)
            job.mkdir()
            link(job / "video")
        self.assertEqual(retention.expire_videos(self.root, self.cutoff, apply=True)["eligible_files"], 0)
        self.assertEqual(outside.read_bytes(), b"fixture")
        alias = self.base / "alias"
        alias.symlink_to(self.root, target_is_directory=True)
        with self.assertRaises(RuntimeError):
            retention.expire_videos(alias, self.cutoff, apply=True)

    def test_cli_apply_is_off_without_enable_file(self):
        with (
            patch.object(retention.socket, "gethostname", return_value="ser177572288603"),
            patch.object(retention.os, "geteuid", return_value=0),
            patch.object(retention, "ENABLE_FILE", self.base / "not-enabled"),
            patch.object(retention, "expire_videos") as expire,
            patch("sys.argv", ["retention.py", "--apply"]),
        ):
            with self.assertRaises(SystemExit) as result:
                retention.main()
            self.assertEqual(result.exception.code, 2)
            expire.assert_not_called()


if __name__ == "__main__":
    unittest.main()
