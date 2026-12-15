import hashlib
import json
import os
from pathlib import Path
import shutil
import subprocess
import sys
import time
import urllib.request
import urllib.error

RELEASE = Path("/var/lib/us2-core-ingress/profile-username-20261209-r1")
ROOT = Path("/srv/us2-core-cutover-v1/candidate-release-ad999d9f0aef444e")
BINARY = ROOT / "bin/new-api"
NGINX = Path("/srv/us2-core-cutover-v1/ingress/http/nginx.production-ui-20261124-r1.conf")
MAIN = Path("/var/lib/us2-core-ingress/username-auth-20261209-r1/index.username-auth-20261209-r1.js")
COMPOSE = ROOT / "compose.runtime.prepared.json"
CONTAINER = "us2-candidate-newapi-v1"
TAG = "profile-username-20261209-r1"
ENV = dict(os.environ, CANDIDATE_RUN_ROOT="/run/candidate",
           CANDIDATE_STATE_ROOT="/srv/us2-core-cutover-v1/config-parity-v1/sub-settings/runtime-v1/state")
COMMAND = ["docker", "compose", "--profile", "final-approved", "-f", str(COMPOSE), "-p", "us2-candidate-apps-v1"]


def run(args, **kwargs):
    return subprocess.run(args, capture_output=True, text=True, check=True, **kwargs).stdout


def sha(path):
    return hashlib.sha256(Path(path).read_bytes()).hexdigest()


def containers():
    return {c["Name"]: c["Id"] for c in json.loads(run(
        ["docker", "inspect"] + run(["docker", "ps", "-q"]).split()))}


def request(path, payload=None, method=None):
    data = None if payload is None else json.dumps(payload).encode()
    req = urllib.request.Request("http://127.0.0.1:32794" + path, data=data,
                                 headers={"Content-Type": "application/json"}, method=method)
    try:
        with urllib.request.urlopen(req, timeout=15) as response:
            return response.status, json.load(response)
    except urllib.error.HTTPError as error:
        return error.code, json.load(error)


def resources():
    memory = dict(line.split(":", 1) for line in Path("/proc/meminfo").read_text().splitlines())
    assert int(memory["MemAvailable"].split()[0]) > 1500 * 1024, "Insufficient production headroom"
    assert shutil.disk_usage(ROOT).free > 2 * 1024**3
    print(run(["free", "-h"]))


def install(source, target):
    temporary = target.with_name(target.name + ".next-" + TAG)
    shutil.copy2(source, temporary)
    os.replace(temporary, target)


def nginx_test(config):
    return run([str(ROOT / "bin/nginx"), "-p", "/var/lib/us2-core-ingress/run/",
                "-c", str(config), "-t"])


def recreate():
    print(run(COMMAND + ["up", "-d", "--no-deps", "--force-recreate",
                         "--no-build", "--pull", "never", "newapi"], env=ENV))
    for _ in range(40):
        try:
            status, result = request("/api/status")
            if status == 200 and result.get("success"):
                return
        except (OSError, ValueError):
            pass
        time.sleep(1)
    raise RuntimeError("New API did not become healthy; inspect before continuing")


