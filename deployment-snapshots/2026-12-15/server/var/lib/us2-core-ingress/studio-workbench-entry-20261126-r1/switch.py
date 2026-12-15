"""Switch only the US2 Workbench entry; keep older hashed assets routable."""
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
import tempfile
import time

NAME = "studio-workbench-entry-20261126-r1"
BASE = Path("/var/lib/us2-core-ingress")
RELEASE = BASE / NAME
SITE = BASE / "ui-20261124-r1"
WEB = SITE / "studio-history-source-20261124-r1"
LEGACY_WEB = SITE / "video-workbench-prod-20261124"
PREFIX = "/video-canvas/workbench/"
HTML = WEB / (PREFIX.lstrip("/") + "index.html")
CANVAS = WEB / "video-canvas/index.html"
CORE = Path("/srv/us2-core-cutover-v1")
CANDIDATE = CORE / "candidate-release-ad999d9f0aef444e"
ROUTES = CANDIDATE / "routes/workbench.inc"
NGINX = CANDIDATE / "bin/nginx"
CONFIG = CORE / "ingress/http/nginx.production-ui-20261124-r1.conf"
UNIT = "us2-core-ingress.service"
HOST = "api.yisama.asia"


def require(ok, message):
    if not ok:
        raise RuntimeError(message)


def sha(content):
    return hashlib.sha256(content).hexdigest()


def curl(route):
    output = sp.check_output([
        "curl", "--noproxy", "*", "--resolve", f"{HOST}:443:127.0.0.1",
        "--compressed", "-sS", "--max-time", "6", "-H", "Accept: */*",
        "-D", "-", f"https://{HOST}{route}",
    ], timeout=8)
    raw_head, content = output.split(b"\r\n\r\n", 1)
    rows = raw_head.decode("latin-1").splitlines()
    return int(rows[0].split()[1]), {k.lower(): v.strip() for k, v in (row.split(":",1) for row in rows[1:])}, content


def service_state():
    return (
        sp.check_output(["systemctl", "show", UNIT, "-p", "ActiveState", "-p", "MainPID", "-p", "NRestarts"], timeout=8),
        sp.check_output(["docker", "inspect", "--format",
                         "{{.Id}} {{.State.Status}} {{.RestartCount}}", "us2-candidate-newapi-v1"], timeout=8),
    )


def update(path, content):
    info = path.stat()
    with tempfile.NamedTemporaryFile(dir=path.parent, prefix=".studio-entry-", delete=False) as file:
        staged = Path(file.name)
        try:
            os.fchown(file.fileno(), info.st_uid, info.st_gid)
            os.fchmod(file.fileno(), info.st_mode & 0o777)
            file.write(content)
            file.flush()
            os.fsync(file.fileno())
            os.replace(staged, path)
        finally:
            staged.unlink(missing_ok=True)


def create(path, content, mode):
    with path.open("xb") as file:
        os.fchmod(file.fileno(), mode)
        file.write(content)


def replace_once(text, old, new):
    require(text.count(old) == 1, f"Unexpected route layout: {old[:90]}")
    return text.replace(old, new, 1)


def routes_for(before, plan):
    text = before.decode()
    home = re.search(r"(?ms)^location = /video-canvas/workbench/ \{\n.*?^\}", text)[0]
    text = replace_once(text, home, home.replace("    charset utf-8;", "    charset utf-8;\n    gzip on;\n    gzip_vary on;"))
    alias = """location = /video-canvas/video {
    absolute_redirect off;
    return 302 /video-canvas/workbench/$is_args$args;"""
    direct = """location = /video-canvas/video {
    absolute_redirect off;
    if ($arg_v = 2) {
        rewrite ^ /video-canvas/workbench/ last;
    }
    return 302 /video-canvas/workbench/$is_args$args;"""
    text = replace_once(text, alias, direct)
    api = plan["deps"][0]["file"]
    template = re.search(r"(?ms)^location = " + re.escape(PREFIX + "js/" + api) + r" \{\n.*?^\}", text)[0]
    gzipped = template.replace("    charset utf-8;", "    charset utf-8;\n    gzip on;\n    gzip_types application/javascript;\n    gzip_vary on;")
    add = [gzipped, *(gzipped.replace(api, file).replace(str(WEB), str(LEGACY_WEB)) for file in (plan["appFile"], plan["deps"][1]["file"]))]
    return replace_once(text, template, "\n\n".join(add)).encode()


def nginx_test():
    sp.run([str(NGINX), "-t", "-p", str(BASE / "run") + "/", "-c", str(CONFIG)], timeout=10, check=True)


def reload():
    sp.run(["systemctl", "reload", UNIT], timeout=12, check=True)


