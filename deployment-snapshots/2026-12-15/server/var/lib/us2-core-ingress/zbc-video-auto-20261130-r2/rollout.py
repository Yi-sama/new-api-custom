"""Deploy the ZBCAPI video catalog sync on US2 only."""

import base64
import fcntl
import gzip
import hashlib
import json
import os
import re
import shutil
import socket
import stat
import subprocess
import sys
import tempfile
import time
from pathlib import Path

NAME = "zbc-video-auto-20261130-r2"
BASE = Path("/var/lib/us2-core-ingress")
RELEASE = BASE / NAME
LIVE = Path("/srv/us2-core-cutover-v1/candidate-release-ad999d9f0aef444e/bin/new-api")
API = "us2-candidate-newapi-v1"
HOST = "api.yisama.asia"
OLD = "488dfcb5b5ff436a501b4e8e82738a3fecdbcf1d4bc6417a1caba40b58efe8da"
DATA = Path("/srv/us2-core-cutover-v1/config-parity-v1/sub-settings/runtime-v1/state/newapi")
ENABLE = DATA / "zbcapi-video-sync.enabled"


def require(condition, message):
    if not condition:
        raise RuntimeError(message)


def run(*args, timeout=10):
    return subprocess.check_output(args, timeout=timeout)


def digest(path):
    sha = hashlib.sha256()
    with Path(path).open("rb") as stream:
        for chunk in iter(lambda: stream.read(1024 * 1024), b""):
            sha.update(chunk)
    return sha.hexdigest()


def api_pid():
    data = json.loads(run("docker", "inspect", API))[0]
    origins = [item["Source"] for item in data["Mounts"] if item["Destination"] == "/new-api"]
    data_paths = [item["Source"] for item in data["Mounts"] if item["Destination"] == "/data"]
    require(origins == [str(LIVE)] and data["State"]["Running"] and data["State"]["Pid"] > 0,
            "API process is not running on the expected bind mount")
    require(data_paths == [str(DATA)] and DATA.resolve(strict=True) == DATA, "Unexpected New API data mount")
    return data["State"]["Pid"]


def sql(query, read_only=True):
    mode = "on" if read_only else "off"
    return subprocess.check_output([
        "docker", "exec", "-i", "-u", "postgres", "-e",
        f"PGOPTIONS=-c default_transaction_read_only={mode} -c statement_timeout=5000",
        "us2-core-postgres-v1", "psql", "-XqAt", "-v", "ON_ERROR_STOP=1", "-d", "newapi",
    ], input=query.encode("utf-8"), timeout=12).decode("utf-8").strip()


def check_jobs():
    query = (
        "SELECT kind,status,count(*) FROM studio_jobs "
        "WHERE status IN ('queued','running') GROUP BY kind,status ORDER BY kind,status; "
        "SELECT 'active-provider-task',status,count(*) FROM tasks "
        "WHERE submit_time>extract(epoch FROM NOW()-interval '1 hour') "
        "AND status NOT IN ('SUCCESS','FAILURE','FAILED','CANCELLED') GROUP BY status;"
    )
    result = sql(query)
    require(not result, f"Studio or provider tasks queued/running; restart deferred: {result}")


def before_route():
    raw = sql("""SELECT json_build_object(
      'models', channels.models,
      'abilities', (SELECT COALESCE(json_agg(a ORDER BY a.model),'[]') FROM abilities a WHERE a.channel_id=88),
      'metadata', (SELECT COALESCE(json_agg(m ORDER BY m.model_name),'[]')
          FROM (SELECT id,model_name,description,endpoints,parameters,sync_official,updated_time
                FROM models WHERE deleted_at IS NULL AND tags='video,zbcapi'
                  AND model_name=ANY(string_to_array(channels.models,','))) m))
      FROM channels WHERE id=88 AND name='ZBCAPI' AND base_url='https://openzbc.top' AND "group"='video';""")
    require(bool(raw), "ZBCAPI channel identity changed")
    snapshot = json.loads(raw)
    names = set(snapshot["models"].split(",")) - {""}
    require(names and names == {m["model_name"] for m in snapshot["metadata"]} and
            names == {a["model"] for a in snapshot["abilities"] if a["enabled"] and a["group"] == "video"},
            "Unrecognized ZBCAPI channel state; won't enable automation")
    return raw


