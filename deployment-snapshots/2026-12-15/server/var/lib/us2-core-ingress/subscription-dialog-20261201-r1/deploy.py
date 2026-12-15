import fcntl
import gzip
import hashlib
import json
import os
import socket
import stat
import subprocess
import sys
import tempfile
import time
from pathlib import Path

BASE = Path("/var/lib/us2-core-ingress")
HERE = BASE / "subscription-dialog-20261201-r1"
CONF = Path("/srv/us2-core-cutover-v1/ingress/http/nginx.production-ui-20261124-r1.conf")
NGINX = Path("/srv/us2-core-cutover-v1/candidate-release-ad999d9f0aef444e/bin/nginx")
UNIT = "us2-core-ingress.service"
PREFIX = "/site/console-performance-20261113/static/js/"
ASSETS = Path("/var/www/yisama-site-20261025T155517Z" + PREFIX)
BACKUP = CONF.with_name(CONF.name + ".before-subscription-dialog-20261201-r1")
HOST = "api.yisama.asia"


def require(ok, message):
    if not ok:
        raise RuntimeError(message)


def sha(data):
    return hashlib.sha256(data).hexdigest()


def run(*args):
    return subprocess.check_output(args, timeout=20)


def origin(path):
    return run("curl", "--noproxy", "*", "--resolve", HOST + ":443:127.0.0.1",
               "-fsS", "--max-time", "8", "https://" + HOST + path)


def check_html(entry):
    for _ in range(12):
        if (PREFIX + entry).encode() in origin("/wallet"):
            return
        time.sleep(.25)
    raise RuntimeError("Wallet HTML is not serving the expected entry")


def swap(expected, replacement):
    src = CONF.stat()
    f = tempfile.NamedTemporaryFile(dir=CONF.parent, prefix=".subscription-dialog-", delete=False)
    tmp = Path(f.name)
    try:
        with f:
            f.write(replacement)
            f.flush()
            os.fchown(f.fileno(), src.st_uid, src.st_gid)
            os.fchmod(f.fileno(), stat.S_IMODE(src.st_mode))
            os.fsync(f.fileno())
        run(str(NGINX), "-p", str(BASE / "run") + "/", "-t", "-c", str(tmp))
        require(CONF.read_bytes() == expected, "Nginx config changed during release")
        os.replace(tmp, CONF)
    finally:
        tmp.unlink(missing_ok=True)


def reload(entry):
    run("systemctl", "reload", UNIT)
    require(run("systemctl", "is-active", UNIT).strip() == b"active", "Nginx is inactive")
    check_html(entry)


def main(action, expected_manifest):
    require(socket.gethostname().split(".")[0] == "ser177572288603" and HERE == Path(__file__).resolve().parent,
            "Wrong release host or directory")
    raw = (HERE / "manifest.json").read_bytes()
    require(sha(raw) == expected_manifest, "Manifest mismatch")
    m = json.loads(raw)
    old = (PREFIX + m["oldMain"]).encode()
    new = (PREFIX + m["main"]).encode()
    current = CONF.read_bytes()
    if action == "rollback":
        original = BACKUP.read_bytes()
        require(original.count(old) == 1 and current == original.replace(old, new), "Config changed; no rollback")
        swap(current, original)
        reload(m["oldMain"])
        return
    require(action == "apply", "Unknown action")
    require(current.count(old) == 1 and new not in current, "Unexpected entry mapping")
    check_html(m["oldMain"])
    require(sha(origin(PREFIX + m["oldMain"])).startswith("78ae81423f"), "Old entry differs")
    require(sha(origin(PREFIX + "async/" + m["oldChunk"])) == "ed124aa91843935b06917538aa59d017b38736977a3016a3aa058f395280be89",
            "Old wallet asset differs")
    require(not BACKUP.exists(), "Unexpected existing backup")
    os.link(CONF, BACKUP)
    for name, checksum in m["files"].items():
        data = (HERE / name).read_bytes()
        require(sha(data) == checksum, f"Candidate asset corrupt: {name}")
        rel = ("async/" if name.startswith("8422.") else "") + name
        dst = ASSETS / rel
        if not dst.exists():
            with tempfile.NamedTemporaryFile(dir=dst.parent) as f:
                f.write(data)
                f.flush()
                os.fchmod(f.fileno(), 0o644)
                os.link(f.name, dst)
        require(not dst.is_symlink() and sha(dst.read_bytes()) == checksum, f"Origin file mismatch: {rel}")
        if name.endswith(".gz"):
            require(sha(gzip.decompress(data)) == m["files"][name[:-3]], f"Gzip mismatch: {name}")
        else:
            require(sha(origin(PREFIX + rel)) == checksum, f"Origin response mismatch: {rel}")
    candidate = current.replace(old, new)
    swap(current, candidate)
    try:
        reload(m["main"])
        require(json.loads(origin("/api/status"))["success"] is True, "API health failed")
    except (OSError, ValueError, RuntimeError, subprocess.SubprocessError):
        swap(candidate, current)
        reload(m["oldMain"])
        print("Frontend entry restored", flush=True)
        raise
    print(f"Wallet entry {m['main']}; chunk {m['chunk']}; Nginx backup {BACKUP}")


if __name__ == "__main__":
    with (BASE / ".canvas-static.lock").open("rb") as lock:
        fcntl.flock(lock, fcntl.LOCK_EX | fcntl.LOCK_NB)
        main(*sys.argv[1:])
