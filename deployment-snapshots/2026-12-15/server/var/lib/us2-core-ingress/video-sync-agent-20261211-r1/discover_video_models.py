"""Discover compatible upstream video models without reclaiming manual routes."""

from decimal import Decimal, ROUND_CEILING, ROUND_HALF_UP
import json
import re
import time
from urllib.request import Request, ProxyHandler, build_opener

from check_video_upstream_health import NoRedirect, assess_hourly, public_data, query
from sync_video_metadata import ENDPOINT, sql_json
from video_sync_agent import reviewed_info


FIXED = re.compile(r'tier\("base",\s*u\("(seconds|video_seconds|video_count)"\)\s*\*\s*([0-9]+(?:\.[0-9]+)?)\)')
DURATION = re.compile(r"(\d{1,4})\s*[-\u2013\u2014~]\s*(\d{1,4})\s*\u79d2")
RESOLUTION = re.compile(r"(?<![0-9])(?:480p|720p|768p|1080p|2k|4k)(?![a-z0-9])", re.I)


def validate_pricing(cid, pricing):
    endpoint = (pricing.get("supported_endpoint") or {}).get("openai-video")
    ratios = pricing.get("group_ratio") or {}
    # Zenveo declares video endpoints per model, but omits this global entry.
    if (pricing.get("success") is not True or ratios.get("default") != 1 or
            (endpoint != ENDPOINT and not (cid == 90 and endpoint is None))):
        raise ValueError("upstream video endpoint or default group pricing changed")
    video_groups = {g for r in pricing["data"] if "openai-video" in (r.get("supported_endpoint_types") or [])
                    for g in (r.get("enable_groups") or [])}
    if any(ratios.get(group) != 1 for group in video_groups):
        raise ValueError("upstream video group pricing changed")


def context(cid, origin):
    identity = query(f"""SELECT json_build_object('digest',md5(key),'key',key)
        FROM channels WHERE id={cid} AND type=1 AND status=1 AND base_url={sql_json(origin)}#>>'{{}}'""")
    if not identity or not identity["key"] or any(c.isspace() for c in identity["key"]):
        raise ValueError("video channel identity or credential unavailable")
    request = Request(origin + "/v1/models", headers={"Authorization": "Bearer " + identity["key"]})
    with build_opener(ProxyHandler({}), NoRedirect()).open(request, timeout=8) as response:
        payload = json.load(response)
    entries = payload.get("data")
    if payload.get("object") != "list" or not isinstance(entries, list) or not entries:
        raise ValueError("credential returned an invalid model catalog")
    allowed = {r["id"] for r in entries}
    if not all(isinstance(n, str) and n for n in allowed):
        raise ValueError("invalid credential model IDs")
    with build_opener(ProxyHandler({}), NoRedirect()).open(origin + "/api/pricing", timeout=8) as response:
        pricing = json.load(response)
    validate_pricing(cid, pricing)
    summary = public_data(origin, "/api/perf-metrics/summary", hours=24)
    rows = summary.get("models")
    if not isinstance(rows, list):
        raise ValueError("missing upstream model metrics")
    metrics = {}
    for row in rows:
        name = row["model_name"]
        if name in metrics:
            raise ValueError("duplicate upstream model metrics")
        metrics[name] = assess_hourly({
            "window_start": summary["window_start"], "window_end": summary["window_end"],
            "summary": {"success_rate": row.get("success_rate")},
            "series": row.get("recent_success_series"),
        }, time.time())
    # Zenveo publishes USD expressions but its existing quote engine stores
    # upstream CNY numeric costs, billed as USD 1:1.
    exchange = Decimal(str(public_data(origin, "/api/status")["usd_exchange_rate"])) if cid == 90 else Decimal(1)
    if not exchange.is_finite() or exchange <= 0:
        raise ValueError("invalid upstream currency conversion")
    return {"allowed": allowed, "metrics": metrics, "exchange": exchange, "digest": identity["digest"]}


def sale(cost, unit):
    step = Decimal("0.02" if unit == "second" else "0.5")
    value = cost * Decimal("1.15" if unit == "second" else "1.30")
    return (value / step).to_integral_value(rounding=ROUND_CEILING) * step


