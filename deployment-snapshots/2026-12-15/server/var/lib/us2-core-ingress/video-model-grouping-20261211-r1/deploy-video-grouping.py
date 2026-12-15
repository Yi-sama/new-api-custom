import fcntl
import hashlib
import json
import os
from pathlib import Path
import socket
import subprocess
import sys
from datetime import datetime, timezone

BASE = Path("/var/lib/us2-core-ingress")
RELEASE = BASE / "video-model-grouping-20261211-r1"
WEB = BASE / "ui-20261124-r1/studio-history-source-20261124-r1/video-canvas"
ASSETS = WEB / "history-source-dist-20261124-r1"
ENTRY = WEB / "workbench/index.html"
NS = "/video-canvas/history-source-dist-20261124-r1/"
OLD_ENTRY = "studio-video-plaza-entry-3d3ecc95cb91ec6579ea289e53c9d0842182514f89b1380986561b62549fec3c.js"
OLD_MODULE = "studio-video-plaza-f3cd6dc12656ebf862bf39ac4055d55cb690dcb8dde8ba7afa64072159e631d0.js"


def require(value, message):
    if not value:
        raise RuntimeError(message)


def sha(data):
    return hashlib.sha256(data).hexdigest()


def write_new(path, data, mode=0o644):
    with path.open("xb") as stream:
        os.fchmod(stream.fileno(), mode)
        stream.write(data)


def fetch(url):
    return subprocess.check_output([
        "curl", "--noproxy", "*", "--resolve", "api.yisama.asia:443:127.0.0.1",
        "-fsS", "--compressed", "--max-time", "15", "https://api.yisama.asia" + url
    ], timeout=20)


def runtime():
    return subprocess.check_output([
        "docker", "inspect", "--format",
        "{{.Id}} {{.State.Status}} {{.State.Pid}} {{.RestartCount}}", "us2-candidate-newapi-v1"
    ], timeout=15)


def switch(expected, target):
    require(ENTRY.read_bytes() == expected, "Concurrent HTML modification; stop")
    temp = ENTRY.with_name(".index.video-grouping.tmp")
    write_new(temp, target)
    os.chown(temp, ENTRY.stat().st_uid, ENTRY.stat().st_gid)
    os.chmod(temp, ENTRY.stat().st_mode & 0o777)
    os.replace(temp, ENTRY)


def main():
    require(socket.gethostname() == "ser336289360532" and os.geteuid() == 0, "Wrong server/user")
    require(Path(__file__).resolve().parent == RELEASE, "Wrong release directory")
    state_path = RELEASE / "state.json"
    if sys.argv[1:] == ["rollback"]:
        state = json.loads(state_path.read_text(encoding="utf-8"))
        current = ENTRY.read_bytes()
        require(sha(current) == state["after"], "HTML changed after release; stop")
        switch(current, Path(state["backup"]).read_bytes())
        require(fetch("/video-canvas/workbench/") == ENTRY.read_bytes(), "Rollback serving mismatch")
        print("Rolled back HTML entry; no services restarted")
        return
    require(not state_path.exists(), "Release already applied")
    available = next(int(line.split()[1]) for line in Path("/proc/meminfo").read_text().splitlines()
                     if line.startswith("MemAvailable:"))
    require(available > 350 * 1024, "Insufficient available memory")
    original = ENTRY.read_bytes()
    require(original.count(OLD_ENTRY.encode()) == 1, "Unexpected current entry")
    entry_source = (ASSETS / OLD_ENTRY).read_bytes()
    require(sha(entry_source) in OLD_ENTRY, "Old entry hash mismatch")
    require(entry_source.count(OLD_MODULE.encode()) == 1, "Unexpected module imports")
    module = (RELEASE / "video-plaza.mjs").read_bytes()
    module.decode("utf-8", errors="strict")
    module_name = "studio-video-plaza-" + sha(module) + ".js"
    new_entry = entry_source.replace(OLD_MODULE.encode(), module_name.encode())
    entry_name = "studio-video-plaza-entry-" + sha(new_entry) + ".js"
    target = original.replace(OLD_ENTRY.encode(), entry_name.encode())
    require(fetch("/video-canvas/workbench/") == original, "Current served HTML mismatch")
    before = runtime()
    require(b" running " in before, "API not running")
    for name, content in [(module_name, module), (entry_name, new_entry)]:
        path = ASSETS / name
        if path.exists():
            require(path.read_bytes() == content, "Asset conflict")
        else:
            write_new(path, content)
        require(fetch(NS + name) == content, "Published asset mismatch")
    stamp = datetime.now(timezone.utc).strftime("%Y%m%dT%H%M%SZ")
    backup = ENTRY.with_name("index.html.before-video-grouping-" + stamp)
    write_new(backup, original, 0o600)
    state = {"backup": str(backup), "before": sha(original), "after": sha(target),
             "module": module_name, "entry": entry_name}
    write_new(state_path, json.dumps(state).encode(), 0o600)
    switch(original, target)
    try:
        require(fetch("/video-canvas/workbench/") == target, "Published HTML mismatch")
        require(json.loads(fetch("/api/status"))["success"], "API health failed")
        require(fetch("/nginx-health").strip() == b"healthy", "Ingress health failed")
        require(runtime() == before, "API process changed during publication")
    except BaseException:
        switch(target, original)
        raise
    print(json.dumps({**state, "available_mib": available // 1024, "services_restarted": False}))


if __name__ == "__main__":
    with (BASE / ".canvas-static.lock").open("rb") as lock:
        fcntl.flock(lock, fcntl.LOCK_EX | fcntl.LOCK_NB)
        main()
