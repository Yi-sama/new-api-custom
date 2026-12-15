"""Publish or roll back the Canvas document without restarting a service."""
from datetime import datetime, timezone
from pathlib import Path
import fcntl
import hashlib
import json
import os
import re
import socket
import subprocess
import sys
import tempfile

NAME = "studio-node-progress-20261126-r1"
BASE = Path("/var/lib/us2-core-ingress")
RELEASE = BASE / NAME
WEB = BASE / "ui-20261124-r1/studio-history-source-20261124-r1/video-canvas"
DIST = "history-source-dist-20261124-r1"
DOC = WEB / "index.html"
HOST = "api.yisama.asia"
ROUTE = Path("/srv/us2-core-cutover-v1/candidate-release-ad999d9f0aef444e/routes/workbench.inc")


def require(ok, reason):
    if not ok:
        raise RuntimeError(reason)


def digest(data):
    return hashlib.sha256(data).hexdigest()


def response(route):
    data = subprocess.check_output([
        "curl", "--noproxy", "*", "--resolve", f"{HOST}:443:127.0.0.1", "--compressed",
        "-sS", "--max-time", "8", "-H", "Accept: */*", "-D", "-", f"https://{HOST}{route}",
    ], timeout=10)
    head, body = data.split(b"\r\n\r\n", 1)
    status, *headers = head.decode("latin-1").splitlines()
    return int(status.split()[1]), {key.lower(): val.strip() for key, val in (line.split(":", 1) for line in headers)}, body


def verified(route, expected=None, cache=None, status=200):
    code, headers, body = response(route)
    require(code == status and (expected is None or digest(body) == expected), f"Unexpected live response: {route} ({code})")
    require(cache is None or cache in headers.get("cache-control", ""), f"Unexpected cache header: {route}")
    return body


def services():
    return (
        subprocess.check_output(["systemctl", "show", "us2-core-ingress.service", "-p", "ActiveState", "-p", "MainPID", "-p", "NRestarts"], timeout=8),
        subprocess.check_output(["docker", "inspect", "--format", "{{.Id}} {{.State.Status}} {{.RestartCount}}", "us2-candidate-newapi-v1"], timeout=8),
    )


def create(path, data, mode=0o600):
    with path.open("xb") as file:
        os.fchmod(file.fileno(), mode)
        file.write(data)


def replace_document(data):
    info = DOC.stat()
    with tempfile.NamedTemporaryFile(dir=DOC.parent, prefix=".canvas-actions-", delete=False) as out:
        temporary = Path(out.name)
        try:
            os.fchown(out.fileno(), info.st_uid, info.st_gid)
            os.fchmod(out.fileno(), info.st_mode & 0o777)
            out.write(data)
            out.flush()
            os.fsync(out.fileno())
            os.replace(temporary, DOC)
        finally:
            temporary.unlink(missing_ok=True)


def switch(action, fingerprint=None):
    raw = (RELEASE / "manifest.json").read_bytes()
    require(fingerprint is None or digest(raw) == fingerprint, "Manifest changed")
    plan = json.loads(raw)
    require(plan["release"] == NAME and digest(ROUTE.read_bytes()) == plan["route"], "Unexpected release or active route change")
    ns = f"/video-canvas/{DIST}/"
    require(plan["ns"] == ns, "Unexpected asset namespace")
    require(DOC.resolve(strict=True) == DOC and DOC.stat().st_nlink == 1 and (WEB / DIST).resolve(strict=True) == WEB / DIST, "Live file/directory changed")
    rollback = action == "rollback"
    current = DOC.read_bytes()
    prior = plan["after" if rollback else "before"]
    expected = plan["before" if rollback else "after"]
    require(digest(current) == prior, "Live Canvas changed; do not replace it")
    for route in ("/video-canvas/canvas", "/video-canvas/canvas/progress-smoke", "/video-canvas/assets"):
        verified(route, prior, "no-store")
    workbench = digest(verified("/video-canvas/video?v=2", cache="no-store"))
    require(rollback or workbench == plan["workbench"], "Workbench release changed")
    status = services()
    require(b"ActiveState=active" in status[0] and b" running " in status[1], "Production services are not running")
    verified("/api/video-studio/context", status=401)
    for asset, checksum in plan["oldAssets"].items():
        require(re.fullmatch(r"(?:index|app|project)-(?:asset-polish-[a-f0-9]{64}|[A-Za-z0-9_-]{8})\.(?:js|css)", asset), f"Unexpected original asset: {asset}")
        verified(ns + asset, checksum, "immutable")
    receipt = RELEASE / "backup-name"
    stamp = datetime.now(timezone.utc).strftime("%Y%m%dT%H%M%SZ")
    backup_name = receipt.read_text(encoding="ascii").strip() if rollback else f"index.html.before-{NAME}-{stamp}"
    require(re.fullmatch(rf"index\.html\.before-{NAME}-\d{{8}}T\d{{6}}Z", backup_name), "Unexpected backup name")
    backup = DOC.with_name(backup_name)
    target = (backup if rollback else RELEASE / "canvas.html").read_bytes()
    require(digest(target) == expected, "Target document checksum mismatch")
    if action in ("check", "apply"):
        for key, prefix, ext in (("entryFile", "index", "js"), ("projectFile", "project", "js"), ("appFile", "app", "js"), ("cssFile", "project", "css")):
            asset = plan[key]
            match = re.fullmatch(rf"{prefix}-progress-([a-f0-9]{{64}})\.{ext}", asset)
            require(match and ((ns + asset).encode() in target if ext == "js" else asset.encode() in (RELEASE / plan["appFile"]).read_bytes()), f"Unexpected release asset: {asset}")
            data = (RELEASE / asset).read_bytes()
            path = WEB / DIST / asset
            require(digest(data) == match[1] and (not path.exists() or path.read_bytes() == data), f"Asset mismatch: {asset}")
            if action == "apply":
                if not path.exists():
                    create(path, data, 0o644)
                verified(ns + asset, match[1], "immutable")
    if action == "check":
        print(json.dumps({"status": "ready", "live_document": prior, "candidate_document": expected}))
        return
    if not rollback:
        create(backup, current)
        create(receipt, (backup_name + "\n").encode("ascii"))
    require(DOC.read_bytes() == current, "Concurrent Canvas edit detected")
    replace_document(target)
    try:
        for route in ("/video-canvas/canvas", "/video-canvas/canvas/progress-smoke", "/video-canvas/assets"):
            verified(route, expected, "no-store")
        verified("/video-canvas/video?v=2", workbench, "no-store")
        require(verified("/nginx-health").strip() == b"healthy", "Ingress health did not pass")
        verified("/api/video-studio/context", status=401)
        require(status == services(), "Ingress or API process changed during deployment")
    except BaseException:
        if DOC.read_bytes() == target:
            replace_document(current)
        raise
    print(json.dumps({"status": "rolled back" if rollback else "active", "document": expected, "backup": str(backup), "services_restarted": False}))


if __name__ == "__main__":
    require(socket.gethostname() == "ser177572288603" and os.geteuid() == 0 and Path(__file__).resolve().parent == RELEASE, "Incorrect server, user, or release directory")
    args = sys.argv[1:]
    require(args == ["rollback"] or (len(args) == 2 and args[0] in ("check", "apply") and re.fullmatch(r"[a-f0-9]{64}", args[1])), "Expected check/apply <manifest hash> or rollback")
    with (BASE / ".canvas-static.lock").open("rb") as mutex:
        fcntl.flock(mutex, fcntl.LOCK_EX | fcntl.LOCK_NB)
        switch(args[0], args[1] if len(args) == 2 else None)
