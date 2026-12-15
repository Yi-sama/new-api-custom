"""Publish the merged US2 Studio static assets and two entry documents."""
from datetime import datetime, timezone
from pathlib import Path
import fcntl
import hashlib
import json
import os
import re
import socket
import subprocess as sp
import sys
import tarfile
import tempfile

NAME = "studio-image-frame-20261126-r1"
BASE = Path("/var/lib/us2-core-ingress")
STAGE = BASE / NAME
WEB = BASE / "ui-20261124-r1/studio-history-source-20261124-r1/video-canvas"
DIST = "history-source-dist-20261124-r1"
ROUTES = Path("/srv/us2-core-cutover-v1/candidate-release-ad999d9f0aef444e/routes/workbench.inc")
HOST = "api.yisama.asia"
DOCS = {"index.html", "workbench/index.html"}


def require(condition, message):
    if not condition:
        raise RuntimeError(message)


def sha(data):
    return hashlib.sha256(data).hexdigest()


def read(path):
    require(path.is_file() and not path.is_symlink(), f"Unexpected file: {path}")
    return path.read_bytes()


def response(route):
    data = sp.check_output([
        "curl", "--noproxy", "*", "--resolve", f"{HOST}:443:127.0.0.1",
        "--compressed", "-sS", "--max-time", "8", "-H", "Accept: */*",
        "-D", "-", f"https://{HOST}{route}",
    ], timeout=10)
    head, body = data.split(b"\r\n\r\n", 1)
    lines = head.decode("latin-1").splitlines()
    headers = {k.lower(): v.strip() for k, v in (line.split(":", 1) for line in lines[1:])}
    return int(lines[0].split()[1]), headers, body


def state():
    return (
        sp.check_output(["systemctl", "show", "us2-core-ingress.service", "-p", "ActiveState", "-p", "MainPID", "-p", "NRestarts"], timeout=8),
        sp.check_output(["docker", "inspect", "-f", "{{.Id}} {{.State.Status}} {{.RestartCount}}", "us2-candidate-newapi-v1"], timeout=8),
    )


def create(path, data, mode=0o600):
    with path.open("xb") as out:
        os.fchmod(out.fileno(), mode)
        out.write(data)


def replace(path, data):
    info = path.stat()
    fd, name = tempfile.mkstemp(prefix=".studio-frame-", dir=path.parent)
    tmp = Path(name)
    try:
        with os.fdopen(fd, "wb") as out:
            os.fchown(out.fileno(), info.st_uid, info.st_gid)
            os.fchmod(out.fileno(), info.st_mode & 0o777)
            out.write(data)
            out.flush()
            os.fsync(out.fileno())
        os.replace(tmp, path)
    finally:
        tmp.unlink(missing_ok=True)


def verify_docs(expected):
    for route, rel in (
        ("canvas", "index.html"), ("canvas/release-smoke", "index.html"),
        ("image", "index.html"), ("workbench/", "workbench/index.html"),
        ("video?v=2", "workbench/index.html"),
    ):
        code, headers, content = response("/video-canvas/" + route)
        require(code == 200 and content == expected[rel] and headers.get("cache-control") == "no-store",
                f"Unexpected active HTML: {route}")


def verify_asset(route, expected_sha):
    code, headers, data = response(route)
    require(code == 200 and sha(data) == expected_sha and "immutable" in headers.get("cache-control", ""),
            f"Immutable asset check failed: {route}")


def verify_healthy(service, route_hash):
    require(sha(read(ROUTES)) == route_hash, "Nginx routing changed during release")
    require(response("/nginx-health")[2].strip() == b"healthy", "Ingress health failed")
    require(response("/api/video-studio/context")[0] == 401, "Authentication response changed")
    require(state() == service, "Ingress or backend state changed")


def collect(plan):
    archive = STAGE / "studio.tgz"
    require(sha(read(archive)) == plan["archiveSha256"], "Archive checksum mismatch")
    expected = plan["files"]
    out = {}
    with tarfile.open(archive, "r:gz") as tar:
        members = tar.getmembers()
        require(len(members) == len(expected) and {m.name for m in members} == set(expected), "Unexpected archive members")
        for entry in members:
            require(entry.isfile() and 0 < entry.size <= 10_000_000 and (
                entry.name in DOCS or re.fullmatch(rf"{DIST}/[a-zA-Z0-9_.-]+\.(?:js|css|webp)", entry.name)
            ), f"Invalid release asset: {entry.name}")
            data = tar.extractfile(entry).read()
            require(sha(data) == expected[entry.name] == plan["allFiles"][entry.name], f"Checksum mismatch: {entry.name}")
            out[entry.name] = data
    return out


