"""Publish one locally tested binary after draining requests, with exact guards."""
from pathlib import Path
from datetime import datetime, timezone
import fcntl
import hashlib
import json
import os
import shutil
import socket
import subprocess
import sys
import time
from urllib.request import build_opener, ProxyHandler

ROOT = Path("/srv/us2-core-cutover-v1/candidate-release-ad999d9f0aef444e")
RELEASE = Path("/var/lib/us2-core-ingress/studio-processing-fix-20261210-r1")
BINARY = ROOT / "bin/new-api"
COMPOSE = ROOT / "compose.runtime.prepared.json"
CONTAINER = "us2-candidate-newapi-v1"
BASELINE = "40d857e1767e20fbf25f78caadcb195cde20b21f89677be5ac82a950e24e4f27"
INGRESS = Path("/srv/us2-core-cutover-v1/ingress/http/nginx.production-ui-20261124-r1.conf")
NGINX = [str(ROOT / "bin/nginx"), "-p", "/var/lib/us2-core-ingress/run/", "-c", str(INGRESS)]
GATE = '\n        # Temporary studio-processing publication drain.\n        if ($uri != "/api/status") { return 503; }\n'
ENV = dict(os.environ, CANDIDATE_RUN_ROOT="/run/candidate",
           CANDIDATE_STATE_ROOT="/srv/us2-core-cutover-v1/config-parity-v1/sub-settings/runtime-v1/state")
OPENER = build_opener(ProxyHandler({}))


def sha(path):
    digest = hashlib.sha256()
    with path.open("rb") as stream:
        for data in iter(lambda: stream.read(1024 * 1024), b""):
            digest.update(data)
    return digest.hexdigest()


def run(*args, timeout=30, env=None):
    return subprocess.check_output(args, text=True, timeout=timeout, env=env)


def inspect():
    return json.loads(run("docker", "inspect", CONTAINER))[0]


def containers():
    return dict(line.split(" ", 1) for line in run("docker", "ps", "--no-trunc", "--format", "{{.Names}} {{.ID}}").splitlines())


def pending():
    sql = """BEGIN READ ONLY;
    SELECT json_build_object(
      'studio',(SELECT count(*) FROM studio_jobs WHERE status IN ('queued','running','submitted')),
      'native',(SELECT count(*) FROM tasks WHERE status NOT IN ('SUCCESS','FAILURE')));
    ROLLBACK;"""
    return json.loads(run("docker", "exec", "-u", "postgres", "us2-core-postgres-v1",
                          "psql", "-XqAt", "-v", "ON_ERROR_STOP=1", "-d", "newapi", "-c", sql))


def health():
    with OPENER.open("http://127.0.0.1:32794/api/status", timeout=8) as response:
        assert json.load(response)["success"] is True


def replace(source):
    temporary = BINARY.with_name("new-api.studio-processing-next")
    assert not temporary.exists(), "Stale publication file; inspect before retrying"
    with temporary.open("xb") as output, source.open("rb") as incoming:
        shutil.copyfileobj(incoming, output)
        output.flush()
        os.fsync(output.fileno())
    temporary.chmod(0o755)
    os.replace(temporary, BINARY)


def recreate():
    run("docker", "compose", "--profile", "final-approved", "-f", str(COMPOSE),
        "-p", "us2-candidate-apps-v1", "up", "-d", "--no-deps",
        "--force-recreate", "--no-build", "--pull", "never", "newapi", timeout=100, env=ENV)
    for _ in range(40):
        try:
            health()
            return
        except (OSError, ValueError, AssertionError):
            time.sleep(1)
    raise RuntimeError("API health did not recover")


