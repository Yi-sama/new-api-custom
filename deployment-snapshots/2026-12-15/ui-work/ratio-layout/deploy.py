import fcntl
import hashlib
import json
import os
from pathlib import Path
import shutil
import subprocess
import sys
import time

stage = Path(__file__).resolve().parent
base = Path("/var/lib/us2-core-ingress")
root = base / "ui-20261124-r1/studio-history-source-20261124-r1/video-canvas"
dist = root / "history-source-dist-20261124-r1"
entry = root / "index.html"
manifest = json.loads((stage / "manifest.json").read_text())
before = "02527b4eb2f5aff3b24a742108ac318443303a918ed5daa6284fd30975b8577d"
after = "6b39fa7137e293f6d4539adaf39c4916d6f86326aa139d460e6f9b70e2c79248"
asset_hash = "4c7920d8023f8245d110361711b4ee3e0bdf2a0dd75e39ed6c7cd661cd463352"
notice_hash = "21cd96eefeaa0d657e12410db7b138f2e2b9851a1c9ee5e9acad2e5741563220"
old = "canvas-video-frame-24d3d8289a0b081a4530f05b01e8aa900df6fa1253c7787f08c04e6c2cc19be4.js"
asset = f"canvas-video-layout-{asset_hash}.js"
notice = f"studio-notice-cause-{notice_hash}.js"
tmp = root / ".studio-layout-20261214-r4.tmp"


def check(ok, description):
    if not ok:
        raise RuntimeError(description)


def digest(data):
    return hashlib.sha256(data).hexdigest()


def probe(path, expected):
    data = subprocess.check_output(["curl", "-fsS", "--max-time", "8", "--resolve",
                                    "api.yisama.asia:443:127.0.0.1", "https://api.yisama.asia/video-canvas/" + path])
    check(digest(data) == expected, "nginx response differs: " + path)


def activate(source, current, desired):
    with tmp.open("xb") as target:
        target.write(source.read_bytes())
        target.flush()
        os.fsync(target.fileno())
    tmp.chmod(0o644)
    check(digest(tmp.read_bytes()) == desired and digest(entry.read_bytes()) == current, "concurrent change")
    os.replace(tmp, entry)


check(os.geteuid() == 0 and os.uname().nodename.split(".")[0] == "ser336289360532", "wrong host")
check(entry.resolve() == entry and dist.resolve() == dist, "unexpected paths")
check(manifest == dict(old=old, asset=asset, before=before, after=after, hash=asset_hash,
                       noticeHash=notice_hash, noticeAsset=notice), "manifest mismatch")
check(notice.endswith(digest((dist / notice).read_bytes()) + ".js"), "notice module changed")
check(old.endswith(digest((dist / old).read_bytes()) + ".js"), "old module changed")
with (base / ".studio-static-release.lock").open("rb") as lock1, (base / ".canvas-static.lock").open("rb") as lock2:
    for lock in (lock1, lock2):
        fcntl.flock(lock, fcntl.LOCK_NB | fcntl.LOCK_EX)
    if sys.argv[1] == "rollback":
        backup = root / (stage / "backup-name").read_text()
        check(backup.parent == root and backup.name.startswith("index.html.before-studio-layout-"), "backup path")
        activate(backup, after, before)
        probe("canvas", before)
        print("restored", before)
    elif sys.argv[1] == "apply":
        current = entry.read_bytes()
        updated = (stage / "index.html").read_bytes()
        script = (stage / asset).read_bytes()
        check(digest(current) == before and digest(updated) == after and digest(script) == asset_hash, "checksum mismatch")
        check(current.count(old.encode()) == 4 and current.replace(old.encode(), asset.encode()) == updated, "unexpected changes")
        check(not (dist / asset).exists() and not tmp.exists(), "target already exists")
        probe("canvas", before)
        backup = root / ("index.html.before-studio-layout-" + time.strftime("%Y%m%dT%H%M%SZ", time.gmtime()))
        check(not backup.exists(), "backup exists")
        shutil.copy2(entry, backup)
        check(digest(backup.read_bytes()) == before, "backup mismatch")
        with (stage / "backup-name").open("x") as f:
            f.write(backup.name)
        print("backup", backup, flush=True)
        with (dist / asset).open("xb") as out:
            out.write(script)
        (dist / asset).chmod(0o644)
        probe(dist.name + "/" + asset, asset_hash)
        probe(dist.name + "/" + notice, notice_hash)
        activate(stage / "index.html", before, after)
        try:
            probe("canvas", after)
            probe("index.html", after)
        except Exception:
            activate(backup, after, before)
            probe("canvas", before)
            raise
        print("active", after, asset)
    else:
        raise ValueError("expected apply or rollback")
