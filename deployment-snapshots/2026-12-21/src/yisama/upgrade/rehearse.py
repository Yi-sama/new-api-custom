"""Offline, read-only Go upgrade preview for a materialized new-api source tree."""

import argparse
from collections import Counter
import hashlib
import io
import json
import os
from pathlib import Path
import stat
import subprocess
import sys
import tempfile

if __name__ == "__main__":
    # Running the CLI from the source tree must not create __pycache__ there.
    sys.dont_write_bytecode = True

if __package__:
    from .conflict_hunks import conflict_markers, parse_hunks
else:
    from conflict_hunks import conflict_markers, parse_hunks


def git(repo, *args, data=b""):
    # Git 2.34 lacks --no-lazy-fetch. Deny all transports on both versions;
    # never retry a failed command with fewer restrictions.
    env = {k: v for k, v in os.environ.items() if not k.startswith("GIT_")}
    env.update(GIT_ALLOW_PROTOCOL=":", GIT_NO_LAZY_FETCH="1", GIT_TERMINAL_PROMPT="0",
               GIT_CONFIG_NOSYSTEM="1", GIT_CONFIG_GLOBAL=os.devnull)
    command = ["git", "--no-optional-locks", "--no-replace-objects",
               "-c", "protocol.allow=never", f"--git-dir={repo}", *args]
    result = subprocess.run(command, input=data, capture_output=True, env=env)
    if result.returncode:
        # parse_hunks validates the entire diff3 structure and the exit count.
        if args[0] == "merge-file" and 1 <= result.returncode <= 127 and not result.stderr:
            return result
        error = result.stderr.decode("utf-8", errors="replace").strip()
        raise ValueError(f"git {args[0]} failed ({result.returncode}): {error}")
    return result


def require_offline_repo(repo):
    # Older Git may try to spawn a fetch even for read-only object access.
    # Reject partial or externally configured object stores before resolving refs.
    keys = git(repo, "config", "--local", "--no-includes", "--name-only", "--list", "-z")
    for key in keys.stdout.lower().split(b"\0"):
        if (key in (b"extensions.partialclone", b"extensions.worktreeconfig", b"include.path")
                or key.startswith(b"includeif.") and key.endswith(b".path")
                or key.startswith(b"remote.") and key.endswith((b".promisor", b".partialclonefilter"))):
            raise ValueError("offline preview requires a complete, self-contained Git repository")
    objects = repo / "objects"
    if ((objects / "info" / "alternates").exists()
            or any((objects / "pack").glob("*.promisor"))):
        raise ValueError("offline preview does not accept alternates or promisor packs")


def included(path):
    return (path.endswith(".go") and not path.endswith("_test.go")
            and "testdata" not in path.split("/")[:-1])


def official_tree(repo, revision):
    # Peel annotated tags. Accept tree IDs too, for rehearsals without commits.
    oid = git(repo, "rev-parse", "--verify", "--end-of-options",
              revision + "^{}").stdout.decode("ascii").strip()
    entries = {}
    for record in git(repo, "ls-tree", "-rz", "--full-tree", oid).stdout.split(b"\0"):
        if not record:
            continue
        header, name = record.split(b"\t", 1)
        path = name.decode("utf-8", "surrogateescape")
        if not included(path):
            continue
        mode, kind, blob = header.split()
        if mode not in (b"100644", b"100755") or kind != b"blob":
            raise ValueError(f"non-regular Git entry: {path}")
        entries[path] = blob

    # Size-framed blobs preserve NULs, CRLFs and missing final newlines.
    request = b"".join(blob + b"\n" for blob in entries.values())
    stream = io.BytesIO(git(repo, "cat-file", "--batch", data=request).stdout)
    files = {}
    for path, blob in entries.items():
        header = stream.readline().split()
        if len(header) != 3 or header[:2] != [blob, b"blob"]:
            raise ValueError(f"missing or invalid blob for {path} at {oid}")
        size = int(header[2])
        files[path] = stream.read(size)
        if len(files[path]) != size or stream.read(1) != b"\n":
            raise ValueError(f"truncated blob for {path} at {oid}")
    return oid, files


