"""Switch the US2 Studio video relay and its two documents together."""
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

NAME = "studio-video-profile-20261126-r1"
BASE = Path("/var/lib/us2-core-ingress")
RELEASE = BASE / NAME
HOST = "api.yisama.asia"
ROOT = Path("/srv/us2-core-cutover-v1/candidate-release-ad999d9f0aef444e")
LIVE = ROOT / "bin/new-api"
BACKUP = LIVE.with_name("new-api.before-" + NAME)
API = "us2-candidate-newapi-v1"
OLD = "b8e21595dd7395d6930bd2f111265912252dfa299df18ab64459f47970a7da2b"
NEW = "709ddd3bd063f4bba39050710ee7d75a834d615ff4c4fc31a999cb1d26fa2ef2"
COMPRESSED = "e93e76bba2555e8955dff433adbdb082acca19cae4a5923234aa09d17ff6f2d7"
MANIFEST = "0a497b6f88848419dcd3a08e1a159cc8de1163dfd8165c81d5766f1e9bcd1daa"
DATA = Path("/srv/us2-core-cutover-v1/config-parity-v1/sub-settings/runtime-v1/state/newapi")
WEB = BASE / "ui-20261124-r1/studio-history-source-20261124-r1/video-canvas"
DIST = "history-source-dist-20261124-r1"
DOCS = {
    "canvas": (WEB / "index.html", ("/video-canvas/canvas", "/video-canvas/assets")),
    "workbench": (WEB / "workbench/index.html", ("/video-canvas/video?v=2", "/video-canvas/workbench/")),
}


def require(condition, message):
    if not condition:
        raise RuntimeError(message)


def run(*args, timeout=10, **kwargs):
    return subprocess.check_output(args, timeout=timeout, **kwargs)


def sha(data):
    return hashlib.sha256(data).hexdigest()


def digest(path):
    with Path(path).open("rb") as stream:
        h = hashlib.sha256()
        for data in iter(lambda: stream.read(1024 * 1024), b""):
            h.update(data)
        return h.hexdigest()


def get(path, digest_value=None, status=200, cache=None):
    raw = run("curl", "--noproxy", "*", "--resolve", f"{HOST}:443:127.0.0.1", "--compressed",
              "-sS", "--max-time", "6", "-D", "-", f"https://{HOST}{path}", timeout=8)
    head, body = raw.split(b"\r\n\r\n", 1)
    first, *lines = head.decode("latin-1").splitlines()
    headers = {key.lower(): value.strip() for key, value in (line.split(":", 1) for line in lines)}
    require(int(first.split()[1]) == status and (not digest_value or sha(body) == digest_value), f"Unexpected response: {path}")
    require(not cache or cache in headers.get("cache-control", ""), f"Unexpected cache policy: {path}")
    return body


def api_pid():
    raw = run("docker", "inspect", "--format", "{{.State.Running}} {{.State.Pid}} {{range .Mounts}}{{if eq .Destination \"/new-api\"}}{{.Source}}{{end}}{{end}}", API, text=True)
    active, pid, mount = raw.strip().split(" ", 2)
    require(active == "true" and int(pid) > 0 and Path(mount) == LIVE, "Unexpected API runtime or executable mount")
    return int(pid)


def no_inflight():
    sql = ("BEGIN READ ONLY; SET LOCAL statement_timeout='4s';"
           "SELECT kind || ':' || status || ':' || count(*) FROM studio_jobs "
           "WHERE status IN ('queued','running') GROUP BY kind,status; ROLLBACK;")
    rows = run("docker", "exec", "-i", "us2-core-postgres-v1", "sh", "-c",
               'exec psql -X -qAt -v ON_ERROR_STOP=1 -U "${POSTGRES_USER:-postgres}" -d newapi', input=sql, text=True)
    require(not rows.strip(), f"Active Studio jobs; restart deferred: {rows.strip()}")


