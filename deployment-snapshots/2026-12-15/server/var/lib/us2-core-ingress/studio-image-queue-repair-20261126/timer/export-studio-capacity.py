"""Read the US Sub2API image pool; publish no credentials or account identities."""
import datetime
import json
import math
import os
import pathlib
import re
import subprocess
import tempfile
import urllib.request

OUTPUT = pathlib.Path("/var/lib/us2-core-ingress/ui-20261124-runtime/capacity/capacity.json")
POSTGRES = "us2-core-postgres-v1"
SUB2API = "us2-candidate-sub2api-v1"
MODEL = "gpt-image-2.5-web"
GROUP = "images"


def read_command(args, input=None):
    result = subprocess.run(args, input=input, capture_output=True, timeout=30)
    if result.returncode:
        raise RuntimeError("Capacity read command failed; private output withheld")
    return result.stdout.decode("utf-8").strip()


def inspect(container):
    return json.loads(read_command(["docker", "inspect", container]))[0]


def query(database, sql):
    return read_command([
        "docker", "exec", "-i", "-e",
        "PGOPTIONS=-c default_transaction_read_only=on -c statement_timeout=8000",
        POSTGRES, "sh", "-c",
        'exec psql -X -qAt -v ON_ERROR_STOP=1 -U "${POSTGRES_USER:-postgres}" -d "$1"',
        "sh", database,
    ], input=sql.encode("utf-8"))


def timestamp(value):
    # Python 3.10 rejects RFC3339 fractional seconds with 1, 2, 4, 5 or 7-9 digits.
    normalized = re.sub(
        r"(\.\d{1,9})(?=Z$|[+-]\d{2}:\d{2}$|$)",
        lambda match: match.group(1).ljust(7, "0")[:7],
        value,
    )
    return datetime.datetime.fromisoformat(normalized.replace("Z", "+00:00")).timestamp()


def future(value, now):
    if not value:
        return False
    if isinstance(value, (int, float)):
        return value > now
    return timestamp(value) > now


def model_allowed(patterns, model):
    model = model.lower()
    return any(model == pattern.lower() or
               (pattern.endswith("*") and model.startswith(pattern[:-1].lower()))
               for pattern in patterns)


def number(value, default=0):
    try:
        result = float(value)
        return result if math.isfinite(result) else default
    except (TypeError, ValueError):
        return default


def flag(value):
    if isinstance(value, str):
        return value.strip().lower() in ["true", "1", "t"]
    return isinstance(value, (bool, int, float)) and bool(value)


def quota_paused(extra, defaults, now):
    pause_reached = False
    auto_reset = flag(extra.get("auto_reset_credit_enabled"))
    for window in ["5h", "7d"]:
        used = number(extra.get(f"codex_{window}_used_percent")) / 100
        if used <= 0:
            continue
        updated = extra.get("codex_usage_updated_at")
        updated_at = None
        if updated:
            try:
                updated_at = timestamp(updated)
            except ValueError:
                pass
        if updated_at is not None and now - updated_at >= 7200:
            continue
        reset = extra.get(f"codex_{window}_reset_at")
        if reset:
            try:
                if not future(reset, now):
                    continue
            except ValueError:
                reset = None
        if not reset and updated_at is not None:
            seconds = number(extra.get(f"codex_{window}_reset_after_seconds"))
            if seconds > 0 and now >= updated_at + seconds:
                continue
        if auto_reset:
            threshold = number(extra.get(f"auto_reset_credit_{window}_threshold"), 1)
            if not 0.001 <= threshold <= 1:
                threshold = 1
            if used >= threshold:
                return True
        if flag(extra.get(f"auto_pause_{window}_disabled")):
            continue
        threshold = min(1, max(0, number(extra.get(f"auto_pause_{window}_threshold"))))
        if threshold == 0:
            threshold = min(1, max(0, number(defaults[f"default_threshold_{window}"])))
        pause_reached |= threshold > 0 and used >= threshold
    if pause_reached and auto_reset:
        state = extra.get("codex_auto_reset_credit_state") or {}
        if state.get("status") == "available" and number(state.get("available_count")) > 0:
            try:
                checked = timestamp(state["checked_at"])
                if now - checked < 600:
                    return False
            except (KeyError, ValueError):
                pass
    return pause_reached