def source_tree(root):
    files = {}
    pending = [root]
    while pending:
        for path in pending.pop().iterdir():
            if path.name in (".git", "testdata"):
                continue
            info = path.lstat()
            if stat.S_ISLNK(info.st_mode) or (
                getattr(info, "st_file_attributes", 0) & stat.FILE_ATTRIBUTE_REPARSE_POINT
            ):
                raise ValueError(f"source must be materialized, not linked: {path}")
            if stat.S_ISDIR(info.st_mode):
                pending.append(path)
                continue
            name = path.relative_to(root).as_posix()
            if included(name):
                if not stat.S_ISREG(info.st_mode):
                    raise ValueError(f"non-regular source entry: {name}")
                files[name] = path.read_bytes()
    if not files:
        raise ValueError("source has no non-test Go files")
    return files


def input_overlay(manifest, source):
    receipt = json.loads(manifest.read_text(encoding="utf-8-sig"))
    if (not isinstance(receipt, dict) or receipt.get("format") != 1
            or not isinstance(receipt.get("files"), dict)):
        raise ValueError("expected a format-1 frozen inputs manifest")
    paths = {"matching": [], "modified": [], "missing": []}
    for path, entry in sorted(receipt["files"].items()):
        if not included(path):
            continue
        if not isinstance(entry, dict) or entry.get("layer") not in ("base", "overlay"):
            raise ValueError(f"invalid input layer for {path}")
        if entry["layer"] == "base":
            continue
        checksum = entry.get("sha256")
        if (not isinstance(checksum, str) or len(checksum) != 64
                or any(c not in "0123456789abcdef" for c in checksum)):
            raise ValueError(f"invalid overlay checksum for {path}")
        if path not in source:
            paths["missing"].append(path)
        elif hashlib.sha256(source[path]).hexdigest() == checksum:
            paths["matching"].append(path)
        else:
            paths["modified"].append(path)
    return paths


def change(before, after):
    if before == after:
        return "unchanged"
    if before is None:
        return "added"
    if after is None:
        return "deleted"
    return "modified"


def binary(data):
    if data is None:
        return False
    if b"\0" in data:
        return True
    try:
        data.decode("utf-8")
    except UnicodeDecodeError:
        return True
    return False


def compare(repo, scratch, reference, source, target, *, hunks=False):
    changes = {name: {} for name in (
        "upstream_only", "local_only", "both_identical", "both_merged", "conflicts"
    )}
    overlay = {}
    ranges = {}
    binaries = []
    paths = sorted(reference.keys() | source.keys() | target.keys())
    unchanged = 0
    for path in paths:
        base, local, new = reference.get(path), source.get(path), target.get(path)
        is_binary = any(binary(data) for data in (base, local, new))
        if is_binary:
            binaries.append(path)
        if base == local == new:
            unchanged += 1
            continue
        if base == local:
            changes["upstream_only"][path] = change(base, new)
            continue
        if local == new:
            changes["both_identical"][path] = change(base, local)
            continue
        if base == new:
            changes["local_only"][path] = change(base, local)
            overlay[path] = change(new, local)
            continue

        # Empty files are distinct from absent files. Do not invent a base or
        # silently resurrect either side of a deletion.
        if base is None:
            conflict = {"kind": "add_add"}
        elif local is None:
            conflict = {"kind": "local_delete_upstream_modify"}
        elif new is None:
            conflict = {"kind": "local_modify_upstream_delete"}
        elif is_binary:
            conflict = {"kind": "binary"}
        else:
            sides = {"local": local, "reference": base, "target": new}
            inputs = [scratch / name for name in sides]
            for file, data in zip(inputs, sides.values()):
                file.write_bytes(data)
            markers = conflict_markers(sides)
            # The default merge-file algorithm works on Git 2.34 and modern Git.
            result = git(repo, "merge-file", "--stdout", "--diff3",
                         "--marker-size", str(len(markers[2])),
                         "-L", "local", "-L", "reference", "-L", "target", *inputs)
            blocks = parse_hunks(result.stdout, result.returncode, markers, sides, locate=hunks)
            if result.returncode == 0:
                changes["both_merged"][path] = hashlib.sha256(result.stdout).hexdigest()
                if result.stdout != new:
                    overlay[path] = "modified"
                continue
            conflict = {"kind": "text", "hunks": len(blocks)}
            if hunks:
                ranges[path] = blocks
        changes["conflicts"][path] = conflict

    counts = {name: len(group) for name, group in changes.items()}
    both = counts["both_identical"] + counts["both_merged"] + counts["conflicts"]
    counts.update(reference_files=len(reference), source_files=len(source),
                  target_files=len(target), unchanged=unchanged, both_changed=both,
                  upstream_changed=counts["upstream_only"] + both,
                  local_changed=counts["local_only"] + both, active_overlay=len(overlay))
    reasons = Counter(conflict["kind"] for conflict in changes["conflicts"].values())
    report = {"counts": counts, "conflict_counts": reasons, "changes": changes,
              "binary_paths": binaries, "active_overlay": overlay}
    if hunks:
        report["conflict_hunks"] = ranges
        counts["text_hunks"] = sum(map(len, ranges.values()))
        report["hunk_basis"] = (
            "Text conflicts only. One-based start and line count; zero lines means insert before "
            "start. diff3 includes markers. Source matches use line context; null start means "
            "ambiguous. Go declarations are lexical hints, not parsed scope."
        )
    return report


