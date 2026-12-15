"""Switch only the Canvas quote follow-up; retain the active video API."""
import fcntl
import json
import os
import re
import socket
import sys
from pathlib import Path

from rollout import API, BASE, DOCS, DIST, NEW, RELEASE, WEB, api_pid, create, digest, get, replace, require, sha


def main(action, checksum):
    raw = (RELEASE / "quote.json").read_bytes()
    require(sha(raw) == checksum, "Quote manifest changed")
    plan = json.loads(raw)
    require(plan["ns"] == f"/video-canvas/{DIST}/", "Wrong namespace")
    path, urls = DOCS["canvas"]
    original = path.read_bytes()
    undo = action == "rollback"
    before, after = ("after", "before") if undo else ("before", "after")
    require(path.resolve(strict=True) == path and sha(original) == plan[before], "Canvas changed")
    for url in urls:
        get(url, plan[before], cache="no-store")
    get("/video-canvas/video?v=2", plan["workbench"], cache="no-store")
    pid = api_pid()
    require(digest(f"/proc/{pid}/exe") == NEW, f"Unexpected running {API} version")
    asset = plan["asset"]
    require(re.fullmatch(r"studio-quote-[0-9a-f]{64}\.js", asset) and asset.endswith(plan["digest"] + ".js"), "Invalid asset name")
    source = (RELEASE / asset).read_bytes()
    require(sha(source) == plan["digest"], "Asset digest differs")
    target = WEB / DIST / asset
    require(not target.exists() or target.read_bytes() == source, "Asset collision")
    backup = path.with_name("index.html.before-studio-video-quote-20261126-r1")
    wanted = (backup if undo else RELEASE / "quote-canvas.html").read_bytes()
    require(sha(wanted) == plan[after], "Wrong next document")
    if not undo:
        if not target.exists():
            create(target, source, 0o644)
        get(plan["ns"] + asset, plan["digest"], cache="immutable")
        create(backup, original)
    require(path.read_bytes() == original, "Concurrent Canvas edit")
    replace(path, wanted)
    try:
        for url in urls:
            get(url, plan[after], cache="no-store")
        get("/video-canvas/video?v=2", plan["workbench"], cache="no-store")
        require(api_pid() == pid and get("/nginx-health").strip() == b"healthy", "Runtime changed")
    except BaseException:
        if path.read_bytes() == wanted:
            replace(path, original)
        raise
    print(json.dumps({"status": "rolled back" if undo else "active", "document": plan[after], "backup": str(backup), "restarted": False}))


if __name__ == "__main__":
    require(socket.gethostname().split(".")[0] == "ser177572288603" and os.geteuid() == 0 and
            Path(__file__).resolve().parent == RELEASE, "Wrong server or release")
    require(len(sys.argv) == 3 and sys.argv[1] in ("apply", "rollback"), "Expected apply/rollback and manifest digest")
    with (BASE / ".canvas-static.lock").open("rb") as lock:
        fcntl.flock(lock, fcntl.LOCK_EX | fcntl.LOCK_NB)
        main(sys.argv[1], sys.argv[2])
