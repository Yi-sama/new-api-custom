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

NAME = "studio-still-controls-20261126-r1"
ROOT = Path("/var/lib/us2-core-ingress")
STAGE = ROOT / NAME
UI = ROOT / "ui-20261124-r1"
CANVAS = UI / "studio-history-source-20261124-r1/video-canvas"
WORKBENCH_MODULES = UI / "video-workbench-prod-20261124/video-canvas/workbench"
ASSETS = "history-source-dist-20261124-r1"
ROUTES = Path("/srv/us2-core-cutover-v1/candidate-release-ad999d9f0aef444e/routes/workbench.inc")
ROUTES_SHA = "3863bb37c33d95983abe4afab8b4d928169603dc51ea796912ac6331189307a6"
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


def verify_url(path, digest):
    require(sha(get(path)) == digest, f"Unexpected HTTPS response: {path}")


def backend():
    return subprocess.check_output([
        "docker", "inspect", "-f", "{{.Id}} {{.State.Status}} {{.RestartCount}}", "us2-candidate-newapi-v1",
    ], timeout=8).decode().split()


def atomic(path, content):
    info = path.stat()
    fd, tmp = tempfile.mkstemp(prefix=".studio-still-", dir=path.parent)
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


def add_asset(path, content, digest):
    if not path.exists():
        with path.open("xb") as out:
            os.fchmod(out.fileno(), 0o644)
            out.write(content)
    require(sha(read(path)) == digest, f"Immutable asset mismatch: {path}")


def canvas_files(plan):
    bundle = STAGE / "canvas.tgz"
    require(sha(read(bundle)) == plan["archiveSha256"], "Canvas archive checksum mismatch")
    files = {}
    with tarfile.open(bundle, "r:gz") as archive:
        members = archive.getmembers()
        require(len(members) == len(plan["files"]) and {item.name for item in members} == set(plan["files"]),
                "Unexpected Canvas archive members")
        for item in members:
            require(item.isfile() and 0 < item.size <= 10_000_000 and (
                item.name == "index.html" or re.fullmatch(rf"{ASSETS}/[a-zA-Z0-9_.-]+\.(?:js|css|webp)", item.name)
            ), f"Unexpected Canvas asset: {item.name}")
            with archive.extractfile(item) as member:
                data = member.read()
            require(sha(data) == plan["files"][item.name], f"Bad Canvas asset: {item.name}")
            files[item.name] = data
    return files


def verify_pages(canvas, wb, previous):
    for page in ("index.html", "canvas", "image"):
        verify_url(f"/video-canvas/{page}", canvas["previousIndex"] if previous else canvas["files"]["index.html"])
    for page in ("workbench/", "workbench/index.html"):
        verify_url(f"/video-canvas/{page}", wb["previousIndex"] if previous else wb["files"]["index.html"])
    canvas_entry = canvas["previousEntry"] if previous else canvas["entry"]
    wb_entry = wb["previousEntry"] if previous else wb["entry"]
    verify_url(canvas_entry, canvas["previousEntrySha"] if previous else canvas["files"][canvas_entry.removeprefix("/video-canvas/")])
    verify_url(f"/video-canvas/workbench/{wb_entry}", wb_entry.split(".")[1])
    require(get("/nginx-health").strip() == b"healthy", "Unhealthy ingress")


