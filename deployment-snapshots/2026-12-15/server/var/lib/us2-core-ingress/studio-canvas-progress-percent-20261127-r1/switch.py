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
NAME = "studio-canvas-progress-percent-20261127-r1"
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
    with tempfile.NamedTemporaryFile(dir=DOC.parent, prefix=".canvas-progress-", delete=False) as out:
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


def switch(action, fingerprint):
    raw = (RELEASE / "manifest.json").read_bytes()
    require(digest(raw) == fingerprint, "Release manifest changed")
    plan = json.loads(raw)
    require(plan["release"] == NAME and digest(ROUTE.read_bytes()) == plan["route"], "Unexpected release or route")
    ns = f"/video-canvas/{DIST}/"
    require(plan["ns"] == ns and DOC.resolve(strict=True) == DOC and DOC.stat().st_nlink == 1
            and (WEB / DIST).resolve(strict=True) == WEB / DIST, "Live paths changed")
    available = int(re.search(r"(?m)^MemAvailable:\s+(\d+)", Path("/proc/meminfo").read_text())[1])
    require(action == "rollback" or available >= 350 * 1024, "Insufficient free memory")
    rollback = action == "rollback"
    current = DOC.read_bytes()
    prior = plan["after"] if rollback else plan["before"]
    expected = plan["before"] if rollback else plan["after"]
    require(digest(current) == prior, "Live Canvas changed; do not replace it")
    routes = ("/video-canvas/canvas", "/video-canvas/canvas/progress-smoke", "/video-canvas/assets")
    for route in routes:
        verify(route, prior, "no-store")
    workbench = digest(verify("/video-canvas/video?v=2", cache="no-store"))
    require(rollback or workbench == plan["workbench"], "Workbench changed since validation")
    state = services()
    require(b"ActiveState=active" in state[0] and b" running " in state[1], "Production services are not running")
    verify("/api/status")
    verify("/api/video-studio/context", status=401)
    baseline = re.fullmatch(r"studio-quote-([a-f0-9]{64})\.js", plan["baselineFile"])
    require(baseline, "Unexpected former Canvas asset")
    verify(ns + plan["baselineFile"], baseline[1], "immutable")
    receipt = RELEASE / "backup-name"
    stamp = datetime.now(timezone.utc).strftime("%Y%m%dT%H%M%SZ")
    backup_name = receipt.read_text("ascii").strip() if rollback else f"index.html.before-{NAME}-{stamp}"
    require(re.fullmatch(rf"index\.html\.before-{NAME}-\d{{8}}T\d{{6}}Z", backup_name), "Unexpected backup name")
    backup = DOC.with_name(backup_name)
    target = (backup if rollback else RELEASE / "canvas.html").read_bytes()
    require(digest(target) == expected, "Target document checksum mismatch")
    if not rollback:
        files = []
        for key, ext in [("jsFile", "js"), ("cssFile", "css")]:
            asset = plan[key]
            match = re.fullmatch(rf"project-progress-percent-([a-f0-9]{{64}})\.{ext}", asset)
            require(match and (ns + asset).encode() in target, "Unexpected progress asset")
            content = (RELEASE / asset).read_bytes()
            path = WEB / DIST / asset
            require(digest(content) == match[1] and (not path.exists() or path.read_bytes() == content), "Progress asset checksum mismatch")
            files.append((path, content, match[1]))
        if action == "check":
            print(json.dumps({"status": "ready", "entry": prior, "candidate": expected, "available_mib": available // 1024}))
            return
        for path, content, checksum in files:
            if not path.exists():
                write_new(path, content, 0o644)
            verify(ns + path.name, checksum, "immutable")
        write_new(backup, current, 0o600)
        write_new(receipt, (backup_name + "\n").encode("ascii"), 0o600)
    require(DOC.read_bytes() == current, "Concurrent Canvas edit detected")
    replace_entry(target)
    try:
        for route in routes:
            verify(route, expected, "no-store")
        verify("/video-canvas/video?v=2", workbench, "no-store")
        require(verify("/nginx-health").strip() == b"healthy", "Ingress health check failed")
        verify("/api/status")
        verify("/api/video-studio/context", status=401)
        require(services() == state, "Ingress or API process changed during the update")
    except BaseException:
        if DOC.read_bytes() == target:
            replace_entry(current)
        raise
    print(json.dumps({"status": "rolled back" if rollback else "active", "document": expected, "backup": str(backup),
                      "services_restarted": False, "available_mib": available // 1024}))


if __name__ == "__main__":
    require(socket.gethostname() == "ser177572288603" and os.geteuid() == 0 and Path(__file__).resolve().parent == RELEASE, "Wrong server, user, or release directory")
    require(len(sys.argv) == 3 and sys.argv[1] in ("check", "apply", "rollback")
            and re.fullmatch(r"[a-f0-9]{64}", sys.argv[2]), "Expected check/apply/rollback <manifest hash>")
    with (BASE / ".canvas-static.lock").open("rb") as mutex:
        fcntl.flock(mutex, fcntl.LOCK_EX | fcntl.LOCK_NB)
        switch(sys.argv[1], sys.argv[2])
