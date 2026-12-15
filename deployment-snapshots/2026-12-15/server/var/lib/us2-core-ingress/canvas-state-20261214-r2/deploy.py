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
before = "d0c2b499c28978944b9f753b4d8617dfe8a39a26e0aeefec33320872364e1c81"
after = "e52269a5692d743b51da53151be1076cec19106ab00fc4838bb9fab8ef015654"
asset_hash = "8dbe9a3463e3fd06251341636bb7de77958ff052efef288e4bf7181b18af28d6"
old = "canvas-media-retry-b7e8a2b9817ba4207a031884b986f820a79a8dc1ee3372048883c6f5d3f9c063.js"
asset = f"canvas-media-state-{asset_hash}.js"
tmp = root / ".canvas-state-20261214-r2.tmp"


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
check(manifest == dict(old=old, asset=asset, before=before, after=after, hash=asset_hash), "manifest mismatch")
check(old.endswith(digest((dist / old).read_bytes()) + ".js"), "old module changed")
with (base / ".studio-static-release.lock").open("rb") as lock1, (base / ".canvas-static.lock").open("rb") as lock2:
    for lock in (lock1, lock2):
        fcntl.flock(lock, fcntl.LOCK_NB | fcntl.LOCK_EX)
    if sys.argv[1] == "rollback":
        backup = root / (stage / "backup-name").read_text()
        check(backup.parent == root and backup.name.startswith("index.html.before-media-state-"), "backup path")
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
        backup = root / ("index.html.before-media-state-" + time.strftime("%Y%m%dT%H%M%SZ", time.gmtime()))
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
