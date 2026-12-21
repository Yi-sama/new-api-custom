"""Offline validation and usage-row matching for trusted Fast receipts."""

import json
import re


MAX_PAYLOAD_BYTES = 1024
_FIELDS = {"id", "model", "output", "channel", "path", "stream"}
# Only independently matched, administrator-controlled local routes.
# Values are database record IDs, never API credentials.
ROUTES = {32: (1, 3), 34: (4, 6)}
_UUID4 = re.compile(r"[0-9a-f]{8}-[0-9a-f]{4}-4[0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}")
# Check family and slug syntax here; the sender maintains the model allowlist.
_MODEL = re.compile(r"(?:gpt-[a-z0-9]+|o[0-9]+)(?:[._-][a-z0-9]+)*")


def _unique_object(pairs: list) -> dict:
    obj = dict(pairs)
    if len(obj) != len(pairs):
        raise ValueError("duplicate receipt key")
    return obj


def _valid_request(request: dict) -> bool:
    if type(request) is not dict or request.keys() != _FIELDS:
        return False
    return (
        type(request["id"]) is str
        and _UUID4.fullmatch(request["id"]) is not None
        and type(request["model"]) is str
        and len(request["model"]) <= 128
        and _MODEL.fullmatch(request["model"]) is not None
        and type(request["output"]) is int
        and 0 < request["output"] <= 2_147_483_647
        and type(request["channel"]) is int
        and request["channel"] in ROUTES
        and request["path"] in ("/v1/responses", "/v1/chat/completions")
        and type(request["stream"]) is bool
    )


def parse_request(payload: bytes) -> dict:
    """Decode one bounded UTF-8 JSON object without coercing any fields."""
    if type(payload) is not bytes or not 0 < len(payload) <= MAX_PAYLOAD_BYTES:
        raise ValueError("invalid receipt payload type or size")
    try:
        request = json.loads(payload.decode("utf-8"), object_pairs_hook=_unique_object)
    except RecursionError as exc:
        raise ValueError("receipt nested too deeply") from exc
    if not _valid_request(request):
        raise ValueError("invalid receipt fields")
    return request


def qualifies(request: dict, row: dict) -> bool:
    """Require a valid receipt and an exact match on every trusted row field."""
    if not _valid_request(request) or type(row) is not dict:
        return False
    age = row.get("age_ms")
    if type(age) is not int or not 0 <= age <= 15_000:
        return False

    key_id, group_id = ROUTES[request["channel"]]
    expected = {
        "request_id": "client:" + request["id"],
        "api_key_id": key_id,
        "group_id": group_id,
        "platform": "openai",
        "account_type": "oauth",
        "service_tier": "priority",
        "request_model": request["model"],
        "response_model": request["model"],
        "model_mismatch": False,
        "endpoint": "/v1/responses",
        "inbound_endpoint": request["path"],
        "stream": request["stream"],
        "ws": False,
        "output_tokens": request["output"],
        "cost_positive": True,
        "free_fast": False,
        "active": True,
    }
    for key, value in expected.items():
        actual = row.get(key)
        # Python equality alone would allow e.g. 1 == True and 4.0 == 4.
        if type(actual) is not type(value) or actual != value:
            return False
    return True