def restore_route(snapshot):
    encoded = base64.b64encode(snapshot.read_bytes()).decode("ascii")
    sql(f"""BEGIN;
      CREATE TEMP TABLE zbc_restore AS SELECT convert_from(decode('{encoded}','base64'),'UTF8')::jsonb AS p;
      DO $check$ BEGIN
        IF NOT EXISTS (SELECT 1 FROM channels WHERE id=88 AND name='ZBCAPI' AND base_url='https://openzbc.top'
                       AND "group"='video' AND status=1) THEN RAISE EXCEPTION 'ZBCAPI routing identity changed'; END IF;
        IF EXISTS (SELECT 1 FROM channels, unnest(string_to_array(models,',')) AS route(name)
                   WHERE id=88 AND route.name<>'' AND NOT EXISTS
                      (SELECT 1 FROM models m WHERE m.model_name=route.name AND m.tags='video,zbcapi'
                       AND m.deleted_at IS NULL)) THEN RAISE EXCEPTION 'Non-ZBCAPI route was added'; END IF;
      END $check$;
      UPDATE models m SET description=r.description, endpoints=r.endpoints, parameters=r.parameters,
                          sync_official=r.sync_official, updated_time=r.updated_time
      FROM zbc_restore z, jsonb_to_recordset(z.p->'metadata') AS
        r(id bigint, model_name text, description text, endpoints text, parameters text, sync_official bigint, updated_time bigint)
      WHERE m.id=r.id AND m.model_name=r.model_name AND m.tags='video,zbcapi' AND m.deleted_at IS NULL;
      UPDATE channels AS c SET models=z.p->>'models' FROM zbc_restore z WHERE c.id=88;
      DELETE FROM abilities WHERE channel_id=88;
      INSERT INTO abilities ("group", model, channel_id, enabled, priority, weight, tag)
      SELECT a."group", a.model, 88, a.enabled, c.priority, c.weight, c.tag FROM zbc_restore z
        CROSS JOIN LATERAL jsonb_to_recordset(z.p->'abilities') AS a("group" text, model text, enabled boolean)
        CROSS JOIN channels c WHERE c.id=88;
      COMMIT;""", read_only=False)


def available_mib():
    return int(re.search(r"^MemAvailable:\s+(\d+)", Path("/proc/meminfo").read_text(), re.M)[1]) // 1024


def origin(path, status):
    raw = run(
        "curl", "--noproxy", "*", "--resolve", f"{HOST}:443:127.0.0.1",
        "-sS", "--max-time", "5", "-w", "\n%{http_code}", f"https://{HOST}{path}",
    )
    body, actual = raw.rsplit(b"\n", 1)
    require(actual == str(status).encode(), f"Unexpected origin response on {path}: {actual!r}")
    return body


def verify(expected):
    pid = api_pid()
    require(digest(f"/proc/{pid}/exe") == expected, "Running executable does not match expected SHA-256")
    status = run("curl", "--noproxy", "*", "-fsS", "--max-time", "5", "http://127.0.0.1:32794/api/status")
    require(json.loads(status)["success"] is True, "Local New API status unavailable")
    require(json.loads(origin("/api/status", 200))["success"] is True, "Origin New API status unavailable")
    require(origin("/nginx-health", 200).strip() == b"healthy", "Nginx health response changed")
    origin("/api/video-studio/catalog", 401)
    origin("/video-canvas/canvas", 200)
    return pid


def await_ready(expected):
    deadline = time.monotonic() + 40
    while True:
        try:
            return verify(expected)
        except (OSError, ValueError, RuntimeError, subprocess.SubprocessError):
            if time.monotonic() >= deadline:
                raise
            time.sleep(2)


def restart_and_verify(expected):
    run("docker", "restart", "--time", "90", API, timeout=120)
    return await_ready(expected)


def link_for_restore(backup, expected):
    require(digest(backup) == expected, "Backup executable checksum mismatch")
    staged = LIVE.with_name(f".restore-{NAME}-{os.getpid()}")
    os.link(backup, staged)
    return staged


def apply(plan, backup):
    archive = RELEASE / "new-api.gz"
    require(digest(archive) == plan["gzipSha256"], "Compressed artifact checksum mismatch")
    current = LIVE.stat()
    out = tempfile.NamedTemporaryFile(dir=LIVE.parent, prefix=f".{NAME}-", delete=False)
    staged = Path(out.name)
    try:
        # Linux cannot exec the new inode while the staging writer is open.
        with out:
            with gzip.open(archive, "rb") as src:
                shutil.copyfileobj(src, out, 1024 * 1024)
            os.fchown(out.fileno(), current.st_uid, current.st_gid)
            os.fchmod(out.fileno(), stat.S_IMODE(current.st_mode))
            out.flush()
            os.fsync(out.fileno())
        require(digest(staged) == plan["binarySha256"], "Unpacked artifact checksum mismatch")
        require(digest(LIVE) == OLD, "Active executable changed during staging")
        check_jobs()
        if backup.exists():
            require(backup.samefile(LIVE), "Existing backup is not the verified original executable")
        else:
            os.link(LIVE, backup)
        print(f"Backup: {backup}", flush=True)
        os.replace(staged, LIVE)
        try:
            return restart_and_verify(plan["binarySha256"])
        except (OSError, ValueError, RuntimeError, subprocess.SubprocessError):
            if digest(LIVE) == plan["binarySha256"]:
                os.replace(link_for_restore(backup, OLD), LIVE)
                restart_and_verify(OLD)
                print("Activation failed; original executable restored and verified.", flush=True)
            raise
    finally:
        staged.unlink(missing_ok=True)


