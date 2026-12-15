import hashlib
import json
import os
from pathlib import Path
import shutil
import subprocess
import sys
from datetime import datetime, timezone

SITE = Path("/var/www/yisama-site-20261025T155517Z")
RELEASE = Path(__file__).resolve().parent
HTML = SITE / "pricing/index.html"
MANIFEST = json.loads((RELEASE / "manifest.json").read_text())
BACKUP_RECORD = RELEASE / "backup.json"


def digest(data):
    return hashlib.sha256(data).hexdigest()


def require(condition, message):
    if not condition:
        raise RuntimeError(message)


def get(url):
    return subprocess.check_output([
        "curl", "--noproxy", "*", "--resolve", "api.yisama.asia:443:127.0.0.1",
        "-fsS", "--compressed", "--max-time", "15", "https://api.yisama.asia" + url,
    ])


def atomic_html(data):
    target = HTML.with_name(".index.html.video-families-staged")
    with target.open("xb") as output:
        output.write(data)
        output.flush()
        os.fsync(output.fileno())
    shutil.copystat(HTML, target)
    os.replace(target, HTML)


def apply():
    require(not BACKUP_RECORD.exists(), "Release already applied; inspect before continuing")
    current = HTML.read_bytes()
    require(digest(current) == MANIFEST["htmlBefore"], "HTML changed; stop without overwriting")
    source = SITE / "site/pricing/plaza-point-20261210-r2.js"
    require(digest(source.read_bytes()) == MANIFEST["sourceBefore"], "Source changed; stop")
    require(digest((RELEASE / "index.html").read_bytes()) == MANIFEST["htmlAfter"], "Staged HTML mismatch")
    require(get("/nginx-health").strip() == b"healthy", "Pre-deploy ingress health failed")
    require(json.loads(get("/api/status")).get("success"), "Pre-deploy API health failed")
    for name, expected in MANIFEST["assets"].items():
        require(Path(name).name == name, "Invalid asset name")
        data = (RELEASE / name).read_bytes()
        require(digest(data) == expected, "Staged asset mismatch: " + name)
        target = SITE / "site/pricing" / name
        if target.exists():
            require(digest(target.read_bytes()) == expected, "Existing asset mismatch: " + name)
        else:
            with target.open("xb") as output:
                output.write(data)
            target.chmod(0o644)
        require(digest(get("/site/pricing/" + name)) == expected, "Served asset mismatch: " + name)
    backup = HTML.with_name("index.html.before-main-video-families-" +
                            datetime.now(timezone.utc).strftime("%Y%m%dT%H%M%SZ"))
    shutil.copy2(HTML, backup)
    BACKUP_RECORD.write_text(json.dumps({"backup": str(backup)}))
    require(digest(HTML.read_bytes()) == MANIFEST["htmlBefore"], "Concurrent HTML change; stop")
    atomic_html((RELEASE / "index.html").read_bytes())
    try:
        require(digest(get("/pricing")) == MANIFEST["htmlAfter"], "Served HTML mismatch")
        require(get("/nginx-health").strip() == b"healthy", "Post-deploy ingress health failed")
        require(json.loads(get("/api/status")).get("success"), "Post-deploy API health failed")
    except Exception:
        require(digest(HTML.read_bytes()) == MANIFEST["htmlAfter"], "Concurrent change; automatic rollback stopped")
        atomic_html(current)
        raise
    print(json.dumps({"status": "deployed", "backup": str(backup), "service_restarts": 0}))


def rollback():
    record = json.loads(BACKUP_RECORD.read_text())
    require(digest(HTML.read_bytes()) == MANIFEST["htmlAfter"], "Concurrent change; rollback stopped")
    original = Path(record["backup"]).read_bytes()
    require(digest(original) == MANIFEST["htmlBefore"], "Backup mismatch")
    atomic_html(original)
    require(digest(get("/pricing")) == MANIFEST["htmlBefore"], "Rollback serve check failed")
    print("Rolled back main pricing HTML")


if __name__ == "__main__":
    require(len(sys.argv) == 2 and sys.argv[1] in ("apply", "rollback"), "Choose apply or rollback")
    (apply if sys.argv[1] == "apply" else rollback)()
