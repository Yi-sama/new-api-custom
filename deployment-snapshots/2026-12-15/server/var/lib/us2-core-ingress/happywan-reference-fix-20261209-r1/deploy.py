"""Deploy the tested Happywan multipart and explicit-rejection fix on US3."""
from datetime import datetime, timezone
from pathlib import Path
import hashlib
import json
import os
import shutil
import socket
import subprocess
import sys
import time
import urllib.error
import urllib.request

ROOT = Path("/srv/us2-core-cutover-v1/candidate-release-ad999d9f0aef444e")
RELEASE = Path("/var/lib/us2-core-ingress/happywan-reference-fix-20261209-r1")
BINARY = ROOT / "bin/new-api"
COMPOSE = ROOT / "compose.runtime.prepared.json"
CONTAINER = "us2-candidate-newapi-v1"
BEFORE = "f90b41e377912042c325ccff35cd59c975aa7c884f9a6d45ac259e66da8b1a9b"
AFTER = "acb2c045df62ec8275c3fd558b36c447024e60b0cd47653a6fa49648846bdbcb"
STATE = RELEASE / "deployment-state.json"
JOB = "studio_1898ddf0faf14c27bf168802f40c03d4"


def sha(path):
    digest = hashlib.sha256()
    with path.open("rb") as source:
        for chunk in iter(lambda: source.read(1024 * 1024), b""):
            digest.update(chunk)
    return digest.hexdigest()


def run(*args, timeout=45, env=None):
    return subprocess.check_output(args, text=True, timeout=timeout, env=env)


def sql(query):
    return run("docker", "exec", "-u", "postgres", "us2-core-postgres-v1",
               "psql", "-X", "-qAt", "-v", "ON_ERROR_STOP=1", "-d", "newapi",
               "-c", "BEGIN READ ONLY; SET LOCAL statement_timeout='8s'; " + query + "; ROLLBACK")


def endpoint(path, expected=200):
    try:
        with urllib.request.urlopen("http://127.0.0.1:32794" + path, timeout=8) as response:
            assert response.status == expected
            return response.read()
    except urllib.error.HTTPError as error:
        assert error.code == expected
        return b""


def replace(source):
    pending = BINARY.with_name("new-api.next-happywan")
    with pending.open("xb") as output, source.open("rb") as incoming:
        shutil.copyfileobj(incoming, output)
        output.flush()
        os.fsync(output.fileno())
    os.chmod(pending, 0o755)
    os.replace(pending, BINARY)


def restart(env):
    subprocess.run(["docker", "compose", "--profile", "final-approved",
                    "-f", str(COMPOSE), "-p", "us2-candidate-apps-v1",
                    "up", "-d", "--no-deps", "--force-recreate", "--no-build",
                    "--pull", "never", "newapi"], env=env, check=True, timeout=90)
    for _ in range(40):
        try:
            if json.loads(endpoint("/api/status")).get("success") is True:
                return
        except (OSError, ValueError, AssertionError):
            pass
        time.sleep(1)
    raise RuntimeError("API health did not recover; diagnose before further changes")


def main():
    assert socket.gethostname() == "ser336289360532" and os.geteuid() == 0
    action = sys.argv[1]
    assert action in ("check", "apply", "rollback")
    expected = AFTER if action == "rollback" else BEFORE
    assert sha(BINARY) == expected, "Live version changed; stop rather than overwrite"
    assert run("docker", "exec", CONTAINER, "sha256sum", "/new-api").split()[0] == expected
    available = int(next(line.split()[1] for line in Path("/proc/meminfo").read_text().splitlines()
                         if line.startswith("MemAvailable:"))) // 1024
    assert available > 1500 and shutil.disk_usage(ROOT).free > 1024**3
    assert sql("SELECT count(*) FROM studio_jobs WHERE status IN ('queued','running','submitted')").strip() == "0", "Active studio work; stop"
    assert sql("SELECT count(*) FROM tasks WHERE status NOT IN ('SUCCESS','FAILURE')").strip() == "0", "Active native tasks; stop"
    assert json.loads(endpoint("/api/status")).get("success") is True
    endpoint("/api/video-studio/context", 401)
    env = dict(os.environ, CANDIDATE_RUN_ROOT="/run/candidate",
               CANDIDATE_STATE_ROOT="/srv/us2-core-cutover-v1/config-parity-v1/sub-settings/runtime-v1/state")
    config = json.loads(run("docker", "compose", "--profile", "final-approved",
                           "-f", str(COMPOSE), "-p", "us2-candidate-apps-v1",
                           "config", "--format", "json", env=env))
    service = config["services"]["newapi"]
    assert service["container_name"] == CONTAINER
    assert any(m["target"] == "/new-api" and m["source"] == str(BINARY) for m in service["volumes"])
    if action != "rollback":
        assert sha(RELEASE / "new-api.build") == AFTER
    if action == "check":
        print(json.dumps({"status": "ready", "available_mib": available, "active_jobs": 0, "baseline": expected}))
        return
    if action == "apply":
        assert not STATE.exists()
        stamp = datetime.now(timezone.utc).strftime("%Y%m%dT%H%M%SZ")
        backup = BINARY.with_name("new-api.before-happywan-reference-" + stamp)
        compose_backup = COMPOSE.with_name(COMPOSE.name + ".before-happywan-reference-" + stamp)
        assert not backup.exists() and not compose_backup.exists()
        shutil.copy2(BINARY, backup)
        shutil.copy2(COMPOSE, compose_backup)
        os.chmod(compose_backup, 0o600)
        state = {"binary_backup": str(backup), "compose_backup": str(compose_backup),
                 "compose_sha": sha(COMPOSE), "before": BEFORE, "after": AFTER}
        STATE.write_text(json.dumps(state))
        os.chmod(STATE, 0o600)
        receipt = RELEASE / "affected-job-before.jsonl"
        receipt.write_text(sql("SELECT row_to_json(j) FROM (SELECT id,user_id,status,error,task_id,updated_at FROM studio_jobs WHERE id='" + JOB + "') j"))
        os.chmod(receipt, 0o600)
        replace(RELEASE / "new-api.build")
        desired = AFTER
    else:
        state = json.loads(STATE.read_text())
        backup = Path(state["binary_backup"])
        assert sha(backup) == BEFORE
        assert sha(COMPOSE) == state["compose_sha"], "Compose changed; diagnose before rollback"
        replace(backup)
        desired = BEFORE
    restart(env)
    assert run("docker", "exec", CONTAINER, "sha256sum", "/new-api").split()[0] == desired
    endpoint("/api/video-studio/context", 401)
    print(json.dumps({"status": action, "binary": desired, "backup": state, "restarted": CONTAINER}))


if __name__ == "__main__":
    main()
