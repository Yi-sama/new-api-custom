import fcntl
import hashlib
import json
import os
from pathlib import Path
import re
import socket
import stat
import subprocess
import sys
import tempfile

NAME = "studio-video-ratio-20261204-r1"
BASE = Path("/var/lib/us2-core-ingress")
SITE = BASE / "ui-20261124-r1/studio-history-source-20261124-r1/video-canvas"
DIST = "history-source-dist-20261124-r1"
NS = f"/video-canvas/{DIST}/"
PUBLIC = "/video-canvas/canvas"
HOST = "api.yisama.asia"
ENTRY = SITE / "index.html"
BACKUP = SITE / ("index.html.before-" + NAME)
STAGE = BASE / NAME

def require(condition, message):
    if not condition:
        raise RuntimeError(message)

def sha(data):
    return hashlib.sha256(data).hexdigest()

def run(*args):
    return subprocess.check_output(args, timeout=12)

def get(path, digest=None):
    data = run("curl", "--noproxy", "*", "--resolve", f"{HOST}:443:127.0.0.1",
               "--fail", "--silent", "--show-error", "--compressed", "--max-time", "8", f"https://{HOST}{path}")
    require(digest is None or sha(data) == digest, f"Origin mismatch: {path}")
    return data

def state():
    nginx = run("systemctl", "show", "us2-core-ingress.service", "-p", "ActiveState", "-p", "MainPID", "-p", "NRestarts")
    api = run("docker", "inspect", "--format", "{{.Id}} {{.State.Status}} {{.State.Pid}} {{.RestartCount}}", "us2-candidate-newapi-v1")
    require(b"ActiveState=active" in nginx and b" running " in api, "Ingress or API not active")
    require(get("/nginx-health").strip() == b"healthy" and json.loads(get("/api/status"))["success"], "Health check failed")
    return nginx, api

def replace(data):
    info = ENTRY.stat()
    with tempfile.NamedTemporaryFile(dir=SITE, prefix="." + NAME, delete=False) as stream:
        temp = Path(stream.name)
        try:
            os.fchown(stream.fileno(), info.st_uid, info.st_gid)
            os.fchmod(stream.fileno(), stat.S_IMODE(info.st_mode))
            stream.write(data)
            stream.flush()
            os.fsync(stream.fileno())
            os.replace(temp, ENTRY)
        finally:
            temp.unlink(missing_ok=True)

def create(path, data, mode):
    with path.open("xb") as stream:
        os.fchmod(stream.fileno(), mode)
        stream.write(data)
        stream.flush()
        os.fsync(stream.fileno())

def main(action, fingerprint):
    require(socket.gethostname().split(".")[0] == "ser336289360532" and os.geteuid() == 0, "Wrong host")
    require(action in {"check", "publish", "rollback"}, "Unknown action")
    require(ENTRY.resolve(strict=True) == ENTRY and ENTRY.stat().st_nlink == 1 and (SITE / DIST).resolve(strict=True) == SITE / DIST, "Unexpected production path")
    raw = (STAGE / "manifest.json").read_bytes()
    require(sha(raw) == fingerprint, "Manifest checksum mismatch")
    plan = json.loads(raw)
    require(plan["release"] == NAME and len(plan["assets"]) == 4 and len(plan["oldAssets"]) == 3, "Unexpected release")
    rollback = action == "rollback"
    before, after = (plan["next"], plan["entry"]) if rollback else (plan["entry"], plan["next"])
    original = ENTRY.read_bytes()
    target = (BACKUP if rollback else STAGE / "index.html").read_bytes()
    require(sha(original) == before and sha(target) == after, "Entry baseline changed")
    available = int(re.search(r"(?m)^MemAvailable:\s+(\d+)", Path("/proc/meminfo").read_text())[1])
    require(rollback or available > 350 * 1024, "Insufficient memory")
    runtime = state()
    get(PUBLIC, before)
    for name, digest in plan["oldAssets"].items():
        require(re.fullmatch(r"[a-z0-9-]+-[a-f0-9]{64}\.js", name) and name.endswith(digest + ".js"), "Invalid baseline asset")
        get(NS + name, digest)
    prepared = []
    if not rollback:
        require(not BACKUP.exists() or BACKUP.read_bytes() == original, "Backup conflict")
        for name, digest in plan["assets"].items():
            require(re.fullmatch(re.escape(NAME) + r"-[a-z]+-[a-f0-9]{64}\.js", name) and name.endswith(digest + ".js"), "Invalid new asset")
            data = (STAGE / name).read_bytes()
            file = SITE / DIST / name
            require(sha(data) == digest and (not file.exists() or file.read_bytes() == data), f"Asset conflict: {name}")
            prepared.append((file, data, digest))
    if action == "check":
        print(f"Ready: {len(prepared)} assets, {available // 1024} MiB available")
        return
    if not rollback:
        for file, data, digest in prepared:
            if not file.exists():
                create(file, data, 0o644)
            get(NS + file.name, digest)
        if not BACKUP.exists():
            create(BACKUP, original, 0o600)
    replace(target)
    try:
        get(PUBLIC, after)
        require(state() == runtime, "Service runtime changed")
    except BaseException:
        replace(original)
        get(PUBLIC, before)
        raise
    print(f"{action}: {after}; backup: {BACKUP}; {available // 1024} MiB available; services unchanged")

if __name__ == "__main__":
    with (BASE / ".studio-static-release.lock").open("a") as lock:
        fcntl.flock(lock, fcntl.LOCK_EX | fcntl.LOCK_NB)
        main(*sys.argv[1:])
