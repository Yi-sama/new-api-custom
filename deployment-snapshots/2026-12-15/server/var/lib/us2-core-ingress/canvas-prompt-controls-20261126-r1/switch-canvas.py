import fcntl
import hashlib
import json
import os
from datetime import datetime, timezone
from pathlib import Path
import re
import socket
import stat
import subprocess
import sys
import tarfile
import tempfile

NAME = "canvas-prompt-controls-20261126-r1"
ROOT = Path("/var/lib/us2-core-ingress")
STAGE = ROOT / NAME
WEB = ROOT / "ui-20261124-r1/studio-history-source-20261124-r1/video-canvas"
ASSETS = "history-source-dist-20261124-r1"
ROUTES = Path("/srv/us2-core-cutover-v1/candidate-release-ad999d9f0aef444e/routes/workbench.inc")
ROUTES_SHA = "3863bb37c33d95983abe4afab8b4d928169603dc51ea796912ac6331189307a6"
WORKBENCH_SHA = "fb9f0f51d19d51d2fab9855dddcf60c3227cf9fe6fb25d37e95646bd9b1befc6"
HOST = "api.yisama.asia"


def require(value, message):
    if not value:
        raise RuntimeError(message)


def sha(data):
    return hashlib.sha256(data).hexdigest()


def read(path):
    require(path.is_file() and not path.is_symlink(), f"Unexpected file: {path}")
    return path.read_bytes()


def get(path):
    return subprocess.check_output([
        "curl", "--noproxy", "*", "--resolve", f"{HOST}:443:127.0.0.1",
        "--max-time", "8", "-fsS", f"https://{HOST}{path}",
    ], timeout=10)


def backend():
    return subprocess.check_output([
        "docker", "inspect", "-f", "{{.Id}} {{.State.Status}} {{.RestartCount}}", "us2-candidate-newapi-v1",
    ], timeout=8).decode().split()


def atomic(path, content, info):
    fd, tmp = tempfile.mkstemp(prefix=".canvas-index-", dir=path.parent)
    try:
        with os.fdopen(fd, "wb") as out:
            os.fchown(out.fileno(), info.st_uid, info.st_gid)
            os.fchmod(out.fileno(), stat.S_IMODE(info.st_mode))
            out.write(content)
            out.flush()
            os.fsync(out.fileno())
        os.replace(tmp, path)
    finally:
        if os.path.exists(tmp):
            os.unlink(tmp)


def release_files(plan):
    bundle = STAGE / "canvas.tgz"
    require(sha(read(bundle)) == plan["archiveSha256"], "Archive checksum mismatch")
    files = {}
    with tarfile.open(bundle, "r:gz") as archive:
        members = archive.getmembers()
        require(len(members) == len(plan["files"]) and {item.name for item in members} == set(plan["files"]),
                "Unexpected archive members")
        for item in members:
            require(item.isfile() and 0 < item.size <= 10_000_000 and (
                item.name == "index.html" or re.fullmatch(rf"{ASSETS}/[a-zA-Z0-9_.-]+\.(?:js|css|webp)", item.name)
            ), "Unexpected asset: " + item.name)
            with archive.extractfile(item) as member:
                data = member.read()
            require(sha(data) == plan["files"][item.name], "Asset checksum mismatch: " + item.name)
            files[item.name] = data
    return files


def verify_entry(entry, index_sha, module_sha):
    for page in ("index.html", "canvas", "canvas/release-smoke", "image"):
        require(sha(get(f"/video-canvas/{page}")) == index_sha, f"Wrong origin entry: {page}")
    require(sha(get(entry)) == module_sha, "Wrong origin entry module")
    require(sha(get("/video-canvas/workbench/")) == WORKBENCH_SHA, "Standalone workbench changed")
    require(get("/nginx-health").strip() == b"healthy", "Ingress health check failed")


