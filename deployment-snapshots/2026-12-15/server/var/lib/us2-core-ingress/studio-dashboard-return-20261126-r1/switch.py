"""Switch only the US2 Workbench document, leaving the routers and assets alone."""
from datetime import datetime, timezone
from pathlib import Path
import fcntl
import hashlib
import json
import os
import re
import socket
import stat
import subprocess
import sys
import tempfile

NAME = "studio-dashboard-return-20261126-r1"
BASE = Path("/var/lib/us2-core-ingress")
RELEASE = BASE / NAME
DOC = BASE / "ui-20261124-r1/studio-history-source-20261124-r1/video-canvas/workbench/index.html"
ROUTES = Path("/srv/us2-core-cutover-v1/candidate-release-ad999d9f0aef444e/routes/workbench.inc")
HOST = "api.yisama.asia"
WORKBENCH = ("/video-canvas/video?v=2", "/video-canvas/workbench/", "/video-canvas/workbench/index.html")


def require(ok, message):
    if not ok:
        raise RuntimeError(message)


def sha(data):
    return hashlib.sha256(data).hexdigest()


def response(route, status=200, digest=None, no_store=False):
    data = subprocess.check_output([
        "curl", "--noproxy", "*", "--resolve", f"{HOST}:443:127.0.0.1", "--compressed",
        "-sS", "--max-time", "6", "-H", "Accept: */*", "-D", "-", f"https://{HOST}{route}",
    ], timeout=8)
    head, body = data.split(b"\r\n\r\n", 1)
    first, *lines = head.decode("latin-1").splitlines()
    headers = dict((k.lower(), v.strip()) for k, v in (line.split(":", 1) for line in lines))
    require(int(first.split()[1]) == status, f"Unexpected status for {route}")
    require(digest is None or sha(body) == digest, f"Unexpected bytes for {route}")
    require(not no_store or "no-store" in headers.get("cache-control", ""), f"Unexpected caching for {route}")
    return body


def services():
    return (
        subprocess.check_output(["systemctl", "show", "us2-core-ingress.service", "-p", "ActiveState", "-p", "MainPID"], timeout=8),
        subprocess.check_output(["docker", "inspect", "-f", "{{.Id}} {{.State.Status}} {{.State.StartedAt}}", "us2-candidate-newapi-v1"], timeout=8),
    )


def write_new(path, data):
    with path.open("xb") as out:
        os.fchmod(out.fileno(), 0o600)
        out.write(data)
        out.flush()
        os.fsync(out.fileno())


def replace_document(data):
    info = DOC.stat()
    with tempfile.NamedTemporaryFile(dir=DOC.parent, prefix=".dashboard-return-", delete=False) as out:
        temp = Path(out.name)
        try:
            os.fchown(out.fileno(), info.st_uid, info.st_gid)
            os.fchmod(out.fileno(), stat.S_IMODE(info.st_mode))
            out.write(data)
            out.flush()
            os.fsync(out.fileno())
            os.replace(temp, DOC)
        finally:
            temp.unlink(missing_ok=True)


def switch(action, manifest_hash=None):
    manifest = (RELEASE / "manifest.json").read_bytes()
    require(manifest_hash is None or sha(manifest) == manifest_hash, "Unexpected manifest bytes")
    plan = json.loads(manifest)
    rollback = action == "rollback"
    require(plan["release"] == NAME and sha(ROUTES.read_bytes()) == plan["route"], "Unexpected release or route change")
    require(DOC.resolve(strict=True) == DOC and DOC.is_file() and DOC.stat().st_nlink == 1, "Workbench document changed")
    before = DOC.read_bytes()
    current, next_hash = (plan["after"], plan["before"]) if rollback else (plan["before"], plan["after"])
    require(sha(before) == current, "Workbench document has changed; do not overwrite it")
    for path in WORKBENCH:
        response(path, digest=current, no_store=True)
    if not rollback:
        response("/video-studio", digest=plan["studio"], no_store=True)
        response("/site/console-performance-20261113/static/js/async/6932.69de68f532.js", digest=plan["bridge"])
    canvas = sha(response("/video-canvas/canvas", no_store=True))
    state = services()
    require(b"ActiveState=active" in state[0] and b" running " in state[1], "Production services are not running")
    require(response("/nginx-health").strip() == b"healthy", "Ingress is unhealthy")
    response("/api/video-studio/context", status=401)
    receipt = RELEASE / "backup-name"
    timestamp = datetime.now(timezone.utc).strftime("%Y%m%dT%H%M%SZ")
    name = receipt.read_text(encoding="ascii").strip() if rollback else f"index.html.before-{NAME}-{timestamp}"
    require(re.fullmatch(rf"index\.html\.before-{NAME}-\d{{8}}T\d{{6}}Z", name), "Unexpected backup name")
    backup = DOC.with_name(name)
    target = (backup if rollback else RELEASE / "candidate.html").read_bytes()
    require(sha(target) == next_hash, "Target document bytes changed")
    if action == "check":
        print(json.dumps({"status": "ready", "candidate": next_hash}))
        return
    if not rollback:
        write_new(backup, before)
        write_new(receipt, (name + "\n").encode("ascii"))
    require(DOC.read_bytes() == before, "Concurrent Workbench document edit")
    replace_document(target)
    try:
        for path in WORKBENCH:
            response(path, digest=next_hash, no_store=True)
        response("/video-canvas/canvas", digest=canvas, no_store=True)
        response("/dashboard", no_store=True)
        response("/api/video-studio/context", status=401)
        require(response("/nginx-health").strip() == b"healthy", "Ingress health changed")
        require(services() == state, "Services changed during the switch")
    except BaseException:
        if DOC.read_bytes() == target:
            replace_document(before)
        raise
    print(json.dumps({"status": "rolled back" if rollback else "active", "document": next_hash,
                      "backup": str(backup), "canvas": canvas, "services_restarted": False}))


if __name__ == "__main__":
    require(socket.gethostname() == "ser177572288603" and os.geteuid() == 0
            and Path(__file__).resolve().parent == RELEASE, "Wrong host, user, or release")
    args = sys.argv[1:]
    require(args == ["rollback"] or (len(args) == 2 and args[0] in ("check", "apply")
            and re.fullmatch(r"[0-9a-f]{64}", args[1])), "Expected check/apply <manifest hash> or rollback")
    with (BASE / ".canvas-static.lock").open("rb") as lock:
        fcntl.flock(lock, fcntl.LOCK_EX | fcntl.LOCK_NB)
        switch(args[0], args[1] if len(args) > 1 else None)
