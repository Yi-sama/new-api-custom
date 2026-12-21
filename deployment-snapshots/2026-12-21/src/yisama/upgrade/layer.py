"""Export and replay a sparse, pinned layer over an offline new-api Git tree."""

import argparse
from dataclasses import dataclass
import hashlib
import io
import json
import os
from pathlib import Path
import re
import stat
import sys
import tarfile
import tempfile
import unicodedata

if __name__ == "__main__":
    sys.dont_write_bytecode = True

if __package__:
    from .rehearse import git, require_offline_repo
else:
    from rehearse import git, require_offline_repo


def sha(data):
    return hashlib.sha256(data).hexdigest()


def canonical(value):
    return (json.dumps(value, sort_keys=True, separators=(",", ":"), allow_nan=False)
            + "\n").encode("ascii")


@dataclass(frozen=True)
class File:
    mode: str
    data: bytes

    def metadata(self):
        return {"mode": self.mode, "sha256": sha(self.data), "bytes": len(self.data)}


def check_name(name):
    for part in name.split("/"):
        if (not part or part.endswith((" ", ".")) or part.casefold() == ".git"
                or re.search(r'[\x00-\x1f\\:*?"<>|]', part)
                or re.fullmatch(r"CON|CONIN\$|CONOUT\$|PRN|AUX|NUL|(?:COM|LPT)[0-9\xb9\xb2\xb3]",
                                part.split(".")[0].rstrip().upper())):
            raise ValueError(f"unsafe project path: {name!r}")
    name.encode("utf-8")


def check_paths(files):
    # Avoid aliasing paths even when exporting on a case-sensitive filesystem.
    seen = {}
    for name in files:
        check_name(name)
        parts = name.split("/")
        for end in range(1, len(parts) + 1):
            prefix = "/".join(parts[:end])
            key = unicodedata.normalize("NFC", prefix).casefold()
            if (seen.setdefault(key, prefix) != prefix
                    or (end < len(parts) and prefix in files)):
                raise ValueError(f"colliding project path: {name!r}")


def project_input(name):
    # Only the materialized build export is accepted. Never recursively bundle
    # a checkout, home directory, runtime data, environment files or caches.
    parts = name.split("/")
    if any(part.startswith(".") or part.casefold() in {
            "uploads", "logs", "backups", "sessions", "node_modules", "__pycache__"
    } for part in parts):
        return False
    leaf = parts[-1]
    if leaf in {"go.mod", "go.sum", "LICENSE", "NOTICE", "VERSION", "THIRD-PARTY-LICENSES.md",
                "README.md", "AGENTS.md"} or leaf.endswith(".go"):
        return True
    if name == "pkg/billingexpr/expr.md" or name.startswith("yisama/upgrade/") and leaf.endswith(".py"):
        return True
    if "testdata" in parts or "fixtures" in parts:
        return leaf.endswith((".json", ".txt", ".xml", ".yaml", ".yml", ".bin"))
    if name.startswith(("i18n/", "common/limiter/lua/")):
        return leaf.endswith((".yaml", ".yml", ".json", ".lua"))
    return name.startswith("web/dist/") and leaf.endswith((
        ".html", ".css", ".js", ".json", ".svg", ".ico", ".png", ".jpg", ".webp",
        ".woff", ".woff2", ".ttf", ".LICENSE.txt"))


def check_entry(path):
    info = path.lstat()
    if (stat.S_ISLNK(info.st_mode)
            or getattr(info, "st_file_attributes", 0) & stat.FILE_ATTRIBUTE_REPARSE_POINT):
        raise ValueError(f"links and reparse points are not allowed: {path}")
    return info


def directory(path, *, destination=False):
    if ".." in path.parts or str(path).startswith(("//", "\\\\")):
        raise ValueError("use direct local directory paths without '..'")
    path = path.absolute()
    for parent in reversed(path.parents):
        check_entry(parent)
    if not destination or os.path.lexists(path):
        if not stat.S_ISDIR(check_entry(path).st_mode):
            raise ValueError(f"expected directory: {path}")
        if destination and any(path.iterdir()):
            raise ValueError("output directory must be empty or absent")
    return path


def portable_modes(root):
    # DrvFS without metadata reports every Windows file as executable. Treat
    # those files as Git regular files, just as on native Windows.
    if os.name == "nt":
        return True
    if sys.platform != "linux" or "microsoft" not in os.uname().release.lower():
        return False
    with open("/proc/self/mountinfo", encoding="utf-8") as mounts:
        for line in mounts:
            fields = line.split()
            if ("drvfs" in line and root.is_relative_to(fields[4])
                    and "metadata" not in line):
                return True
    return False