def main(rollback, fingerprint=None):
    manifest = read(STAGE / "manifest.json")
    if not rollback:
        require(sha(manifest) == fingerprint, "Manifest checksum mismatch")
    plan = json.loads(manifest)
    require(plan["release"] == NAME and plan["assetsDir"] == ASSETS, "Unexpected release")
    require(WEB.resolve(strict=True) == WEB and (WEB / ASSETS).resolve(strict=True) == WEB / ASSETS, "Canvas path changed")
    require(sha(read(ROUTES)) == ROUTES_SHA and sha(read(WEB / "workbench/index.html")) == WORKBENCH_SHA,
            "Live routing or standalone workbench changed")
    container = backend()
    require(container[1] == "running", "New API is not running")
    index = WEB / "index.html"
    state = STAGE / "state.json"
    current = read(index)
    mode = index.stat()
    before, after = plan["previousIndex"], plan["files"]["index.html"]
    candidate_rel = plan["entry"].removeprefix("/video-canvas/")
    previous_rel = plan["previousEntry"].removeprefix("/video-canvas/")
    require(previous_rel == f"{ASSETS}/index-CKqGC7IO.js" and sha(read(WEB / previous_rel)) == plan["previousEntrySha"],
            "Previous Canvas module changed")
    require(re.fullmatch(rf"{ASSETS}/index-[a-zA-Z0-9_-]+\.js", candidate_rel), "Unexpected entry module")
    require(sha(current) == (after if rollback else before), "Current Canvas document changed; stop without replacing it")

    if rollback:
        name = json.loads(read(state))["backup"]
        require(re.fullmatch(rf"index\.html\.before-{NAME}-\d{{8}}T\d{{6}}Z", name), "Unexpected backup location")
        backup = WEB / name
        target = read(backup)
        require(sha(target) == before, "Backup checksum mismatch")
    else:
        verify_entry(plan["previousEntry"], before, plan["previousEntrySha"])
        files = release_files(plan)
        stamp = datetime.now(timezone.utc).strftime("%Y%m%dT%H%M%SZ")
        backup = WEB / f"index.html.before-{NAME}-{stamp}"
        with backup.open("xb") as out:
            out.write(current)
        require(sha(read(backup)) == before, "Backup verification failed")
        with state.open("x", encoding="utf-8") as out:
            json.dump({"backup": backup.name, "before": before, "after": after}, out)
        target = files.pop("index.html")
        for rel, data in files.items():
            dst = WEB / rel
            if not dst.exists():
                with dst.open("xb") as out:
                    os.fchmod(out.fileno(), 0o644)
                    out.write(data)
            require(sha(read(dst)) == plan["files"][rel], f"Immutable name collision: {rel}")
            require(sha(get(f"/video-canvas/{rel}")) == plan["files"][rel], f"Origin asset mismatch: {rel}")
        # The candidate also imports unchanged hashed modules, not just uploaded files.
        for rel, digest in plan["allFiles"].items():
            if rel.startswith(f"{ASSETS}/") and rel not in files:
                require(sha(read(WEB / rel)) == digest, f"Unchanged asset missing or changed: {rel}")

    require(read(index) == current, "Canvas entry changed during preparation")
    atomic(index, target, mode)
    entry = plan["previousEntry"] if rollback else plan["entry"]
    index_sha = before if rollback else after
    module_sha = plan["previousEntrySha"] if rollback else plan["files"][candidate_rel]
    try:
        verify_entry(entry, index_sha, module_sha)
        require(backend() == container, "New API state changed during the static switch")
    except BaseException:
        if read(index) == target:
            atomic(index, current, mode)
            print("Verification failed; prior Canvas document restored.", flush=True)
        raise
    print(json.dumps({"status": "rolled back" if rollback else "active", "entry": entry,
                      "backup": str(backup), "indexSha": index_sha, "backendUnchanged": True}))


if __name__ == "__main__":
    require(socket.gethostname() == "ser177572288603" and os.geteuid() == 0
            and Path(__file__).resolve().parent == STAGE, "Wrong host, user or stage")
    args = sys.argv[1:]
    apply = len(args) == 2 and args[0] == "apply"
    require(apply or args == ["rollback"], "Expected apply <manifest SHA256> or rollback")
    with (ROOT / ".canvas-static.lock").open("a") as lock:
        fcntl.flock(lock, fcntl.LOCK_EX | fcntl.LOCK_NB)
        main(not apply, args[1] if apply else None)
