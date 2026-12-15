"""Publish hashed Studio static assets and switch only the canvas HTML entry."""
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

NAME = "studio-image-single-call-20261201-r1"
BASE = Path("/var/lib/us2-core-ingress")
RELEASE = BASE / NAME
WEB = BASE / "ui-20261124-r1/studio-history-source-20261124-r1/video-canvas"
DIST = "history-source-dist-20261124-r1"
NS = f"/video-canvas/{DIST}/"
ROUTE = Path("/srv/us2-core-cutover-v1/candidate-release-ad999d9f0aef444e/routes/workbench.inc")
HOST = "api.yisama.asia"
DOCS = {
    "canvas": (WEB / "index.html", ("/video-canvas/canvas", "/video-canvas/canvas/video-frame-smoke", "/video-canvas/assets", "/video-canvas/image")),
}


def require(ok, why):
    if not ok:
        raise RuntimeError(why)


def sha(data):
    return hashlib.sha256(data).hexdigest()


def run(*args, timeout=8):
    return subprocess.check_output(args, timeout=timeout)


def get(path, checksum=None, cache=None, status=200):
    raw = run("curl", "--noproxy", "*", "--resolve", f"{HOST}:443:127.0.0.1",
              "--compressed", "-sS", "--max-time", "6", "-D", "-", f"https://{HOST}{path}")
    head, data = raw.split(b"\r\n\r\n", 1)
    first, *headers = head.decode("latin-1").splitlines()
    fields = {key.lower(): value.strip() for key, value in (line.split(":", 1) for line in headers)}
    require(int(first.split()[1]) == status, f"Wrong status for {path}: {first}")
    require(checksum is None or sha(data) == checksum, f"Wrong bytes for {path}")
    require(cache is None or cache in fields.get("cache-control", ""), f"Wrong cache policy for {path}")
    return data


def runtime():
    nginx = run("systemctl", "show", "us2-core-ingress.service", "-p", "ActiveState", "-p", "MainPID", "-p", "NRestarts")
    api = run("docker", "inspect", "--format", "{{.Id}} {{.State.Status}} {{.State.Pid}} {{.RestartCount}}", "us2-candidate-newapi-v1")
    require(b"ActiveState=active" in nginx and b" running " in api, "Ingress or API is not running")
    return nginx, api


def health():
    require(get("/nginx-health").strip() == b"healthy", "Ingress health check failed")
    require(json.loads(get("/api/status"))["success"] is True, "API status check failed")
    get("/api/video-studio/context", status=401)


def create(path, data, mode):
    with path.open("xb") as stream:
        os.fchmod(stream.fileno(), mode)
        stream.write(data)
        stream.flush()
        os.fsync(stream.fileno())


def replace(path, data):
    info = path.stat()
    with tempfile.NamedTemporaryFile(dir=path.parent, prefix=".studio-prompt-tools-", delete=False) as stream:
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
    require(sha(raw) == fingerprint, "Manifest checksum mismatch")
    plan = json.loads(raw)
    require(plan["release"] == NAME and plan["ns"] == NS and sha(ROUTE.read_bytes()) == plan["route"], "Unexpected release, namespace or ingress route")
    require((WEB / DIST).resolve(strict=True) == WEB / DIST, "Canvas asset directory changed")
    available = int(re.search(r"(?m)^MemAvailable:\s+(\d+)", Path("/proc/meminfo").read_text())[1])
    rollback = action == "rollback"
    require(rollback or available >= 350 * 1024, "Insufficient available memory")
    before, after = ("after", "before") if rollback else ("before", "after")
    state = runtime()
    health()
    workbench_urls = ("/video-canvas/video?v=2", "/video-canvas/workbench/")
    for url in workbench_urls:
        get(url, plan["workbench"], cache="no-store")
    documents = []
    for name, (entry, urls) in DOCS.items():
        require(entry.resolve(strict=True) == entry and entry.stat().st_nlink == 1, f"Unexpected path: {entry}")
        backup = entry.with_name("index.html.before-studio-image-single-call-20261201-r1-20261201T062018Z")
        record = plan["docs"][name]
        original = entry.read_bytes()
        target = (backup if rollback else RELEASE / f"{name}.html").read_bytes()
        require(sha(original) == record[before] and sha(target) == record[after], f"Entry baseline mismatch: {name}")
        require(rollback or not backup.exists(), f"Backup already exists: {backup}")
        for url in urls:
            get(url, record[before], cache="no-store")
        documents.append((entry, original, target, backup, urls))
    for path, checksum in plan["baselineAssets"].items():
        require(re.fullmatch(re.escape(NS) + r"[a-z0-9-]+-[0-9a-f]{64}\.(?:js|css)", path), "Unexpected baseline asset")
        get(path, checksum, cache="immutable")
    if not rollback:
        assets = []
        for name, checksum in plan["assets"].items():
            require(re.fullmatch(r"[a-z0-9-]+-[0-9a-f]{64}\.(?:js|css)", name) and name.split(".")[0].endswith(checksum), "Unexpected staged asset")
            content = (RELEASE / name).read_bytes()
            path = WEB / DIST / name
            require(sha(content) == checksum and (not path.exists() or path.read_bytes() == content), f"Staging checksum conflict: {name}")
            assets.append((path, content, checksum))
        if action == "check":
            print(json.dumps({"status": "ready", "assets": len(assets), "available_mib": available // 1024}))
            return
        for path, data, checksum in assets:
            if not path.exists():
                create(path, data, 0o644)
            get(NS + path.name, checksum, cache="immutable")
        for _, original, _, backup, _ in documents:
            create(backup, original, 0o600)
            require(backup.read_bytes() == original, "Rollback backup verification failed")
    changed = []
    try:
        for entry, original, target, _, _ in documents:
            require(entry.read_bytes() == original, f"Concurrent edit: {entry}")
            replace(entry, target)
            changed.append((entry, original, target))
        for _, _, target, _, urls in documents:
            for url in urls:
                get(url, sha(target), cache="no-store")
        health()
        for url in workbench_urls:
            get(url, plan["workbench"], cache="no-store")
        require(runtime() == state, "Ingress or API restarted during switch")
    except BaseException:
        for entry, original, target in reversed(changed):
            if entry.read_bytes() == target:
                replace(entry, original)
        raise
    print(json.dumps({
        "status": "rolled back" if rollback else "active", "docs": {name: hashes[after] for name, hashes in plan["docs"].items()},
        "backups": [str(row[3]) for row in documents], "available_mib": available // 1024, "services_restarted": False,
    }))


if __name__ == "__main__":
    require(socket.gethostname() == "ser177572288603" and os.geteuid() == 0 and Path(__file__).resolve().parent == RELEASE,
            "Wrong host, user or release directory")
    require(len(sys.argv) == 3 and sys.argv[1] in ("check", "apply", "rollback") and re.fullmatch(r"[0-9a-f]{64}", sys.argv[2]),
            "Expected check/apply/rollback <manifest hash>")
    with (BASE / ".canvas-static.lock").open("rb") as lock:
        fcntl.flock(lock, fcntl.LOCK_EX | fcntl.LOCK_NB)
        switch(sys.argv[1], sys.argv[2])
