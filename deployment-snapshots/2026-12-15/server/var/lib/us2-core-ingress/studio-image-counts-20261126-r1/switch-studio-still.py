import fcntl
import hashlib
import json
import os
from datetime import datetime, timezone
from pathlib import Path
import re
import socket
import stat
import subprocess
import sys
import tarfile
import tempfile
import time

NAME = "studio-image-counts-20261126-r1"
ROOT = Path("/var/lib/us2-core-ingress")
STAGE = ROOT / NAME
UI = ROOT / "ui-20261124-r1"
CANVAS = UI / "studio-history-source-20261124-r1/video-canvas"
WORKBENCH_MODULES = UI / "video-workbench-prod-20261124/video-canvas/workbench"
ASSETS = "history-source-dist-20261124-r1"
ROUTES = Path("/srv/us2-core-cutover-v1/candidate-release-ad999d9f0aef444e/routes/workbench.inc")
ROUTES_SHA = "3a9a5614d71dad6167a036bad3f9fcb216ae91122681400ab93715ec3dbdb801"
NGINX = Path("/srv/us2-core-cutover-v1/candidate-release-ad999d9f0aef444e/bin/nginx")
NGINX_CONF = "/srv/us2-core-cutover-v1/ingress/http/nginx.production-ui-20261124-r1.conf"
HOST = "api.yisama.asia"


def require(value, message):
    if not value:
        raise RuntimeError(message)


def sha(data):
    return hashlib.sha256(data).hexdigest()


def read(path):
    require(path.is_file() and not path.is_symlink(), f"Unexpected file: {path}")
    return path.read_bytes()


def get(path):
    return subprocess.check_output([
        "curl", "--noproxy", "*", "--resolve", f"{HOST}:443:127.0.0.1",
        "--max-time", "8", "-fsS", f"https://{HOST}{path}",
    ], timeout=10)


def verify_url(path, digest):
    require(sha(get(path)) == digest, f"Unexpected HTTPS response: {path}")


def nginx(*options):
    subprocess.run([str(NGINX), "-p", str(ROOT / "run") + "/", "-c", NGINX_CONF, *options],
                   check=True, timeout=10)


def workbench_routes(original, wb, modules):
    new = original
    previous_catalog = next(name for name in wb["deps"] if name.startswith("js/catalog."))
    for name in modules:
        old_name = wb["previousEntry"] if name == wb["entry"] else previous_catalog
        old = f"location = /video-canvas/workbench/{old_name} {{\n".encode()
        head = f"location = /video-canvas/workbench/{name} {{\n".encode()
        require(new.count(old) == 1 and head not in new, "WorkBench routing template changed")
        start = new.index(old)
        end = new.index(b"\n}\n", start) + len(b"\n}\n")
        block = new[start:end]
        require(b"    gzip on;\n" in block and b"immutable" in block, "Expected gzip and immutable Workbench routes")
        new = new[:end] + b"\n" + block.replace(old, head, 1) + new[end:]
    return new


def verify_workbench_cache(names):
    for _ in range(10):
        missing = []
        for name in names:
            response = subprocess.check_output([
                "curl", "--noproxy", "*", "--resolve", f"{HOST}:443:127.0.0.1",
                "--max-time", "5", "-fsS", "-D", "-", "-o", "/dev/null", "-H", "Accept-Encoding: gzip",
                f"https://{HOST}/video-canvas/workbench/{name}",
            ], timeout=6).lower()
            if b"\ncontent-encoding: gzip\r\n" not in response or b"\ncache-control: public, max-age=31536000, immutable\r\n" not in response:
                missing.append(name)
        if not missing:
            return
        time.sleep(0.3)
    raise RuntimeError(f"Workbench cache headers did not activate: {missing}")


def backend():
    return subprocess.check_output([
        "docker", "inspect", "-f", "{{.Id}} {{.State.Status}} {{.RestartCount}}", "us2-candidate-newapi-v1",
    ], timeout=8).decode().split()


def atomic(path, content):
    info = path.stat()
    fd, tmp = tempfile.mkstemp(prefix=".studio-still-", dir=path.parent)
    try:
        with os.fdopen(fd, "wb") as out:
            os.fchown(out.fileno(), info.st_uid, info.st_gid)
            os.fchmod(out.fileno(), stat.S_IMODE(info.st_mode))
            out.write(content)
            out.flush()
            os.fsync(out.fileno())
        os.replace(tmp, path)
    finally:
        if os.path.exists(tmp):
            os.unlink(tmp)


def add_asset(path, content, digest):
    if not path.exists():
        with path.open("xb") as out:
            os.fchmod(out.fileno(), 0o644)
            out.write(content)
    require(sha(read(path)) == digest, f"Immutable asset mismatch: {path}")