def check_ready(expected):
    deadline = time.monotonic() + 45
    while time.monotonic() < deadline:
        try:
            require(digest(f"/proc/{api_pid()}/exe") == expected, "Running API hash mismatch")
            require(json.loads(get("/api/status"))["success"] is True, "API status unavailable")
            break
        except (OSError, RuntimeError, ValueError, subprocess.SubprocessError):
            if time.monotonic() + 2 >= deadline:
                raise
            time.sleep(2)
    else:
        raise RuntimeError("API readiness timeout")
    require(get("/nginx-health").strip() == b"healthy", "Ingress unhealthy")
    get("/api/video-studio/catalog", status=401)
    rate_rows = json.loads(get("/api/pricing"))["data"]
    return sorted(row["model_name"] for row in rate_rows if row.get("video_pricing") and "video" in row.get("enable_groups", []))


def create(path, data, mode=0o600):
    with path.open("xb") as output:
        os.fchmod(output.fileno(), mode)
        output.write(data)
        output.flush()
        os.fsync(output.fileno())


def replace(path, data):
    info = path.stat()
    name = None
    try:
        with tempfile.NamedTemporaryFile(dir=path.parent, prefix=".video-profile-", delete=False) as out:
            name = Path(out.name)
            os.fchown(out.fileno(), info.st_uid, info.st_gid)
            os.fchmod(out.fileno(), stat.S_IMODE(info.st_mode))
            out.write(data)
            out.flush()
            os.fsync(out.fileno())
        os.replace(name, path)
    finally:
        if name:
            name.unlink(missing_ok=True)


def change_api(staged, expected):
    os.replace(staged, LIVE)
    run("docker", "restart", "--time", "90", API, timeout=120)
    return check_ready(expected)


def binary_side(main, expected):
    path = LIVE.with_name(".restore-" + NAME)
    require(digest(main) == expected and not path.exists(), "Unexpected API rollback source")
    os.link(main, path)
    return path


