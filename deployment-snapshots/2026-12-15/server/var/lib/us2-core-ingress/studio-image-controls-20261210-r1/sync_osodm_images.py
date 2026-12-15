"""Synchronize the four OSODM image credentials, with USD retail cent rounding."""

from decimal import Decimal, ROUND_CEILING
import json
import os
from pathlib import Path
import re
import subprocess
from datetime import datetime, timezone
from urllib.request import Request, ProxyHandler, build_opener

from check_video_upstream_health import NoRedirect, query
from sync_video_metadata import sql_json

ORIGIN = "https://api.osodm.com"
CHANNELS = {64: "OSODM_Seedream_images", 65: "OSODM_Gemini_images",
            66: "OSODM_Midjourney_images", 85: "OSODM_grok"}
STATE = Path("/var/lib/video-route-health")
FIXED_IMAGE = re.compile(r'tier\("image",\s*fixed\(([0-9.]+)\)\)\s*\*\s*image_count')
FIXED_REQUEST = re.compile(r'tier\("request",\s*u\("request_count"\)\s*\*\s*([0-9.]+)\)')
FLASH = re.compile(
    r'\(param\("banana_image_resolution"\)\s*==\s*"4K"\s*\?\s*'
    r'tier\("4K",\s*fixed\(([0-9.]+)\)\)\s*:\s*'
    r'tier\("1K / 2K",\s*fixed\(([0-9.]+)\)\)\)\s*\*\s*image_count')
SNAPSHOT = """
SELECT json_build_object(
 'channels',(SELECT json_agg(json_build_object('id',id,'name',name,'type',type,
   'status',status,'base_url',base_url,'models',models,'group',"group",
   'mapping',model_mapping,'digest',md5(key),'settings',settings,
   'priority',priority,'weight',weight,'tag',tag))
   FROM channels WHERE id IN (64,65,66,85)),
 'abilities',(SELECT coalesce(json_agg(a),'[]') FROM abilities a
   WHERE channel_id IN (64,65,66,85)),
 'models',(SELECT coalesce(json_agg(m),'[]') FROM models m WHERE deleted_at IS NULL),
 'deleted_models',(SELECT coalesce(json_agg(DISTINCT model_name),'[]') FROM models m WHERE deleted_at IS NOT NULL
    AND NOT EXISTS(SELECT 1 FROM models live WHERE live.model_name=m.model_name AND live.deleted_at IS NULL)),
 'prices',(SELECT value::jsonb FROM options WHERE key='ModelPrice'),
 'modes',(SELECT value::jsonb FROM options WHERE key='billing_setting.billing_mode'),
 'owner_all',(SELECT coalesce(json_agg(a ORDER BY channel_id,model),'[]')
   FROM abilities a WHERE channel_id IN (64,65,66,85) AND "group"='owner-all'))
"""


def sale(value):
    cost = Decimal(str(value))
    if not cost.is_finite() or cost <= 0 or cost > 10000:
        raise ValueError("invalid upstream image price")
    return (cost * Decimal("1.35")).quantize(Decimal("0.01"), rounding=ROUND_CEILING)


def family(cid, name):
    return {64: name.startswith("seedream-"),
            65: name.startswith("nano-banana-") or
                (name.startswith("gemini-") and ("image" in name or "banana" in name)),
            66: name.startswith("Midjourney-"),
            85: name.startswith("grok-imagine-image")}[cid]


def tariff(row):
    expr = (row.get("billing_expr") or "").strip()
    unit, count = "image", 1
    if row.get("billing_mode") == "tiered_expr":
        if match := FLASH.fullmatch(expr):
            costs = {"default": match[2], "4K": match[1]}
        elif match := FIXED_IMAGE.fullmatch(expr):
            costs = {"default": match[1]}
        elif match := FIXED_REQUEST.fullmatch(expr):
            if not row["model_name"].startswith("Midjourney-"):
                raise ValueError("unsupported per-request image adapter")
            costs, unit, count = {"default": match[1]}, "request", 4
        else:
            raise ValueError("unsupported upstream image tariff")
    else:
        if row.get("quota_type") != 1:
            raise ValueError("image model has no fixed price")
        costs = {"default": str(row["model_price"])}
    prices = {k: str(sale(v)) for k, v in costs.items()}
    # Existing image billing and UI use price per returned image. Round the
    # upstream request first, then split its four-image bundle, never vice versa.
    base = Decimal(prices["default"]) / count
    return {"currency": "USD", "unit": unit, "images_per_request": count,
            "upstream": costs, "sale": prices, "model_price": str(base),
            "markup": "1.35", "round_up_step": "0.01"}


