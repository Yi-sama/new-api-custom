import datetime as dt
import fcntl
import gzip
import hashlib
import json
import os
from pathlib import Path
import shutil
import subprocess
import sys
import time
import urllib.request

HERE = Path(__file__).resolve().parent
BIN = Path("/srv/us2-core-cutover-v1/candidate-release-ad999d9f0aef444e/bin/new-api")
SVC = "us2-candidate-newapi-v1"
OLD = "5291b2eae5e64da4f548bd5e75892f450cde9ca24919d3f5f51d49897be030b6"
NEW = "4b2094f2aa87f300f7499262c39ab40699d35749fb59abd14674652ecd2b59f2"
PACK = "7b5a1e5398cbcef5d66cfd698dd647ca5deb87d2bb8478d113ec93c1cc19bd07"
MODEL = "Y2-dola2.5-720-69d17e23-v1"
STATE = HERE / "before.json"
NEXT = BIN.with_name("new-api.next-studio-frame-20261214-r3")


def run(*args, **kwargs):
    return subprocess.run(args, check=True, text=True, capture_output=True, **kwargs).stdout.strip()


def check(condition, why):
    if not condition:
        raise RuntimeError(why)


def sha(file):
    return run("sha256sum", str(file)).split()[0]


def sql(statement):
    result = run("docker", "exec", "-i", "us2-core-postgres-v1", "sh", "-c",
                 'exec psql -XqAt -U "$POSTGRES_USER" -d newapi -v ON_ERROR_STOP=1',
                 input=f"BEGIN READ ONLY; SET LOCAL statement_timeout='4s'; {statement}; ROLLBACK;")
    return json.loads(result)


def api(endpoint):
    with urllib.request.urlopen("http://127.0.0.1:32794/api/" + endpoint, timeout=6) as response:
        body = json.load(response)
    check(body.get("success") is True, endpoint + " not ready")
    return body["data"]


def catalog():
    rows = api("pricing")
    prices = {x["model_name"]: x.get("video_pricing") for x in rows if x["model_name"].startswith("Y2-")}
    check(prices and all(prices.values()), "Y2 pricing empty")
    return prices


def status():
    row = json.loads(run("docker", "inspect", "-f", "{{json .State}}", SVC))
    check(row["Running"] and not row["OOMKilled"], "newapi not healthy")
    check(run("docker", "port", SVC, "3000/tcp") == "127.0.0.1:32794", "newapi port mismatch")
    return row


