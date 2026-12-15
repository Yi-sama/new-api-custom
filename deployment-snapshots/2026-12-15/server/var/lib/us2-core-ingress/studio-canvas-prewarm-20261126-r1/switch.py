"""Atomically switch the Canvas entry document, without a service reload."""
from datetime import datetime, timezone
from pathlib import Path
import fcntl
import hashlib
import json
import os
import re
import socket
import subprocess as sp
import sys
import tempfile

NAME = "studio-canvas-prewarm-20261126-r1"
BASE = Path("/var/lib/us2-core-ingress")
RELEASE = BASE / NAME
WEB = BASE / "ui-20261124-r1/studio-history-source-20261124-r1/video-canvas"
TARGET = WEB / "index.html"
HOST = "api.yisama.asia"
UNIT = "us2-core-ingress.service"


def require(condition, message):
    if not condition:
        raise RuntimeError(message)


def sha(data):
    return hashlib.sha256(data).hexdigest()


def response(route):
    return sp.check_output([
        "curl", "--noproxy", "*", "--resolve", f"{HOST}:443:127.0.0.1",
        "-fsS", "--max-time", "9", "-H", "Accept: */*", f"https://{HOST}{route}",
    ], timeout=11)


def service_state():
    return (
        sp.check_output(["systemctl", "show", UNIT, "-p", "ActiveState", "-p", "MainPID", "-p", "NRestarts"]),
        sp.check_output(["docker", "inspect", "--format",
                         "{{.Id}} {{.State.Status}} {{.RestartCount}}", "us2-candidate-newapi-v1"]),
    )


def atomic(path, data):
    original = path.stat()
    with tempfile.NamedTemporaryFile(dir=path.parent, prefix=".canvas-prewarm-", delete=False) as tmp:
        staged = Path(tmp.name)
        try:
            os.fchown(tmp.fileno(), original.st_uid, original.st_gid)
            os.fchmod(tmp.fileno(), original.st_mode & 0o777)
            tmp.write(data)
            tmp.flush()
            os.fsync(tmp.fileno())
            os.replace(staged, path)
        finally:
            staged.unlink(missing_ok=True)


def switch(rollback):
    plan = json.loads((RELEASE / "manifest.json").read_bytes())
    hashes = plan["hashes"]
    current = TARGET.read_bytes()
    before, after = hashes["canvasBefore"], hashes["canvasAfter"]
    require(TARGET.resolve(strict=True) == TARGET and TARGET.stat().st_nlink == 1, "Unexpected Canvas file")
    require(sha(current) == (after if rollback else before), "The active Canvas document changed; stop")
    workbench = response("/video-canvas/workbench/")
    require(sha(response("/video-canvas/canvas")) == sha(current), "Canvas file is not the active origin")
    service = service_state()
    require(b"ActiveState=active" in service[0] and b" running " in service[1], "Production service not running")
    require(response("/nginx-health").strip() == b"healthy", "Ingress not healthy")
    pointer = RELEASE / "backup-name"
    if rollback:
        name = pointer.read_text().strip()
        require(re.fullmatch(rf"index\.html\.before-{NAME}-\d{{8}}T\d{{6}}Z", name), "Invalid backup name")
        backup = TARGET.with_name(name)
        candidate = backup.read_bytes()
        require(sha(candidate) == before, "Backup fingerprint mismatch")
    else:
        require(sha(workbench) == hashes["workbench"], "The Workbench has changed; stop")
        require(sha(response("/video-canvas/" + plan["originalApp"])) == hashes["app"], "Workbench module changed")
        for i, asset in enumerate(plan["canvasStartup"]):
            require(re.fullmatch(r"history-source-dist-20261124-r1/[\w-]+\.(?:js|css)", asset), "Unexpected asset URL")
            data = response("/video-canvas/" + asset)
            require(data == (WEB / asset).read_bytes(), "Startup asset differs at origin: " + asset)
            if i == 0:
                require(sha(data) == hashes["entry"], "Canvas entry script changed")
        candidate = (RELEASE / "candidate.html").read_bytes()
        require(sha(candidate) == after, "Candidate fingerprint mismatch")
        stamp = datetime.now(timezone.utc).strftime("%Y%m%dT%H%M%SZ")
        backup = TARGET.with_name(f"index.html.before-{NAME}-{stamp}")
        with backup.open("xb") as stream:
            stream.write(current)
        with pointer.open("x") as stream:
            stream.write(backup.name + "\n")
    require(TARGET.read_bytes() == current, "Concurrent edit detected; stop")
    atomic(TARGET, candidate)
    try:
        for route in ("/video-canvas/canvas", "/video-canvas/index.html"):
            require(response(route) == candidate, "Canvas document not served at " + route)
        require(response("/video-canvas/workbench/") == workbench, "Workbench document changed")
        require(response("/nginx-health").strip() == b"healthy", "Ingress not healthy after switch")
        require(service_state() == service, "An owning service changed during the switch")
    except BaseException:
        if TARGET.read_bytes() == candidate:
            atomic(TARGET, current)
            print("Restored the prior Canvas document after the verification failure.", flush=True)
        raise
    print(json.dumps({"status": "rolled back" if rollback else "active", "canvas": str(TARGET),
                      "backup": str(backup), "sha256": sha(candidate), "services_restarted": False}))


if __name__ == "__main__":
    require(socket.gethostname() == "ser177572288603" and os.geteuid() == 0, "Incorrect server or user")
    require(Path(__file__).resolve().parent == RELEASE, "Incorrect release path")
    require(len(sys.argv) == 2 and sys.argv[1] in ("apply", "rollback"), "Expected apply or rollback")
    with (BASE / ".canvas-static.lock").open("rb") as lock:
        fcntl.flock(lock, fcntl.LOCK_EX | fcntl.LOCK_NB)
        switch(sys.argv[1] == "rollback")
