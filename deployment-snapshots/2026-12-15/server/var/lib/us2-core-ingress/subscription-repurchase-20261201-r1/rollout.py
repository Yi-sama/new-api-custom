"""Deploy subscription repurchase pricing on US2 only."""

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

NAME = "subscription-repurchase-20261201-r1"
BASE = Path("/var/lib/us2-core-ingress")
RELEASE = BASE / NAME
LIVE = Path("/srv/us2-core-cutover-v1/candidate-release-ad999d9f0aef444e/bin/new-api")
API = "us2-candidate-newapi-v1"
HOST = "api.yisama.asia"
OLD = "ab6353c778a10b8d7bd09f1a7be3cc2ac4acdcfec53141a629178a10c0cf1aba"
PG = "us2-core-postgres-v1"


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
    require(origins == [str(LIVE)] and data["State"]["Running"] and data["State"]["Pid"] > 0,
            "API process is not running on the expected bind mount")
    return data["State"]["Pid"]


def check_jobs():
    query = (
        "SELECT kind,status,count(*) FROM studio_jobs "
        "WHERE status IN ('queued','running') GROUP BY kind,status ORDER BY kind,status; "
        "SELECT 'active-provider-task',status,count(*) FROM tasks "
        "WHERE submit_time>extract(epoch FROM NOW()-interval '1 hour') "
        "AND status NOT IN ('SUCCESS','FAILURE','FAILED','CANCELLED') GROUP BY status;"
    )
    result = run(
        "docker", "exec", "us2-core-postgres-v1", "sh", "-c",
        'PGOPTIONS="-c default_transaction_read_only=on -c statement_timeout=4000" '
        'exec psql -X -w -qAt -v ON_ERROR_STOP=1 -U "$POSTGRES_USER" -d newapi -c "$1"',
        "sh", query,
    ).decode().strip()
    require(not result, f"Studio or provider tasks queued/running; restart deferred: {result}")


def available_mib():
    return int(re.search(r"^MemAvailable:\s+(\d+)", Path("/proc/meminfo").read_text(), re.M)[1]) // 1024


def verify_schema():
    query = ("SELECT column_name, data_type, is_nullable FROM information_schema.columns "
             "WHERE table_schema='public' AND table_name='subscription_orders' "
             "AND column_name IN ('original_money','repurchase_discount') ORDER BY column_name")
    actual = run("docker", "exec", PG, "psql", "-X", "-U", "postgres", "-d", "newapi", "-qAt", "-c", query)
    require(actual.splitlines() == [b"original_money|numeric|YES", b"repurchase_discount|boolean|NO"],
            "Unexpected subscription order columns")


def migrate(backup):
    schema = backup.with_name(backup.name + ".subscription-orders.sql")
    if not schema.exists():
        dump = run("docker", "exec", PG, "pg_dump", "-U", "postgres", "-d", "newapi", "--schema-only",
                   "--table=public.subscription_orders")
        require(b"CREATE TABLE public.subscription_orders" in dump, "Missing order schema backup")
        with os.fdopen(os.open(schema, os.O_WRONLY | os.O_CREAT | os.O_EXCL, 0o600), "wb") as stream:
            stream.write(dump)
    run("docker", "exec", PG, "psql", "-X", "-U", "postgres", "-d", "newapi", "-v", "ON_ERROR_STOP=1", "-c",
        "BEGIN; SET LOCAL lock_timeout = '2s'; SET LOCAL statement_timeout = '5s'; "
        "ALTER TABLE public.subscription_orders ADD COLUMN IF NOT EXISTS original_money numeric(10,6), "
        "ADD COLUMN IF NOT EXISTS repurchase_discount boolean NOT NULL DEFAULT false; COMMIT;")
    verify_schema()
    print(f"Order schema backup: {schema}", flush=True)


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
    if expected != OLD:
        verify_schema()
        listing = json.loads(origin("/api/subscription/plans", 200))
        require(listing.get("success") is True and listing.get("data"), "Plan quote list is unavailable")
        for item in listing["data"]:
            plan = item["plan"]
            require(plan["purchase_count"] == 0 and plan["repurchase_eligible"] is False
                    and plan["repurchase_discount_rate"] == 0.9
                    and plan["repurchase_price_amount"] == plan["price_amount"], "Unexpected guest quote")
        origin("/api/subscription/self", 401)
    return pid


def restart_and_verify(expected):
    run("docker", "restart", "--time", "90", API, timeout=120)
    deadline = time.monotonic() + 40
    while True:
        try:
            return verify(expected)
        except (OSError, ValueError, RuntimeError, subprocess.SubprocessError):
            if time.monotonic() >= deadline:
                raise
            time.sleep(2)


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
        migrate(backup)
        check_jobs()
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
        require(not backup.exists() or backup.samefile(LIVE), "Existing backup is not the original executable")
        require(digest(RELEASE / "new-api.gz") == plan["gzipSha256"], "Compressed artifact checksum mismatch")
    elif action == "apply":
        pid = apply(plan, backup)
        expected = target
    elif action == "rollback":
        os.replace(link_for_restore(backup, OLD), LIVE)
        pid = restart_and_verify(OLD)
        expected = OLD
    print(json.dumps({"action": action, "running_sha256": expected, "pid": pid,
                      "available_mib": available_mib(), "backup": str(backup)}))


if __name__ == "__main__":
    require(socket.gethostname().split(".")[0] == "ser177572288603" and os.geteuid() == 0
            and Path(__file__).resolve().parent == RELEASE, "Wrong server or rollout directory")
    require(len(sys.argv) == 3 and sys.argv[1] in ("check", "apply", "verify", "rollback"),
            "Expected check/apply/verify/rollback and manifest SHA-256")
    with (BASE / ".canvas-static.lock").open("rb") as lock:
        fcntl.flock(lock, fcntl.LOCK_EX | fcntl.LOCK_NB)
        main(*sys.argv[1:])