def eligible(account, now, defaults):
    if account["platform"] != "openai" or account["type"] != "oauth":
        return False
    if account["status"] != "active" or not account["schedulable"]:
        return False
    if not account.get("credentials_status", {}).get("has_access_token"):
        return False
    if not account.get("credentials", {}).get("chatgpt_account_id"):
        return False
    credentials = account.get("credentials", {})
    if str(credentials.get("plan_type", "")).strip().lower() == "free":
        return False
    if account.get("parent_account_id") is not None or str(credentials.get("auth_mode", "")).strip().lower() == "agentidentity":
        return False
    if 7 not in account["group_ids"]:
        return False
    if any(future(account.get(key), now) for key in [
        "rate_limit_reset_at", "overload_until", "temp_unschedulable_until",
    ]):
        return False
    if account.get("auto_pause_on_expired") and account.get("expires_at") and not future(account["expires_at"], now):
        return False
    mapping = credentials.get("model_mapping") or {}
    mapping = {k: v for k, v in mapping.items() if isinstance(v, str)}
    matches = [k for k in mapping if k == MODEL or (k.endswith("*") and MODEL.startswith(k[:-1]))]
    if any(k.startswith("gpt-image-") for k in mapping) and not matches:
        return False
    mapped = mapping.get(MODEL, mapping[sorted(matches, key=lambda k: (-len(k), k))[0]] if matches else MODEL)
    if mapped != MODEL:
        return False
    extra = account.get("extra", {})
    cooldowns = extra.get("model_rate_limits") or {}
    if any(future((cooldowns.get(k) or {}).get("rate_limit_reset_at"), now)
           for k in [mapped, "openai:image_generation"]):
        return False
    if quota_paused(extra, defaults, now):
        return False
    return True


def pool_slots(accounts, user_limit, image_limit, now, defaults):
    # Total eligible slots, not free slots: the Studio runner already counts
    # its in-flight work. Subtracting occupancy here would count it twice.
    usable = {a["id"]: a for a in accounts if eligible(a, now, defaults)}
    caps = [limit for limit in [user_limit, image_limit] if limit > 0]
    if any(a["concurrency"] <= 0 for a in usable.values()):
        if not caps:
            raise ValueError("Unbounded account pool needs an explicit native finite capacity limit")
    else:
        caps.append(sum(a["concurrency"] for a in usable.values()))
    return min(caps)


def atomic_save(path, data):
    path.parent.mkdir(mode=0o700, parents=True, exist_ok=True)
    fd, name = tempfile.mkstemp(prefix=".capacity-", dir=path.parent)
    try:
        with os.fdopen(fd, "w", encoding="utf-8") as file:
            json.dump(data, file, separators=(",", ":"))
            file.flush()
            os.fsync(file.fileno())
        os.replace(name, path)
    finally:
        if os.path.exists(name):
            os.unlink(name)


def capacity(slots):
    return {"updated_at": int(datetime.datetime.now(datetime.timezone.utc).timestamp()),
            "group": GROUP, "model": MODEL, "slots": slots}


