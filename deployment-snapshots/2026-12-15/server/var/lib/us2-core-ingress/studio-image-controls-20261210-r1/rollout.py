"""Switch two backed-up HTML entry points; never restart services or submit jobs."""
from pathlib import Path
from datetime import datetime, timezone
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

BASE = Path("/var/lib/us2-core-ingress")
RELEASE = BASE / "studio-image-controls-20261210-r1"
WEB = BASE / "ui-20261124-r1/studio-history-source-20261124-r1/video-canvas"
NS = "/video-canvas/history-source-dist-20261124-r1/"
HOST = "api.yisama.asia"


def require(condition, message):
    if not condition:
        raise RuntimeError(message)


def sha(data):
    return hashlib.sha256(data).hexdigest()


def run(*args):
    return subprocess.check_output(args, timeout=15)


def get(url, checksum=None, status=200):
    data = run("curl", "--noproxy", "*", "--resolve", f"{HOST}:443:127.0.0.1",
               "--compressed", "-sS", "--max-time", "10", "-D", "-", f"https://{HOST}{url}")
    headers, body = data.split(b"\r\n\r\n", 1)
    require(int(headers.splitlines()[0].split()[1]) == status, f"HTTP status mismatch: {url}")
    if checksum:
        require(sha(body) == checksum, f"Served checksum mismatch: {url}")
    return body


def runtime():
    nginx = run("systemctl", "show", "us2-core-ingress.service", "-p", "ActiveState", "-p", "MainPID", "-p", "NRestarts")
    api = run("docker", "inspect", "--format", "{{.Id}} {{.State.Status}} {{.State.Pid}} {{.RestartCount}}", "us2-candidate-newapi-v1")
    require(b"ActiveState=active" in nginx and b" running " in api, "Ingress or API is not running")
    return nginx, api


def health():
    require(get("/nginx-health").strip() == b"healthy", "Ingress is unhealthy")
    require(json.loads(get("/api/status"))["success"] is True, "API is unhealthy")
    get("/api/video-studio/context", status=401)


def create(path, data, mode):
    with path.open("xb") as stream:
        os.fchmod(stream.fileno(), mode)
        stream.write(data)
        stream.flush()
        os.fsync(stream.fileno())


def replace(path, data):
    info = path.stat()
    with tempfile.NamedTemporaryFile(dir=path.parent, prefix=".studio-auto-query-", delete=False) as stream:
        temp = Path(stream.name)
        try:
            os.fchown(stream.fileno(), info.st_uid, info.st_gid)
            os.fchmod(stream.fileno(), stat.S_IMODE(info.st_mode))
            stream.write(data)
            stream.flush()
            os.fsync(stream.fileno())
            os.replace(temp, path)
        finally:
            temp.unlink(missing_ok=True)


def switch(action, fingerprint):
    raw = (RELEASE / "manifest.json").read_bytes()
    require(sha(raw) == fingerprint, "Manifest changed")
    plan = json.loads(raw)
    require(plan["host"] == socket.gethostname() and plan["web"] == str(WEB) and plan["ns"] == NS, "Unexpected release paths")
    require(RELEASE.resolve(strict=True) == RELEASE and (WEB / NS.split("/")[-2]).resolve(strict=True) == WEB / NS.split("/")[-2], "Unexpected symlink")
    available = int(re.search(r"(?m)^MemAvailable:\s+(\d+)", Path("/proc/meminfo").read_text())[1])
    require(action == "rollback" or available >= 350 * 1024, "Insufficient available memory")
    state = runtime()
    health()
    rollback = action == "rollback"
    record_path = RELEASE / "state.json"
    state_record = json.loads(record_path.read_text()) if rollback else None
    documents = []
    stamp = datetime.now(timezone.utc).strftime("%Y%m%dT%H%M%SZ")
    for name, info in plan["documents"].items():
        expected_path = WEB / ("index.html" if name == "canvas" else "workbench/index.html")
        require(info["path"] == str(expected_path), "Unexpected document")
        require(expected_path.resolve(strict=True) == expected_path and expected_path.stat().st_nlink == 1, "Unexpected document link")
        current = expected_path.read_bytes()
        backup = Path(state_record["backups"][name]) if rollback else expected_path.with_name(f"index.html.before-{plan['release']}-{stamp}")
        target = backup.read_bytes() if rollback else (RELEASE / f"{name}.html").read_bytes()
        before, after = ("after", "before") if rollback else ("before", "after")
        require(sha(current) == info[before] and sha(target) == info[after], f"Concurrent entry change: {name}")
        require(rollback or not backup.exists(), f"Backup exists: {name}")
        for url in info["urls"]:
            get(url, info[before])
        documents.append((name, expected_path, current, target, backup))
    for name, checksum in plan["assets"].items():
        require(re.fullmatch(r"[a-z0-9-]+-[0-9a-f]{64}\.(js|css)", name) and checksum in name, "Unexpected asset name")
        data = (RELEASE / name).read_bytes()
        require(sha(data) == checksum, f"Asset mismatch: {name}")
        path = WEB / NS.split("/")[-2] / name
        require(not path.exists() or path.read_bytes() == data, f"Asset conflict: {name}")
        if action == "apply":
            if not path.exists():
                create(path, data, 0o644)
            get(NS + name, checksum)
    if action == "check":
        print(json.dumps({"status": "ready", "available_mib": available // 1024, "assets": len(plan["assets"])}))
        return
    require(rollback or not record_path.exists(), "Release has already been applied")
    if not rollback:
        for _, _, original, _, backup in documents:
            create(backup, original, 0o600)
        create(record_path, json.dumps({"backups": {name: str(backup) for name, _, _, _, backup in documents}}).encode(), 0o600)
    changed = []
    try:
        for name, entry, original, target, _ in documents:
            require(entry.read_bytes() == original, f"Entry changed before switch: {name}")
            replace(entry, target)
            changed.append((entry, original, target))
        for name, _, _, target, _ in documents:
            for url in plan["documents"][name]["urls"]:
                get(url, sha(target))
        health()
        require(runtime() == state, "A service restarted during publication")
    except BaseException:
        for entry, original, target in reversed(changed):
            if entry.read_bytes() == target:
                replace(entry, original)
        raise
    print(json.dumps({"status": "rolled_back" if rollback else "active",
                      "backups": [str(row[4]) for row in documents], "available_mib": available // 1024,
                      "services_restarted": False, "generation_requests": 0}))


if __name__ == "__main__":
    require(socket.gethostname() == "ser336289360532" and os.geteuid() == 0 and Path(__file__).resolve().parent == RELEASE, "Wrong host, user or release")
    require(len(sys.argv) == 3 and sys.argv[1] in ("check", "apply", "rollback") and re.fullmatch(r"[0-9a-f]{64}", sys.argv[2]), "Expected check/apply/rollback <manifest hash>")
    with (BASE / ".canvas-static.lock").open("rb") as lock:
        fcntl.flock(lock, fcntl.LOCK_EX | fcntl.LOCK_NB)
        switch(sys.argv[1], sys.argv[2])
