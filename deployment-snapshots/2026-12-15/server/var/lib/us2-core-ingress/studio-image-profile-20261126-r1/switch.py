"""Activate or roll back the Studio image capabilities on US2."""
import fcntl
import hashlib
import json
import os
from pathlib import Path
import re
import socket
import stat
import subprocess
import sys
import tempfile
from datetime import datetime, timezone

NAME = "studio-image-profile-20261126-r1"
BASE = Path("/var/lib/us2-core-ingress")
RELEASE = BASE / NAME
WEB = BASE / "ui-20261124-r1/studio-history-source-20261124-r1/video-canvas"
DIST = "history-source-dist-20261124-r1"
ROUTE = Path("/srv/us2-core-cutover-v1/candidate-release-ad999d9f0aef444e/routes/workbench.inc")
HOST = "api.yisama.asia"
DOCS = {
    "canvas": (WEB / "index.html", ("/video-canvas/canvas", "/video-canvas/canvas/image-profile-smoke", "/video-canvas/assets")),
    "workbench": (WEB / "workbench/index.html", ("/video-canvas/video?v=2", "/video-canvas/workbench/", "/video-canvas/workbench/index.html")),
}


def require(condition, message):
    if not condition:
        raise RuntimeError(message)


def digest(data):
    return hashlib.sha256(data).hexdigest()


def get(path, expected=None, status=200, cache=None):
    raw = subprocess.check_output(
        ["curl", "--noproxy", "*", "--resolve", f"{HOST}:443:127.0.0.1", "--compressed",
         "-sS", "--max-time", "6", "-D", "-", f"https://{HOST}{path}"], timeout=8)
    head, body = raw.split(b"\r\n\r\n", 1)
    first, *lines = head.decode("latin-1").splitlines()
    headers = dict((key.lower(), val.strip()) for key, val in (line.split(":", 1) for line in lines))
    require(int(first.split()[1]) == status and (not expected or digest(body) == expected), f"Unexpected response: {path}")
    require(not cache or cache in headers.get("cache-control", ""), f"Unexpected cache policy: {path}")
    return body


def services():
    return (
        subprocess.check_output(["systemctl", "show", "us2-core-ingress.service", "-p", "ActiveState", "-p", "MainPID"], timeout=8),
        subprocess.check_output(["docker", "inspect", "-f", "{{.Id}} {{.State.Status}} {{.State.StartedAt}}", "us2-candidate-newapi-v1"], timeout=8),
    )


def sql(query):
    return subprocess.check_output(
        ["docker", "exec", "-i", "us2-core-postgres-v1", "sh", "-c",
         'exec psql -X -qAt -v ON_ERROR_STOP=1 -U "${POSTGRES_USER:-postgres}" -d newapi'],
        input=query, text=True, timeout=10).strip()


def literal(value):
    return "'" + value.replace("'", "''") + "'"


def model_record(profile):
    return (f"id={profile['id']} AND model_name={literal(profile['model'])} "
            "AND status=1 AND name_rule=0 AND sync_official=0 AND deleted_at IS NULL")


def read_profile(profile):
    record = sql("BEGIN READ ONLY;\n"
                 f"SELECT json_build_object('raw',parameters,'updated_time',updated_time) FROM models WHERE {model_record(profile)};\n"
                 "ROLLBACK;\n")
    require(record, "Expected active model metadata not found")
    return json.loads(record)


def validate_route(profile):
    rows = sql("BEGIN READ ONLY;\n"
               'SELECT a."group", a.channel_id, c.type FROM abilities a JOIN channels c ON c.id=a.channel_id '
               f"WHERE a.model={literal(profile['model'])} AND a.enabled AND c.status=1 ORDER BY 1,2;\n"
               "ROLLBACK;\n").splitlines()
    require(rows == [f"{group}|{profile['channel']}|58" for group in sorted(profile["groups"])],
            "Image alias is no longer confined to the verified Web channel")


def change_profile(profile, before, after):
    query = ("BEGIN;\nSET LOCAL lock_timeout = '3s';\n"
             f"UPDATE models SET parameters={literal(after['raw'])}, updated_time={int(after['updated_time'])} "
             f"WHERE {model_record(profile)} AND parameters={literal(before['raw'])} "
             f"AND updated_time={int(before['updated_time'])} RETURNING id;\nCOMMIT;\n")
    require(sql(query) == str(profile["id"]), "Concurrent profile edit; did not overwrite")


def create(path, data, mode=0o600):
    with path.open("xb") as file:
        os.fchmod(file.fileno(), mode)
        file.write(data)
        file.flush()
        os.fsync(file.fileno())


def replace_document(path, data):
    info = path.stat()
    with tempfile.NamedTemporaryFile(dir=path.parent, prefix=".image-profile-", delete=False) as out:
        temp = Path(out.name)
        try:
            os.fchown(out.fileno(), info.st_uid, info.st_gid)
            os.fchmod(out.fileno(), stat.S_IMODE(info.st_mode))
            out.write(data)
            out.flush()
            os.fsync(out.fileno())
            os.replace(temp, path)
        finally:
            temp.unlink(missing_ok=True)