def switch(rollback, fingerprint):
    raw = read(STAGE / "manifest.json")
    require(rollback or sha(raw) == fingerprint, "Manifest checksum mismatch")
    plan = json.loads(raw)
    require(plan["release"] == NAME and plan["assetsDir"] == DIST and set(plan["before"]) == DOCS, "Wrong release")
    require(sha(read(ROUTES)) == plan["routeCheck"], "Active Nginx routing changed")
    for directory in (WEB, WEB / "workbench", WEB / DIST):
        require(directory.resolve(strict=True) == directory, f"Production directory changed: {directory}")
    current = {name: read(WEB / name) for name in sorted(DOCS)}
    require(all(sha(data) == (plan["files"] if rollback else plan["before"])[name] for name, data in current.items()),
            "Production entry changed; rebase before switching")
    verify_docs(current)
    service = state()
    require(b"ActiveState=active" in service[0] and b" running " in service[1], "Production services are not running")
    receipt = STAGE / "backup-stamp"
    stamp = read(receipt).decode("ascii").strip() if rollback else datetime.now(timezone.utc).strftime("%Y%m%dT%H%M%SZ")
    require(re.fullmatch(r"\d{8}T\d{6}Z", stamp), "Invalid backup stamp")
    backups = {name: (WEB / name).with_name(f"index.html.before-{NAME}-{stamp}") for name in current}
    if rollback:
        target = {name: read(backup) for name, backup in backups.items()}
        require(all(sha(data) == plan["before"][name] for name, data in target.items()), "Backup checksum mismatch")
    else:
        for key in ("liveCanvasEntry", "liveProjectEntry", "liveWorkbenchEntry"):
            route = plan[key]
            match = re.fullmatch(rf"/video-canvas/{DIST}/(?:index|project|workbench)-resume-([0-9a-f]{{64}})\.js", route)
            require(match, "Invalid live resume route")
            verify_asset(route, match[1])
        assets = collect(plan)
        target = {name: assets.pop(name) for name in current}
        for name, data in assets.items():
            path = WEB / name
            if not path.exists():
                create(path, data, 0o644)
            require(read(path) == data, f"Immutable asset collision: {name}")
            verify_asset("/video-canvas/" + name, plan["files"][name])
        for name, digest in plan["allFiles"].items():
            if name.startswith(DIST + "/") and name not in assets:
                require(re.fullmatch(rf"{DIST}/[a-zA-Z0-9_.-]+\.(?:js|css|webp)", name)
                        and sha(read(WEB / name)) == digest, f"Unchanged dependency missing: {name}")
        for name, backup in backups.items():
            create(backup, current[name])
            require(read(backup) == current[name], f"Backup check failed: {backup}")
        create(receipt, (stamp + "\n").encode("ascii"))
    require(all(read(WEB / name) == data for name, data in current.items()), "Concurrent entry update detected")
    verify_healthy(service, plan["routeCheck"])
    changed = []
    try:
        for name, data in target.items():
            require(read(WEB / name) == current[name], f"Concurrent entry update: {name}")
            replace(WEB / name, data)
            changed.append(name)
        verify_docs(target)
        verify_healthy(service, plan["routeCheck"])
    except BaseException:
        for name in reversed(changed):
            if read(WEB / name) == target[name]:
                replace(WEB / name, current[name])
        raise
    print(json.dumps({"status": "rolled back" if rollback else "active", "backups": list(map(str, backups.values())),
                      "canvas": plan["liveCanvasEntry" if rollback else "entry"],
                      "workbench": plan["liveWorkbenchEntry" if rollback else "workbenchEntry"], "services_restarted": False}))


if __name__ == "__main__":
    require(socket.gethostname() == "ser177572288603" and os.geteuid() == 0
            and Path(__file__).resolve().parent == STAGE, "Wrong host, user or stage")
    args = sys.argv[1:]
    apply = len(args) == 2 and args[0] == "apply"
    require(apply or args == ["rollback"], "Expected apply <manifest hash> or rollback")
    with (BASE / ".canvas-static.lock").open("rb") as mutex:
        fcntl.flock(mutex, fcntl.LOCK_EX | fcntl.LOCK_NB)
        switch(not apply, args[1] if apply else None)