def main(rollback, fingerprints):
    raw = [read(STAGE / name) for name in ("manifest.json", "workbench/manifest.json")]
    require(rollback or [sha(data) for data in raw] == fingerprints, "Manifest checksums changed")
    canvas, wb = map(json.loads, raw)
    require(canvas["release"] == NAME and canvas["assetsDir"] == ASSETS, "Wrong Canvas release")
    require(canvas["previousEntry"] == f"/video-canvas/{ASSETS}/index-o2n6Lesd.js"
            and canvas["previousIndex"] == "03a3df1544d16be792d2eb46cebbb3a0e4f3a93957c97e779fb0ed1d89934e48", "Wrong Canvas baseline")
    require(wb["previousEntry"] == "js/app.4e1af1d6bb58244363777d88d96e7f0dc099360cdf0b6eaad770cf0c499c6e08.js"
            and wb["previousIndex"] == "fb9f0f51d19d51d2fab9855dddcf60c3227cf9fe6fb25d37e95646bd9b1befc6", "Wrong Workbench baseline")
    wb_entry = wb["entry"]
    require(re.fullmatch(r"js/app\.[a-f0-9]{64}\.js", wb_entry) and set(wb["files"]) == {"index.html", wb_entry}
            and wb["files"][wb_entry] == wb_entry.split(".")[1], "Wrong Workbench assets")
    require(re.fullmatch(rf"/video-canvas/{ASSETS}/index-[a-zA-Z0-9_-]+\.js", canvas["entry"]), "Wrong Canvas entry")
    for directory in (CANVAS, CANVAS / ASSETS, CANVAS / "workbench", WORKBENCH_MODULES / "js"):
        require(directory.resolve(strict=True) == directory, f"Directory changed: {directory}")
    require(sha(read(ROUTES)) == ROUTES_SHA, "Active Nginx routing changed")
    original_backend = backend()
    require(original_backend[1] == "running", "New API is not running")
    targets = (CANVAS / "index.html", CANVAS / "workbench/index.html")
    current = [read(target) for target in targets]
    plans = (canvas, wb)
    require([sha(data) for data in current] == [
        plan["files"]["index.html"] if rollback else plan["previousIndex"] for plan in plans
    ], "Active documents changed; leave them untouched")

    verify_pages(canvas, wb, not rollback)
    for dep, digest in wb["deps"].items():
        require(re.fullmatch(r"js/(?:api|catalog)\.[a-f0-9]{64}\.js", dep), "Unexpected Workbench dependency")
        verify_url(f"/video-canvas/workbench/{dep}", digest)
    state = STAGE / "state.json"
    if rollback:
        backups = []
        for target, name in zip(targets, json.loads(read(state))["backups"], strict=True):
            require(re.fullmatch(rf"index\.html\.before-{NAME}-\d{{8}}T\d{{6}}Z", name), "Bad backup path")
            backups.append(target.with_name(name))
        desired = [read(backup) for backup in backups]
        require([sha(data) for data in desired] == [plan["previousIndex"] for plan in plans], "Bad backup bytes")
    else:
        files = canvas_files(canvas)
        desired = [files.pop("index.html"), read(STAGE / "workbench/index.html")]
        require([sha(data) for data in desired] == [plan["files"]["index.html"] for plan in plans], "Bad candidate documents")
        app = read(STAGE / "workbench" / wb_entry)
        require(sha(app) == wb["files"][wb_entry], "Bad Workbench application bytes")
        stamp = datetime.now(timezone.utc).strftime("%Y%m%dT%H%M%SZ")
        backups = [target.with_name(f"index.html.before-{NAME}-{stamp}") for target in targets]
        for backup, data in zip(backups, current, strict=True):
            with backup.open("xb") as out:
                out.write(data)
            require(read(backup) == data, f"Backup verification failed: {backup}")
        with state.open("x", encoding="utf-8") as out:
            json.dump({"backups": [backup.name for backup in backups]}, out)
        for rel, data in files.items():
            add_asset(CANVAS / rel, data, canvas["files"][rel])
            verify_url(f"/video-canvas/{rel}", canvas["files"][rel])
        for rel, digest in canvas["allFiles"].items():
            if rel.startswith(f"{ASSETS}/") and rel not in files:
                require(sha(read(CANVAS / rel)) == digest, f"Missing unchanged Canvas asset: {rel}")
        add_asset(WORKBENCH_MODULES / wb_entry, app, wb["files"][wb_entry])
        verify_url(f"/video-canvas/workbench/{wb_entry}", wb["files"][wb_entry])

    require([read(target) for target in targets] == current, "Active documents changed during preparation")
    switched = []
    try:
        for target, data in zip(targets, desired, strict=True):
            atomic(target, data)
            switched.append(target)
        verify_pages(canvas, wb, rollback)
        require(backend() == original_backend, "Backend state changed")
    except BaseException:
        for target, before, after in zip(targets, current, desired, strict=True):
            if target in switched and read(target) == after:
                atomic(target, before)
        raise
    print(json.dumps({"status": "rolled back" if rollback else "active", "backups": list(map(str, backups)),
                      "canvas": canvas["previousEntry" if rollback else "entry"],
                      "workbench": wb["previousEntry" if rollback else "entry"], "backend_unchanged": True}))


if __name__ == "__main__":
    require(socket.gethostname() == "ser177572288603" and os.geteuid() == 0
            and Path(__file__).resolve().parent == STAGE, "Wrong host, identity or stage")
    args = sys.argv[1:]
    apply = len(args) == 3 and args[0] == "apply"
    require(apply or args == ["rollback"], "Expected apply <Canvas SHA> <Workbench SHA> or rollback")
    with (ROOT / ".canvas-static.lock").open("a") as lock:
        fcntl.flock(lock, fcntl.LOCK_EX | fcntl.LOCK_NB)
        main(not apply, args[1:])