def fetch(path, key=None):
    request = Request(ORIGIN + path, headers={"Authorization": "Bearer " + key} if key else {})
    with build_opener(ProxyHandler({}), NoRedirect()).open(request, timeout=8) as response:
        data = json.load(response)
    if data.get("success") is False:
        raise ValueError("OSODM returned an unsuccessful response")
    return data


def save(path, data):
    temporary = path.with_suffix(".tmp")
    with temporary.open("x", encoding="utf-8") as f:
        json.dump(data, f, ensure_ascii=True)
        f.flush()
        os.fsync(f.fileno())
    os.replace(temporary, path)


def metadata(existing, upstream, config, cid):
    name = upstream["model_name"]
    parameters = json.loads((existing or {}).get("parameters") or "{}")
    parameters["osodm_image_pricing"] = config
    image = parameters.setdefault("image", {})
    # Every synchronized image model must advertise all three controls.
    ratios = ["1:1", "3:2", "2:3", "4:3", "3:4", "5:4", "4:5", "16:9", "9:16", "21:9", "auto"]
    if cid == 65:
        image.update(aspect_ratios=ratios, resolutions=["1k", "2k", "4k"], counts=[1])
    elif cid == 64:
        if name == "seedream-5.5":
            ratios = [r for r in ratios if r not in ("5:4", "4:5")]
        image.update(aspect_ratios=ratios, resolutions=["1k", "2k"],
                     counts=[1] if name == "seedream-5.0-pro" else [1, 2, 3, 4])
    elif cid == 66:
        image.update(aspect_ratios=[r for r in ratios if r != "auto"],
                     resolutions=["1k", "2k"], counts=[4])
    elif cid == 85:
        image.update(aspect_ratios=[r for r in ratios if r not in ("5:4", "4:5")],
                     resolutions=["1k", "2k"], counts=list(range(1, 11)))
    if not all(image.get(k) for k in ("aspect_ratios", "resolutions", "counts")):
        raise ValueError("image aspect ratios, resolutions and counts are required")
    if config["unit"] == "request":
        description = f'OSODM: USD ${config["sale"]["default"]}/request, 4 images per request.'
    else:
        description = f'OSODM: USD ${config["sale"]["default"]}/image.'
        if "4K" in config["sale"]:
            description += f' 1K/2K ${config["sale"]["default"]}; 4K ${config["sale"]["4K"]}.'
    description += " Upstream price +35%, rounded UP to USD 0.01 per billing unit."
    endpoints = {"openai": {"path": "/v1/chat/completions", "method": "POST"}}
    if cid != 65:
        endpoints["image-generation"] = {"path": "/v1/images/generations", "method": "POST"}
    if cid == 66:
        endpoints["image-edit"] = {"path": "/v1/images/edits", "method": "POST"}
    return {"model_name": name, "description": description,
            "parameters": json.dumps(parameters, ensure_ascii=True),
            "endpoints": (existing or {}).get("endpoints") or json.dumps(endpoints),
            "tags": (existing or {}).get("tags") or "image",
            "vendor_id": (existing or {}).get("vendor_id") or 0}


