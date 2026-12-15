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
temp = root / ".studio-contract-20261214-r5.tmp"
expected = "47cf3176b2518a35b20e3168695a0ba714540563a5f4732fc3e9d6b3508f51e0"

def check(condition, reason):
    if not condition:
        raise RuntimeError(reason)

def sha(data):
    return hashlib.sha256(data).hexdigest()

def probe(suffix, target):
    data = subprocess.check_output(["curl", "-fsS", "--max-time", "8", "--resolve",
                                    "api.yisama.asia:443:127.0.0.1", "https://api.yisama.asia/video-canvas/" + suffix])
    check(sha(data) == target, "ingress mismatch: " + suffix)

def switch(source, old, new):
    with temp.open("xb") as f:
        f.write(source.read_bytes())
        f.flush()
        os.fsync(f.fileno())
    temp.chmod(0o644)
    check(sha(temp.read_bytes()) == new and sha(entry.read_bytes()) == old, "release collision")
    os.replace(temp, entry)

check(os.geteuid() == 0 and os.uname().nodename.split(".")[0] == "ser336289360532", "wrong server")
check(entry.resolve() == entry and dist.resolve() == dist, "unexpected paths")
raw = (stage / "manifest.json").read_bytes()
check(sha(raw) == expected, "manifest changed")
manifest = json.loads(raw)
before, after = manifest["before"], manifest["after"]
with (base / ".studio-static-release.lock").open("rb") as a, (base / ".canvas-static.lock").open("rb") as b:
    for lock in (a, b):
        fcntl.flock(lock, fcntl.LOCK_EX | fcntl.LOCK_NB)
    if sys.argv[1] == "rollback":
        backup = root / (stage / "backup-name").read_text()
        check(backup.parent == root and backup.name.startswith("index.html.before-studio-contract-"), "backup path")
        switch(backup, after, before)
        probe("canvas", before)
        print("restored", before)
    elif sys.argv[1] == "apply":
        current = entry.read_bytes()
        check(sha(current) == before and not temp.exists(), "entry changed")
        probe("canvas", before)
        for item in manifest["files"]:
            src, dst = item["old"], item["asset"]
            check(src.endswith(sha((dist/src).read_bytes()) + ".js"), "old asset changed")
            check(sha((stage/dst).read_bytes()) == item["hash"] and not (dist/dst).exists(), "staged file mismatch")
            check(current.count(src.encode()) == item["count"], "reference count mismatch")
            current = current.replace(src.encode(),dst.encode())
        check(current == (stage/"index.html").read_bytes() and sha(current) == after, "unexpected entry change")
        backup = root / ("index.html.before-studio-contract-" + time.strftime("%Y%m%dT%H%M%SZ", time.gmtime()))
        check(not backup.exists(), "backup collision")
        shutil.copy2(entry, backup)
        check(sha(backup.read_bytes()) == before, "backup changed")
        with (stage / "backup-name").open("x") as f:
            f.write(backup.name)
        print("backup", backup, flush=True)
        for item in manifest["files"]:
            asset = item["asset"]
            with (dist/asset).open("xb") as f:
                f.write((stage/asset).read_bytes())
            (dist/asset).chmod(0o644)
            probe(dist.name + "/" + asset, item["hash"])
        switch(stage/"index.html", before, after)
        try:
            probe("canvas", after)
            probe("index.html", after)
        except Exception:
            switch(backup, after, before)
            probe("canvas", before)
            raise
        print("active", after)
    else:
        raise ValueError("apply or rollback")
