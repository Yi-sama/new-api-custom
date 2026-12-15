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

RELEASE = Path("/var/lib/us2-core-ingress/shared-pool-restore-20261202-r1")
LIVE = Path("/srv/us2-core-cutover-v1/candidate-release-ad999d9f0aef444e/bin/new-api")
BACKUP = LIVE.with_name("new-api.before-shared-pool-restore-20261202-r1")
OLD = "5b5e5b079d98771677b8731edd63d0ddeea975a96e769d255674a887e25f705e"
API = "us2-candidate-newapi-v1"
HOST = "api.yisama.asia"


def run(*args, timeout=12):
    return subprocess.check_output(args, timeout=timeout)


def require(ok, message):
    if not ok:
        raise RuntimeError(message)


def sha(path):
    value = hashlib.sha256()
    with Path(path).open("rb") as stream:
        for chunk in iter(lambda: stream.read(1024 * 1024), b""):
            value.update(chunk)
    return value.hexdigest()


def inspect():
    info = json.loads(run("docker", "inspect", API))[0]
    require(info["State"]["Running"], "New API is not running")
    require([m["Source"] for m in info["Mounts"] if m["Destination"] == "/new-api"] == [str(LIVE)],
            "New API mount changed")
    return info["State"]


def database(sql):
    return run(
        "docker", "exec", "us2-core-postgres-v1", "sh", "-c",
        'PGOPTIONS="-c default_transaction_read_only=on -c statement_timeout=4000" '
        'exec psql -X -w -qAt -v ON_ERROR_STOP=1 -U "$POSTGRES_USER" -d newapi -c "$1"',
        "sh", sql,
    ).decode().strip()


def pool_config_digest():
    result = database("SELECT md5(value) FROM options WHERE key='DailyTokenPoolConfig';")
    require(re.fullmatch(r"[0-9a-f]{32}", result), "Shared pool configuration is missing")
    return result


def preflight():
    available = int(re.search(r"^MemAvailable:\s+(\d+)", Path("/proc/meminfo").read_text(), re.M)[1])
    require(available >= 1536 * 1024 and shutil.disk_usage(LIVE.parent).free >= 768 * 1024**2,
            "Insufficient restart or staging headroom")
    require(database(
        "SELECT count(*) FROM studio_jobs WHERE status IN ('queued','running'); "
        "SELECT count(*) FROM tasks WHERE submit_time>extract(epoch FROM NOW()-interval '1 hour') "
        "AND status NOT IN ('SUCCESS','FAILURE','FAILED','CANCELLED');"
    ).splitlines() == ["0", "0"], "Active Studio or provider tasks; defer restart")
    require(database(
        "SELECT (to_regclass('public.daily_token_pool_days') IS NOT NULL "
        "AND to_regclass('public.daily_token_pool_reservations') IS NOT NULL);"
    ) == "t", "Pool tables are missing; do not restart")


def request(path, expected, ingress=False):
    url = "http://127.0.0.1:32794"
    args = []
    if ingress:
        url = f"https://{HOST}"
        args = ["--resolve", f"{HOST}:443:127.0.0.1"]
    raw = run("curl", "--noproxy", "*", "-sS", "--max-time", "6", "-w", "\n%{http_code}",
              *args, url + path)
    body, code = raw.rsplit(b"\n", 1)
    require(int(code) == expected, f"{path} returned HTTP {code.decode()} (expected {expected})")
    return body


def verify(plan, fixed):
    expected = plan["binarySha256"] if fixed else OLD
    state = inspect()
    require(not state["OOMKilled"] and sha(f"/proc/{state['Pid']}/exe") == expected,
            "Running SHA-256 does not match or the process was OOM-killed")
    require(json.loads(request("/api/status", 200))["success"], "Loopback status failed")
    require(json.loads(request("/api/status", 200, True))["success"], "Ingress status failed")
    request("/api/video-studio/catalog", 401, True)
    request("/video-canvas/canvas", 200, True)
    if fixed:
        for ingress in (False, True):
            response = json.loads(request("/api/daily-token-pool", 200, ingress))
            require(response.get("success") is True and "enabled" in response.get("data", {}),
                    "Shared pool returned an invalid status")
        request("/api/daily-token-pool/admin", 401, True)
        html = request("/shared-tokens", 200, True)
        asset = plan["entry"]
        require(asset.encode() in html, "Shared pool document does not load the candidate entry")
        bundle = request(asset, 200, True)
        require(hashlib.sha256(bundle).hexdigest() == plan["entrySha256"],
                "Ingress serves different frontend entry bytes")
    else:
        request("/api/daily-token-pool", 404)
    return state["Pid"]


