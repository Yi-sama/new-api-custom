"""Publish one locally built API binary with an exact baseline guard."""
from pathlib import Path
from datetime import datetime, timezone
import hashlib
import json
import os
import socket
import subprocess
import sys
import time
import urllib.request

ROOT = Path("/srv/us2-core-cutover-v1/candidate-release-ad999d9f0aef444e")
RELEASE = Path("/var/lib/us2-core-ingress/studio-notices-20261209-r2")
BINARY = ROOT / "bin/new-api"
EXPECTED = "b73b454c2b6f6fbf304c151bd24c305f7240d3c3966cf94c325d28c50dc23ac5"
CONTAINER = "us2-candidate-newapi-v1"


def sha(path):
    digest = hashlib.sha256()
    with path.open("rb") as stream:
        for data in iter(lambda: stream.read(1024 * 1024), b""):
            digest.update(data)
    return digest.hexdigest()


def run(*args):
    return subprocess.check_output(args, timeout=45)


def request(path, status=200, method="GET"):
    try:
        req = urllib.request.Request("http://127.0.0.1:32794" + path, method=method)
        with urllib.request.urlopen(req, timeout=8) as response:
            assert response.status == status
            return response.read()
    except urllib.error.HTTPError as error:
        assert error.code == status


def main():
    assert socket.gethostname() == "ser336289360532" and os.geteuid() == 0
    action, desired = sys.argv[1:]
    assert action in ("check", "apply", "rollback") and len(desired) == 64
    available = int(next(s.split()[1] for s in Path("/proc/meminfo").read_text().splitlines() if s.startswith("MemAvailable:")))
    assert available > 1500 * 1024
    assert sha(RELEASE / "new-api.build") == desired
    record = RELEASE / "backend-state.json"
    if action == "rollback":
        state = json.loads(record.read_text())
        source, expected, target = Path(state["backup"]), desired, EXPECTED
    else:
        source, expected, target = RELEASE / "new-api.build", EXPECTED, desired
    assert sha(BINARY) == expected, "API changed since baseline inspection; stop."
    assert run("docker", "exec", CONTAINER, "sha256sum", "/new-api").split()[0].decode() == expected
    request("/api/status")
    request("/api/video-studio/context", 401)
    if action == "check":
        print(json.dumps({"status": "ready", "available_mib": available // 1024}))
        return
    if action == "apply":
        assert not record.exists()
        stamp = datetime.now(timezone.utc).strftime("%Y%m%dT%H%M%SZ")
        backup = BINARY.with_name("new-api.before-studio-error-review-" + stamp)
        with backup.open("xb") as stream:
            stream.write(BINARY.read_bytes())
        os.chmod(backup, 0o700)
        record.write_text(json.dumps({"backup": str(backup), "before": EXPECTED, "after": desired}))
        os.chmod(record, 0o600)
    data = source.read_bytes()
    assert hashlib.sha256(data).hexdigest() == target
    pending = BINARY.with_name("new-api.next-studio-error-review")
    with pending.open("xb") as stream:
        stream.write(data)
        stream.flush()
        os.fsync(stream.fileno())
    os.chmod(pending, 0o755)
    os.replace(pending, BINARY)
    # Existing deployment mounts the individual binary; recreate only this service.
    env = dict(os.environ, CANDIDATE_RUN_ROOT="/run/candidate",
               CANDIDATE_STATE_ROOT="/srv/us2-core-cutover-v1/config-parity-v1/sub-settings/runtime-v1/state")
    subprocess.run(["docker", "compose", "--profile", "final-approved", "-f", str(ROOT / "compose.runtime.prepared.json"),
                    "-p", "us2-candidate-apps-v1", "up", "-d", "--no-deps", "--force-recreate",
                    "--no-build", "--pull", "never", "newapi"], check=True, timeout=90, env=env)
    healthy = False
    for _ in range(30):
        try:
            healthy = json.loads(request("/api/status")).get("success") is True
            if healthy:
                break
        except (OSError, ValueError, AssertionError):
            time.sleep(1)
    assert healthy, "API did not recover; diagnose before further operations."
    assert run("docker", "exec", CONTAINER, "sha256sum", "/new-api").split()[0].decode() == target
    request("/api/video-studio/context", 401)
    if action == "apply":
        request("/api/video-studio/error-review", 401, "POST")
    print(json.dumps({"status": action, "binary": target, "available_mib": available // 1024,
                      "restarted_service": CONTAINER, "backup": json.loads(record.read_text())["backup"]}))


if __name__ == "__main__":
    main()
