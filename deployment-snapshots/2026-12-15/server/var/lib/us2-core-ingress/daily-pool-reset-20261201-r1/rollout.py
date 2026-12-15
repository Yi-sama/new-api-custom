"""Deploy the daily shared quota reset on US2 only."""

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

NAME = "daily-pool-reset-20261201-r1"
BASE = Path("/var/lib/us2-core-ingress")
RELEASE = BASE / NAME
LIVE = Path("/srv/us2-core-cutover-v1/candidate-release-ad999d9f0aef444e/bin/new-api")
API = "us2-candidate-newapi-v1"
HOST = "api.yisama.asia"
OLD = "7cf5fa6e6438dc424c7d67ac058e7798ee9a569bfc2d19c6f80de0054b456374"
CONF = Path("/srv/us2-core-cutover-v1/ingress/http/nginx.production-ui-20261124-r1.conf")
CONF_SHA = "ade961e142dac02f42e6b5c2d376bc8d95d47969581d1d7a3945b3045baa5571"
NGINX = LIVE.with_name("nginx")
NGINX_UNIT = "us2-core-ingress.service"
PREFIX = "/site/console-performance-20261113/"
WEB = Path("/var/www/yisama-site-20261025T155517Z" + PREFIX)
SETTINGS = "/system-settings/operations/daily-token-pool"
RESET = "/api/daily-token-pool/admin/reset"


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
        "WHERE submit_time>extract(epoch FROM NOW()-interval '6 hours') "
        "AND status NOT IN ('SUCCESS','FAILURE','FAILED','CANCELLED','CANCELED') GROUP BY status;"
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


def origin(path, status):
    raw = run(
        "curl", "--noproxy", "*", "--resolve", f"{HOST}:443:127.0.0.1",
        "--compressed", "-sS", "--max-time", "5", "-w", "\n%{http_code}", f"https://{HOST}{path}",
    )
    body, actual = raw.rsplit(b"\n", 1)
    require(actual == str(status).encode(), f"Unexpected origin status for {path}: {actual!r}")
    return body


def verify(expected):
    pid = api_pid()
    require(Path(f"/proc/{pid}/root/data/zbcapi-video-sync.enabled").is_file(),
            "ZBCAPI video sync is not enabled")
    require(digest(f"/proc/{pid}/exe") == expected, "Running executable does not match expected SHA-256")
    status = run("curl", "--noproxy", "*", "-fsS", "--max-time", "5", "http://127.0.0.1:32794/api/status")
    require(json.loads(status)["success"] is True, "Local New API status unavailable")
    require(json.loads(origin("/api/status", 200))["success"] is True, "Origin New API status unavailable")
    require(origin("/nginx-health", 200).strip() == b"healthy", "Nginx health response changed")
    origin("/api/video-studio/catalog", 401)
    origin("/video-canvas/canvas", 200)
    pool = json.loads(origin("/api/daily-token-pool", 200))
    require(pool["success"] is True and "enabled" in pool["data"], "Public daily quota unavailable")
    if expected != OLD:
        # No credentials: this must stop at RootAuth, before reaching the reset handler.
        raw = run("curl", "--noproxy", "*", "--resolve", f"{HOST}:443:127.0.0.1",
                  "-sS", "--max-time", "5", "-X", "POST", "-w", "\n%{http_code}", f"https://{HOST}{RESET}")
        body, status = raw.rsplit(b"\n", 1)
        require(status == b"401" and json.loads(body)["success"] is False,
                "Reset API does not return the intended unauthenticated response")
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


def entry(name):
    require(bool(re.fullmatch(r"index\.[a-f0-9]{10}\.js", name)), "Invalid frontend entry")
    return (PREFIX + "static/js/" + name).encode()


def verify_html(name):
    address = entry(name)
    for _ in range(12):
        if address in origin(SETTINGS, 200):
            return
        time.sleep(0.25)
    raise RuntimeError("Settings HTML did not select the expected frontend entry")


def check_ui(plan, before):
    require(hashlib.sha256(before).hexdigest() == CONF_SHA, "Nginx baseline changed")
    old, new = entry(plan["oldMain"]), entry(plan["main"])
    require(before.count(old) == 1 and new not in before, "Unexpected frontend entry mapping")
    require(digest(WEB / "static/js" / plan["oldMain"]) == plan["oldMainDigest"],
            "Production frontend baseline changed")
    require("static/js/" + plan["main"] in plan["files"], "Missing frontend entry artifact")
    return before.replace(old, new)