def canvas_files(plan):
    bundle = STAGE / "canvas.tgz"
    require(sha(read(bundle)) == plan["archiveSha256"], "Canvas archive checksum mismatch")
    files = {}
    with tarfile.open(bundle, "r:gz") as archive:
        members = archive.getmembers()
        require(len(members) == len(plan["files"]) and {item.name for item in members} == set(plan["files"]),
                "Unexpected Canvas archive members")
        for item in members:
            require(item.isfile() and 0 < item.size <= 10_000_000 and (
                item.name == "index.html" or re.fullmatch(rf"{ASSETS}/[a-zA-Z0-9_.-]+\.(?:js|css|webp)", item.name)
            ), f"Unexpected Canvas asset: {item.name}")
            with archive.extractfile(item) as member:
                data = member.read()
            require(sha(data) == plan["files"][item.name], f"Bad Canvas asset: {item.name}")
            files[item.name] = data
    return files


def verify_pages(canvas, wb, previous):
    for page in ("index.html", "canvas", "image"):
        verify_url(f"/video-canvas/{page}", canvas["previousIndex"] if previous else canvas["files"]["index.html"])
    for page in ("workbench/", "workbench/index.html"):
        verify_url(f"/video-canvas/{page}", wb["previousIndex"] if previous else wb["files"]["index.html"])
    canvas_entry = canvas["previousEntry"] if previous else canvas["entry"]
    wb_entry = wb["previousEntry"] if previous else wb["entry"]
    verify_url(canvas_entry, canvas["previousEntrySha"] if previous else canvas["files"][canvas_entry.removeprefix("/video-canvas/")])
    verify_url(f"/video-canvas/workbench/{wb_entry}", wb_entry.split(".")[1])
    require(get("/nginx-health").strip() == b"healthy", "Unhealthy ingress")