def verify(plan, expected, live):
    status, head, body = curl(PREFIX)
    require(status == 200 and body == expected and head["cache-control"] == "no-store", "Workbench document mismatch")
    status, head, body = curl("/video-canvas/video?v=2")
    if live:
        require(status == 200 and body == expected and "location" not in head, "Current portal entry still redirects")
    else:
        require(status == 302 and head["location"] == PREFIX + "?v=2", "Previous entry redirect was not restored")
    status, head, _ = curl("/video-canvas/video?legacy=1")
    require(status == 302 and head["location"] == PREFIX + "?legacy=1", "Legacy entry changed")
    require(sha(curl("/video-canvas/canvas")[2]) == plan["canvas"], "Canvas prewarm document changed")
    require(curl("/nginx-health")[2].strip() == b"healthy", "Ingress unhealthy")
    require(curl("/api/video-studio/context")[0] == 401, "Studio authentication response changed")
    if live:
        assets = [{"file": plan["appFile"], "digest": plan["appFile"].split(".")[1]}, *plan["deps"]]
        for asset in assets:
            route = PREFIX + "js/" + asset["file"]
            status, head, body = curl(route)
            require(status == 200 and sha(body) == asset["digest"], f"Module mismatch: {route}")
            require("immutable" in head.get("cache-control", "") and head.get("content-encoding") == "gzip",
                    f"Module compression or cache header missing: {route}")


def switch(rollback):
    plan = json.loads((RELEASE / "manifest.json").read_bytes())
    for p in (HTML, ROUTES):
        require(p.resolve(strict=True) == p and p.stat().st_nlink == 1, f"Unexpected active file: {p}")
    require(sha(CANVAS.read_bytes()) == plan["canvas"], "Canvas document differs; recheck active release")
    require(re.fullmatch(r"app\.[a-f0-9]{64}\.js", plan["appFile"]), "Invalid app filename")
    current_html, current_routes = HTML.read_bytes(), ROUTES.read_bytes()
    state = service_state()
    require(b"ActiveState=active" in state[0] and b" running " in state[1], "Production services not running")
    receipt = RELEASE / "backup-stamp"
    if rollback:
        stamp = receipt.read_text().strip()
        require(re.fullmatch(r"\d{8}T\d{6}Z", stamp), "Invalid backup stamp")
    else:
        stamp = datetime.now(timezone.utc).strftime("%Y%m%dT%H%M%SZ")
    html_backup, route_backup = [p.with_name(f"{p.name}.before-{NAME}-{stamp}") for p in (HTML, ROUTES)]
    if rollback:
        old_html, old_routes = html_backup.read_bytes(), route_backup.read_bytes()
        require(sha(old_html) == plan["documentBefore"] and sha(old_routes) == plan["configBefore"], "Backup mismatch")
        require(sha(current_html) == plan["documentAfter"] and current_routes == routes_for(old_routes, plan),
                "A newer Workbench deployment is active; stop")
        target_html, target_routes = old_html, old_routes
    else:
        require(sha(current_html) == plan["documentBefore"] and sha(current_routes) == plan["configBefore"], "Active baseline changed; stop")
        target_html, target_routes = (RELEASE / "index.html").read_bytes(), routes_for(current_routes, plan)
        require(sha(target_html) == plan["documentAfter"], "Candidate HTML mismatch")
        candidate = (RELEASE / plan["appFile"]).read_bytes()
        require(sha(candidate) == plan["appFile"].split(".")[1], "Candidate app mismatch")
        for asset in plan["deps"] + [{"file": plan["old"], "digest": plan["old"].split(".")[1]}]:
            status, _, data = curl(PREFIX + "js/" + asset["file"])
            require(status == 200 and sha(data) == asset["digest"], f"Baseline module mismatch: {asset['file']}")
        create(html_backup, current_html, 0o600)
        create(route_backup, current_routes, 0o600)
        create(receipt, (stamp + "\n").encode(), 0o600)
        create(LEGACY_WEB / (PREFIX.lstrip("/") + "js/" + plan["appFile"]), candidate, 0o644)
    require(HTML.read_bytes() == current_html and ROUTES.read_bytes() == current_routes, "Concurrent change detected")
    wrote_config = wrote_html = reloaded = False
    try:
        update(ROUTES, target_routes)
        wrote_config = True
        nginx_test()
        if not rollback:
            update(HTML, target_html)
            wrote_html = True
        reload()
        reloaded = True
        if rollback:
            update(HTML, target_html)
            wrote_html = True
        time.sleep(0.6)
        verify(plan, target_html, not rollback)
        require(service_state() == state, "Service process or restart count changed")
    except BaseException:
        if wrote_config and ROUTES.read_bytes() == target_routes:
            update(ROUTES, current_routes)
            if reloaded:
                nginx_test()
                reload()
        if wrote_html and HTML.read_bytes() == target_html:
            update(HTML, current_html)
        raise
    print(json.dumps({
        "state": "rolled_back" if rollback else "active", "entry": str(HTML), "config": str(ROUTES),
        "html_backup": str(html_backup), "config_backup": str(route_backup), "sha256": sha(target_html),
        "nginx_reloaded": True, "services_restarted": False,
    }))


if __name__ == "__main__":
    require(socket.gethostname() == "ser177572288603" and os.geteuid() == 0, "Incorrect server or user")
    require(Path(__file__).resolve().parent == RELEASE, "Incorrect release path")
    require(len(sys.argv) == 2 and sys.argv[1] in ("apply", "rollback"), "Expected apply or rollback")
    with (BASE / ".canvas-static.lock").open("rb") as lock:
        fcntl.flock(lock, fcntl.LOCK_EX | fcntl.LOCK_NB)
        switch(sys.argv[1] == "rollback")
