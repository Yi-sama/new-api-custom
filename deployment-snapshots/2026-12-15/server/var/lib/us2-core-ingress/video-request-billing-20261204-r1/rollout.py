import hashlib
import json
import os
from pathlib import Path
import re
import subprocess as sp
import sys
import time
from urllib.error import HTTPError
from urllib.request import urlopen

live = Path("/srv/us2-core-cutover-v1/candidate-release-ad999d9f0aef444e/bin/new-api")
staged = live.with_name("new-api.video-request-billing-20261204.staged")
old = "cdc3f29eeacb1c26e06e2abbfefb3fba6a9e76e62343f1ebfecd5ac8c2045919"
container = "us2-candidate-newapi-v1"


def sha(path):
    digest = hashlib.sha256()
    with path.open("rb") as stream:
        for block in iter(lambda: stream.read(1024 * 1024), b""):
            digest.update(block)
    return digest.hexdigest()


def inspect():
    return json.loads(sp.check_output(["docker", "inspect", container], timeout=8))[0]


def status(path):
    try:
        with urlopen("http://127.0.0.1:32794" + path, timeout=4) as res:
            return res.status, json.load(res)
    except HTTPError as err:
        return err.code, None


def verify(expected):
    for _ in range(20):
        try:
            if status("/api/status")[1]["success"]:
                break
        except (OSError, ValueError, TypeError, KeyError):
            pass
        time.sleep(1)
    else:
        raise RuntimeError("New API readiness check failed")
    state = inspect()["State"]
    assert state["Running"] and not state["OOMKilled"]
    assert sha(Path(f'/proc/{state["Pid"]}/exe')) == expected
    for route in ("/api/video-studio/catalog", "/api/video-studio/jobs/health-check"):
        assert status(route)[0] == 401, route
    print("Verified running binary, readiness and Studio authentication", flush=True)


def restart():
    sp.run(["docker", "restart", "--timeout", "10", container], check=True, timeout=40)


def restore(backup):
    assert sha(backup) == old
    recovery = live.with_name(f".new-api.progress-restore-{os.getpid()}")
    os.link(backup, recovery)
    os.replace(recovery, live)
    restart()
    verify(old)


def idle():
    sql = """BEGIN READ ONLY;
    SET LOCAL statement_timeout='4s';
    SELECT count(*) FROM studio_jobs WHERE status = 'running' OR (status = 'queued' AND
        (kind <> 'image' OR updated_at > extract(epoch FROM now()-interval '1 hour')));
    SELECT count(*) FROM tasks WHERE submit_time > extract(epoch FROM now()-interval '1 hour')
        AND status NOT IN ('SUCCESS','FAILURE','FAILED','CANCELLED');
    SELECT count(*) FROM studio_jobs WHERE status = 'queued';
    ROLLBACK;"""
    counts = sp.check_output(["docker", "exec", "-u", "postgres", "us2-core-postgres-v1",
                             "psql", "-XqAt", "-v", "ON_ERROR_STOP=1", "-d", "newapi", "-c", sql],
                            text=True, timeout=8).splitlines()
    if len(counts) != 3 or counts[:2] != ["0", "0"]:
        raise SystemExit(f"Deployment not started: active Studio/relay task counts {counts}")
    if counts[2] != "0":
        env = dict(item.split("=", 1) for item in state["Config"]["Env"])
        config = Path(env["VIDEO_STUDIO_IMAGE_CAPACITY_FILE"])
        assert config.is_absolute() and env["VIDEO_STUDIO_IMAGE_CONCURRENCY"] == "auto"
        capacity = Path(f'/proc/{state["State"]["Pid"]}/root') / str(config).lstrip("/")
        slots = json.loads(capacity.read_text())
        assert slots["slots"] == 0 and time.time() - slots["updated_at"] > 60
        print(f"Preserving {counts[2]} old image queue records with unavailable capacity", flush=True)


mode, candidate, *extra = sys.argv[1:]
assert re.fullmatch(r"[0-9a-f]{64}", candidate) and candidate != old
state = inspect()
assert any(m["Source"] == str(live) and m["Destination"] == "/new-api" for m in state["Mounts"])
if mode == "rollback":
    assert sha(live) == candidate
    backup = Path(extra[0])
    assert backup.parent == live.parent and backup.name.startswith("new-api.before-video-request-billing-")
    restore(backup)
else:
    assert mode == "apply" and not extra
    assert state["State"]["Running"]
    assert sha(live) == sha(Path(f'/proc/{state["State"]["Pid"]}/exe')) == old
    assert staged.is_file() and sha(staged) == candidate
    mem_kib = int(next(line.split()[1] for line in Path("/proc/meminfo").read_text().splitlines()
                       if line.startswith("MemAvailable:")))
    assert mem_kib >= 1024 * 1024
    idle()
    backup = live.with_name("new-api.before-video-request-billing-" + time.strftime("%Y%m%dT%H%M%SZ", time.gmtime()))
    os.link(live, backup)
    print(f"Backup: {backup}", flush=True)
    os.chmod(staged, 0o755)
    os.replace(staged, live)
    try:
        restart()
        verify(candidate)
    except Exception:
        restore(backup)
        raise
