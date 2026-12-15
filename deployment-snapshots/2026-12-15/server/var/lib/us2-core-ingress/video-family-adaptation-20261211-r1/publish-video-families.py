from pathlib import Path
import fcntl
import hashlib
import json
import os
import socket
import subprocess
import sys
from datetime import datetime, timezone

BASE = Path("/var/lib/us2-core-ingress")
RELEASE = BASE / "video-family-adaptation-20261211-r1"
WEB = BASE / "ui-20261124-r1/studio-history-source-20261124-r1/video-canvas"
ASSETS = WEB / "history-source-dist-20261124-r1"
NS = "/video-canvas/history-source-dist-20261124-r1/"


def sha(content):
    return hashlib.sha256(content).hexdigest()


def require(condition, message):
    if not condition:
        raise RuntimeError(message)


def run(*args):
    return subprocess.check_output(args, timeout=20)


def get(url):
    return run("curl", "--noproxy", "*", "--resolve", "api.yisama.asia:443:127.0.0.1",
               "-fsS", "--compressed", "--max-time", "15", "https://api.yisama.asia" + url)


def runtime():
    return (
        run("docker", "inspect", "--format", "{{.Id}} {{.State.Status}} {{.State.Pid}} {{.RestartCount}}",
            "us2-candidate-newapi-v1"),
        run("systemctl", "show", "us2-core-ingress.service", "-p", "MainPID", "-p", "ActiveState"),
    )


def health():
    require(get("/nginx-health").strip() == b"healthy", "Ingress health check failed")
    require(json.loads(get("/api/status"))["success"], "API health check failed")


def create(path, content, mode=0o644):
    with path.open("xb") as stream:
        os.fchmod(stream.fileno(), mode)
        stream.write(content)
        stream.flush()
        os.fsync(stream.fileno())


def replace(path, content, expected):
    require(path.read_bytes() == expected, "Concurrent entry modification: " + str(path))
    temp = path.with_name("." + path.name + ".video-family.tmp")
    create(temp, content, path.stat().st_mode & 0o777)
    os.chown(temp, path.stat().st_uid, path.stat().st_gid)
    os.replace(temp, path)


def main():
    require(socket.gethostname() == "ser336289360532" and os.geteuid() == 0, "Wrong host/user")
    require(Path(__file__).resolve().parent == RELEASE, "Wrong release path")
    plan = json.loads((RELEASE / "manifest.json").read_text(encoding="utf-8"))
    rollback = sys.argv[1:] == ["rollback"]
    require(rollback or sys.argv[1:] == ["apply"], "Expected apply or rollback")
    state_path = RELEASE / "state.json"
    state = json.loads(state_path.read_text()) if rollback else {}
    require(rollback or not state_path.exists(), "Already applied; inspect state first")
    available = next(int(line.split()[1]) for line in Path("/proc/meminfo").read_text().splitlines()
                     if line.startswith("MemAvailable:"))
    require(rollback or available > 350 * 1024, "Low available memory")
    before_runtime = runtime()
    require(b" running " in before_runtime[0] and b"ActiveState=active" in before_runtime[1],
            "Services not active")
    health()
    for name, expected in plan["original_assets"].items():
        require("/" not in name and sha((ASSETS / name).read_bytes()) == expected,
                "Original source changed: " + name)
    documents = []
    for name, record in plan["documents"].items():
        require(name in ("canvas", "workbench"), "Unexpected document")
        path = WEB / ("index.html" if name == "canvas" else "workbench/index.html")
        current = path.read_bytes()
        expected = record["after"] if rollback else record["before"]
        require(sha(current) == expected, "Entry changed: " + name)
        target = Path(state["backups"][name]).read_bytes() if rollback else (RELEASE / (name + ".html")).read_bytes()
        require(sha(target) == (record["before"] if rollback else record["after"]), "Target hash mismatch")
        require(get(record["url"]) == current, "Current serving mismatch: " + name)
        documents.append((name, path, current, target))
    if not rollback:
        for name, expected in plan["assets"].items():
            require("/" not in name and expected in name and name.endswith(".js"), "Invalid asset")
            content = (RELEASE / name).read_bytes()
            require(sha(content) == expected, "New asset hash mismatch")
            content.decode("utf-8", errors="strict")
            path = ASSETS / name
            if path.exists():
                require(path.read_bytes() == content, "Asset conflict")
            else:
                create(path, content)
            require(get(NS + name) == content, "Asset serving mismatch")
        stamp = datetime.now(timezone.utc).strftime("%Y%m%dT%H%M%SZ")
        state = {"backups": {}}
        for name, path, current, _ in documents:
            backup = path.with_name("index.html.before-video-families-" + stamp)
            create(backup, current, 0o600)
            state["backups"][name] = str(backup)
        create(state_path, json.dumps(state).encode(), 0o600)
    changed = []
    try:
        for name, path, current, target in documents:
            replace(path, target, current)
            changed.append((path, current, target))
        for name, path, _, target in documents:
            require(get(plan["documents"][name]["url"]) == target, "New HTML serving mismatch")
        health()
        require(runtime() == before_runtime, "Services changed during deployment")
    except BaseException:
        for path, original, target in reversed(changed):
            if path.read_bytes() == target:
                replace(path, original, target)
        raise
    print(json.dumps({"status": "rolled_back" if rollback else "active", "backups": state["backups"],
                      "available_mib": available // 1024, "services_restarted": False,
                      "paid_generations": 0}))


if __name__ == "__main__":
    with (BASE / ".canvas-static.lock").open("rb") as lock:
        fcntl.flock(lock, fcntl.LOCK_EX | fcntl.LOCK_NB)
        main()
