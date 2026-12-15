"""Guarded deployment of the video prompt and rejection-classification fix."""
from pathlib import Path
from datetime import datetime, timezone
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

RELEASE = Path("/var/lib/us2-core-ingress/video-prompt-fix-20261209-r1")
ROOT = Path("/srv/us2-core-cutover-v1/candidate-release-ad999d9f0aef444e")
UI = Path("/var/lib/us2-core-ingress/ui-20261124-r1/studio-history-source-20261124-r1/video-canvas")
BINARY = ROOT / "bin/new-api"
BEFORE = "d08542ac408a778d364b1d13e90965d4a08cc4819fbd1f58da559017a734441a"
AFTER = "37fd6f3aebde88454d0f45b7a0a9c3766f35c535b0342f38d52e57d8226acc69"
CONTAINER = "us2-candidate-newapi-v1"
STATE = RELEASE / "deployment-state.json"


def sha(path):
    digest = hashlib.sha256()
    with path.open("rb") as source:
        for chunk in iter(lambda: source.read(1024 * 1024), b""):
            digest.update(chunk)
    return digest.hexdigest()


def run(*args):
    return subprocess.check_output(args, timeout=45, text=True)


def sql(query):
    return run("docker", "exec", "-u", "postgres", "us2-core-postgres-v1",
               "psql", "-X", "-v", "ON_ERROR_STOP=1", "-d", "newapi", "-At",
               "-c", "BEGIN READ ONLY; SET LOCAL statement_timeout='8s'; " + query + "; ROLLBACK;")


def endpoint(path, expected=200):
    try:
        with urllib.request.urlopen("http://127.0.0.1:32794" + path, timeout=8) as response:
            assert response.status == expected
            return response.read()
    except urllib.error.HTTPError as error:
        assert error.code == expected
        return b""


def replace(source, target, mode):
    pending = target.with_name(target.name + ".next-video-prompt-fix")
    with pending.open("xb") as stream, source.open("rb") as incoming:
        shutil.copyfileobj(incoming, stream)
        stream.flush()
        os.fsync(stream.fileno())
    os.chmod(pending, mode)
    os.replace(pending, target)


def restart():
    env = dict(os.environ, CANDIDATE_RUN_ROOT="/run/candidate",
               CANDIDATE_STATE_ROOT="/srv/us2-core-cutover-v1/config-parity-v1/sub-settings/runtime-v1/state")
    subprocess.run(["docker", "compose", "--profile", "final-approved",
                    "-f", str(ROOT / "compose.runtime.prepared.json"), "-p", "us2-candidate-apps-v1",
                    "up", "-d", "--no-deps", "--force-recreate", "--no-build", "--pull", "never", "newapi"],
                   env=env, check=True, timeout=90)
    for _ in range(40):
        try:
            if json.loads(endpoint("/api/status")).get("success") is True:
                return
        except (OSError, ValueError, AssertionError):
            pass
        time.sleep(1)
    raise RuntimeError("API health did not recover; diagnose before further changes.")


def main():
    assert socket.gethostname() == "ser336289360532" and os.geteuid() == 0
    action = sys.argv[1]
    assert action in ("check", "apply", "rollback")
    manifest = json.loads((RELEASE / "frontend/manifest.json").read_text())
    available = int(next(line.split()[1] for line in Path("/proc/meminfo").read_text().splitlines()
                         if line.startswith("MemAvailable:"))) // 1024
    assert available > 1500
    assert shutil.disk_usage(ROOT).free > 1024**3
    expected = AFTER if action == "rollback" else BEFORE
    assert sha(BINARY) == expected, "Live binary differs from inspected baseline."
    assert run("docker", "exec", CONTAINER, "sha256sum", "/new-api").split()[0] == expected
    assert sha(UI / "index.html") == (manifest["after"] if action == "rollback" else manifest["before"])
    endpoint("/api/status")
    endpoint("/api/video-studio/context", 401)
    if action != "rollback":
        assert sha(RELEASE / "new-api.build") == AFTER
        for name, digest in manifest["files"].items():
            assert Path(name).name == name and sha(RELEASE / "frontend" / name) == digest
        assert sha(RELEASE / "frontend/index.html") == manifest["after"]
    active = sql("SELECT count(*) FROM studio_jobs WHERE status IN ('queued','running','submitted')")
    assert "\n0\n" in "\n" + active, "Studio jobs are active; do not restart."
    native = sql("SELECT count(*) FROM tasks WHERE status NOT IN ('SUCCESS','FAILURE') AND submit_time > extract(epoch FROM now())::bigint - 86400")
    assert "\n0\n" in "\n" + native, "Native tasks are active; do not restart."
    if action == "check":
        print(json.dumps({"status": "ready", "available_mib": available, "active_studio_jobs": 0, "active_native_tasks": 0}))
        return
    if action == "apply":
        assert not STATE.exists()
        stamp = datetime.now(timezone.utc).strftime("%Y%m%dT%H%M%SZ")
        binary_backup = BINARY.with_name("new-api.before-video-prompt-" + stamp)
        html_backup = UI / ("index.html.before-video-prompt-" + stamp)
        for source, target in [(BINARY, binary_backup), (UI / "index.html", html_backup)]:
            assert not target.exists()
            shutil.copy2(source, target)
        jobs = sql("SELECT row_to_json(s) FROM (SELECT id,status,error,updated_at,task_id FROM studio_jobs WHERE kind='video' AND status='uncertain') s")
        (RELEASE / "video-status-before.jsonl").write_text(jobs)
        state = {"binary_backup": str(binary_backup), "html_backup": str(html_backup),
                 "html_mode": (UI / "index.html").stat().st_mode & 0o777}
        STATE.write_text(json.dumps(state))
        os.chmod(STATE, 0o600)
        os.chmod(RELEASE / "video-status-before.jsonl", 0o600)
        assets = UI / "history-source-dist-20261124-r1"
        for name, digest in manifest["files"].items():
            destination = assets / name
            if destination.exists():
                assert sha(destination) == digest
            else:
                replace(RELEASE / "frontend" / name, destination, 0o644)
        replace(RELEASE / "frontend/index.html", UI / "index.html", state["html_mode"])
        replace(RELEASE / "new-api.build", BINARY, 0o755)
        desired = AFTER
    else:
        state = json.loads(STATE.read_text())
        assert sha(Path(state["binary_backup"])) == BEFORE
        assert sha(Path(state["html_backup"])) == manifest["before"]
        replace(Path(state["html_backup"]), UI / "index.html", state["html_mode"])
        replace(Path(state["binary_backup"]), BINARY, 0o755)
        desired = BEFORE
    restart()
    assert run("docker", "exec", CONTAINER, "sha256sum", "/new-api").split()[0] == desired
    endpoint("/api/video-studio/context", 401)
    print(json.dumps({"status": action, "binary": desired, "available_mib": available,
                      "backup": state, "restarted": CONTAINER}))


if __name__ == "__main__":
    main()