def execute(action, checksum):
    payload = (RELEASE / "manifest.json").read_bytes()
    require(checksum is None or digest(payload) == checksum, "Manifest hash mismatch")
    m = json.loads(payload)
    require(m["release"] == NAME and m["ns"] == f"/video-canvas/{DIST}/"
            and digest(ROUTE.read_bytes()) == m["route"], "Unexpected active route")
    require(set(m["docs"]) == set(DOCS), "Unexpected documents")
    rollback = action == "rollback"
    prior, target = ("after", "before") if rollback else ("before", "after")
    stamp = datetime.now(timezone.utc).strftime("%Y%m%dT%H%M%SZ")
    receipt = RELEASE / "backup.json"
    backup = json.loads(receipt.read_bytes()) if rollback else {"stamp": stamp}
    require(re.fullmatch(r"\d{8}T\d{6}Z", backup["stamp"]), "Invalid backup timestamp")
    docs = {}
    for key, (file, paths) in DOCS.items():
        require(file.resolve(strict=True) == file and file.stat().st_nlink == 1, f"Unexpected file {key}")
        previous = file.read_bytes()
        require(digest(previous) == m["docs"][key][prior], f"Concurrent document change: {key}")
        for path in paths:
            get(path, m["docs"][key][prior], cache="no-store")
        old = file.with_name(f"index.html.before-{NAME}-{backup['stamp']}")
        next_doc = (old if rollback else RELEASE / f"{key}.html").read_bytes()
        require(digest(next_doc) == m["docs"][key][target], f"Unexpected target: {key}")
        docs[key] = (file, old, previous, next_doc)

    before_state = services()
    require(b"ActiveState=active" in before_state[0] and b" running " in before_state[1], "Service not active")
    require(get("/nginx-health").strip() == b"healthy", "Ingress unhealthy")
    get("/api/video-studio/catalog", status=401)
    for asset, checksum in m["oldAssets"].items():
        require(re.fullmatch(r"[\w.-]+\.js", asset), "Invalid old asset")
        get(m["ns"] + asset, checksum, cache="immutable")
    profile = m["profile"]
    require(profile["id"] == 179 and profile["channel"] == 35 and profile["model"] == "gpt-image-2.6-web", "Unexpected rotation target")
    validate_route(profile)
    row = read_profile(profile)
    require(json.loads(row["raw"]) == profile[prior], "Model profile changed; did not overwrite")
    if rollback:
        require(row == backup["after"], "Model profile no longer matches release")
        new_row = backup["before"]
    else:
        new_row = {"raw": json.dumps(profile["after"], separators=(",", ":")), "updated_time": int(datetime.now(timezone.utc).timestamp())}
    require(json.loads(new_row["raw"]) == profile[target], "Profile target mismatch")

    assets_path = WEB / DIST
    require(assets_path.resolve(strict=True) == assets_path, "Unexpected asset path")
    for asset, checksum in m["assets"].items():
        require(re.fullmatch(r"(?:studio-store|studio-image-panel|workbench-catalog|workbench-entry)-image-profile-(\w{64})\.js", asset)
                and asset.endswith(checksum + ".js"), "Invalid immutable asset")
        data = (RELEASE / asset).read_bytes()
        require(digest(data) == checksum, "Candidate asset hash mismatch")
        path = assets_path / asset
        require(not path.exists() or path.read_bytes() == data, "Unexpected asset collision")
        if action == "apply":
            if not path.exists():
                create(path, data, 0o644)
            get(m["ns"] + asset, checksum, cache="immutable")
    if action == "check":
        print(json.dumps({"status": "ready", "profile_before": json.loads(row["raw"]), "profile_after": json.loads(new_row["raw"])}))
        return
    if not rollback:
        for _, backup_path, previous, _ in docs.values():
            create(backup_path, previous)
        create(receipt, (json.dumps({**backup, "before": row, "after": new_row}) + "\n").encode())

    updated = []
    profile_changed = False
    try:
        # During rollout, new UI can read either profile; the old Canvas must not see the new size hints.
        if rollback:
            change_profile(profile, row, new_row)
            profile_changed = True
        for file, _, previous, next_doc in docs.values():
            require(file.read_bytes() == previous, f"Concurrent document update: {file}")
            replace_document(file, next_doc)
            updated.append((file, previous, next_doc))
        if not rollback:
            validate_route(profile)
            change_profile(profile, row, new_row)
            profile_changed = True

        require(read_profile(profile) == new_row, "Profile verification failed")
        for key, (_, paths) in DOCS.items():
            for path in paths:
                get(path, m["docs"][key][target], cache="no-store")
        require(get("/nginx-health").strip() == b"healthy" and services() == before_state, "Production service state changed")
        get("/api/video-studio/catalog", status=401)
    except BaseException:
        if not rollback and profile_changed:
            change_profile(profile, new_row, row)
        for file, previous, next_doc in reversed(updated):
            if file.read_bytes() == next_doc:
                replace_document(file, previous)
        if rollback and profile_changed:
            change_profile(profile, new_row, row)
        raise
    print(json.dumps({"status": "rolled back" if rollback else "active", "metadata": json.loads(new_row["raw"]),
                      "backups": [str(data[1]) for data in docs.values()], "services_restarted": False}))


if __name__ == "__main__":
    require(socket.gethostname() == "ser177572288603" and os.geteuid() == 0 and Path(__file__).resolve().parent == RELEASE, "Wrong host, user or directory")
    args = sys.argv[1:]
    require(args == ["rollback"] or (len(args) == 2 and args[0] in ("check", "apply")
            and re.fullmatch(r"[a-f0-9]{64}", args[1])), "Expected check/apply <manifest sha256> or rollback")
    with (BASE / ".canvas-static.lock").open("rb") as lock:
        fcntl.flock(lock, fcntl.LOCK_EX | fcntl.LOCK_NB)
        execute(args[0], args[1] if len(args) > 1 else None)