def read_files(root, *, project=False, expected=None):
    portable = portable_modes(root)
    files = {}
    pending = [root]
    while pending:
        for path in pending.pop().iterdir():
            name = path.relative_to(root).as_posix()
            check_name(name)
            info = check_entry(path)
            if stat.S_ISDIR(info.st_mode):
                pending.append(path)
                continue
            if not stat.S_ISREG(info.st_mode) or info.st_nlink != 1:
                raise ValueError(f"not an independent regular file: {name}")
            if project and not project_input(name):
                raise ValueError(f"not a permitted project input: {name}")
            if expected is not None and name not in expected:
                raise ValueError(f"unexpected file: {name}")
            mode = "100755" if not portable and info.st_mode & stat.S_IXUSR else "100644"
            files[name] = File(mode, path.read_bytes())
    check_paths(files)
    return files


def upstream(repo, revision):
    require_offline_repo(repo)
    oid = git(repo, "rev-parse", "--verify", "--end-of-options",
              revision + "^{}").stdout.decode("ascii").strip()
    tree = git(repo, "rev-parse", "--verify", oid + "^{tree}").stdout.decode("ascii").strip()
    entries = {}
    for record in git(repo, "ls-tree", "-rz", "--full-tree", tree).stdout.split(b"\0"):
        if not record:
            continue
        header, raw = record.split(b"\t", 1)
        mode, kind, blob = header.split()
        name = raw.decode("utf-8")
        if name in entries or mode not in (b"100644", b"100755") or kind != b"blob":
            raise ValueError(f"unsupported Git entry: {name}")
        entries[name] = (mode.decode("ascii"), blob)
    check_paths(entries)
    request = b"".join(blob + b"\n" for mode, blob in entries.values())
    stream = io.BytesIO(git(repo, "cat-file", "--batch", data=request).stdout)
    files = {}
    for name, (mode, blob) in entries.items():
        header = stream.readline().split()
        if len(header) != 3 or header[:2] != [blob, b"blob"]:
            raise ValueError(f"invalid Git object: {name}")
        size = int(header[2])
        data = stream.read(size)
        digest = hashlib.new("sha1" if len(blob) == 40 else "sha256")
        digest.update(b"blob " + header[2] + b"\0")
        digest.update(data)
        if (len(data) != size or stream.read(1) != b"\n"
                or digest.hexdigest().encode("ascii") != blob):
            raise ValueError(f"Git blob mismatch: {name}")
        files[name] = File(mode, data)
    return {"object": oid, "tree": tree}, files


def make_layer(pin, base, active):
    check_paths(active)
    if not active or not all(project_input(name) for name in active):
        raise ValueError("expected a nonempty materialized build export")
    for name in ("LICENSE", "NOTICE", "THIRD-PARTY-LICENSES.md"):
        if name not in base:
            continue
        if name not in active or not active[name].data.strip():
            raise ValueError(f"missing upstream attribution: {name}")
        # The project's third-party inventory varies by release.
        if name != "THIRD-PARTY-LICENSES.md" and (
                base[name].data.replace(b"\r\n", b"\n") != active[name].data.replace(b"\r\n", b"\n")):
            raise ValueError(f"upstream attribution mismatch: {name}")
    before = {name: file.metadata() for name, file in base.items()}
    after = {name: file.metadata() for name, file in active.items()}
    changes = {}
    bundle = {}
    for name in sorted(before.keys() | after.keys()):
        old, new = before.get(name), after.get(name)
        if old == new:
            continue
        op = "add" if old is None else "delete" if new is None else "modify"
        changes[name] = {"op": op, "before": old, "after": new}
        if new and (not old or old["sha256"] != new["sha256"]):
            bundle["blobs/" + new["sha256"]] = File("100644", active[name].data)
    manifest = {
        "format": "new-api-layer-v1", "reference": pin,
        "provenance": "Git comparison tree and materialized project inputs; ancestry not asserted",
        "reference_sha256": sha(canonical(before)), "active_sha256": sha(canonical(after)),
        "reference_files": len(before), "active_files": len(after), "changes": changes,
    }
    bundle["manifest.json"] = File("100644", canonical(manifest))
    return manifest, bundle


def replay(root, expected_sha, pin, base):
    paths = [root / "manifest.json"]
    payload = root / "blobs"
    if os.path.lexists(payload):
        if not stat.S_ISDIR(check_entry(payload).st_mode):
            raise ValueError("invalid payload directory")
        paths.extend(payload.iterdir())
    if any(p.name not in ("manifest.json", "blobs") for p in root.iterdir()):
        raise ValueError("unexpected layer entry")
    if any(not re.fullmatch("[a-f0-9]{64}", p.name)
           or not stat.S_ISREG(check_entry(p).st_mode) for p in paths[1:]):
        raise ValueError("invalid payload name")
    files = read_files(root, expected={p.relative_to(root).as_posix() for p in paths})
    raw = files["manifest.json"].data
    if sha(raw) != expected_sha:
        raise ValueError("manifest SHA-256 mismatch")
    manifest = json.loads(raw)
    if (not isinstance(manifest, dict) or manifest.get("reference") != pin
            or not isinstance(manifest.get("changes"), dict)):
        raise ValueError("invalid manifest or Git reference mismatch")
    active = dict(base)
    for name, edit in manifest["changes"].items():
        check_name(name)
        new = edit["after"]
        if new is None:
            del active[name]
            continue
        if new["mode"] not in ("100644", "100755") or not re.fullmatch("[0-9a-f]{64}", new["sha256"]):
            raise ValueError(f"invalid file metadata: {name}")
        if name in base and sha(base[name].data) == new["sha256"]:
            data = base[name].data
        else:
            data = files["blobs/" + new["sha256"]].data
        active[name] = File(new["mode"], data)
    # Recreate the canonical delta to authenticate all before/after modes,
    # sizes, content digests, deletions, provenance, and the exact payload set.
    if make_layer(pin, base, active)[1] != files:
        raise ValueError("noncanonical layer or project SHA-256/mode mismatch")
    return manifest, active