def plan(snapshot, previous, feeds, catalog):
    updates, channel_plans, skipped = [], [], {}
    prices, remove_prices = {}, []
    next_state = dict(previous)
    by_name = {m["model_name"]: m for m in snapshot["models"]}
    rows = {r["model_name"]: r for r in catalog["data"]}
    if len(rows) != len(catalog["data"]):
        raise ValueError("duplicate upstream pricing model")
    for channel in snapshot["channels"]:
        cid, sid = channel["id"], str(channel["id"])
        if (channel["name"] != CHANNELS[cid] or channel["base_url"] != ORIGIN or channel["type"] != 1):
            raise ValueError("OSODM channel identity changed")
        if channel["status"] != 1 or cid not in feeds or "images" not in channel["group"].split(","):
            continue
        settings = json.loads(channel["settings"] or "{}")
        if settings.get("upstream_model_update_auto_sync_enabled"):
            raise ValueError("conflicting native automatic model synchronization")
        abilities = [a for a in snapshot["abilities"] if a["channel_id"] == cid]
        image_routes = {a["model"]: a for a in abilities if a["group"] == "images"}
        current = {n for n, a in image_routes.items() if a["enabled"]}
        old = previous.get(sid, {})
        manual = set(old.get("manual", []))
        manual.update(set(old.get("managed", [])) - current - set(old.get("removed", [])))
        manual.update(n for n, a in image_routes.items() if not a["enabled"])
        offered = {n for n in feeds[cid] if n in rows and family(cid, n)}
        desired = set()
        for name in sorted(offered):
            upstream = rows[name]
            existing = by_name.get(name)
            if name in manual or name in snapshot.get("deleted_models", []) or (existing and existing["status"] != 1):
                continue
            if (snapshot.get("modes") or {}).get(name) == "tiered_expr":
                skipped[name] = "existing custom billing expression"
                continue
            if any(catalog.get("group_ratio", {}).get(g) != 1 for g in upstream.get("enable_groups", [])):
                skipped[name] = "upstream group discount requires explicit adaptation"
                continue
            try:
                config = tariff(upstream)
            except (ValueError, KeyError) as error:
                skipped[name] = str(error)
                continue
            desired.add(name)
            value = metadata(existing, upstream, config, cid)
            if not existing or any(existing.get(k) != v for k, v in value.items()):
                updates.append({"before": existing, "after": value})
            prices[name] = config["model_price"]
            if "4K" in config["sale"]:
                prices[name + "-4K"] = config["sale"]["4K"]
            elif name + "-4K" in old.get("price_keys", []):
                remove_prices.append(name + "-4K")
        removed = current - offered
        additions = desired - current
        # Never enable an existing disabled ability. owner-all rows are not edited.
        additions -= set(image_routes)
        channel_plans.append({"channel": channel, "abilities": abilities,
                              "add": sorted(additions), "remove": sorted(removed)})
        next_state[sid] = {"managed": sorted(desired | (set(old.get("managed", [])) - manual)),
                          "manual": sorted(manual),
                          "removed": sorted((set(old.get("removed", [])) | removed) - additions),
                          "price_keys": sorted(k for k in prices if k in desired or k.removesuffix("-4K") in desired)}
    changed = {n: v for n, v in prices.items()
               if n not in snapshot["prices"] or Decimal(str(snapshot["prices"][n])) != Decimal(v)}
    return {"models": updates, "channels": channel_plans, "prices": changed,
            "remove_prices": remove_prices, "state": next_state, "skipped": skipped}


