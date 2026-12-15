"""Switch only the existing Workbench HTML; keep the Canvas and API unchanged."""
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

NAME = "studio-workbench-toolbar-20261129-r1"
BASE = Path("/var/lib/us2-core-ingress")
RELEASE = BASE / NAME
WEB = BASE / "ui-20261124-r1/studio-history-source-20261124-r1/video-canvas"
ENTRY = WEB / "workbench/index.html"
BACKUP = ENTRY.with_name(f"index.html.before-{NAME}")
ROUTE = Path("/srv/us2-core-cutover-v1/candidate-release-ad999d9f0aef444e/routes/workbench.inc")
HOST = "api.yisama.asia"
WORKBENCH = ("/video-canvas/workbench/", "/video-canvas/workbench/index.html", "/video-canvas/video?v=2")


def require(ok, why):
    if not ok:
        raise RuntimeError(why)


def sha(data):
    return hashlib.sha256(data).hexdigest()


def run(*args):
    return subprocess.check_output(args, timeout=8)


def get(path, checksum=None, cache=None, status=200):
    raw = run("curl", "--noproxy", "*", "--resolve", f"{HOST}:443:127.0.0.1",
              "--compressed", "-sS", "--max-time", "6", "-D", "-", f"https://{HOST}{path}")
    head, data = raw.split(b"\r\n\r\n", 1)
    first, *headers = head.decode("latin-1").splitlines()
    fields = dict((key.lower(), value.strip()) for key, value in (line.split(":", 1) for line in headers))
    require(int(first.split()[1]) == status, f"Wrong status for {path}: {first}")
    require(checksum is None or sha(data) == checksum, f"Wrong bytes for {path}")
    require(cache is None or cache in fields.get("cache-control", ""), f"Wrong cache policy for {path}")
    return data


def health(plan):
    nginx = run("systemctl", "show", "us2-core-ingress.service", "-p", "ActiveState", "-p", "MainPID", "-p", "NRestarts")
    api = run("docker", "inspect", "--format", "{{.Id}} {{.State.Status}} {{.State.Pid}} {{.RestartCount}}", "us2-candidate-newapi-v1")
    require(b"ActiveState=active" in nginx and b" running " in api, "Ingress or API is not running")
    require(get("/nginx-health").strip() == b"healthy", "Ingress health check failed")
    require(json.loads(get("/api/status"))["success"] is True, "API status check failed")
    get("/api/video-studio/context", status=401)
    get("/video-canvas/canvas", plan["canvas"], cache="no-store")
    return nginx, api


def replace(data):
    info = ENTRY.stat()
    with tempfile.NamedTemporaryFile(dir=ENTRY.parent, prefix=".studio-workbench-toolbar-", delete=False) as stream:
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


def switch(action, fingerprint):
    raw = (RELEASE / "manifest.json").read_bytes()
    require(sha(raw) == fingerprint, "Manifest mismatch")
    plan = json.loads(raw)
    require(plan["release"] == NAME and sha(ROUTE.read_bytes()) == plan["route"], "Release or route mismatch")
    require(ENTRY.resolve(strict=True) == ENTRY and ENTRY.stat().st_nlink == 1, "Unexpected live path")
    rollback = action == "rollback"
    available = int(re.search(r"(?m)^MemAvailable:\s+(\d+)", Path("/proc/meminfo").read_text())[1]) // 1024
    require(rollback or available >= 350, "Insufficient available memory")
    before, after = (plan["after"], plan["before"]) if rollback else (plan["before"], plan["after"])
    original = ENTRY.read_bytes()
    target = (BACKUP if rollback else RELEASE / "workbench.html").read_bytes()
    require(sha(original) == before and sha(target) == after, "Entry hash mismatch")
    require(rollback or not BACKUP.exists(), f"Backup already exists: {BACKUP}")
    state = health(plan)
    for url in WORKBENCH:
        get(url, before, cache="no-store")
    for url, digest in plan["assets"].items():
        require(re.fullmatch(r"/video-canvas/history-source-dist-20261124-r1/[a-z0-9-]+-[a-f0-9]{64}\.js", url), "Unexpected module URL")
        get(url, digest, cache="immutable")
    if action == "check":
        print(json.dumps({"status": "ready", "available_mib": available, "before": before, "after": after}))
        return
    if not rollback:
        with BACKUP.open("xb") as stream:
            os.fchmod(stream.fileno(), 0o600)
            stream.write(original)
            stream.flush()
            os.fsync(stream.fileno())
        require(sha(BACKUP.read_bytes()) == before, "Rollback backup verification failed")
    require(ENTRY.read_bytes() == original, "Concurrent entry change")
    replace(target)
    try:
        for url in WORKBENCH:
            get(url, after, cache="no-store")
        require(health(plan) == state, "Ingress or API restarted during switch")
    except BaseException:
        if ENTRY.read_bytes() == target:
            replace(original)
        raise
    print(json.dumps({"status": "rolled back" if rollback else "active", "entry": after,
                      "backup": str(BACKUP), "available_mib": available, "services_restarted": False}))


if __name__ == "__main__":
    require(socket.gethostname() == "ser177572288603" and os.geteuid() == 0
            and Path(__file__).resolve().parent == RELEASE, "Wrong host, user or release path")
    require(len(sys.argv) == 3 and sys.argv[1] in ("check", "apply", "rollback")
            and re.fullmatch(r"[a-f0-9]{64}", sys.argv[2]), "Expected check/apply/rollback <manifest SHA-256>")
    with (BASE / ".canvas-static.lock").open("rb") as lock:
        fcntl.flock(lock, fcntl.LOCK_EX | fcntl.LOCK_NB)
        switch(sys.argv[1], sys.argv[2])