def main():
    parser = argparse.ArgumentParser(
        description=__doc__,
        epilog="Exit 0 for a completed preview, 1 for conflicts with --fail-on-conflict, "
               "2 for errors. A clean text merge is not a build or compatibility test.")
    parser.add_argument("--repo", required=True, type=Path, help="local bare Git directory")
    parser.add_argument("--reference", required=True, help="comparison revision, not proven ancestry")
    parser.add_argument("--target", required=True, help="candidate upstream revision")
    parser.add_argument("--source", required=True, type=Path, help="materialized local source root")
    parser.add_argument("--manifest", type=Path, help="optional frozen inputs.json for overlay provenance")
    parser.add_argument("--scratch", type=Path, help="temporary parent outside the inputs (default: OS temp)")
    parser.add_argument("--hunks", action="store_true",
                        help="include diff3 conflict ranges and Go declaration hints, no source text")
    parser.add_argument("--fail-on-conflict", action="store_true")
    args = parser.parse_args()
    try:
        repo = args.repo.resolve(strict=True)
        source = args.source.resolve(strict=True)
        scratch = (args.scratch or Path(tempfile.gettempdir())).resolve()
        if scratch.is_relative_to(repo) or scratch.is_relative_to(source):
            raise ValueError("scratch must be outside the Git repository and source")
        require_offline_repo(repo)
        reference_id, base = official_tree(repo, args.reference)
        target_id, target = official_tree(repo, args.target)
        local = source_tree(source)
        digest = hashlib.sha256()
        for name, data in sorted(local.items()):
            digest.update(name.encode("utf-8", "surrogateescape") + b"\0" + hashlib.sha256(data).digest())
        scratch.mkdir(parents=True, exist_ok=True)
        with tempfile.TemporaryDirectory(dir=scratch, prefix="rehearse-") as tmp:
            report = compare(repo, Path(tmp), base, local, target, hunks=args.hunks)
        report.update(schema_version=1, reference=reference_id, target=target_id,
                      source_tree_sha256=digest.hexdigest(),
                      scope="*.go except *_test.go and testdata; raw bytes by path, no rename detection",
                      preview="text only; ancestry and production compatibility unverified",
                      active_overlay_basis="resolved changes relative to target, excluding conflicts")
        if args.manifest:
            report["input_overlay"] = input_overlay(args.manifest, local)
            origins = set().union(*report["input_overlay"].values())
            collisions = origins.intersection(report["changes"]["conflicts"])
            report["input_overlay_conflicts"] = sorted(collisions)
            report["counts"].update(input_overlay_paths=len(origins),
                                    input_overlay_conflicts=len(collisions))
    except (OSError, ValueError) as exc:
        parser.error(str(exc))
    print(json.dumps(report, sort_keys=True, indent=2))
    return int(args.fail_on_conflict and bool(report["changes"]["conflicts"]))


if __name__ == "__main__":
    raise SystemExit(main())
