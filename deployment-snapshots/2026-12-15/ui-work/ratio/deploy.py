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
before = "e52269a5692d743b51da53151be1076cec19106ab00fc4838bb9fab8ef015654"
after = "02527b4eb2f5aff3b24a742108ac318443303a918ed5daa6284fd30975b8577d"
asset_hash = "24d3d8289a0b081a4530f05b01e8aa900df6fa1253c7787f08c04e6c2cc19be4"
notice_hash = "21cd96eefeaa0d657e12410db7b138f2e2b9851a1c9ee5e9acad2e5741563220"
old = "canvas-media-state-8dbe9a3463e3fd06251341636bb7de77958ff052efef288e4bf7181b18af28d6.js"
old_notice = "studio-processing-notice-76cbd3dc9bbf00018f91cbc6683c37b224e229b344936d653dbde4761e29f5ca.js"
asset = f"canvas-video-frame-{asset_hash}.js"
notice = f"studio-notice-cause-{notice_hash}.js"
tmp = root / ".studio-frame-20261214-r3.tmp"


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
                       noticeHash=notice_hash, noticeAsset=notice, oldNotice=old_notice), "manifest mismatch")
check(old_notice.endswith(digest((dist / old_notice).read_bytes()) + ".js"), "notice module changed")
check(old.endswith(digest((dist / old).read_bytes()) + ".js"), "old module changed")
with (base / ".studio-static-release.lock").open("rb") as lock1, (base / ".canvas-static.lock").open("rb") as lock2:
    for lock in (lock1, lock2):
        fcntl.flock(lock, fcntl.LOCK_NB | fcntl.LOCK_EX)
    if sys.argv[1] == "rollback":
        backup = root / (stage / "backup-name").read_text()
        check(backup.parent == root and backup.name.startswith("index.html.before-studio-frame-"), "backup path")
        activate(backup, after, before)
        probe("canvas", before)
        print("restored", before)
    elif sys.argv[1] == "apply":
        current = entry.read_bytes()
        updated = (stage / "index.html").read_bytes()
        script = (stage / asset).read_bytes()
        check(digest(current) == before and digest(updated) == after and digest(script) == asset_hash, "checksum mismatch")
        check(current.count(old.encode()) == 4 and current.count(old_notice.encode())==1 and
              current.replace(old.encode(), asset.encode()).replace(old_notice.encode(), notice.encode()) == updated, "unexpected changes")
        check(not (dist / asset).exists() and not (dist/notice).exists() and not tmp.exists(), "target already exists")
        check(digest((stage/notice).read_bytes())==notice_hash,"notice hash")
        probe("canvas", before)
        backup = root / ("index.html.before-studio-frame-" + time.strftime("%Y%m%dT%H%M%SZ", time.gmtime()))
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
        with (dist/notice).open("xb") as out:
            out.write((stage/notice).read_bytes())
        (dist/notice).chmod(0o644)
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