def main(rollback, fingerprints):
    raw = [read(STAGE / name) for name in ("manifest.json", "workbench/manifest.json")]
    require(rollback or [sha(data) for data in raw] == fingerprints, "Manifest checksums changed")
    canvas, wb = map(json.loads, raw)
    require(canvas["release"] == NAME and canvas["assetsDir"] == ASSETS, "Wrong Canvas release")
    require(canvas["previousEntry"] == f"/video-canvas/{ASSETS}/index-hAlYp1vk.js"
            and canvas["previousIndex"] == "901fa967efe376bb7ae22cb322a201022b4e7bf226ef7fc69cf0d6c59c0a4dc2", "Wrong Canvas baseline")
    require(wb["previousEntry"] == "js/app.3fed3933015a88afbad0fb6ac02a923e1bb1d6e908ff6771d22beb76b43623d2.js"
            and wb["previousIndex"] == "23213536cfc3df826b6b377bd79efd8c8127bea5539a268b0104b842bc67edee", "Wrong Workbench baseline")
    wb_entry = wb["entry"]
    wb_modules = {name: digest for name, digest in wb["files"].items() if name != "index.html"}
    require(re.fullmatch(r"js/app\.[a-f0-9]{64}\.js", wb_entry) and len(wb_modules) == 2
            and wb_entry in wb_modules and all(
                (name == wb_entry or re.fullmatch(r"js/catalog\.[a-f0-9]{64}\.js", name)) and name.split(".")[1] == digest
                for name, digest in wb_modules.items()
            ), "Wrong Workbench assets")
    require(re.fullmatch(rf"/video-canvas/{ASSETS}/index-[a-zA-Z0-9_-]+\.js", canvas["entry"]), "Wrong Canvas entry")
    for directory in (CANVAS, CANVAS / ASSETS, CANVAS / "workbench", WORKBENCH_MODULES / "js"):
        require(directory.resolve(strict=True) == directory, f"Directory changed: {directory}")
    route_current = read(ROUTES)
    state = STAGE / "state.json"
    if rollback:
        saved = json.loads(read(state))
        route_backup = ROUTES.with_name(saved["routes_backup"])
        require(re.fullmatch(rf"workbench\.inc\.before-{NAME}-\d{{8}}T\d{{6}}Z", route_backup.name), "Bad route backup path")
        route_previous = read(route_backup)
    else:
        route_previous = route_current
    require(sha(route_previous) == ROUTES_SHA, "Active Nginx routing changed")
    route_candidate = workbench_routes(route_previous, wb, wb_modules)
    if rollback:
        require(route_current == route_candidate, "Active routes changed since this release; leave them untouched")
    route_desired = route_previous if rollback else route_candidate
    original_backend = backend()
    require(original_backend[1] == "running", "New API is not running")
    targets = (CANVAS / "index.html", CANVAS / "workbench/index.html")
    current = [read(target) for target in targets]
    plans = (canvas, wb)
    require([sha(data) for data in current] == [
        plan["files"]["index.html"] if rollback else plan["previousIndex"] for plan in plans
    ], "Active documents changed; leave them untouched")

    verify_pages(canvas, wb, not rollback)
    for dep, digest in wb["deps"].items():
        require(re.fullmatch(r"js/(?:api|catalog)\.[a-f0-9]{64}\.js", dep), "Unexpected Workbench dependency")
        verify_url(f"/video-canvas/workbench/{dep}", digest)
    nginx("-t")
    if rollback:
        backups = []
        for target, name in zip(targets, saved["backups"], strict=True):
            require(re.fullmatch(rf"index\.html\.before-{NAME}-\d{{8}}T\d{{6}}Z", name), "Bad backup path")
            backups.append(target.with_name(name))
        desired = [read(backup) for backup in backups]
        require([sha(data) for data in desired] == [plan["previousIndex"] for plan in plans], "Bad backup bytes")
    else:
        files = canvas_files(canvas)
        desired = [files.pop("index.html"), read(STAGE / "workbench/index.html")]
        require([sha(data) for data in desired] == [plan["files"]["index.html"] for plan in plans], "Bad candidate documents")
        workbench_files = {name: read(STAGE / "workbench" / name) for name in wb_modules}
        require(all(sha(data) == wb_modules[name] for name, data in workbench_files.items()), "Bad Workbench module bytes")
        stamp = datetime.now(timezone.utc).strftime("%Y%m%dT%H%M%SZ")
        backups = [target.with_name(f"index.html.before-{NAME}-{stamp}") for target in targets]
        route_backup = ROUTES.with_name(f"workbench.inc.before-{NAME}-{stamp}")
        for backup, data in zip([*backups, route_backup], [*current, route_current], strict=True):
            with backup.open("xb") as out:
                out.write(data)
            require(read(backup) == data, f"Backup verification failed: {backup}")
        with state.open("x", encoding="utf-8") as out:
            json.dump({"backups": [backup.name for backup in backups], "routes_backup": route_backup.name}, out)
        for rel, data in files.items():
            add_asset(CANVAS / rel, data, canvas["files"][rel])
            verify_url(f"/video-canvas/{rel}", canvas["files"][rel])
        for rel, digest in canvas["allFiles"].items():
            if rel.startswith(f"{ASSETS}/") and rel not in files:
                require(sha(read(CANVAS / rel)) == digest, f"Missing unchanged Canvas asset: {rel}")
        for name, data in workbench_files.items():
            add_asset(WORKBENCH_MODULES / name, data, wb_modules[name])
            verify_url(f"/video-canvas/workbench/{name}", wb_modules[name])

    require([read(target) for target in targets] == current and read(ROUTES) == route_current,
            "An active document or route changed during preparation")
    switched = []
    reload_sent = False
    try:
        atomic(ROUTES, route_desired)
        nginx("-t")
        reload_sent = True
        nginx("-s", "reload")
        verify_workbench_cache([wb["previousEntry"], *wb["deps"]] if rollback else wb_modules)
        for target, data in zip(targets, desired, strict=True):
            require(read(ROUTES) == route_desired, "Active routes changed during release")
            atomic(target, data)
            switched.append(target)
        verify_pages(canvas, wb, rollback)
        require(backend() == original_backend, "Backend state changed")
    except BaseException:
        for target, before, after in zip(targets, current, desired, strict=True):
            if target in switched and read(target) == after:
                atomic(target, before)
        if read(ROUTES) == route_desired:
            atomic(ROUTES, route_current)
            if reload_sent:
                nginx("-t")
                nginx("-s", "reload")
        raise
    print(json.dumps({"status": "rolled back" if rollback else "active", "backups": list(map(str, [*backups, route_backup])),
                      "canvas": canvas["previousEntry" if rollback else "entry"],
                      "workbench": wb["previousEntry" if rollback else "entry"], "backend_unchanged": True, "nginx_reloaded": True}))


if __name__ == "__main__":
    require(socket.gethostname() == "ser177572288603" and os.geteuid() == 0
            and Path(__file__).resolve().parent == STAGE, "Wrong host, identity or stage")
    args = sys.argv[1:]
    apply = len(args) == 3 and args[0] == "apply"
    require(apply or args == ["rollback"], "Expected apply <Canvas SHA> <Workbench SHA> or rollback")
    with (ROOT / ".canvas-static.lock").open("a") as lock:
        fcntl.flock(lock, fcntl.LOCK_EX | fcntl.LOCK_NB)
        main(not apply, args[1:])