def transaction(snapshot, change):
    payload = {"before": snapshot, "change": change}
    return f"""
BEGIN;
SET LOCAL statement_timeout='10s';
SET LOCAL lock_timeout='2s';
DO $osodm$
DECLARE p jsonb := {sql_json(payload)}; b jsonb := p->'before'; d jsonb := p->'change';
 c jsonb; m jsonb; n text; old jsonb; cid int; route_models text[]; a jsonb;
BEGIN
 PERFORM pg_advisory_xact_lock(90856465);
 FOR c IN SELECT value FROM jsonb_array_elements(d->'channels') LOOP
  c := c->'channel'; cid := (c->>'id')::int;
  PERFORM 1 FROM channels WHERE id=cid AND name=c->>'name' AND status=1 AND type=1
    AND base_url=c->>'base_url' AND md5(key)=c->>'digest'
    AND models=c->>'models' AND "group"=c->>'group'
    AND coalesce(model_mapping,'')=coalesce(c->>'mapping','') FOR UPDATE;
  IF NOT FOUND THEN RAISE EXCEPTION 'OSODM channel changed'; END IF;
 END LOOP;
 FOR m IN SELECT value FROM jsonb_array_elements(d->'models') LOOP
  IF m->'before'='null'::jsonb THEN
   IF EXISTS(SELECT 1 FROM models WHERE model_name=m->'after'->>'model_name' AND deleted_at IS NULL)
     THEN RAISE EXCEPTION 'OSODM model changed'; END IF;
   INSERT INTO models(model_name,description,parameters,endpoints,tags,icon,vendor_id,status,
       sync_official,name_rule,created_time,updated_time)
   VALUES(m->'after'->>'model_name',m->'after'->>'description',m->'after'->>'parameters',
       m->'after'->>'endpoints',m->'after'->>'tags','',(m->'after'->>'vendor_id')::int,1,0,0,
       extract(epoch FROM now())::bigint,extract(epoch FROM now())::bigint);
  ELSE
   UPDATE models SET description=m->'after'->>'description',parameters=m->'after'->>'parameters',
       endpoints=m->'after'->>'endpoints',tags=m->'after'->>'tags',updated_time=extract(epoch FROM now())::bigint
   WHERE id=(m->'before'->>'id')::int AND status=(m->'before'->>'status')::int
       AND deleted_at IS NULL AND parameters IS NOT DISTINCT FROM m->'before'->>'parameters'
       AND description IS NOT DISTINCT FROM m->'before'->>'description';
   IF NOT FOUND THEN RAISE EXCEPTION 'OSODM metadata changed'; END IF;
  END IF;
 END LOOP;
 PERFORM 1 FROM options WHERE key='ModelPrice' FOR UPDATE;
 FOR n IN SELECT jsonb_object_keys(d->'prices') UNION SELECT jsonb_array_elements_text(d->'remove_prices') LOOP
  SELECT value::jsonb->n INTO old FROM options WHERE key='ModelPrice';
  IF old IS DISTINCT FROM b->'prices'->n THEN RAISE EXCEPTION 'OSODM price changed'; END IF;
 END LOOP;
 UPDATE options SET value=((value::jsonb - ARRAY(SELECT jsonb_array_elements_text(d->'remove_prices'))) ||
   coalesce((SELECT jsonb_object_agg(key,to_jsonb(value::numeric)) FROM jsonb_each_text(d->'prices')),'{{}}'))::text
 WHERE key='ModelPrice' AND (d->'prices'<>'{{}}'::jsonb OR d->'remove_prices'<>'[]'::jsonb);
 FOR c IN SELECT value FROM jsonb_array_elements(d->'channels') LOOP
  cid := (c->'channel'->>'id')::int;
  SELECT coalesce(jsonb_agg(to_jsonb(x) ORDER BY x."group",x.model),'[]') INTO old
    FROM abilities x WHERE channel_id=cid;
  SELECT coalesce(jsonb_agg(x ORDER BY x->>'group',x->>'model'),'[]') INTO a
    FROM jsonb_array_elements(c->'abilities') x;
  IF old<>a THEN RAISE EXCEPTION 'OSODM abilities changed'; END IF;
  route_models := string_to_array(c->'channel'->>'models',',');
  FOR n IN SELECT jsonb_array_elements_text(c->'add') LOOP
   INSERT INTO abilities("group",model,channel_id,enabled,priority,weight,tag)
    VALUES('images',n,cid,true,(c->'channel'->>'priority')::bigint,
      (c->'channel'->>'weight')::int,c->'channel'->>'tag');
   IF NOT n=ANY(route_models) THEN route_models:=array_append(route_models,n); END IF;
  END LOOP;
  FOR n IN SELECT jsonb_array_elements_text(c->'remove') LOOP
   IF EXISTS(SELECT 1 FROM studio_jobs j WHERE j.kind='image' AND j.model=n AND j.user_id>0
      AND (j.status IS NULL OR j.status NOT IN ('succeeded','failed','uncertain','cancelled','canceled')))
    OR EXISTS(SELECT 1 FROM tasks t WHERE t.channel_id=cid AND t.user_id>0
      AND (t.status IS NULL OR t.status NOT IN ('SUCCESS','FAILURE'))
      AND (t.properties->>'origin_model_name'=n OR t.properties->>'upstream_model_name'=n))
    THEN RAISE EXCEPTION 'OSODM image still generating'; END IF;
   DELETE FROM abilities WHERE channel_id=cid AND model=n AND "group"='images' AND enabled=true;
   IF NOT EXISTS(SELECT 1 FROM abilities WHERE channel_id=cid AND model=n AND enabled=true)
    THEN route_models:=array_remove(route_models,n); END IF;
  END LOOP;
  IF c->'add'<>'[]'::jsonb OR c->'remove'<>'[]'::jsonb THEN
   UPDATE channels SET models=array_to_string(route_models,',') WHERE id=cid;
  END IF;
 END LOOP;
END $osodm$;
COMMIT;
"""


