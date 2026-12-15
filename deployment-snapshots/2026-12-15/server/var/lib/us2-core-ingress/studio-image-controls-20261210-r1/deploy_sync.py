"""Deploy only complete image metadata; keep existing prices/routes untouched."""
import hashlib
import importlib.util
import json
import os
from pathlib import Path
import shutil
import socket
import subprocess
import sys
import time

RELEASE = Path("/var/lib/us2-core-ingress/studio-image-controls-20261210-r1")
OPS = Path("/opt/us-whitelist/ops/model-success-rates")
SOURCE = OPS / "sync_osodm_images.py"
BASELINE = "8511f36f621d961c8076ed06cedf7d22be91172244d98224f4c82e1256c6b15d"
sys.path.insert(0, str(OPS))
spec = importlib.util.spec_from_file_location("image_control_sync", RELEASE / "sync_osodm_images.py")
sync = importlib.util.module_from_spec(spec)
spec.loader.exec_module(sync)


def sha(path):
    return hashlib.sha256(path.read_bytes()).hexdigest()


def stable(snapshot):
    return {k: snapshot[k] for k in ("channels", "abilities", "prices", "owner_all")}


def stop_timer():
    subprocess.run(["systemctl", "stop", "video-route-health.timer"], check=True, timeout=15)
    for _ in range(60):
        state = subprocess.run(["systemctl", "is-active", "video-route-health.service"],
                               capture_output=True, text=True).stdout.strip()
        if state not in ("active", "activating", "deactivating"):
            return
        time.sleep(2)
    raise RuntimeError("Health service is still running; no source or metadata changed")


def preview():
    snapshot = sync.query(sync.SNAPSHOT)
    catalog = sync.fetch("/api/pricing")
    feeds = {}
    for channel in snapshot["channels"]:
        cid = channel["id"]
        key = sync.query(f"SELECT to_json(key) FROM channels WHERE id={cid} AND md5(key)='{channel['digest']}'")
        feeds[cid] = {m["id"] for m in sync.fetch("/v1/models", key)["data"]}
    state = json.loads((sync.STATE / "osodm-images.json").read_text())
    change = sync.plan(snapshot, state, feeds, catalog)
    assert not change["prices"] and not change["remove_prices"], "Price changed; review before deployment"
    assert all(not c["add"] and not c["remove"] for c in change["channels"]), "Route changed; review before deployment"
    assert all(m["before"] is not None for m in change["models"]), "New model requires review"
    print(json.dumps({"metadata_updates": [m["after"]["model_name"] for m in change["models"]],
                      "prices_changed": False, "routes_changed": False}))
    return snapshot


def main(action):
    assert socket.gethostname() == "ser336289360532" and os.geteuid() == 0
    assert Path(__file__).resolve().parent == RELEASE
    if action == "check":
        assert sha(SOURCE) == BASELINE
        assert not (OPS / "AGENTS.md").exists(), "Existing rules require merge"
        preview()
        return
    try:
        stop_timer()
        if action == "apply":
            assert sha(SOURCE) == BASELINE
            assert not (OPS / "AGENTS.md").exists()
            assert not (RELEASE / "metadata-before.json").exists()
            before = preview()
            sync.save(RELEASE / "metadata-before.json", before)
            shutil.copy2(SOURCE, RELEASE / "sync.before.py")
            temporary = SOURCE.with_suffix(".image-controls-next")
            assert not temporary.exists()
            shutil.copy2(RELEASE / "sync_osodm_images.py", temporary)
            os.replace(temporary, SOURCE)
            shutil.copy2(RELEASE / "AGENTS.md", OPS / "AGENTS.md")
            sync.sync(True)
            after = sync.query(sync.SNAPSHOT)
            sync.save(RELEASE / "metadata-after.json", after)
            assert stable(before) == stable(after), "Unexpected price or route change"
            rows = [m for m in after["models"] if "osodm_image_pricing" in json.loads(m.get("parameters") or "{}")]
            assert len(rows) == 9
            for row in rows:
                profile = json.loads(row["parameters"])["image"]
                assert all(profile.get(k) for k in ("aspect_ratios", "resolutions", "counts")), row["model_name"]
            print("APPLIED: nine complete profiles; prices, routes and owner-all abilities unchanged")
        elif action == "rollback":
            before = json.loads((RELEASE / "metadata-before.json").read_text())
            after = json.loads((RELEASE / "metadata-after.json").read_text())
            current = sync.query(sync.SNAPSHOT)
            assert stable(current) == stable(after), "Routes/prices changed since release"
            assert sha(SOURCE) == sha(RELEASE / "sync_osodm_images.py")
            assert sha(OPS / "AGENTS.md") == sha(RELEASE / "AGENTS.md")
            originals = {m["id"]: m for m in before["models"]}
            changes = []
            for row in after["models"]:
                old = originals.get(row["id"])
                if old and row["parameters"] != old["parameters"]:
                    changes.append({"before": row, "after": old})
            undo = {"models": changes, "channels": [], "prices": {},
                    "remove_prices": []}
            result = subprocess.run(["docker", "exec", "-i", "us2-core-postgres-v1",
                                     "psql", "-Xq", "-U", "postgres", "-d", "newapi", "-v", "ON_ERROR_STOP=1"],
                                    input=sync.transaction(current, undo), text=True, capture_output=True, timeout=15)
            if result.returncode:
                raise RuntimeError(result.stderr)
            os.replace(OPS / "AGENTS.md", RELEASE / "AGENTS.rolled-back.md")
            shutil.copy2(RELEASE / "sync.before.py", SOURCE)
            print("ROLLED BACK: image metadata and sync source only")
        else:
            raise ValueError("Expected check, apply, or rollback")
    finally:
        subprocess.run(["systemctl", "start", "video-route-health.timer"], check=True, timeout=15)


if __name__ == "__main__":
    main(sys.argv[1])
