import json
import unittest

from receipt_policy import MAX_PAYLOAD_BYTES, parse_request, qualifies


ID = "123e4567-e89b-42d3-a456-426614174000"
REQUEST = {"id": ID, "model": "gpt-6.3-astra", "output": 243, "channel": 34,
           "path": "/v1/responses", "stream": True}
ROW = {
    "request_id": "client:" + ID,
    "api_key_id": 4,
    "group_id": 6,
    "platform": "openai",
    "account_type": "oauth",
    "service_tier": "priority",
    "request_model": "gpt-6.3-astra",
    "response_model": "gpt-6.3-astra",
    "model_mismatch": False,
    "endpoint": "/v1/responses",
    "inbound_endpoint": "/v1/responses",
    "stream": True,
    "ws": False,
    "output_tokens": 243,
    "age_ms": 100,
    "cost_positive": True,
    "free_fast": False,
    "active": True,
}


def encode(obj):
    return json.dumps(obj).encode("utf-8")


class ReceiptTests(unittest.TestCase):
    def assert_invalid(self, obj):
        with self.assertRaises(ValueError):
            parse_request(encode(obj))
        self.assertIs(qualifies(obj, ROW), False)

    def test_valid_receipts(self):
        for model in ("gpt-6.3-astra", "gpt-4o", "o1", "o3-mini", "gpt-" + "a" * 124):
            with self.subTest(model=model):
                obj = dict(REQUEST, model=model)
                parsed = parse_request(encode(obj))
                self.assertEqual(parsed, obj)
                row = dict(ROW, request_model=model, response_model=model)
                self.assertIs(qualifies(parsed, row), True)

    def test_payload_type_encoding_and_framing(self):
        body = encode(REQUEST)
        for payload in (
            None, body.decode(), bytearray(body), b"", b" ", b"\xff", body[:-1],
            body.decode().encode("utf-16"), b"\xef\xbb\xbf" + body,
            body + b"\n" + body, body + b"\x00", body + b"junk",
        ):
            with self.subTest(payload=payload), self.assertRaises(ValueError):
                parse_request(payload)

    def test_size_limit_counts_whitespace(self):
        padded = encode(REQUEST).ljust(MAX_PAYLOAD_BYTES, b" ")
        self.assertEqual(parse_request(padded), REQUEST)
        with self.assertRaises(ValueError):
            parse_request(padded + b" ")

    def test_duplicate_keys_even_when_escaped_or_identical(self):
        for key in (*REQUEST, r"i\u0064"):
            value = REQUEST.get(key, ID)
            duplicate = b'{"' + key.encode() + b'":' + encode(value) + b"," + encode(REQUEST)[1:]
            with self.subTest(key=key), self.assertRaises(ValueError):
                parse_request(duplicate)

    def test_shape(self):
        for obj in (None, True, 34, ID, [REQUEST], {}, dict(REQUEST, ids=[ID])):
            with self.subTest(obj=obj):
                self.assert_invalid(obj)
        for field in REQUEST:
            with self.subTest(missing=field):
                self.assert_invalid({k: v for k, v in REQUEST.items() if k != field})

    def test_id_requires_one_canonical_uuid4(self):
        for value in (
            None, 1, [ID], "client:" + ID, ID.upper(), ID.replace("-", ""),
            "{" + ID + "}", "urn:uuid:" + ID, " " + ID, ID + "\n", ID + "," + ID,
            ID.replace("-42d3", "-12d3"), ID.replace("-a456", "-c456"),
            "00000000-0000-0000-0000-000000000000",
        ):
            with self.subTest(value=value):
                self.assert_invalid(dict(REQUEST, id=value))

    def test_model_syntax(self):
        for model in (
            None, [], 1, "", "gpt-", "o", "other", "llama-3", "GPT-4o", "gpt-4o\n",
            "gpt-4o ", "gpt-\u00e9", "o\u0661", "gpt-4/mini", "gpt-" + "a" * 125,
        ):
            with self.subTest(model=model):
                self.assert_invalid(dict(REQUEST, model=model))

    def test_strict_numbers(self):
        for field, values in {
            "channel": (None, False, True, 33, 35, "34", 34.0),
            "output": (None, False, True, -1, 0, "243", 243.0, float("nan"), float("inf")),
        }.items():
            for value in values:
                with self.subTest(field=field, value=value):
                    self.assert_invalid({**REQUEST, field: value})

    def test_channel_and_endpoint_binding(self):
        other = dict(REQUEST, channel=32, path="/v1/chat/completions", stream=False)
        row = dict(ROW, api_key_id=1, group_id=3, inbound_endpoint=other["path"], stream=False)
        self.assertTrue(qualifies(other, row))
        for override in ({"channel": 34}, {"path": "/v1/responses"}, {"stream": True}):
            self.assertFalse(qualifies({**other, **override}, row))
        for override in ({"channel": 55}, {"path": "/v1/images"}, {"stream": 0}, {"stream": None}):
            self.assert_invalid({**REQUEST, **override})

    def test_qualifies_revalidates_even_when_row_matches(self):
        for obj, row in (
            (dict(REQUEST, id=ID.upper()), dict(ROW, request_id="client:" + ID.upper())),
            (dict(REQUEST, model="x"), dict(ROW, request_model="x", response_model="x")),
            (dict(REQUEST, output=0), dict(ROW, output_tokens=0)),
        ):
            self.assertIs(qualifies(obj, row), False)

    def test_missing_or_null_row_data(self):
        for row in (None, [], "invalid", {}):
            self.assertIs(qualifies(REQUEST, row), False)
        for field in ROW:
            with self.subTest(field=field):
                self.assertIs(qualifies(REQUEST, {k: v for k, v in ROW.items() if k != field}), False)
                self.assertIs(qualifies(REQUEST, {**ROW, field: None}), False)

    def test_age_window_inclusive_and_integer_only(self):
        for age in (0, 15_000):
            self.assertIs(qualifies(REQUEST, dict(ROW, age_ms=age)), True)
        for age in (-1, 15_001, True, False, 0.0, "100"):
            with self.subTest(age=age):
                self.assertIs(qualifies(REQUEST, dict(ROW, age_ms=age)), False)

    def test_each_row_condition_is_required(self):
        for key, value in ROW.items():
            if key == "age_ms":
                continue
            if type(value) is bool:
                invalid = (not value, int(value), str(value))
            elif type(value) is int:
                invalid = (value + 1, float(value), str(value))
            else:
                invalid = (value.upper(), value + " ", "")
            for bad in invalid:
                with self.subTest(key=key, bad=bad):
                    self.assertIs(qualifies(REQUEST, {**ROW, key: bad}), False)

    def test_output_one_is_not_a_boolean(self):
        obj = parse_request(encode(dict(REQUEST, output=1)))
        self.assertIs(qualifies(obj, dict(ROW, output_tokens=1)), True)
        self.assertIs(qualifies(obj, dict(ROW, output_tokens=True)), False)


if __name__ == "__main__":
    unittest.main()
