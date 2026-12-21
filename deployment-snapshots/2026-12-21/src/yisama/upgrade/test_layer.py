"""Offline layer acceptance tests. All Git objects are temporary blobs/trees."""

import hashlib
import json
import os
from pathlib import Path
import subprocess
import sys
import tarfile
import tempfile
import unittest


CLI = Path(__file__).resolve().with_name("layer.py")


def snapshot(root):
    return {p.relative_to(root).as_posix(): p.read_bytes()
            for p in root.rglob("*") if p.is_file()}


class LayerTest(unittest.TestCase):
    def setUp(self):
        temporary = tempfile.TemporaryDirectory(dir=os.environ.get("UPGRADE_SCRATCH"))
        self.addCleanup(temporary.cleanup)
        self.root = Path(temporary.name).resolve()
        self.repo = self.root / "official.git"
        self.source = self.root / "custom source"
        self.layer = self.root / "layer"
        self.output = self.root / "applied"
        self.env = {k: v for k, v in os.environ.items() if not k.startswith("GIT_")}
        self.env.update(GIT_CONFIG_NOSYSTEM="1", GIT_CONFIG_GLOBAL=os.devnull,
                        GIT_ALLOW_PROTOCOL=":", GIT_TERMINAL_PROMPT="0")
        subprocess.run(["git", "init", "-q", "--bare", "--template=", self.repo],
                       check=True, env=self.env)
        self.base = {"main.go": b"package main\n", "go.mod": b"module gateway\n",
                     "old.go": b"retired\n", "LICENSE": b"upstream license\n"}
        entries = []
        for name, data in self.base.items():
            blob = self.git("hash-object", "-w", "--stdin", data=data)
            entries.append(b"100644 blob " + blob + b"\t" + name.encode() + b"\0")
        self.ref = self.git("mktree", "-z", data=b"".join(entries)).decode()
        self.active = {
            "go.mod": self.base["go.mod"], "main.go": b"package main\r\n// custom",
            "go.sum": b"", "LICENSE": b"upstream license\r\n", "pkg/main_test.go": b"test",
            "pkg/testdata/a.json": b'{"key": 1}\n', "web/dist/logo.png": b"\0\xff\r\n\x80",
            "web/dist/other logo.png": b"\0\xff\r\n\x80",
        }
        for name, data in self.active.items():
            path = self.source / name
            path.parent.mkdir(parents=True, exist_ok=True)
            path.write_bytes(data)

    def git(self, *args, data):
        return subprocess.check_output(["git", f"--git-dir={self.repo}", *args],
                                       input=data, env=self.env).strip()

    def cli(self, command, *args, error=False, layer=None, ref=None):
        cmd = [sys.executable, "-B", CLI, command, "--repo", self.repo,
               "--reference", ref or self.ref, "--layer", layer or self.layer, *args]
        result = subprocess.run(cmd, env=self.env, capture_output=True)
        self.assertEqual(result.returncode, 2 if error else 0, result.stderr)
        if error:
            self.assertFalse(result.stdout)
            self.assertIn(b"error:", result.stderr)
            return
        return json.loads(result.stdout)

    def export(self):
        return self.cli("export", "--source", self.source)["manifest_sha256"]

    def apply(self, digest, *, error=False, ref=None):
        return self.cli("apply", "--manifest-sha256", digest, "--output", self.output,
                        error=error, ref=ref)

    def test_sparse_reversible_and_deterministic(self):
        official = snapshot(self.repo)
        digest = self.export()
        again = self.root / "second"
        self.cli("export", "--source", self.source, layer=again)
        self.assertEqual(snapshot(self.layer), snapshot(again))
        raw = (self.layer / "manifest.json").read_bytes()
        self.assertEqual(hashlib.sha256(raw).hexdigest(), digest)
        self.assertNotIn(str(self.root).encode(), raw)
        edits = json.loads(raw)["changes"]
        self.assertNotIn("go.mod", edits)
        self.assertEqual(edits["old.go"]["op"], "delete")
        self.assertIsNone(edits["old.go"]["after"])
        self.assertEqual(len(list((self.layer / "blobs").iterdir())), 6)
        self.output.mkdir()
        self.apply(digest)
        self.assertEqual(snapshot(self.output), self.active)
        restored = self.root / "restored"
        self.cli("reverse", "--source", self.output, "--output", restored,
                 "--manifest-sha256", digest)
        self.assertEqual(snapshot(restored), self.base)
        self.assertEqual(snapshot(self.repo), official)
        self.assertEqual(snapshot(self.source), self.active)

    def test_tampering_and_unpinned_inputs_never_publish(self):
        digest = self.export()
        self.apply("0" * 64, error=True)
        other = self.git("mktree", data=b"").decode()
        self.apply(digest, ref=other, error=True)
        payload = next((self.layer / "blobs").iterdir())
        payload.write_bytes(b"tampered")
        self.apply(digest, error=True)
        self.assertFalse(self.output.exists())

    def test_reverse_archive_retains_mode_only_change(self):
        data = self.active["main.go"]
        blob = self.git("hash-object", "-w", "--stdin", data=data)
        self.ref = self.git("mktree", "-z", data=b"100755 blob " + blob + b"\tmain.go\0").decode()
        digest = self.export()
        entry = json.loads((self.layer / "manifest.json").read_bytes())["changes"]["main.go"]
        self.assertEqual(entry["before"]["mode"], "100755")
        self.assertEqual(entry["after"]["mode"], "100644")
        self.assertFalse((self.layer / "blobs" / hashlib.sha256(data).hexdigest()).exists())
        self.cli("reverse", "--source", self.source, "--output", self.output, "--archive",
                 "--manifest-sha256", digest)
        with tarfile.open(self.output / "upstream.tar") as archive:
            self.assertEqual(archive.getnames(), ["main.go"])
            self.assertEqual(archive.getmember("main.go").mode, 0o755)
            self.assertEqual(archive.extractfile("main.go").read(), data)

    def test_rehashed_inconsistent_manifests_and_traversal(self):
        self.export()
        path = self.layer / "manifest.json"
        initial = path.read_bytes()
        for bad in ("../escape.go", "C:/escape.go", "a\\b.go", "a/../b.go", "/escape.go",
                    "CON.go", "bad-mode", "before-hash", "omit-delete"):
            with self.subTest(bad=bad):
                manifest = json.loads(initial)
                edits = manifest["changes"]
                if bad == "bad-mode":
                    edits["main.go"]["after"]["mode"] = "120000"
                elif bad == "before-hash":
                    edits["main.go"]["before"]["sha256"] = "0" * 64
                elif bad == "omit-delete":
                    del edits["old.go"]
                else:
                    edits[bad] = edits.pop("main.go")
                raw = (json.dumps(manifest, sort_keys=True, separators=(",", ":")) + "\n").encode()
                path.write_bytes(raw)
                self.apply(hashlib.sha256(raw).hexdigest(), error=True)
                self.assertFalse(self.output.exists())
                self.assertFalse((self.root / "escape.go").exists())

    def test_no_overwrite_and_reverse_requires_exact_active_input(self):
        digest = self.export()
        self.output.mkdir()
        sentinel = self.output / "unrelated"
        sentinel.write_bytes(b"keep")
        self.apply(digest, error=True)
        self.assertEqual(snapshot(self.output), {"unrelated": b"keep"})
        self.cli("apply", "--output", self.layer / "nested", "--manifest-sha256", digest,
                 error=True)
        self.assertFalse((self.layer / "nested").exists())
        (self.source / "main.go").write_bytes(b"drift")
        self.cli("reverse", "--source", self.source, "--output", self.root / "revert",
                 "--manifest-sha256", digest, error=True)
        self.assertFalse((self.root / "revert").exists())

    def test_reject_runtime_data_links_and_attribution_loss(self):
        private = self.source / ".env"
        private.write_bytes(b"not a project input")
        self.cli("export", "--source", self.source, error=True)
        private.unlink()
        linked = self.source / "linked.go"
        os.link(self.source / "main.go", linked)
        self.cli("export", "--source", self.source, error=True)
        linked.unlink()
        (self.source / "LICENSE").write_bytes(b"other license")
        self.cli("export", "--source", self.source, error=True)
        self.assertFalse(self.layer.exists())


if __name__ == "__main__":
    unittest.main()