def resources():
    mem = int(run("awk", "/^MemAvailable:/ {print $2}", "/proc/meminfo"))
    check(mem > 2 * 1024**2 and shutil.disk_usage(BIN.parent).free > 2 * 1024**3, "low headroom")
    print("available MiB", mem // 1024, flush=True)


def fingerprints():
    return sql("""SELECT json_build_object(
        'prices',(SELECT md5(string_agg(key||value,'|' ORDER BY key)) FROM options
                 WHERE key IN ('ModelPrice','GroupRatio','GroupGroupRatio','ModelRatio')),
        'profiles',(SELECT md5(string_agg(model_name||parameters,'|' ORDER BY model_name))
                    FROM models WHERE model_name LIKE 'Y2-%' AND deleted_at IS NULL),
        'gway',(SELECT json_agg(status ORDER BY id) FROM channels WHERE id IN (59,91)),
        'target',(SELECT md5(parameters) FROM models WHERE model_name='Y2-dola2.5-720-69d17e23-v1'
                  AND deleted_at IS NULL AND status=1))""")


def running():
    return dict(line.split() for line in run("docker", "ps", "--format", "{{.Names}} {{.ID}}").splitlines())


def prepare():
    check(not STATE.exists() and not NEXT.exists(), "preparation already exists")
    check(not BIN.is_symlink() and sha(BIN) == OLD, "unexpected live binary")
    check(sha("/proc/%s/exe" % status()["Pid"]) == OLD, "unexpected running binary")
    check(sha(HERE / "new-api.gz") == PACK, "archive checksum mismatch")
    resources()
    with gzip.open(HERE / "new-api.gz", "rb") as src, NEXT.open("xb") as dst:
        shutil.copyfileobj(src, dst, 1024**2)
        dst.flush()
        os.fsync(dst.fileno())
    os.chmod(NEXT, 0o755)
    check(sha(NEXT) == NEW, "candidate checksum mismatch")
    stamp = dt.datetime.now(dt.timezone.utc).strftime("%Y%m%dT%H%M%SZ")
    backup = BIN.with_name("new-api.bak-studio-frame-" + stamp)
    check(not backup.exists(), "backup name collision")
    shutil.copy2(BIN, backup)
    check(sha(backup) == OLD and sha(BIN) == OLD, "backup mismatch")
    before = dict(backup=str(backup), prices=catalog(), hashes=fingerprints(), containers=running(),
                  started=status()["StartedAt"])
    with STATE.open("x") as f:
        json.dump(before, f)
    print("prepared", backup, "Y2", len(before["prices"]), "target", before["prices"].get(MODEL))


def verify(before, expected):
    state = status()
    check(sha("/proc/%s/exe" % state["Pid"]) == expected and sha(BIN) == expected, "version mismatch")
    api("status")
    prices = catalog()
    common = prices.keys() & before["prices"].keys()
    changed = [k for k in common if prices[k] != before["prices"][k]]
    hashes = fingerprints()
    after = running()
    print(json.dumps({"running_sha": expected, "started": state["StartedAt"], "target": prices.get(MODEL),
                      "models": len(prices), "common": len(common), "changed_prices": changed,
                      "unchanged": {k: v == hashes[k] for k, v in before["hashes"].items()},
                      "container_changes": sorted(k for k in before["containers"].keys() | after.keys()
                                                  if before["containers"].get(k) != after.get(k))}), flush=True)
    check(not changed and hashes["target"] == before["hashes"]["target"], "pricing changed; inspect")
    check(after[SVC] == before["containers"][SVC], "container changed")
    print(run("free", "-h"), flush=True)


def low_traffic():
    for _ in range(45):
        active, holds = sql("""SELECT json_build_array(
            (SELECT count(*) FROM studio_jobs WHERE status IN ('submitting','dispatching','running','queued')),
            (SELECT count(*) FROM wallet_pre_consume_records WHERE status='pending'
             AND created_at > extract(epoch FROM now())-600))""")
        if not active and not holds:
            print("no studio submissions or recent pending wallet holds", flush=True)
            return
        time.sleep(2)
    raise RuntimeError("no quiet interval; service was not switched")


def switch(before, rollback):
    src, dst = (NEW, OLD) if rollback else (OLD, NEW)
    backup = Path(before["backup"])
    check(backup.parent == BIN.parent and sha(backup) == OLD, "backup unavailable")
    check(sha(BIN) == src, "another release is present")
    if rollback:
        check(not NEXT.exists(), "unexpected candidate in rollback")
        shutil.copy2(backup, NEXT)
    else:
        check(status()["StartedAt"] == before["started"], "service changed since preparation")
        check(sha("/proc/%s/exe" % status()["Pid"]) == OLD, "another backend is running")
        check(fingerprints()["target"] == before["hashes"]["target"], "target changed")
        api("status")
    check(sha(NEXT) == dst, "invalid replacement")
    resources()
    if not rollback:
        low_traffic()
    check(sha(BIN) == src and sha(NEXT) == dst, "concurrent release")
    os.replace(NEXT, BIN)
    print("binary swapped; restarting only", SVC, flush=True)
    print(run("docker", "restart", "--timeout", "135", SVC, timeout=165), flush=True)
    for _ in range(35):
        try:
            api("status")
            break
        except (OSError, ValueError, RuntimeError):
            time.sleep(1)
    else:
        raise RuntimeError("newapi did not recover, inspect before rollback")
    verify(before, dst)


if __name__ == "__main__":
    check(os.geteuid() == 0 and run("hostname", "-s") == "ser336289360532", "wrong host")
    os.umask(0o077)
    with open(__file__, "rb") as lock:
        fcntl.flock(lock, fcntl.LOCK_EX | fcntl.LOCK_NB)
        action = sys.argv[1]
        if action == "prepare":
            prepare()
        elif action in ("apply", "rollback"):
            switch(json.loads(STATE.read_text()), action == "rollback")
        elif action == "verify":
            verify(json.loads(STATE.read_text()), NEW)
        else:
            raise SystemExit("prepare | apply | verify | rollback")
