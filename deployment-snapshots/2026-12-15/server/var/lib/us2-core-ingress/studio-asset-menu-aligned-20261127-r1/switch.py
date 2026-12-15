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

BASE = Path("/var/lib/us2-core-ingress")
NAME = "studio-asset-menu-aligned-20261127-r1"
RELEASE = BASE / NAME
WEB = BASE / "ui-20261124-r1/studio-history-source-20261124-r1/video-canvas"
DIST = "history-source-dist-20261124-r1"
DOC = WEB / "index.html"
HOST = "api.yisama.asia"


def require(ok, reason):
    if not ok:
        raise RuntimeError(reason)


def digest(data):
    return hashlib.sha256(data).hexdigest()


def verify(route, checksum=None, cache=None, status=200):
    result = subprocess.check_output([
        "curl", "--noproxy", "*", "--resolve", f"{HOST}:443:127.0.0.1", "--compressed",
        "-sS", "--max-time", "8", "-D", "-", f"https://{HOST}{route}",
    ], timeout=10)
    head, body = result.split(b"\r\n\r\n", 1)
    first, *headers = head.decode("latin-1").splitlines()
    fields = {key.lower(): val.strip() for key, val in (h.split(":", 1) for h in headers)}
    require(int(first.split()[1]) == status and (checksum is None or digest(body) == checksum),
            f"Unexpected live response: {route} ({first})")
    require(cache is None or cache in fields.get("cache-control", ""), f"Unexpected cache header: {route}")
    return body


def replace_entry(data):
    info = DOC.stat()
    with tempfile.NamedTemporaryFile(dir=DOC.parent, prefix=".canvas-menu-scope-", delete=False) as out:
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


def write_new(path, data, mode):
    with path.open("xb") as out:
        os.fchmod(out.fileno(), mode)
        out.write(data)


def services():
    return (
        subprocess.check_output(["systemctl", "show", "us2-core-ingress.service", "-p", "ActiveState", "-p", "MainPID", "-p", "NRestarts"], timeout=8),
        subprocess.check_output(["docker", "inspect", "--format", "{{.Id}} {{.State.Status}} {{.RestartCount}}", "us2-candidate-newapi-v1"], timeout=8),
    )


def switch(action):
    plan = json.loads((RELEASE / "manifest.json").read_bytes())
    ns = f"/video-canvas/{DIST}/"
    require(plan["ns"] == ns and DOC.resolve(strict=True) == DOC and (WEB / DIST).resolve(strict=True) == WEB / DIST, "Live paths changed")
    available = int(re.search(r"(?m)^MemAvailable:\s+(\d+)", Path("/proc/meminfo").read_text())[1])
    require(action == "rollback" or available >= 350 * 1024, "Insufficient free memory")
    rollback = action == "rollback"
    current = DOC.read_bytes()
    prior = plan["after"] if rollback else plan["before"]
    expected = plan["before"] if rollback else plan["after"]
    require(digest(current) == prior, "Live Canvas changed; do not replace it")
    for route in ("/video-canvas/canvas", "/video-canvas/assets"):
        verify(route, prior, "no-store")
    workbench = digest(verify("/video-canvas/video?v=2", cache="no-store"))
    require(rollback or workbench == plan["workbench"], "Workbench changed since validation")
    state = services()
    require(b"ActiveState=active" in state[0] and b" running " in state[1], "Production services are not running")
    verify("/api/status")
    receipt = RELEASE / "backup-name"
    stamp = datetime.now(timezone.utc).strftime("%Y%m%dT%H%M%SZ")
    backup_name = receipt.read_text("ascii").strip() if rollback else f"index.html.before-{NAME}-{stamp}"
    require(re.fullmatch(rf"index\.html\.before-{NAME}-\d{{8}}T\d{{6}}Z", backup_name), "Unexpected backup name")
    backup = DOC.with_name(backup_name)
    target = (backup if rollback else RELEASE / "canvas.html").read_bytes()
    require(digest(target) == expected, "Target document checksum mismatch")
    if not rollback:
        asset = plan["candidateFile"]
        match = re.fullmatch(r"studio-library-menu-aligned-([a-f0-9]{64})\.js", asset)
        require(match and (ns + asset).encode() in target, "Unexpected library asset")
        content = (RELEASE / asset).read_bytes()
        path = WEB / DIST / asset
        require(digest(content) == match[1] and (not path.exists() or path.read_bytes() == content), "Library asset checksum mismatch")
        baseline = re.fullmatch(r"studio-library-menu-scope-([a-f0-9]{64})\.js", plan["baselineFile"])
        require(baseline, "Unexpected former asset")
        verify(ns + plan["baselineFile"], baseline[1], "immutable")
        if action == "check":
            print(json.dumps({"status": "ready", "entry": prior, "new_asset": asset, "available_mib": available // 1024}))
            return
        write_new(backup, current, 0o600)
        write_new(receipt, (backup_name + "\n").encode("ascii"), 0o600)
        if not path.exists():
            write_new(path, content, 0o644)
        verify(ns + asset, match[1], "immutable")
    require(DOC.read_bytes() == current, "Concurrent Canvas edit detected")
    replace_entry(target)
    try:
        for route in ("/video-canvas/canvas", "/video-canvas/assets"):
            verify(route, expected, "no-store")
        verify("/video-canvas/video?v=2", workbench, "no-store")
        require(verify("/nginx-health").strip() == b"healthy", "Ingress health check failed")
        verify("/api/status")
        require(services() == state, "Ingress or API process changed during the update")
    except BaseException:
        if DOC.read_bytes() == target:
            replace_entry(current)
        raise
    print(json.dumps({"status": "rolled back" if rollback else "active", "document": expected, "backup": str(backup),
                      "services_restarted": False, "available_mib": available // 1024}))


if __name__ == "__main__":
    require(socket.gethostname() == "ser177572288603" and os.geteuid() == 0 and Path(__file__).resolve().parent == RELEASE, "Wrong server, user, or release directory")
    require(len(sys.argv) == 2 and sys.argv[1] in ("check", "apply", "rollback"), "Expected check, apply, or rollback")
    with (BASE / ".canvas-static.lock").open("rb") as mutex:
        fcntl.flock(mutex, fcntl.LOCK_EX | fcntl.LOCK_NB)
        switch(sys.argv[1])