def snapshot():
    channels = json.loads(query("newapi", f"""
        SELECT COALESCE(json_agg(t), '[]'::json) FROM (
            SELECT c.id, c.status, c.base_url, c.models, c."group", c.key
            FROM channels c JOIN abilities a ON a.channel_id = c.id
            WHERE c.status = 1 AND a.enabled AND a."group" = '{GROUP}' AND a.model = '{MODEL}'
        ) t
    """))
    # This snapshot reserves capacity for the legacy web route only. An
    # empty route has zero slots; the worker's separate image lane stays open.
    if not channels:
        return capacity(0)
    channel = channels[0]
    if not (len(channels) == 1 and channel["id"] == 35 and
            channel["base_url"] == "http://sub2api:8080" and channel["models"] == MODEL and
            GROUP in {part.strip() for part in channel["group"].split(",")}):
        raise ValueError("Studio image route changed; capacity binding requires review")

    secret = query("sub2api", "SELECT value FROM settings WHERE key='admin_api_key'")
    if not secret:
        raise ValueError("Existing native admin credential unavailable")
    opener = urllib.request.build_opener(urllib.request.ProxyHandler({}))

    def api(path):
        request = urllib.request.Request(
            "http://127.0.0.1:32808/api/v1/admin/" + path,
            headers={"x-api-key": secret},
        )
        with opener.open(request, timeout=10) as response:
            result = json.load(response)
        if result["code"] != 0:
            raise ValueError("Native capacity read rejected")
        return result["data"]

    # Confirm the actual routing credential; never publish it or its hash.
    quoted_key = "'" + channel["key"].replace("'", "''") + "'"
    key = json.loads(query("sub2api",
        "SELECT row_to_json(t) FROM (SELECT id,user_id,group_id,status,expires_at,quota,quota_used "
        "FROM api_keys WHERE deleted_at IS NULL AND key=" + quoted_key + ") t"
    ))
    if not key or (key["id"], key["user_id"], key["group_id"]) != (5, 1, 7):
        raise ValueError("Sub2API routing credential changed")
    group = api("groups/7")
    user = api("users/1")
    defaults = api("ops/advanced-settings")["openai_account_quota_auto_pause"]
    now = datetime.datetime.now(datetime.timezone.utc).timestamp()
    enabled = (key["status"] == "active" and user["status"] == "active" and
               group["status"] == "active" and group["allow_image_generation"])
    if key["expires_at"] and not future(key["expires_at"], now):
        enabled = False
    if key["quota"] > 0 and key["quota_used"] >= key["quota"]:
        enabled = False
    allowlist = group.get("model_allowlist", {})
    if allowlist.get("enabled") and not model_allowed(allowlist.get("models", []), MODEL):
        enabled = False
    if group.get("model_routing_enabled") or group.get("require_privacy_set"):
        raise ValueError("Image group routing/privacy policy changed")
    accounts = []
    page = 1
    while True:
        result = api(f"accounts?page={page}&page_size=100&group=7")
        accounts.extend(result["items"])
        if page >= result["pages"]:
            break
        page += 1
    parents = json.loads(query("sub2api",
        "SELECT COALESCE(json_object_agg(id,parent_account_id),'{}'::json) FROM accounts WHERE deleted_at IS NULL"
    ))
    for account in accounts:
        account["parent_account_id"] = parents[str(account["id"])]
    env = dict(value.split("=", 1) for value in inspect(SUB2API)["Config"]["Env"] if "=" in value)
    # The installed runtime has no DB overrides. Refuse drift instead of
    # silently ignoring a newly introduced runtime concurrency setting.
    override = query("sub2api",
        "SELECT count(*) FROM settings WHERE key LIKE '%gateway%' OR key LIKE '%image_concurr%'"
    )
    if override != "0":
        raise ValueError("Gateway runtime setting appeared; capacity reader needs review")
    image_limit = 0
    if env.get("GATEWAY_IMAGE_CONCURRENCY_ENABLED") == "true":
        image_limit = int(env["GATEWAY_IMAGE_CONCURRENCY_MAX_CONCURRENT_REQUESTS"])
    elif env.get("GATEWAY_IMAGE_CONCURRENCY_ENABLED") != "false":
        raise ValueError("Image concurrency configuration unavailable")
    slots = pool_slots(accounts, user["concurrency"], image_limit, now, defaults) if enabled else 0
    return capacity(slots)


def main(check=False):
    if os.geteuid() != 0 or os.uname().nodename != "ser177572288603":
        raise SystemExit("Wrong host or user")
    os.umask(0o077)
    try:
        data = snapshot()
    except Exception as exc:
        # Explicitly close admission on read failures. The worker also rejects
        # snapshots older than 60 seconds if this exporter is no longer running.
        if not check:
            atomic_save(OUTPUT, capacity(0))
        print(json.dumps({"capacity_read_failed": type(exc).__name__, "slots": 0}), flush=True)
        raise SystemExit(1) from None
    if not check:
        atomic_save(OUTPUT, data)
    print(json.dumps(data), flush=True)


if __name__ == "__main__":
    import sys

    if sys.argv[1:] not in ([], ["--check"]):
        raise SystemExit("Usage: export-studio-capacity.py [--check]")
    main(check=bool(sys.argv[1:]))
