"""Install the small sync worker without rebuilding or restarting applications."""

from datetime import datetime, timezone
import hashlib
import json
import os
from pathlib import Path
import socket
import subprocess
import sys


RELEASE = Path("/var/lib/us2-core-ingress/video-sync-agent-20261211-r1")
OPS = Path("/opt/us-whitelist/ops/model-success-rates")
EXPECTED_DISCOVERY = "9674718835d401647b85b4d826d8776b91054fcefd3fd0541880c7e144cd386f"
FILES = {
    "video_sync_agent.py": OPS / "video_sync_agent.py",
    "discover_video_models.py": OPS / "discover_video_models.py",
    "video-sync-agent.service": Path("/etc/systemd/system/video-sync-agent.service"),
    "video-sync-agent.timer": Path("/etc/systemd/system/video-sync-agent.timer"),
    "video-sync-agent.json": Path("/etc/video-sync-agent.json"),
}


def sha(data):
    return hashlib.sha256(data).hexdigest()


def command(*args):
    return subprocess.check_output(args, timeout=30, text=True)


def replace(path, content, expected):
    current = path.read_bytes() if path.exists() else None
    if current != expected:
        raise RuntimeError("Concurrent file change: " + str(path))
    temp = path.with_name("." + path.name + ".sync-agent.tmp")
    with temp.open("xb") as handle:
        os.fchmod(handle.fileno(), 0o600 if path.suffix == ".json" else 0o644)
        handle.write(content)
        handle.flush()
        os.fsync(handle.fileno())
    os.replace(temp, path)


def main():
    if socket.gethostname() != "ser336289360532" or os.geteuid() != 0:
        raise SystemExit("Wrong host or user")
    if Path(__file__).resolve().parent != RELEASE:
        raise SystemExit("Wrong release path")
    action = sys.argv[1:] or ["check"]
    state_path = RELEASE / "install.json"
    if action == ["rollback"]:
        state = json.loads(state_path.read_text())
        for name, target in FILES.items():
            if not target.exists() or sha(target.read_bytes()) != state[name]["after"]:
                raise RuntimeError("Rollback stopped at concurrent change: " + str(target))
            if state[name]["backup"] is not None:
                Path(state[name]["backup"]).read_bytes()
        command("systemctl", "disable", "--now", "video-sync-agent.timer")
        command("systemctl", "stop", "video-sync-agent.service")
        names = ["discover_video_models.py"] + [name for name in FILES if name != "discover_video_models.py"]
        for name in names:
            target = FILES[name]
            entry = state[name]
            if not target.exists() or sha(target.read_bytes()) != entry["after"]:
                raise RuntimeError("Rollback stopped at concurrent change: " + str(target))
            if entry["backup"] is None:
                if name == "video_sync_agent.py" and sha(FILES["discover_video_models.py"].read_bytes()) != EXPECTED_DISCOVERY:
                    raise RuntimeError("Discovery changed; keep its worker dependency")
                target.unlink()
            else:
                replace(target, Path(entry["backup"]).read_bytes(), target.read_bytes())
        command("systemctl", "daemon-reload")
        print(json.dumps({"status": "rolled_back", "application_restarts": 0,
                          "metadata": "Use CAS journal rollback for any published metadata."}))
        return
    if action == ["refresh"]:
        state = json.loads(state_path.read_text())
        for name, target in FILES.items():
            if sha(target.read_bytes()) != state[name]["after"]:
                raise RuntimeError("Concurrent file change: " + str(target))
            content = (RELEASE / name).read_bytes()
            if name.endswith(".py"):
                compile(content, name, "exec")
        for name, target in FILES.items():
            before = target.read_bytes()
            content = (RELEASE / name).read_bytes()
            if content != before:
                replace(target, content, before)
                state[name]["after"] = sha(content)
                state_path.write_text(json.dumps(state), encoding="utf-8")
        command("systemctl", "daemon-reload")
        print(json.dumps({"status": "refreshed", "application_restarts": 0}))
        return
    if action not in (["check"], ["apply"]):
        raise SystemExit("Expected check, apply, or rollback")
    current = FILES["discover_video_models.py"].read_bytes()
    if sha(current) != EXPECTED_DISCOVERY:
        raise RuntimeError("Discovery changed since inspection; rebase before publication")
    for name in FILES:
        data = (RELEASE / name).read_bytes()
        if name.endswith(".py"):
            compile(data, name, "exec")
        if name.endswith(".json"):
            json.loads(data)
    if action == ["check"]:
        print(json.dumps({"status": "checked", "discovery": sha(current)}))
        return
    if state_path.exists():
        raise RuntimeError("Release already applied")
    available = next(int(line.split()[1]) for line in Path("/proc/meminfo").read_text().splitlines()
                     if line.startswith("MemAvailable:"))
    if available < 350 * 1024:
        raise RuntimeError("Insufficient memory")
    state = {}
    tag = datetime.now(timezone.utc).strftime("%Y%m%dT%H%M%SZ")
    for name, target in FILES.items():
        before = target.read_bytes() if target.exists() else None
        if name != "discover_video_models.py" and before is not None:
            raise RuntimeError("Unexpected preexisting target: " + str(target))
        backup = str(target) + ".before-sync-agent-" + tag if before is not None else None
        if backup:
            with Path(backup).open("xb") as handle:
                os.fchmod(handle.fileno(), 0o600)
                handle.write(before)
        state[name] = {"backup": backup, "after": sha((RELEASE / name).read_bytes())}
    state_path.write_text(json.dumps(state), encoding="utf-8")
    os.chmod(state_path, 0o600)
    # Worker first, discovery hook second; no import can observe a missing module.
    for name, target in FILES.items():
        before = Path(state[name]["backup"]).read_bytes() if state[name]["backup"] else None
        replace(target, (RELEASE / name).read_bytes(), before)
    Path("/var/lib/video-sync-agent").mkdir(mode=0o700, exist_ok=True)
    command("systemctl", "daemon-reload")
    print(json.dumps({"status": "installed_timer_not_started", "backups": state,
                      "available_mib": available // 1024, "application_restarts": 0}))


if __name__ == "__main__":
    main()
