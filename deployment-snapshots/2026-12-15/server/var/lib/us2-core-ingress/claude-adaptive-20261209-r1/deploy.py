"""Guarded binary-only deployment of the Claude adaptive-thinking fix."""
from pathlib import Path
import copy
import json
import os
import shutil
import socket
import sys
import time

ROOT = Path("/srv/us2-core-cutover-v1/candidate-release-ad999d9f0aef444e")
RELEASE = Path("/var/lib/us2-core-ingress/claude-adaptive-20261209-r1")
BEFORE = "acb2c045df62ec8275c3fd558b36c447024e60b0cd47653a6fa49648846bdbcb"
AFTER = "2eab472e81206081e88c3e23c1a49d4e1aee034474439ffc713471bb41a10e53"
sys.path.insert(0, str(ROOT / "image-price-restore-20261209-r1"))
import release as r


def stable_state(value):
    result = copy.deepcopy(value)
    for channel in result["channels"]:
        settings = json.loads(channel["settings"] or "{}")
        settings.pop("upstream_model_update_last_check_time", None)
        channel["settings"] = settings
    return result


def catalog(base):
    rows = copy.deepcopy(r.request(base + "/api/pricing")["data"])
    for row in rows:
        row.pop("pricing_version", None)
        for field in ("enable_groups", "supported_endpoint_types"):
            if isinstance(row.get(field), list):
                row[field] = sorted(row[field], key=str)
    return sorted(rows, key=lambda row: row["model_name"])


def replace(source):
    pending = r.BINARY.with_name("new-api.next-claude-adaptive")
    with pending.open("xb") as output, source.open("rb") as incoming:
        shutil.copyfileobj(incoming, output)
        output.flush()
        os.fsync(output.fileno())
    os.chmod(pending, 0o755)
    os.replace(pending, r.BINARY)


def verify(expected):
    before = json.loads((RELEASE / "before.json").read_text())
    assert r.sha(r.BINARY) == expected
    assert r.run(["docker", "exec", r.CONTAINER, "sha256sum", "/new-api"]).split()[0] == expected
    assert r.sha(r.COMPOSE) == before["compose_sha"], "Compose changed"
    assert stable_state(r.state()) == stable_state(before["db"]), "Configuration changed"
    now = r.containers()
    assert all(now.get(name) == value for name, value in before["containers"].items()
               if name != r.CONTAINER), "Unrelated container changed"
    info = json.loads(r.run(["docker", "inspect", r.CONTAINER]))[0]
    assert info["State"]["Running"] and not info["State"]["OOMKilled"]
    for base in (r.LOCAL, "https://api.yisama.asia"):
        assert r.request(base + "/api/status")["success"]
        assert catalog(base) == before["catalog"], "Price catalog changed: " + base
    print("VERIFIED binary, local/public health, all prices, channel/model/options state, other containers")


def main():
    assert socket.gethostname() == "ser336289360532" and os.geteuid() == 0
    action = sys.argv[1]
    assert action in ("apply", "verify", "rollback")
    if action == "verify":
        verify(AFTER)
        return
    r.resources()
    expected = AFTER if action == "rollback" else BEFORE
    assert r.sha(r.BINARY) == expected, "Live baseline changed; stop"
    assert r.run(["docker", "exec", r.CONTAINER, "sha256sum", "/new-api"]).split()[0] == expected
    if action == "apply":
        assert r.sha(RELEASE / "new-api.build") == AFTER
        active = r.db("""SELECT json_build_object(
          'submitting',(SELECT count(*) FROM studio_jobs WHERE status IN ('queued','running')),
          'untracked',(SELECT count(*) FROM tasks WHERE status NOT IN ('SUCCESS','FAILURE')
            AND (task_id IS NULL OR task_id='')))""")
        assert active == {"submitting": 0, "untracked": 0}, "Submission in flight; wait"
        assert r.request(r.LOCAL + "/api/status")["success"]
        state = r.state()
        pricing = catalog(r.LOCAL)
        assert catalog("https://api.yisama.asia") == pricing
        binary_backup = r.BINARY.with_name("new-api.before-claude-adaptive-20261209-r1")
        compose_backup = r.COMPOSE.with_name(r.COMPOSE.name + ".before-claude-adaptive-20261209-r1")
        assert not binary_backup.exists() and not compose_backup.exists()
        shutil.copy2(r.BINARY, binary_backup)
        shutil.copy2(r.COMPOSE, compose_backup)
        os.chmod(compose_backup, 0o600)
        r.save(RELEASE / "before.json", {
            "db": state, "catalog": pricing, "containers": r.containers(),
            "compose_sha": r.sha(r.COMPOSE), "binary_backup": str(binary_backup),
            "compose_backup": str(compose_backup), "at": int(time.time()),
            "before": BEFORE, "after": AFTER,
        })
        replace(RELEASE / "new-api.build")
        desired = AFTER
    else:
        before = json.loads((RELEASE / "before.json").read_text())
        backup = Path(before["binary_backup"])
        assert r.sha(backup) == BEFORE and r.sha(r.COMPOSE) == before["compose_sha"]
        replace(backup)
        desired = BEFORE
    r.restart()
    verify(desired)
    print("DEPLOYMENT", action, desired)


if __name__ == "__main__":
    main()