def check_assets(plan, publish=False):
    for rel, sha in plan["files"].items():
        require(bool(re.fullmatch(r"static/(js|css)/(async/)?[a-zA-Z0-9_.-]+", rel)), "Invalid asset path")
        src, dest = RELEASE / "assets" / rel, WEB / rel
        require(dest.parent.resolve(strict=True) == dest.parent, "Unexpected asset directory")
        require(digest(src) == sha, f"Release asset checksum mismatch: {rel}")
        if rel.endswith(".gz"):
            require(hashlib.sha256(gzip.decompress(src.read_bytes())).hexdigest() == plan["files"][rel[:-3]],
                    f"Compressed frontend asset checksum mismatch: {rel}")
        if dest.exists():
            require(not dest.is_symlink() and digest(dest) == sha, f"Existing asset differs: {rel}")
        elif publish:
            with tempfile.NamedTemporaryFile(dir=dest.parent, prefix=f".{NAME}-") as out, src.open("rb") as data:
                shutil.copyfileobj(data, out)
                out.flush()
                os.fchmod(out.fileno(), 0o644)
                os.link(out.name, dest)
        if publish and not rel.endswith(".gz"):
            require(hashlib.sha256(origin(PREFIX + rel, 200)).hexdigest() == sha, f"Origin asset mismatch: {rel}")


def backup_file(path, backup):
    if backup.exists():
        require(backup.samefile(path), f"Unexpected existing backup: {backup}")
    else:
        os.link(path, backup)


def swap_conf(expected, replacement):
    current = CONF.stat()
    with tempfile.NamedTemporaryFile(dir=CONF.parent, prefix=f".{NAME}-", delete=False) as out:
        staged = Path(out.name)
        try:
            out.write(replacement)
            out.flush()
            os.fchown(out.fileno(), current.st_uid, current.st_gid)
            os.fchmod(out.fileno(), stat.S_IMODE(current.st_mode))
            os.fsync(out.fileno())
            run(str(NGINX), "-p", str(BASE / "run") + "/", "-t", "-c", str(staged))
            require(CONF.read_bytes() == expected, "Live Nginx configuration changed during staging")
            os.replace(staged, CONF)
        finally:
            staged.unlink(missing_ok=True)


def reload_ui(name):
    run("systemctl", "reload", NGINX_UNIT, timeout=20)
    require(run("systemctl", "is-active", NGINX_UNIT).strip() == b"active", "Nginx is inactive")
    verify_html(name)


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
        backup_file(LIVE, backup)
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
    conf_backup = CONF.with_name(f"{CONF.name}.before-{NAME}-{plan['backupTimestamp']}")
    target = plan["binarySha256"]
    require(LIVE.resolve(strict=True) == LIVE, "Unexpected executable path")
    require(CONF.resolve(strict=True) == CONF and WEB.resolve(strict=True) == WEB, "Unexpected frontend paths")
    expected = OLD if action in ("check", "apply") else target
    require(digest(LIVE) == expected, "Live executable changed; stop")
    pid = api_pid() if action == "rollback" else verify(expected)
    before = CONF.read_bytes() if action in ("check", "apply") else conf_backup.read_bytes()
    after = check_ui(plan, before)
    if action in ("verify", "rollback"):
        require(CONF.read_bytes() == after, "Active Nginx configuration differs from this release")
    if action in ("check", "apply", "rollback"):
        require(available_mib() >= 1024 and shutil.disk_usage(LIVE.parent).free >= 512 * 1024**2,
                "Insufficient restart or staging headroom")
        check_jobs()
    if action in ("check", "apply"):
        verify_html(plan["oldMain"])
        check_assets(plan)
        require(not backup.exists() or backup.samefile(LIVE), "Existing backup is not the original executable")
        require(not conf_backup.exists() or conf_backup.samefile(CONF), "Existing Nginx backup differs")
        require(digest(RELEASE / "new-api.gz") == plan["gzipSha256"], "Compressed artifact checksum mismatch")
    if action == "apply":
        backup_file(CONF, conf_backup)
        print(f"Nginx backup: {conf_backup}", flush=True)
        check_assets(plan, publish=True)
        pid = apply(plan, backup)
        try:
            swap_conf(before, after)
            reload_ui(plan["main"])
            expected = target
        except (OSError, ValueError, RuntimeError, subprocess.SubprocessError):
            if CONF.read_bytes() == after:
                swap_conf(after, before)
                reload_ui(plan["oldMain"])
            require(digest(LIVE) == target, "API executable changed during frontend activation")
            os.replace(link_for_restore(backup, OLD), LIVE)
            restart_and_verify(OLD)
            print("Frontend activation failed; API binary and frontend mapping restored.", flush=True)
            raise
    elif action == "rollback":
        swap_conf(after, before)
        reload_ui(plan["oldMain"])
        os.replace(link_for_restore(backup, OLD), LIVE)
        pid = restart_and_verify(OLD)
        expected = OLD
    elif action == "verify":
        verify_html(plan["main"])
    print(json.dumps({"action": action, "running_sha256": expected, "pid": pid,
                      "available_mib": available_mib(), "backup": str(backup), "nginx_backup": str(conf_backup)}))


if __name__ == "__main__":
    require(socket.gethostname().split(".")[0] == "ser177572288603" and os.geteuid() == 0
            and Path(__file__).resolve().parent == RELEASE, "Wrong server or rollout directory")
    require(len(sys.argv) == 3 and sys.argv[1] in ("check", "apply", "verify", "rollback"),
            "Expected check/apply/verify/rollback and manifest SHA-256")
    with (BASE / ".canvas-static.lock").open("rb") as lock:
        fcntl.flock(lock, fcntl.LOCK_EX | fcntl.LOCK_NB)
        main(*sys.argv[1:])