def verify(manifest, before, rollback=False):
    expected = manifest["baseline_binary"] if rollback else manifest["binary"]
    assert sha(BINARY) == expected
    assert run(["docker", "exec", CONTAINER, "sha256sum", "/new-api"]).split()[0] == expected
    assert sha(COMPOSE) == before["compose_sha"]
    assert sha(NGINX) == (manifest["baseline_nginx"] if rollback else manifest["nginx"])
    current = containers()
    assert all(current.get(name) == value for name, value in before["containers"].items()
               if name != "/" + CONTAINER), "An unrelated container changed"
    status, result = request("/api/status")
    assert status == 200 and result["success"] and result["data"]["sms_auth_enabled"]
    info = json.loads(run(["docker", "inspect", CONTAINER]))[0]
    assert info["State"]["Running"] and not info["State"]["OOMKilled"] and info["RestartCount"] == 0
    if not rollback:
        status, result = request("/api/user/self", {"username": "Probe20261209"}, method="PUT")
        assert status == 401 and not result.get("success"), result
        body = {"mode": "register", "phone": "13800000000", "code": "123456", "password": "test-password"}
        status, result = request("/api/user/sms/verify", body)
        assert status == 400 and result["message"].startswith("Username must be"), result
        username = run(["docker", "exec", "us2-core-postgres-v1", "psql", "-XqAt", "-U", "postgres",
                        "-d", "newapi", "-c", "SELECT username FROM users WHERE id=1"]).strip()
        body["username"] = username
        status, result = request("/api/user/sms/verify", body)
        assert status == 409 and result["message"] == "Username is already taken", result
        body["username"] = "Probe20261209"
        status, result = request("/api/user/sms/verify", body)
        assert status == 400 and result["message"] == "Request a new verification code", result
        print("LIVE_USERNAME_VALIDATION_OK: missing, duplicate, available without proof; no SMS sent or account created")
    print("VERIFIED: binary, SMS status, compose, unrelated containers, no OOM")
    resources()


def main():
    assert run(["hostname", "-s"]).strip() == "ser336289360532" and os.getuid() == 0
    action = sys.argv[1]
    manifest = json.loads((RELEASE / "manifest.json").read_text())
    if action == "prepare":
        resources()
        assert sha(BINARY) == manifest["baseline_binary"]
        assert sha(NGINX) == manifest["baseline_nginx"] and sha(MAIN) == manifest["baseline_main"]
        config = json.loads(run(COMMAND + ["config", "--format", "json"], env=ENV))["services"]["newapi"]
        active = json.loads(run(["docker", "inspect", CONTAINER]))[0]
        assert config["image"] == active["Config"]["Image"]
        assert sorted((v["source"], v["target"], not v.get("read_only", False)) for v in config["volumes"]) == sorted(
            (v["Source"], v["Destination"], v["RW"]) for v in active["Mounts"])
        nginx_test(NGINX)
        before = {"containers": containers(), "compose_sha": sha(COMPOSE), "backups": {}}
        for target in [BINARY, NGINX]:
            backup = target.with_name(target.name + ".before-" + TAG)
            assert not backup.exists()
            shutil.copy2(target, backup)
            before["backups"][str(target)] = str(backup)
        with (RELEASE / "before.json").open("x") as stream:
            json.dump(before, stream)
        print("BACKUPS_READY", TAG)
        return
    before = json.loads((RELEASE / "before.json").read_text())
    if action == "deploy":
        resources()
        assert sha(BINARY) == manifest["baseline_binary"] and sha(NGINX) == manifest["baseline_nginx"]
        assert sha(RELEASE / "new-api.build") == manifest["binary"]
        assert sha(RELEASE / "nginx.candidate.conf") == manifest["nginx"]
        for name, digest in manifest["assets"].items():
            assert sha(RELEASE / name) == digest
            os.chmod(RELEASE / name, 0o644)
        os.chmod(RELEASE, 0o755)
        os.chmod(RELEASE / "new-api.build", 0o755)
        nginx_test(RELEASE / "nginx.candidate.conf")
        install(RELEASE / "new-api.build", BINARY)
        recreate()
        install(RELEASE / "nginx.candidate.conf", NGINX)
        nginx_test(NGINX)
        run(["systemctl", "reload", "us2-core-ingress"])
        verify(manifest, before)
    elif action == "rollback":
        assert sha(before["backups"][str(BINARY)]) == manifest["baseline_binary"]
        assert sha(before["backups"][str(NGINX)]) == manifest["baseline_nginx"]
        install(Path(before["backups"][str(NGINX)]), NGINX)
        nginx_test(NGINX)
        run(["systemctl", "reload", "us2-core-ingress"])
        install(Path(before["backups"][str(BINARY)]), BINARY)
        recreate()
        verify(manifest, before, rollback=True)
    elif action == "verify":
        verify(manifest, before)
    else:
        raise ValueError("Unknown release action")


if __name__ == "__main__":
    main()
