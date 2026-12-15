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
expected = "3015ba2912e87d240af6a3cfb443420de6a5a0b69c813602a35efb66c511d647"
entries = {"canvas": root / "index.html", "workbench": root / "workbench/index.html"}
routes = {"canvas":"canvas", "workbench":"workbench/"}


def check(ok, reason):
    if not ok:
        raise RuntimeError(reason)


def digest(data):
    return hashlib.sha256(data).hexdigest()


def probe(path, target):
    data = subprocess.check_output(["curl", "-fsS", "--max-time", "10", "--resolve",
                                    "api.yisama.asia:443:127.0.0.1", "https://api.yisama.asia/video-canvas/" + path])
    check(digest(data) == target, "response changed: " + path)


def replace(entry, source, old, new):
    tmp = entry.with_name(".studio-flow-20261214-r6.tmp")
    with tmp.open("xb") as f:
        f.write(source.read_bytes())
        f.flush()
        os.fsync(f.fileno())
    tmp.chmod(0o644)
    check(digest(tmp.read_bytes()) == new and digest(entry.read_bytes()) == old, "release collision")
    os.replace(tmp, entry)


def validate(entries_info):
    for item in entries_info:
        name = item["name"]
        data = entries[name].read_bytes()
        check(digest(data) == item["before"], "entry has changed: " + name)
        probe(routes[name],item["before"])
        for change in item["changes"]:
            src = change["from"]
            if src.endswith(".js"):
                check(src.endswith(digest((dist/src).read_bytes())+".js"),"prior module changed: "+src)
            check(data.count(src.encode()) == change["count"],"reference count mismatch")
            data = data.replace(src.encode(),change["to"].encode())
        data = data.replace(b"</head>",item["link"].encode()+b"\n</head>")
        check(digest(data)==item["after"] and data==(stage/(name+".html")).read_bytes(),"invalid candidate")
    for module in manifest["files"]:
        asset = module["asset"]
        check(not (dist/asset).exists() and digest((stage/asset).read_bytes()) == module["hash"], "module collision")


def publish():
    info = manifest["entries"]
    validate(info)
    stamp=time.strftime("%Y%m%dT%H%M%SZ",time.gmtime())
    backup_name="index.html.before-studio-flow-"+stamp
    for item in info:
        entry=entries[item["name"]]
        backup=entry.with_name(backup_name)
        check(not backup.exists(),"existing backup")
        shutil.copy2(entry,backup)
        check(digest(backup.read_bytes())==item["before"],"backup has changed")
    with (stage/"backup-name").open("x") as f:
        f.write(backup_name)
    print("backups",backup_name,flush=True)
    for module in manifest["files"]:
        asset=module["asset"]
        with (dist/asset).open("xb") as f:
            f.write((stage/asset).read_bytes())
        (dist/asset).chmod(0o644)
        probe(dist.name+"/"+asset,module["hash"])
    changed=[]
    try:
        for item in info:
            name=item["name"]
            replace(entries[name],stage/(name+".html"),item["before"],item["after"])
            changed.append(item)
            probe(routes[name],item["after"])
        probe("index.html",info[0]["after"])
    except Exception:
        for item in reversed(changed):
            entry=entries[item["name"]]
            replace(entry,entry.with_name(backup_name),item["after"],item["before"])
        raise
    print("active", [item["after"] for item in info])


def rollback():
    backup_name=(stage/"backup-name").read_text()
    check(backup_name.startswith("index.html.before-studio-flow-") and Path(backup_name).name==backup_name,"invalid backup")
    for item in manifest["entries"]:
        entry=entries[item["name"]]
        check(digest(entry.read_bytes())==item["after"] and digest(entry.with_name(backup_name).read_bytes())==item["before"],"unexpected release")
    for item in reversed(manifest["entries"]):
        name=item["name"]
        entry=entries[name]
        replace(entry,entry.with_name(backup_name),item["after"],item["before"])
        probe(routes[name],item["before"])
    print("restored both entries")


check(os.geteuid()==0 and os.uname().nodename.split(".")[0]=="ser336289360532","unexpected machine")
check(all(p.resolve()==p for p in [*entries.values(),dist]),"unexpected path")
raw=(stage/"manifest.json").read_bytes()
check(digest(raw)==expected,"manifest mismatch")
manifest=json.loads(raw)
with (base/".studio-static-release.lock").open("rb") as one,(base/".canvas-static.lock").open("rb") as two:
    for lock in (one,two):
        fcntl.flock(lock,fcntl.LOCK_EX|fcntl.LOCK_NB)
    if sys.argv[1]=="apply":
        publish()
    elif sys.argv[1]=="rollback":
        rollback()
    elif sys.argv[1]=="check":
        validate(manifest["entries"])
        print("both live entries and candidate assets validated")
    else:
        raise SystemExit("expected check, apply or rollback")