def model_config(cid, info, exchange):
    """Only emit tariffs understood by the installed provider quote engines."""
    name = info["model_name"]
    if (not isinstance(name, str) or not name or len(name) > 128 or
            any(ord(c) < 32 or c in ",/" for c in name)):
        return None, "invalid model ID"
    if "openai-video" not in (info.get("supported_endpoint_types") or []):
        return None, "not an OpenAI video endpoint"
    match = FIXED.fullmatch((info.get("billing_expr") or "").strip())
    if info.get("billing_mode") != "tiered_expr" or not match:
        return None, "tariff needs an unsupported billing adapter"
    dimension, raw = match.groups()
    if (cid == 88 and dimension not in ("seconds", "video_count")) or (
            cid == 90 and dimension not in ("video_seconds", "video_count")):
        return None, "unsupported provider billing dimension"
    if "default" not in (info.get("enable_groups") or []):
        return None, "not offered in the upstream default group"
    cost = Decimal(raw)
    if not cost.is_finite() or cost <= 0:
        return None, "invalid cost"
    if cid == 90:
        cost = (cost * exchange).quantize(Decimal("0.01"), rounding=ROUND_HALF_UP)
    unit = "request" if dimension == "video_count" else "second"
    description = info.get("description") or ""
    duration = DURATION.search(description)
    reviewed = info.get("_sync_fields")
    duration_range = reviewed.get("durations") if reviewed is not None else (
        list(map(int, duration.groups())) if duration else None)
    if not duration_range:
        return None, "duration range unpublished"
    low, high = duration_range
    # Match the gateway's shared billing safety bound, not a provider-wide range.
    if not 1 <= low <= high <= 3600:
        return None, "duration exceeds task safety bound"
    schema = info.get("billing_usage_schema") or {}
    resolutions = (schema.get("resolution") or {}).get("enum")
    if reviewed is not None:
        resolutions = reviewed.get("resolutions")
    elif not resolutions:
        resolutions = list(dict.fromkeys(r.lower() for r in RESOLUTION.findall(description)))
    if not resolutions or len(resolutions) != 1 or not RESOLUTION.fullmatch(resolutions[0]):
        return None, "resolution is ambiguous"
    resolution = resolutions[0].lower()
    limits = {}
    for key, label in (("images", "\u56fe"), ("videos", "\u89c6"), ("audios", "\u97f3")):
        count = re.search(r"(\d{1,2})\s*" + label, description)
        if reviewed is not None:
            if key in reviewed:
                limits[key] = reviewed[key]
        elif count:
            limits[key] = int(count[1])
    ratios = list(dict.fromkeys(re.findall(r"\b(?:16:9|9:16|1:1|4:3|3:4|21:9)\b", description)))
    video = dict(currency="USD", billing_unit=unit, durations=list(range(low, high + 1)),
                 resolutions=[resolution], require_duration=True, modes=["text"])
    if limits.get("images", 0) > 0 or limits.get("videos", 0) > 0:
        video["modes"].append("reference")
    if ratios:
        video["aspect_ratios"] = ratios
    provider = "zbcapi" if cid == 88 else "zenveo"
    price = sale(cost, unit)
    parameters = {"provider": provider, "video": video,
                  "accounting": "second +15%, request +30%; unit rounded up to 0.02 / 0.50 USD"}
    if cid == 88:
        parameters["zbcapi_unit_price"] = str(price)
    else:
        parameters.update(reference_limits=limits, fixed_resolution=True,
                          zenveo_tariff={"unit": unit, "generation": {resolution: str(cost)},
                                         "reference": {resolution: "0"}})
    owned = {"video.resolutions": video["resolutions"], "video.durations": video["durations"]}
    if cid == 90:
        owned.update({"reference_limits." + field: value for field, value in limits.items()})
    parameters["sync_agent"] = {"fields": owned}
    return dict(model_name=name, description=description, tags="video," + provider,
                parameters=json.dumps(parameters), endpoints=json.dumps({"openai-video": ENDPOINT}),
                price=str(price), unit=unit), None


