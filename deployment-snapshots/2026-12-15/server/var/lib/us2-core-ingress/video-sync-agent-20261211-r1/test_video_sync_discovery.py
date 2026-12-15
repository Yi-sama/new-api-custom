from decimal import Decimal
import json
import unittest
from unittest.mock import patch

import discover_video_models as discovery


class DiscoveryTests(unittest.TestCase):
    def info(self, description):
        return {
            "model_name": "example-720p", "description": description,
            "supported_endpoint_types": ["openai-video"],
            "billing_mode": "tiered_expr",
            "billing_expr": 'tier("base", u("video_seconds") * 0.10)',
            "enable_groups": ["default"],
        }

    def test_unknown_reference_is_not_zero_or_enabled(self):
        result, error = discovery.model_config(90, self.info("720p / 5-15\u79d2"), Decimal(1))
        self.assertIsNone(error)
        params = json.loads(result["parameters"])
        self.assertEqual(params["reference_limits"], {})
        self.assertEqual(params["video"]["modes"], ["text"])
        self.assertEqual(result["price"], "0.12")
        self.assertEqual(params["sync_agent"]["fields"]["video.resolutions"], ["720p"])

    def test_explicit_reference_is_retained(self):
        result, error = discovery.model_config(90, self.info("720p / 5-15\u79d2 / 9\u56fe3\u89c6"), Decimal(1))
        self.assertIsNone(error)
        params = json.loads(result["parameters"])
        self.assertEqual(params["reference_limits"], {"images": 9, "videos": 3})
        self.assertIn("reference", params["video"]["modes"])

    def test_agent_does_not_bypass_unsupported_tariff(self):
        info = self.info("720p / 5-15\u79d2")
        info["billing_expr"] = 'tier("base", u("video_seconds") * unknown())'
        result, error = discovery.model_config(90, info, Decimal(1))
        self.assertIsNone(result)
        self.assertIn("unsupported billing adapter", error)

    def test_only_reviewed_fields_can_enable_references(self):
        info = self.info("720p / 5-15\u79d2 / 9\u56fe3\u89c6")
        info["_sync_fields"] = {"durations": [5, 15], "resolutions": ["720p"]}
        result, error = discovery.model_config(90, info, Decimal(1))
        self.assertIsNone(error)
        params = json.loads(result["parameters"])
        self.assertEqual(params["reference_limits"], {})
        self.assertEqual(params["video"]["modes"], ["text"])

    def test_new_model_waits_for_review(self):
        info = self.info("720p / 5-15\u79d2 / 9\u56fe3\u89c6")
        name = info["model_name"]
        args = ({"id": 90}, {name: info}, {"allowed": {name}, "exchange": Decimal(1)},
                {name: (name, "pass")}, {})
        with patch.object(discovery, "query", return_value=[]), patch.object(
            discovery, "reviewed_info", return_value=info
        ):
            additions, skipped = discovery.plan(*args)
        self.assertEqual(additions, [])
        self.assertIn("awaiting", skipped[name])
        info = {**info, "_sync_fields": {"durations": [5, 15], "resolutions": ["720p"]}}
        with patch.object(discovery, "query", return_value=[]), patch.object(
            discovery, "reviewed_info", return_value=info
        ):
            additions, skipped = discovery.plan(*args)
        self.assertEqual(len(additions), 1)
        self.assertEqual(skipped, {})


if __name__ == "__main__":
    unittest.main()