def sync(apply=False):
    state_path = STATE / "osodm-images.json"
    previous = json.loads(state_path.read_text()) if state_path.exists() else {}
    if list(STATE.glob("osodm-*.pending.json")):
        raise RuntimeError("unresolved OSODM image synchronization journal")
    snapshot = query(SNAPSHOT)
    catalog = fetch("/api/pricing")
    if catalog.get("success") is not True or not catalog.get("data"):
        raise ValueError("invalid OSODM pricing catalog")
    feeds = {}
    for channel in snapshot["channels"]:
        if channel["status"] != 1:
            continue
        cid = channel["id"]
        credential = query(f"SELECT to_json(key) FROM channels WHERE id={cid} AND md5(key)='{channel['digest']}'")
        if not credential:
            raise ValueError("OSODM credential changed")
        feed = fetch("/v1/models", credential)
        entries = feed.get("data")
        if feed.get("object") != "list" or not isinstance(entries, list) or not entries:
            raise ValueError("invalid credential model list; retain existing routes")
        feeds[cid] = {r["id"] for r in entries}
    change = plan(snapshot, previous, feeds, catalog)
    print(json.dumps({"osodm_image_sync": "apply" if apply else "preview",
                     "prices": change["prices"], "skipped": change["skipped"],
                     "routes": [{"channel": c["channel"]["id"], "add": c["add"], "remove": c["remove"]}
                                for c in change["channels"]]}, ensure_ascii=True), flush=True)
    changed = bool(change["models"] or change["prices"] or change["remove_prices"] or
                   any(c["add"] or c["remove"] for c in change["channels"]))
    if not apply or (not changed and change["state"] == previous):
        return
    stamp = datetime.now(timezone.utc).strftime("%Y%m%dT%H%M%S%fZ")
    journal = STATE / ("osodm-" + stamp + ".pending.json")
    save(journal, {"before": snapshot, "previous_state": previous, "change": change})
    result = subprocess.run(["docker", "exec", "-i", "us2-core-postgres-v1", "psql",
                             "-Xq", "-U", "postgres", "-d", "newapi", "-v", "ON_ERROR_STOP=1"],
                            input=transaction(snapshot, change), text=True, capture_output=True, timeout=15)
    if result.returncode:
        if any(s in result.stderr for s in ["OSODM channel changed", "OSODM metadata changed",
                                           "OSODM abilities changed", "OSODM price changed",
                                           "OSODM model changed", "OSODM image still generating"]):
            os.replace(journal, journal.with_suffix(".deferred"))
            print(json.dumps({"osodm_image_sync": "deferred", "reason": result.stderr.strip()}), flush=True)
            return
        raise RuntimeError(result.stderr.strip())
    save(state_path, change["state"])
    os.replace(journal, journal.with_name(journal.name.replace(".pending.", ".applied.")))
    after = query(SNAPSHOT)
    if snapshot["owner_all"] != after["owner_all"]:
        raise RuntimeError("OSODM owner-all abilities changed")
    print(json.dumps({"osodm_image_sync": "applied", "journal": stamp}), flush=True)


if __name__ == "__main__":
    import argparse
    parser = argparse.ArgumentParser()
    parser.add_argument("--apply", action="store_true")
    sync(parser.parse_args().apply)