def plan(row, source, ctx, health, held):
    candidates = {n: r for n, r in source.items()
                  if "openai-video" in (r.get("supported_endpoint_types") or [])}
    existing = query(f"""SELECT coalesce(json_agg(model_name),'[]') FROM models
        WHERE model_name IN (SELECT jsonb_array_elements_text({sql_json(list(candidates))}))""")
    routed = query(f"""SELECT coalesce(json_agg(DISTINCT model),'[]') FROM abilities
        WHERE model IN (SELECT jsonb_array_elements_text({sql_json(list(candidates))}))""")
    priced = query(f"""SELECT coalesce(json_agg(n),'[]') FROM
        jsonb_array_elements_text({sql_json(list(candidates))}) n
        WHERE EXISTS (SELECT 1 FROM options WHERE key='ModelPrice' AND value::jsonb ? n)""")
    # Existing metadata without an automatically held route can mean a manual
    # removal. Never reinterpret that as permission to turn the model back on.
    occupied = set(existing) | set(routed) | set(priced) | set(held)
    additions, skipped = [], {}
    for name, info in sorted(candidates.items()):
        if name in occupied:
            continue
        if health.get(name, (None, None))[1] != "pass" or name not in ctx["allowed"]:
            continue
        reviewed = reviewed_info(row["id"], info)
        if "_sync_fields" not in reviewed:
            skipped[name] = "awaiting sync-agent evidence review"
            continue
        config, reason = model_config(row["id"], reviewed, ctx["exchange"])
        if config is None:
            skipped[name] = reason
        else:
            additions.append(config)
    return additions, skipped


def add_routes(row, after, additions):
    result = {"models": after["models"], "abilities": list(after["abilities"])}
    names = result["models"].split(",") if result["models"] else []
    for config in additions:
        name = config["model_name"]
        if name not in names:
            names.append(name)
        result["abilities"].append(dict(group="video", model=name, channel_id=row["id"],
                                       enabled=True, priority=row["priority"], weight=row["weight"], tag=None))
    result["models"] = ",".join(names)
    result["abilities"].sort(key=lambda a: (a["group"], a["model"]))
    return result


def registration_sql(additions, digest, row):
    if not additions:
        return ""
    return f"""
    IF NOT EXISTS (SELECT 1 FROM channels WHERE id=cid AND type=1
         AND base_url={sql_json(row["base_url"])}#>>'{{}}' AND md5(key)='{digest}') THEN
        RAISE EXCEPTION 'video discovery channel identity changed';
    END IF;
    LOCK TABLE models IN SHARE ROW EXCLUSIVE MODE;
    FOR entry IN SELECT x FROM jsonb_array_elements({sql_json(additions)}) x LOOP
        IF EXISTS (SELECT 1 FROM models WHERE model_name=entry->>'model_name')
           OR EXISTS (SELECT 1 FROM abilities WHERE model=entry->>'model_name') THEN
            RAISE EXCEPTION 'video discovery model changed';
        END IF;
        INSERT INTO models (model_name,description,icon,tags,vendor_id,endpoints,status,
                            sync_official,created_time,updated_time,name_rule,parameters)
        VALUES (entry->>'model_name',entry->>'description','',entry->>'tags',0,
                entry->>'endpoints',1,0,extract(epoch FROM now())::bigint,
                extract(epoch FROM now())::bigint,0,entry->>'parameters');
    END LOOP;
    {billing_sql(additions)}
    """


def billing_sql(additions):
    return f"""
    PERFORM 1 FROM options WHERE key='ModelPrice' FOR UPDATE;
    IF NOT FOUND THEN RAISE EXCEPTION 'missing ModelPrice configuration'; END IF;
    IF EXISTS (
        SELECT 1 FROM options o, jsonb_array_elements({sql_json(additions)}) AS billing_entries(item)
        WHERE o.key='ModelPrice' AND o.value::jsonb ? (billing_entries.item->>'model_name')
    ) THEN RAISE EXCEPTION 'video discovery billing changed'; END IF;
    UPDATE options o SET value=(o.value::jsonb || (
        SELECT jsonb_object_agg(billing_entries.item->>'model_name',(billing_entries.item->>'price')::numeric)
        FROM jsonb_array_elements({sql_json(additions)}) AS billing_entries(item)))::text
        WHERE o.key='ModelPrice';
    """
