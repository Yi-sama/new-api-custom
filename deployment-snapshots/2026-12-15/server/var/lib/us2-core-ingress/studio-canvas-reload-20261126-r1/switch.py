"""Switch the two US2 Studio documents without changing Nginx or the API."""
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

NAME = "studio-canvas-reload-20261126-r1"
BASE = Path("/var/lib/us2-core-ingress")
RELEASE = BASE / NAME
WEB = BASE / "ui-20261124-r1/studio-history-source-20261124-r1/video-canvas"
DIST = "history-source-dist-20261124-r1"
HOST = "api.yisama.asia"
UNIT = "us2-core-ingress.service"
DOCUMENTS = {"index.html": "canvas.html", "workbench/index.html": "workbench.html"}


def require(condition, message):
    if not condition:
        raise RuntimeError(message)


def sha(data):
    return hashlib.sha256(data).hexdigest()


def response(route):
    data = sp.check_output([
        "curl", "--noproxy", "*", "--resolve", f"{HOST}:443:127.0.0.1", "--compressed",
        "-sS", "--max-time", "8", "-H", "Accept: */*", "-D", "-", f"https://{HOST}{route}",
    ], timeout=10)
    head, body = data.split(b"\r\n\r\n", 1)
    lines = head.decode("latin-1").splitlines()
    return int(lines[0].split()[1]), dict(
        (k.lower(), v.strip()) for k, v in (line.split(":", 1) for line in lines[1:])
    ), body


def state():
    return (
        sp.check_output(["systemctl", "show", UNIT, "-p", "ActiveState", "-p", "MainPID", "-p", "NRestarts"], timeout=8),
        sp.check_output(["docker", "inspect", "--format",
                         "{{.Id}} {{.State.Status}} {{.RestartCount}}", "us2-candidate-newapi-v1"], timeout=8),
    )


def create(path, data, mode=0o600):
    with path.open("xb") as out:
        os.fchmod(out.fileno(), mode)
        out.write(data)


def replace(path, data):
    info = path.stat()
    with tempfile.NamedTemporaryFile(dir=path.parent, prefix=".studio-reload-", delete=False) as out:
        temporary = Path(out.name)
        try:
            os.fchown(out.fileno(), info.st_uid, info.st_gid)
            os.fchmod(out.fileno(), info.st_mode & 0o777)
            out.write(data)
            out.flush()
            os.fsync(out.fileno())
            os.replace(temporary, path)
        finally:
            temporary.unlink(missing_ok=True)


def verify_docs(expected):
    for route, name in (
        ("/video-canvas/canvas", "index.html"),
        ("/video-canvas/canvas/reload-check", "index.html"),
        ("/video-canvas/workbench/", "workbench/index.html"),
        ("/video-canvas/video?v=2", "workbench/index.html"),
    ):
        code, headers, body = response(route)
        require(code == 200 and body == expected[name] and headers.get("cache-control") == "no-store",
                f"Active HTML mismatch: {route}")


def switch(rollback):
    plan = json.loads((RELEASE / "manifest.json").read_bytes())
    current = {}
    for name in DOCUMENTS:
        path = WEB / name
        require(path.resolve(strict=True) == path and path.stat().st_nlink == 1, f"Invalid active document: {path}")
        current[name] = path.read_bytes()
        require(sha(current[name]) == plan["after" if rollback else "before"][name], f"Live version changed: {name}")
    require((WEB / DIST).resolve(strict=True) == WEB / DIST, "Static directory changed")
    verify_docs(current)
    service = state()
    require(b"ActiveState=active" in service[0] and b" running " in service[1], "Production services are not running")
    receipt = RELEASE / "backup-stamp"
    stamp = receipt.read_text().strip() if rollback else datetime.now(timezone.utc).strftime("%Y%m%dT%H%M%SZ")
    require(re.fullmatch(r"\d{8}T\d{6}Z", stamp), "Invalid backup stamp")
    backups = {name: (WEB / name).with_name(f"index.html.before-{NAME}-{stamp}") for name in DOCUMENTS}
    target = {name: (backups[name] if rollback else RELEASE / file).read_bytes() for name, file in DOCUMENTS.items()}
    for name, data in target.items():
        require(sha(data) == plan["before" if rollback else "after"][name], f"Document checksum mismatch: {name}")
    if not rollback:
        for key, prefix in (("wbFile", "workbench"), ("entryFile", "index"), ("projectFile", "project")):
            file = plan[key]
            match = re.fullmatch(rf"{prefix}-resume-([a-f0-9]{{64}})\.js", file)
            require(match, f"Unexpected asset name: {file}")
            data = (RELEASE / file).read_bytes()
            require(sha(data) == match[1], f"Asset fingerprint mismatch: {file}")
            create(WEB / DIST / file, data, 0o644)
            code, headers, served = response(f"/video-canvas/{DIST}/{file}")
            require(code == 200 and served == data and "immutable" in headers.get("cache-control", ""),
                    f"Immutable asset is not being served: {file}")
        for name, path in backups.items():
            create(path, current[name])
        create(receipt, (stamp + "\n").encode())
    require(all((WEB / n).read_bytes() == data for n, data in current.items()), "Concurrent edit detected")
    changed = []
    try:
        for name, data in target.items():
            replace(WEB / name, data)
            changed.append(name)
        verify_docs(target)
        require(response("/nginx-health")[2].strip() == b"healthy", "Ingress is not healthy")
        require(response("/api/video-studio/context")[0] == 401, "Authentication response changed")
        require(state() == service, "Ingress or API process identity changed")
    except BaseException:
        for name in reversed(changed):
            if (WEB / name).read_bytes() == target[name]:
                replace(WEB / name, current[name])
        raise
    print(json.dumps({"status": "rolled back" if rollback else "active",
                      "backups": {name: str(path) for name, path in backups.items()},
                      "service_restarted": False, "nginx_reloaded": False}))


if __name__ == "__main__":
    require(socket.gethostname() == "ser177572288603" and os.geteuid() == 0, "Incorrect server/user")
    require(Path(__file__).resolve().parent == RELEASE, "Incorrect release directory")
    require(len(sys.argv) == 2 and sys.argv[1] in ("apply", "rollback"), "Expected apply or rollback")
    with (BASE / ".canvas-static.lock").open("rb") as mutex:
        fcntl.flock(mutex, fcntl.LOCK_EX | fcntl.LOCK_NB)
        switch(sys.argv[1] == "rollback")
