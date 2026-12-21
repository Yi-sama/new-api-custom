"""End-to-end fixtures use only temporary Git blobs and trees, never commits."""

import hashlib
import json
import os
from pathlib import Path
import subprocess
import sys
import tempfile
import unittest

if __package__:
    from .conflict_hunks import conflict_markers, parse_hunks
else:
    from conflict_hunks import conflict_markers, parse_hunks


CLI = Path(__file__).resolve().with_name("rehearse.py")


class RehearsalTest(unittest.TestCase):
    def setUp(self):
        temp = tempfile.TemporaryDirectory(dir=os.environ.get("UPGRADE_SCRATCH"))
        self.addCleanup(temp.cleanup)
        self.root = Path(temp.name)
        self.repo = self.root / "upstream.git"
        self.source = self.root / "custom source"
        self.source.mkdir()
        self.scratch = self.root / "scratch"
        self.env = {k: v for k, v in os.environ.items() if not k.startswith("GIT_")}
        self.env.update(GIT_CONFIG_NOSYSTEM="1", GIT_CONFIG_GLOBAL=os.devnull,
                        GIT_ALLOW_PROTOCOL="", GIT_TERMINAL_PROMPT="0")
        subprocess.run(["git", "init", "-q", "--bare", "--template=", self.repo],
                       check=True, env=self.env)

    def tree(self, files):
        git = ["git", f"--git-dir={self.repo}"]
        entries = []
        for name, content in files.items():
            blob = subprocess.check_output(git + ["hash-object", "-w", "--stdin"],
                                           input=content, env=self.env).strip()
            entries.append(b"100644 blob " + blob + b"\t" + name.encode() + b"\0")
        return subprocess.check_output(git + ["mktree", "-z"], input=b"".join(entries),
                                       env=self.env).decode().strip()

    def fixture(self, rows):
        base, local, target = [
            {path: row[i] for path, row in rows.items() if row[i] is not None}
            for i in range(3)
        ]
        for name, data in local.items():
            (self.source / name).write_bytes(data)
        self.command = [sys.executable, "-B", CLI, "--repo", self.repo, "--source", self.source,
                        "--reference", self.tree(base), "--target", self.tree(target),
                        "--scratch", self.scratch]

    def preview(self, *args, expected=0):
        result = subprocess.run([*self.command, *args], capture_output=True, env=self.env)
        self.assertEqual(result.returncode, expected, result.stderr)
        if expected == 2:
            self.assertTrue(result.stderr)
            self.assertFalse(result.stdout)
        return result.stdout

    def test_direction_collisions_and_empty_files(self):
        self.fixture({
            # (reference, local, target); b"" exists, None does not.
            "stable.go": (b"s", b"s", b"s"),
            "new.go": (None, None, b"new"),
            "gone.go": (b"gone", b"gone", None),
            "update.go": (b"old", b"old", b"up"),
            "custom file.go": (None, b"", None),
            "disabled.go": (b"", None, b""),
            "customized.go": (b"a", b"b", b"a"),
            "same_add.go": (None, b"", b""),
            "same_edit.go": (b"a", b"b", b"b"),
            "same_delete.go": (b"a", None, None),
            "collision.go": (None, b"", b"up"),
            "up_removed.go": (b"a", b"b", None),
            "local_removed.go": (b"a", None, b"b"),
            "ignored_test.go": (b"base", b"local", b"upstream"),
            "go.mod": (b"base", b"local", b"upstream"),
        })
        (self.source / "testdata").mkdir()
        (self.source / "testdata" / "example.go").write_bytes(b"fixture")
        report = json.loads(self.preview())
        changes = report["changes"]
        self.assertEqual(changes["upstream_only"], {
            "new.go": "added", "gone.go": "deleted", "update.go": "modified"})
        self.assertEqual(changes["local_only"], {
            "custom file.go": "added", "disabled.go": "deleted", "customized.go": "modified"})
        self.assertEqual(changes["both_identical"], {
            "same_add.go": "added", "same_edit.go": "modified", "same_delete.go": "deleted"})
        self.assertEqual(changes["conflicts"], {
            "collision.go": {"kind": "add_add"},
            "up_removed.go": {"kind": "local_modify_upstream_delete"},
            "local_removed.go": {"kind": "local_delete_upstream_modify"}})
        self.assertEqual(report["active_overlay"], changes["local_only"])
        self.assertEqual(report["counts"]["unchanged"], 1)
        self.assertEqual(report["counts"]["both_changed"], 6)
        self.assertEqual(report["counts"]["upstream_changed"], 9)
        self.assertEqual(report["counts"]["local_changed"], 9)

    def test_real_merges_binary_preservation_and_repeatability(self):
        base = b"first\r\none\r\ntwo\r\nthree\r\nfour\r\nlast"
        local = base.replace(b"first", b"local")
        target = base.replace(b"last", b"upstream")
        merged = local.replace(b"last", b"upstream")
        self.fixture({
            "separate.go": (base, local, target),
            "absorbed.go": (base, local, merged),
            "overlap.go": (base, local, base.replace(b"first", b"upstream")),
            "binary.go": (b"a\0\r\n", b"a\0\n", b"b\0\r\n"),
            "opaque.go": (b"\xff", b"\xfd", b"\xfe"),
        })
        before = {p: p.read_bytes() for p in self.root.rglob("*") if p.is_file()}
        output = self.preview()
        self.assertEqual(output, self.preview("--fail-on-conflict", expected=1))
        after = {p: p.read_bytes() for p in self.root.rglob("*") if p.is_file()}
        self.assertEqual(before, after)
        self.assertEqual(list(self.scratch.iterdir()), [])
        report = json.loads(output)
        digest = hashlib.sha256(merged).hexdigest()
        self.assertEqual(report["changes"]["both_merged"], {
            "separate.go": digest, "absorbed.go": digest})
        self.assertEqual(report["active_overlay"], {"separate.go": "modified"})
        self.assertEqual(report["changes"]["conflicts"], {
            "overlap.go": {"kind": "text", "hunks": 1},
            "binary.go": {"kind": "binary"}, "opaque.go": {"kind": "binary"}})
        self.assertEqual(report["conflict_counts"], {"text": 1, "binary": 2})
        self.assertEqual(report["binary_paths"], ["binary.go", "opaque.go"])

    def test_hunk_ranges_resolve_independent_shifts_and_omit_source(self):
        base = (b"package p\nvar text = `\nfunc Decoy() { }\n=======\n`\n"
                b"func (g *Gateway[T]) Send() {\n\t// }\n\trefSecret()\n}\n"
                b"\ntype Policy struct {\n\tLimit int\n}\n")
        local = (b"// local\n" + base.replace(b"refSecret()", b"localSecret()")
                 .replace(b"Limit int", b"LocalLimit int"))
        target = base.replace(b"refSecret()", b"upstreamSecret()").replace(
            b"Limit int", b"RemoteLimit int")
        self.fixture({"gateway.go": tuple(data.replace(b"\n", b"\r\n")
                                           for data in (base, local, target))})
        output = self.preview("--hunks")
        self.assertEqual(output, self.preview("--hunks", "--fail-on-conflict", expected=1))
        self.assertNotIn(b"Secret", output)
        self.assertNotIn(b"Decoy", output)
        self.assertNotIn(b"RemoteLimit", output)
        report = json.loads(output)
        self.assertEqual(report["counts"]["text_hunks"], 2)
        first, second = report["conflict_hunks"]["gateway.go"]
        self.assertEqual(first["diff3"], {"start": 9, "lines": 7})
        self.assertEqual(first["local"], {
            "start": 9, "lines": 1, "declarations": [{"line": 7, "name": "func Gateway.Send"}]})
        self.assertEqual(first["reference"], {
            "start": 8, "lines": 1, "declarations": [{"line": 6, "name": "func Gateway.Send"}]})
        self.assertEqual(second["target"], {
            "start": 12, "lines": 1, "declarations": [{"line": 11, "name": "type Policy"}]})

    def test_hunk_insertions_and_no_final_newline(self):
        self.fixture({"insert.go": (b"package p\n", b"package p\nvar A = 1",
                                    b"package p\nvar B = 2")})
        block, = json.loads(self.preview("--hunks"))["conflict_hunks"]["insert.go"]
        self.assertEqual(block["reference"], {"start": 2, "lines": 0, "declarations": []})
        self.assertEqual(block["local"]["declarations"], [{"line": 2, "name": "var A"}])
        self.assertEqual(block["target"]["declarations"], [{"line": 2, "name": "var B"}])

    def test_malformed_diff3_is_an_error_and_repeats_are_not_guessed(self):
        sides = {"local": b"same\nsame\n", "reference": b"old\n", "target": b"new\n"}
        markers = conflict_markers(sides)
        start, base, separator, end = markers
        output = b"\n".join((start, b"same", base, b"old", separator, b"new", end))
        block, = parse_hunks(output, 1, markers, sides, locate=True)
        self.assertIsNone(block["local"]["start"])
        for data, code in ((output, 0), (output, 2), (output.replace(end, b""), 1),
                           (output.replace(base, separator), 1), (b"", 1)):
            with self.assertRaises(ValueError):
                parse_hunks(data, code, markers, sides, locate=False)

    def test_incomplete_or_external_repository_fails_before_object_access(self):
        self.fixture({"main.go": (b"a", b"a", b"b")})
        with (self.repo / "config").open("ab") as config:
            config.write(b'[remote "upstream"]\n\tpromisor = true\n')
        self.preview("--hunks", expected=2)
        self.assertFalse(self.scratch.exists())

    def test_receipt_tracks_materialized_overlay_separately(self):
        self.fixture({"main.go": (b"x", b"x", b"x"), "changed.go": (b"x", b"y", b"x"),
                      "removed.go": (b"old", b"x", None)})
        receipt = self.root / "inputs.json"
        files = {name: {"layer": "overlay", "sha256": hashlib.sha256(b"x").hexdigest()}
                 for name in ("main.go", "changed.go", "missing.go", "removed.go", "ignored_test.go")}
        receipt.write_text(json.dumps({"format": 1, "files": files}), encoding="utf-8")
        report = json.loads(self.preview("--manifest", receipt))
        self.assertEqual(report["input_overlay"], {
            "matching": ["main.go", "removed.go"], "modified": ["changed.go"],
            "missing": ["missing.go"]})
        self.assertEqual(report["input_overlay_conflicts"], ["removed.go"])
        self.assertEqual(report["counts"]["input_overlay_paths"], 4)
        self.assertEqual(report["active_overlay"], {"changed.go": "modified"})
        files["changed.go"]["sha256"] = "invalid"
        receipt.write_text(json.dumps({"format": 1, "files": files}), encoding="utf-8")
        self.preview("--manifest", receipt, expected=2)

    def test_invalid_inputs_do_not_produce_a_partial_preview(self):
        self.fixture({"main.go": (b"base", b"ours", b"base")})
        self.preview("--fail-on-conflict")
        self.preview("--reference", "unknown-revision", expected=2)
        self.preview("--scratch", self.source / "nested", expected=2)
        self.preview("--scratch", self.repo / "nested", expected=2)
        self.assertFalse((self.source / "nested").exists())
        self.assertFalse((self.repo / "nested").exists())


if __name__ == "__main__":
    unittest.main()