def main(action, manifest_sha):
    raw = (RELEASE / "api-manifest.json").read_bytes()
    require(hashlib.sha256(raw).hexdigest() == manifest_sha, "Release manifest checksum mismatch")
    plan = json.loads(raw)
    require(plan["release"] == NAME and plan["baselineSha256"] == OLD, "Wrong release")
    require(digest(Path(__file__).resolve()) == plan["rolloutSha256"], "Rollout script checksum mismatch")
    require(bool(re.fullmatch(r"\d{8}T\d{6}Z", plan["backupTimestamp"])), "Invalid backup timestamp")
    backup = LIVE.with_name(f"new-api.before-{NAME}-{plan['backupTimestamp']}")
    snapshot = RELEASE / f"channel-88.before-{plan['backupTimestamp']}.json"
    target = plan["binarySha256"]
    require(LIVE.resolve(strict=True) == LIVE, "Unexpected executable path")
    expected = OLD if action in ("check", "apply") else target
    require(digest(LIVE) == expected, "Live executable changed; stop")
    pid = api_pid() if action == "rollback" else verify(expected)
    if action in ("check", "apply", "rollback"):
        require(available_mib() >= 1024 and shutil.disk_usage(LIVE.parent).free >= 512 * 1024**2,
                "Insufficient restart or staging headroom")
        check_jobs()
    if action == "check":
        require(not ENABLE.exists() and not ENABLE.is_symlink(), "Automation marker already exists")
        require(not backup.exists() or backup.samefile(LIVE), "Existing backup is not the original executable")
        require(digest(RELEASE / "new-api.gz") == plan["gzipSha256"], "Compressed artifact checksum mismatch")
        before_route()
    elif action == "apply":
        require(not ENABLE.exists() and not ENABLE.is_symlink(), "Automation marker already exists")
        with os.fdopen(os.open(snapshot, os.O_WRONLY | os.O_CREAT | os.O_EXCL, 0o600), "wb") as f:
            f.write(before_route().encode("utf-8"))
            f.flush()
            os.fsync(f.fileno())
        print(f"Channel backup: {snapshot}", flush=True)
        pid = apply(plan, backup)
        with os.fdopen(os.open(ENABLE, os.O_WRONLY | os.O_CREAT | os.O_EXCL, 0o600), "w", encoding="ascii") as f:
            f.write(NAME + "\n")
        expected = target
    elif action == "pause":
        if ENABLE.is_file():
            os.replace(ENABLE, ENABLE.with_name(ENABLE.name + ".paused"))
    elif action == "rollback":
        require(snapshot.is_file() and backup.is_file(), "Scoped rollback backups are missing")
        require(digest(backup) == OLD, "Original executable checksum mismatch")
        if ENABLE.is_file():
            os.replace(ENABLE, ENABLE.with_name(ENABLE.name + ".paused"))
        run("docker", "stop", "--time", "90", API, timeout=120)
        try:
            restore_route(snapshot)
            os.replace(link_for_restore(backup, OLD), LIVE)
        finally:
            run("docker", "start", API, timeout=30)
        pid = await_ready(OLD)
        expected = OLD
    print(json.dumps({"action": action, "running_sha256": expected, "pid": pid,
                      "available_mib": available_mib(), "backup": str(backup), "channel_backup": str(snapshot),
                      "sync_enabled": ENABLE.is_file()}))


if __name__ == "__main__":
    require(socket.gethostname().split(".")[0] == "ser177572288603" and os.geteuid() == 0
            and Path(__file__).resolve().parent == RELEASE, "Wrong server or rollout directory")
    require(len(sys.argv) == 3 and sys.argv[1] in ("check", "apply", "verify", "pause", "rollback"),
            "Expected check/apply/verify/pause/rollback and manifest SHA-256")
    with (BASE / ".canvas-static.lock").open("rb") as lock:
        fcntl.flock(lock, fcntl.LOCK_EX | fcntl.LOCK_NB)
        main(*sys.argv[1:])
