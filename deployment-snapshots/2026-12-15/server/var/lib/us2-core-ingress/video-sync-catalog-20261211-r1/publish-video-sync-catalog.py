"""Publish the capability bridge and plaza together without touching other sync scripts."""

from datetime import datetime, timezone
import fcntl
import hashlib
import json
import os
from pathlib import Path
import socket
import subprocess
import sys

RELEASE = Path("/var/lib/us2-core-ingress/video-sync-catalog-20261211-r1")
WORKER = Path("/opt/us-whitelist/ops/model-success-rates/video_sync_agent.py")
WEB = Path("/var/lib/us2-core-ingress/ui-20261124-r1/studio-history-source-20261124-r1/video-canvas")
HTML = WEB / "workbench/index.html"
ASSETS = WEB / "history-source-dist-20261124-r1"
INSTALL = Path("/var/lib/us2-core-ingress/video-sync-agent-20261211-r1/install.json")


def sha(data):
    return hashlib.sha256(data).hexdigest()


def require(value, message):
    if not value:
        raise RuntimeError(message)


def get(url):
    return subprocess.check_output([
        "curl", "--noproxy", "*", "--resolve", "api.yisama.asia:443:127.0.0.1",
        "-fsS", "--compressed", "--max-time", "15", "https://api.yisama.asia" + url,
    ], timeout=20)


def health():
    require(get("/nginx-health").strip() == b"healthy", "Ingress is unhealthy")
    require(json.loads(get("/api/status"))["success"], "API is unhealthy")


def create(path, data, mode=0o600):
    with path.open("xb") as f:
        os.fchmod(f.fileno(), mode)
        f.write(data)
        f.flush()
        os.fsync(f.fileno())


def replace(path, data, expected):
    require(path.read_bytes() == expected, "Concurrent change: " + str(path))
    temp = path.with_name("." + path.name + ".sync-catalog.tmp")
    create(temp, data, path.stat().st_mode & 0o777)
    os.chown(temp, path.stat().st_uid, path.stat().st_gid)
    os.replace(temp, path)


def main():
    require(socket.gethostname() == "ser336289360532" and os.geteuid() == 0, "Wrong host/user")
    require(Path(__file__).resolve().parent == RELEASE, "Wrong release")
    require(sys.argv[1:] in (["apply"], ["rollback"]), "Expected apply or rollback")
    rollback = sys.argv[1] == "rollback"
    plan = json.loads((RELEASE / "manifest.json").read_text())
    state_path = RELEASE / "state.json"
    state = json.loads(state_path.read_text()) if rollback else {}
    require(rollback or not state_path.exists(), "Already applied")
    health()
    memory = next(int(l.split()[1]) for l in Path("/proc/meminfo").read_text().splitlines()
                  if l.startswith("MemAvailable:"))
    require(memory > 350 * 1024, "Insufficient available memory")
    worker_before, html_before, install_before = WORKER.read_bytes(), HTML.read_bytes(), INSTALL.read_bytes()
    require(sha(worker_before) == plan["worker_after" if rollback else "worker_before"], "Worker changed")
    require(sha(html_before) == plan["after" if rollback else "before"], "Workbench changed")
    require(get("/video-canvas/workbench/") == html_before, "Serving a different workbench")
    install = json.loads(install_before)
    require(install["video_sync_agent.py"]["after"] == sha(worker_before), "Worker ownership changed")
    for name, digest in plan["originals"].items():
        require("/" not in name and sha((ASSETS / name).read_bytes()) == digest, "Original asset changed")
    if rollback:
        worker_after = Path(state["worker_backup"]).read_bytes()
        html_after = Path(state["html_backup"]).read_bytes()
        require(sha(worker_after) == plan["worker_before"], "Worker backup changed")
        require(sha(html_after) == plan["before"], "Workbench backup changed")
    else:
        worker_after, html_after = (RELEASE / "video_sync_agent.py").read_bytes(), (RELEASE / "workbench.html").read_bytes()
        require(sha(worker_after) == plan["worker_after"] and sha(html_after) == plan["after"], "Staging changed")
        compile(worker_after, str(WORKER), "exec")
        for name, digest in plan["assets"].items():
            data = (RELEASE / name).read_bytes()
            require("/" not in name and digest in name and sha(data) == digest, "Invalid asset")
            path = ASSETS / name
            if path.exists():
                require(path.read_bytes() == data, "Asset conflict")
            else:
                create(path, data, 0o644)
            require(get("/video-canvas/history-source-dist-20261124-r1/" + name) == data, "Asset serving mismatch")
        tag = datetime.now(timezone.utc).strftime("%Y%m%dT%H%M%SZ")
        state = {"worker_backup": str(WORKER) + ".before-sync-catalog-" + tag,
                 "html_backup": str(HTML) + ".before-sync-catalog-" + tag}
        create(Path(state["worker_backup"]), worker_before)
        create(Path(state["html_backup"]), html_before)
        create(RELEASE / "install.before.json", install_before)
        create(state_path, json.dumps(state).encode())
    install["video_sync_agent.py"]["after"] = sha(worker_after)
    install_after = json.dumps(install).encode()
    changed = []
    try:
        for path, before, after in [(WORKER, worker_before, worker_after),
                                    (INSTALL, install_before, install_after), (HTML, html_before, html_after)]:
            replace(path, after, before)
            changed.append((path, before, after))
        require(get("/video-canvas/workbench/") == html_after, "New workbench serving mismatch")
        health()
    except BaseException:
        for path, before, after in reversed(changed):
            if path.read_bytes() == after:
                replace(path, before, after)
        raise
    print(json.dumps({"status": "rolled_back" if rollback else "active", "available_mib": memory // 1024,
                      "application_restarts": 0, "backups": state}))


if __name__ == "__main__":
    with Path("/var/lib/us2-core-ingress/.canvas-static.lock").open("rb") as ui_lock, \
            Path("/var/lib/video-sync-agent/run.lock").open("a") as worker_lock:
        fcntl.flock(ui_lock, fcntl.LOCK_EX | fcntl.LOCK_NB)
        fcntl.flock(worker_lock, fcntl.LOCK_EX | fcntl.LOCK_NB)
        main()