def main():
    assert socket.gethostname() == "ser336289360532" and os.geteuid() == 0
    assert Path(__file__).resolve().parent == RELEASE
    action, desired = sys.argv[1:]
    assert action in ("check", "apply", "rollback") and len(desired) == 64
    assert sha(RELEASE / "new-api.build") == desired
    state_file = RELEASE / "backend-state.json"
    rollback = action == "rollback"
    state = json.loads(state_file.read_text()) if rollback else None
    expected = desired if rollback else BASELINE
    target = BASELINE if rollback else desired
    source = Path(state["backup"]) if rollback else RELEASE / "new-api.build"
    assert sha(source) == target and sha(BINARY) == expected, "Production or artifact changed"
    original = inspect()
    assert original["State"]["Running"]
    assert run("docker", "exec", CONTAINER, "sha256sum", "/new-api").split()[0] == expected
    available = int(next(line.split()[1] for line in Path("/proc/meminfo").read_text().splitlines()
                         if line.startswith("MemAvailable:"))) // 1024
    assert available >= 1500 and shutil.disk_usage(ROOT).free > 1024**3
    assert pending() == {"studio": 0, "native": 0}, "Active generation; publication stopped"
    health()
    # Validate the existing service definition without printing credentials.
    config = json.loads(run("docker", "compose", "--profile", "final-approved",
                            "-f", str(COMPOSE), "-p", "us2-candidate-apps-v1",
                            "config", "--format", "json", env=ENV))
    assert config["services"]["newapi"]["container_name"] == CONTAINER
    if action == "check":
        print(json.dumps({"status": "ready", "available_mib": available, "pending": pending()}))
        return
    assert rollback or not state_file.exists(), "Already published; inspect current state"
    before_containers = containers()
    original_ingress = INGRESS.read_text()
    anchor = "        server_name api.yisama.asia;"
    assert original_ingress.count(anchor) == 1 and GATE not in original_ingress
    if not rollback:
        stamp = datetime.now(timezone.utc).strftime("%Y%m%dT%H%M%SZ")
        backup = RELEASE / ("new-api.before-" + stamp)
        shutil.copy2(BINARY, backup)
        backup.chmod(0o700)
        shutil.copy2(INGRESS, RELEASE / "nginx.before.conf")
        state = {"backup": str(backup), "before": BASELINE, "after": desired,
                 "compose_sha256": sha(COMPOSE), "containers": before_containers}
        state_file.write_text(json.dumps(state, indent=2), encoding="utf-8")
        state_file.chmod(0o600)
    assert sha(COMPOSE) == state["compose_sha256"]
    INGRESS.write_text(original_ingress.replace(anchor, anchor + GATE), encoding="utf-8")
    switched = False
    stopped = False
    try:
        run(*NGINX, "-t")
        run(*NGINX, "-s", "reload")
        for _ in range(90):
            active = 0
            for family in ("tcp", "tcp6"):
                for line in Path(f"/proc/{original['State']['Pid']}/net/{family}").read_text().splitlines()[1:]:
                    fields = line.split()
                    active += fields[1].endswith(":0BB8") and fields[3] == "01"
            if active == 0 and pending() == {"studio": 0, "native": 0}:
                break
            time.sleep(2)
        else:
            raise RuntimeError("Requests did not drain; production unchanged")
        assert sha(BINARY) == expected and inspect()["Id"] == original["Id"]
        run("docker", "stop", "-t", "60", CONTAINER, timeout=90)
        stopped = True
        assert inspect()["State"]["ExitCode"] != 137, "Unclean shutdown; inspect before switching"
        replace(source)
        switched = True
        recreate()
        assert run("docker", "exec", CONTAINER, "sha256sum", "/new-api").split()[0] == target
    except BaseException:
        if switched:
            restore = RELEASE / "new-api.build" if rollback else Path(state["backup"])
            replace(restore)
            recreate()
        elif stopped:
            run("docker", "start", CONTAINER)
        raise
    finally:
        current = INGRESS.read_text()
        if GATE in current:
            INGRESS.write_text(current.replace(GATE, "", 1), encoding="utf-8")
            run(*NGINX, "-t")
            run(*NGINX, "-s", "reload")
    now = containers()
    assert all(now.get(name) == cid for name, cid in before_containers.items() if name != CONTAINER)
    assert sha(COMPOSE) == state["compose_sha256"]
    health()
    state["result"] = action
    state["active_sha256"] = target
    state_file.write_text(json.dumps(state, indent=2), encoding="utf-8")
    print(json.dumps({"status": action, "sha256": target, "available_mib": available,
                      "restarted_service": CONTAINER, "backup": state["backup"],
                      "other_containers_unchanged": True, "generation_requests": 0}))


if __name__ == "__main__":
    with open("/run/lock/newapi-publish.lock", "a") as lock:
        fcntl.flock(lock, fcntl.LOCK_EX | fcntl.LOCK_NB)
        main()