def restart_and_verify(plan, fixed):
    run("docker", "restart", "--time", "90", API, timeout=120)
    deadline = time.monotonic() + 45
    while True:
        try:
            return verify(plan, fixed)
        except (OSError, ValueError, RuntimeError, subprocess.SubprocessError):
            if time.monotonic() >= deadline:
                raise
            time.sleep(2)


def restore(plan):
    require(sha(BACKUP) == OLD, "Rollback backup mismatch")
    restored = LIVE.with_name(f".pool-restore-{os.getpid()}")
    os.link(BACKUP, restored)
    os.replace(restored, LIVE)
    return restart_and_verify(plan, False)


def apply(plan):
    archive = RELEASE / "new-api.gz"
    require(sha(archive) == plan["gzipSha256"], "Archive checksum mismatch")
    cfg = pool_config_digest()
    old_attrs = LIVE.stat()
    temp = tempfile.NamedTemporaryFile(dir=LIVE.parent, prefix=".shared-pool-", delete=False)
    staged = Path(temp.name)
    try:
        with temp, gzip.open(archive, "rb") as packed:
            shutil.copyfileobj(packed, temp, 1024 * 1024)
            os.fchown(temp.fileno(), old_attrs.st_uid, old_attrs.st_gid)
            os.fchmod(temp.fileno(), stat.S_IMODE(old_attrs.st_mode))
            temp.flush()
            os.fsync(temp.fileno())
        require(sha(staged) == plan["binarySha256"] and sha(LIVE) == OLD, "Candidate or active artifact changed")
        preflight()
        require(not BACKUP.exists(), "Backup already exists; inspect before applying")
        os.link(LIVE, BACKUP)
        print(f"Backup: {BACKUP}", flush=True)
        os.replace(staged, LIVE)
        try:
            pid = restart_and_verify(plan, True)
            print("Pool configuration preserved:", pool_config_digest() == cfg, flush=True)
            return pid
        except (OSError, ValueError, RuntimeError, subprocess.SubprocessError):
            if sha(LIVE) == plan["binarySha256"]:
                restore(plan)
                print("Activation failed; restored and verified original binary.", flush=True)
            raise
    finally:
        staged.unlink(missing_ok=True)


def main():
    require(socket.gethostname().split(".")[0] == "ser177572288603" and os.geteuid() == 0,
            "Wrong server or user")
    require(Path(__file__).resolve().parent == RELEASE and LIVE.resolve(strict=True) == LIVE,
            "Wrong release or executable path")
    action, manifest_sha = sys.argv[1:]
    raw = (RELEASE / "manifest.json").read_bytes()
    require(hashlib.sha256(raw).hexdigest() == manifest_sha, "Manifest checksum mismatch")
    plan = json.loads(raw)
    require(plan["baselineSha256"] == OLD and plan["release"] == RELEASE.name, "Wrong baseline or release")
    require(sha(__file__) == plan["rolloutSha256"], "Rollout script checksum mismatch")
    require(re.fullmatch(r"/static/js/index\.[a-z0-9]+\.js", plan["entry"]), "Unexpected entry path")
    with (RELEASE.parent / ".canvas-static.lock").open("rb") as lock:
        fcntl.flock(lock, fcntl.LOCK_EX | fcntl.LOCK_NB)
        if action in ("check", "apply"):
            require(sha(LIVE) == OLD, "Current executable changed; stop")
            verify(plan, False)
            preflight()
            pool_config_digest()
            if action == "check":
                require(sha(RELEASE / "new-api.gz") == plan["gzipSha256"], "Archive checksum mismatch")
                return
            pid = apply(plan)
        elif action == "rollback":
            require(sha(LIVE) == plan["binarySha256"], "A different version is active; stop")
            preflight()
            pid = restore(plan)
        elif action == "verify":
            pid = verify(plan, True)
        else:
            raise RuntimeError("Expected check, apply, verify, or rollback")
        print(json.dumps({"action": action, "pid": pid, "binary": sha(LIVE), "backup": str(BACKUP)}), flush=True)


if __name__ == "__main__":
    main()