def upstream_archive(files):
    # Preserve Git executable bits when reversing on a non-POSIX filesystem.
    buffer = io.BytesIO()
    with tarfile.open(fileobj=buffer, mode="w") as archive:
        for name, file in sorted(files.items()):
            entry = tarfile.TarInfo(name)
            entry.mode = int(file.mode[-3:], 8)
            entry.size = len(file.data)
            archive.addfile(entry, io.BytesIO(file.data))
    return {"upstream.tar": File("100644", buffer.getvalue())}


def publish(output, files):
    portable = portable_modes(output.parent)
    if portable and any(file.mode == "100755" for file in files.values()):
        raise ValueError("executable output requires a filesystem with POSIX modes")
    # Validate the complete staging tree before publishing a fresh directory.
    with tempfile.TemporaryDirectory(dir=output.parent, prefix=".layer-") as tmp:
        stage = Path(tmp) / "tree"
        stage.mkdir()
        for name, file in sorted(files.items()):
            dest = stage / name
            dest.parent.mkdir(parents=True, exist_ok=True)
            with dest.open("xb") as stream:
                stream.write(file.data)
            if not portable:
                dest.chmod(int(file.mode[-3:], 8))
        if read_files(stage, expected=files) != files:
            raise ValueError("staged tree verification failed")
        directory(output, destination=True)
        if os.name == "nt" and output.exists():
            output.rmdir()  # Windows rename requires an absent destination.
        stage.rename(output)


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("command", choices=("export", "apply", "reverse"))
    parser.add_argument("--repo", required=True, type=Path, help="self-contained local Git directory")
    parser.add_argument("--reference", required=True, help="Git commit, tag or tree to pin")
    parser.add_argument("--source", type=Path, help="materialized active tree (export/reverse)")
    parser.add_argument("--layer", required=True, type=Path, help="bundle directory; empty/absent on export")
    parser.add_argument("--manifest-sha256", help="trusted digest from export (apply/reverse)")
    parser.add_argument("--output", type=Path, help="new or empty output directory (apply/reverse)")
    parser.add_argument("--archive", action="store_true",
                        help="reverse to upstream.tar, preserving Git modes on Windows/DrvFS")
    args = parser.parse_args()
    exporting = args.command == "export"
    if args.archive and args.command != "reverse":
        parser.error("--archive is for reverse only")
    if (args.source is not None) != (args.command != "apply"):
        parser.error("--source is required only for export and reverse")
    if (exporting and (args.output or args.manifest_sha256)
            or not exporting and not (args.output and args.manifest_sha256)):
        parser.error("--output and --manifest-sha256 are required only for apply and reverse")
    try:
        repo = directory(args.repo)
        source = directory(args.source) if args.source else None
        layer = directory(args.layer, destination=exporting)
        output = layer if exporting else directory(args.output, destination=True)
        inputs = [repo] + ([source] if source else []) + ([] if exporting else [layer])
        if any(output.is_relative_to(path) or path.is_relative_to(output) for path in inputs):
            raise ValueError("output and inputs must not overlap")
        pin, base = upstream(repo, args.reference)
        if exporting:
            manifest, files = make_layer(pin, base, read_files(source, project=True))
        else:
            manifest, files = replay(layer, args.manifest_sha256, pin, base)
            if args.command == "reverse":
                if read_files(source, project=True) != files:
                    raise ValueError("active source does not match the pinned layer")
                files = upstream_archive(base) if args.archive else base
        publish(output, files)
    except (OSError, ValueError, KeyError, TypeError, RecursionError) as exc:
        parser.error(str(exc))
    edits = manifest["changes"].values()
    print(json.dumps({
        "command": args.command, "reference": pin, "manifest_sha256": sha(canonical(manifest)),
        "active_sha256": manifest["active_sha256"], "active_files": manifest["active_files"],
        "reference_sha256": manifest["reference_sha256"], "reference_files": len(base),
        "changes": {op: sum(edit["op"] == op for edit in edits) for op in ("add", "modify", "delete")},
        "output_files": len(files),
    }, sort_keys=True))


if __name__ == "__main__":
    main()
