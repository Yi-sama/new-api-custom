"""Raise existing Studio budgets without changing queue concurrency."""
from pathlib import Path
from datetime import datetime, timezone
import fcntl
import hashlib
import importlib.util
import json
import os
import shutil
import socket
import sys
import time

RELEASE = Path("/var/lib/us2-core-ingress/studio-processing-fix-20261210-r1")
spec = importlib.util.spec_from_file_location("publish", RELEASE / "publish_backend.py")
pub = importlib.util.module_from_spec(spec)
spec.loader.exec_module(pub)
BEFORE = "08df3667e725fff37becf674c67438694aae37d11e5b38b5e41ed5b3abdb6f10"
BINARY = "2d0c241fbfb4ecb6bd528ee410a010f9d5b30dcf58dca6cc220eb899ebf852f7"
STATE = RELEASE / "memory-state.json"


def save(path, data):
    temporary = path.with_name(path.name + ".memory-next")
    with temporary.open("xb") as stream:
        os.chmod(temporary, 0o600)
        stream.write(data)
        stream.flush()
        os.fsync(stream.fileno())
    os.replace(temporary, path)


def desired():
    assert pub.sha(pub.COMPOSE) == BEFORE, "Compose changed; inspect first"
    config = json.loads(pub.COMPOSE.read_text())
    service = config["services"]["newapi"]
    assert service["mem_limit"] == service["memswap_limit"] == "2g"
    assert service["environment"]["GOMEMLIMIT"] == "900MiB"
    assert "MAX_FILE_DOWNLOAD_MB" not in service["environment"]
    service["mem_limit"] = service["memswap_limit"] = "3g"
    service["environment"]["GOMEMLIMIT"] = "1536MiB"
    service["environment"]["MAX_FILE_DOWNLOAD_MB"] = "128"
    return (json.dumps(config, indent=2) + "\n").encode()


def verify():
    current = pub.inspect()
    env = dict(value.split("=", 1) for value in current["Config"]["Env"])
    assert current["HostConfig"]["Memory"] == 3 * 1024**3
    assert current["HostConfig"]["MemorySwap"] == 3 * 1024**3
    assert env["GOMEMLIMIT"] == "1536MiB"
    assert env["MAX_FILE_DOWNLOAD_MB"] == "128"
    assert env["VIDEO_STUDIO_IMAGE_CONCURRENCY"] == "auto"
    assert pub.sha(pub.BINARY) == BINARY
    assert pub.run("docker", "exec", pub.CONTAINER, "sha256sum", "/new-api").split()[0] == BINARY
    pub.health()


def main():
    assert socket.gethostname() == "ser336289360532" and os.geteuid() == 0
    action = sys.argv[1]
    assert action in ("check", "apply", "rollback")
    assert pub.sha(pub.BINARY) == BINARY
    original = pub.inspect()
    assert original["State"]["Running"]
    available = int(next(line.split()[1] for line in Path("/proc/meminfo").read_text().splitlines()
                         if line.startswith("MemAvailable:"))) // 1024
    assert available >= 3500, "Insufficient host headroom"
    assert pub.pending() == {"studio": 0, "native": 0}, "Active jobs; leave unchanged"
    pub.health()
    rollback = action == "rollback"
    state = json.loads(STATE.read_text()) if rollback else None
    if rollback:
        assert pub.sha(pub.COMPOSE) == state["after"]
        payload = Path(state["backup"]).read_bytes()
        assert hashlib.sha256(payload).hexdigest() == BEFORE
    else:
        payload = desired()
        assert not STATE.exists(), "Already applied; inspect first"
    if action == "check":
        print(json.dumps({"ready": True, "available_mib": available, "pending": pub.pending(),
                          "memory_gib": 3, "go_target_mib": 1536, "media_limit_mib": 128}))
        return
    before = pub.containers()
    old = pub.COMPOSE.read_bytes()
    ingress = pub.INGRESS.read_bytes()
    text = ingress.decode()
    anchor = "        server_name api.yisama.asia;"
    assert text.count(anchor) == 1 and pub.GATE not in text
    stamp = datetime.now(timezone.utc).strftime("%Y%m%dT%H%M%SZ")
    backup = pub.COMPOSE.with_name(pub.COMPOSE.name + ".before-memory-" + stamp)
    shutil.copy2(pub.COMPOSE, backup)
    backup.chmod(0o600)
    ingress_backup = pub.INGRESS.with_name(pub.INGRESS.name + ".before-memory-" + stamp)
    shutil.copy2(pub.INGRESS, ingress_backup)
    if not rollback:
        state = {"before": BEFORE, "after": hashlib.sha256(payload).hexdigest(),
                 "backup": str(backup), "ingress_backup": str(ingress_backup),
                 "binary": BINARY, "containers": before}
    changed = False
    stopped = False
    try:
        save(pub.INGRESS, text.replace(anchor, anchor + pub.GATE).encode())
        pub.run(*pub.NGINX, "-t")
        pub.run(*pub.NGINX, "-s", "reload")
        for _ in range(90):
            active = 0
            for family in ("tcp", "tcp6"):
                path = Path(f"/proc/{original['State']['Pid']}/net/{family}")
                for line in path.read_text().splitlines()[1:]:
                    fields = line.split()
                    active += fields[1].endswith(":0BB8") and fields[3] == "01"
            if active == 0 and pub.pending() == {"studio": 0, "native": 0}:
                break
            time.sleep(2)
        else:
            raise RuntimeError("Requests did not drain; configuration unchanged")
        assert pub.inspect()["Id"] == original["Id"] and pub.COMPOSE.read_bytes() == old
        save(pub.COMPOSE, payload)
        changed = True
        resolved = json.loads(pub.run("docker", "compose", "--profile", "final-approved",
                                     "-f", str(pub.COMPOSE), "config", "--format", "json", env=pub.ENV))
        assert resolved["services"]["newapi"]["container_name"] == pub.CONTAINER
        pub.run("docker", "stop", "-t", "60", pub.CONTAINER, timeout=90)
        stopped = True
        assert pub.inspect()["State"]["ExitCode"] != 137, "Unclean shutdown"
        pub.recreate()
        if not rollback:
            verify()
    except BaseException:
        if changed:
            save(pub.COMPOSE, old)
            if stopped:
                pub.recreate()
        raise
    finally:
        if pub.GATE.encode() in pub.INGRESS.read_bytes():
            save(pub.INGRESS, ingress)
            pub.run(*pub.NGINX, "-t")
            pub.run(*pub.NGINX, "-s", "reload")
    after = pub.containers()
    assert all(after.get(name) == cid for name, cid in before.items() if name != pub.CONTAINER)
    pub.health()
    state["result"] = action
    save(STATE, (json.dumps(state, indent=2) + "\n").encode())
    print(json.dumps({"result": action, "backup": str(backup), "pending": pub.pending(),
                      "other_containers_unchanged": True, "binary_unchanged": True}))


if __name__ == "__main__":
    with open("/run/lock/newapi-publish.lock", "a") as lock:
        fcntl.flock(lock, fcntl.LOCK_EX | fcntl.LOCK_NB)
        main()
