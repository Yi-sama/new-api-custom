import contextlib
import io
import json
from pathlib import Path
import tempfile
import unittest
from unittest.mock import patch

import publish_video_sync_agent as publisher


class RollbackTests(unittest.TestCase):
    def check_rollback(self, conflict):
        with tempfile.TemporaryDirectory() as folder:
            root = Path(folder).resolve()
            release = root / "release"
            release.mkdir()
            worker, discovery, backup = [root / name for name in ("worker.py", "discovery.py", "before.py")]
            worker.write_bytes(b"worker")
            discovery.write_bytes(b"changed" if conflict else b"patched")
            backup.write_bytes(b"original")
            files = {"video_sync_agent.py": worker, "discover_video_models.py": discovery}
            state = {"video_sync_agent.py": {"after": publisher.sha(b"worker"), "backup": None},
                     "discover_video_models.py": {"after": publisher.sha(b"patched"), "backup": str(backup)}}
            (release / "install.json").write_text(json.dumps(state))
            with patch.object(publisher, "RELEASE", release), patch.object(publisher, "FILES", files), \
                 patch.object(publisher, "__file__", str(release / "publisher.py")), \
                 patch.object(publisher, "EXPECTED_DISCOVERY", publisher.sha(b"original")), \
                 patch.object(publisher.socket, "gethostname", return_value="ser336289360532"), \
                 patch.object(publisher.os, "geteuid", create=True, return_value=0), \
                 patch.object(publisher.sys, "argv", ["publisher", "rollback"]), \
                 patch.object(publisher, "command", return_value="") as command, \
                 contextlib.redirect_stdout(io.StringIO()):
                if conflict:
                    with self.assertRaises(RuntimeError):
                        publisher.main()
                    command.assert_not_called()
                    self.assertEqual(worker.read_bytes(), b"worker")
                    self.assertEqual(discovery.read_bytes(), b"changed")
                else:
                    publisher.main()
                    self.assertEqual(discovery.read_bytes(), b"original")
                    self.assertFalse(worker.exists())

    def test_conflict_preflight_preserves_import_dependency(self):
        self.check_rollback(True)

    def test_discovery_is_restored_before_worker_removal(self):
        self.check_rollback(False)


if __name__ == "__main__":
    unittest.main()