def main(action):
    raw = (RELEASE / "manifest.json").read_bytes()
    require(sha(raw) == MANIFEST, "Release manifest hash mismatch")
    plan = json.loads(raw)
    require(plan["release"] == NAME and plan["ns"] == f"/video-canvas/{DIST}/", "Unexpected manifest")
    require(digest(ROOT / "routes/workbench.inc") == plan["route"], "Active Workbench routing changed")
    require((DATA / "gway-video-prices.json").is_file() and LIVE.resolve(strict=True) == LIVE, "Live pricing or binary was moved")
    require((WEB / DIST).resolve(strict=True) == WEB / DIST, "Unexpected static directory")
    rollback = action == "rollback"
    current_hash, next_hash = (NEW, OLD) if rollback else (OLD, NEW)
    require(digest(LIVE) == current_hash, "Active API changed")
    require(rollback == BACKUP.exists(), "Backup state does not match this operation")
    memory = int(re.search(r"^MemAvailable:\s+(\d+)", Path("/proc/meminfo").read_text(), re.M)[1])
    require(memory >= 700 * 1024 and shutil.disk_usage(LIVE.parent).free >= 450 * 1024**2, "Insufficient staging or restart headroom")
    rates_before = check_ready(current_hash)
    require(rates_before and "seedance2.0-g6" in rates_before, "Gway price sync is not ready")
    no_inflight()

    docs = {}
    prior, dest = ("after", "before") if rollback else ("before", "after")
    for key, (path, urls) in DOCS.items():
        current = path.read_bytes()
        require(path.resolve(strict=True) == path and sha(current) == plan["docs"][key][prior], f"Live {key} changed")
        for url in urls:
            get(url, plan["docs"][key][prior], cache="no-store")
        backup = path.with_name("index.html.before-" + NAME)
        next_body = (backup if rollback else RELEASE / f"{key}.html").read_bytes()
        require(sha(next_body) == plan["docs"][key][dest], f"Invalid {key} target")
        docs[key] = (path, backup, current, next_body)
    for route, digest_value in plan["baselineAssets"].items():
        require(re.fullmatch(r"/video-canvas/(?:[\w.-]+/)*[\w.-]+\.js", route) and ".." not in route, "Unexpected baseline asset path")
        if action != "check" or route.endswith(("image-CLlr_bGK.js", "asset-picker-modal-BQBg_hHW.js", "canvas-script-breakdown-dialog-ClgNZN7n.js")):
            get(route, digest_value, cache="immutable")
    for asset, digest_value in plan["assets"].items():
        require(re.fullmatch(r"[\w-]+-video-profile-[a-f0-9]{64}\.js", asset) and asset.endswith(digest_value + ".js"), "Invalid staged asset")
        data = (RELEASE / asset).read_bytes()
        location = WEB / DIST / asset
        require(sha(data) == digest_value and (not location.exists() or digest(location) == digest_value), "Invalid staged asset bytes")
        if action == "apply":
            if not location.exists():
                create(location, data, 0o644)
            get(plan["ns"] + asset, digest_value, cache="immutable")

    if not rollback:
        archive = RELEASE / "new-api.gz"
        require(digest(archive) == COMPRESSED, "Compressed executable mismatch")
    if action == "check":
        print(json.dumps({"status": "ready", "video_models": len(rates_before), "available_memory_mib": memory // 1024}))
        return

    if rollback:
        staged = binary_side(BACKUP, OLD)
        candidate_backup = LIVE.with_name("new-api.rolled-back-" + NAME)
        os.link(LIVE, candidate_backup)
    else:
        staged = LIVE.with_name(".candidate-" + NAME)
        info = LIVE.stat()
        with gzip.open(archive, "rb") as stream, staged.open("xb") as out:
            shutil.copyfileobj(stream, out, 1024 * 1024)
            os.fchown(out.fileno(), info.st_uid, info.st_gid)
            os.fchmod(out.fileno(), stat.S_IMODE(info.st_mode))
            out.flush()
            os.fsync(out.fileno())
        require(digest(staged) == NEW, "Unpacked API mismatch")

    updated = []
    switched = False
    try:
        no_inflight()
        for key, (path, backup, before, _) in docs.items():
            require(path.read_bytes() == before, f"Concurrent change: {key}")
            if not rollback:
                create(backup, before)
        if not rollback:
            os.link(LIVE, BACKUP)
            print("Backups saved; replacing API", flush=True)
        switched = True
        rates = change_api(staged, next_hash)
        require(rates == rates_before, "Published model list changed; inspect the feed before continuing")
        for key, (path, _, before, next_body) in docs.items():
            require(path.read_bytes() == before, f"Concurrent change: {key}")
            replace(path, next_body)
            updated.append((path, before, next_body))
            for url in DOCS[key][1]:
                get(url, plan["docs"][key][dest], cache="no-store")
        check_ready(next_hash)
    except BaseException:
        for path, before, next_body in reversed(updated):
            if path.read_bytes() == next_body:
                replace(path, before)
        if switched and digest(LIVE) == next_hash:
            change_api(binary_side(candidate_backup if rollback else BACKUP, current_hash), current_hash)
        raise
    print(json.dumps({"status": "rolled back" if rollback else "active", "api_hash": next_hash,
                      "video_models": len(rates), "backup": str(BACKUP), "api_pid": api_pid()}))


if __name__ == "__main__":
    require(socket.gethostname().split(".")[0] == "ser177572288603" and os.geteuid() == 0
            and Path(__file__).resolve().parent == RELEASE, "Wrong server or rollout directory")
    require(len(sys.argv) == 2 and sys.argv[1] in ("check", "apply", "rollback"), "Expected check, apply, or rollback")
    with (BASE / ".canvas-static.lock").open("rb") as lock:
        fcntl.flock(lock, fcntl.LOCK_EX | fcntl.LOCK_NB)
        main(sys.argv[1])
