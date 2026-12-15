import copy
import contextlib
import io
import json
from pathlib import Path
import sys
import tempfile
import types
import unittest
from unittest.mock import Mock, patch

import video_sync_agent as agent


class ReviewTests(unittest.TestCase):
    def setUp(self):
        self.info = {
            "model_name": "example-720p",
            "description": "9\u56fe3\u97f33\u89c6 / 5\uff5e15\u79d2",
            "supported_endpoint_types": ["openai-video"],
        }
        self.facts = [
            {"field": "resolutions", "value": ["720p"], "source": "model_name", "quote": "example-720p"},
            {"field": "durations", "value": [5, 15], "source": "description", "quote": "5\uff5e15\u79d2"},
            {"field": "videos", "value": 3, "source": "description", "quote": "3\u89c6"},
        ]

    def review(self, facts=None):
        return {"models": [{"id": self.info["model_name"], "facts": self.facts if facts is None else facts}]}

    def test_explicit_facts(self):
        fields = agent.validate_review({self.info["model_name"]: self.info}, self.review())
        self.assertEqual(fields[self.info["model_name"]]["fields"]["videos"], 3)

    def test_unordered_groups_do_not_trigger_paid_review(self):
        first = {**self.info, "enable_groups": ["default", "other"]}
        second = {**self.info, "enable_groups": ["other", "default"]}
        self.assertEqual(agent.digest(agent.public_info(first)), agent.digest(agent.public_info(second)))

    def test_structured_duration_bounds(self):
        self.info["billing_usage_schema"] = {"video_seconds": {"minimum": 5, "maximum": 15, "unit": "second"}}
        fact = {"field": "durations", "value": [5, 15], "source": "billing_usage_schema",
                "quote": agent.source_text(self.info, "billing_usage_schema")}
        self.assertEqual(agent.validate_fact(self.info, fact), ("durations", [5, 15]))
        fact["value"] = [5, 30]
        with self.assertRaises(ValueError):
            agent.validate_fact(self.info, fact)
        self.assertIn(agent.source_text(self.info, "billing_usage_schema"),
                      agent.prompt_content({self.info["model_name"]: self.info}))

    def test_no_unsupported_prices_or_hallucinations(self):
        for fact in [
            {"field": "price", "value": 0.1, "source": "description", "quote": "3\u89c6"},
            {"field": "videos", "value": 0, "source": "description", "quote": "3\u89c6"},
            {"field": "videos", "value": 9, "source": "description", "quote": "9\u89c6"},
            {"field": "resolutions", "value": ["1080p"], "source": "model_name", "quote": "example-720p"},
            {"field": "durations", "value": [5, 30], "source": "description", "quote": "5\uff5e15\u79d2"},
        ]:
            with self.subTest(fact=fact), self.assertRaises(ValueError):
                agent.validate_review({self.info["model_name"]: self.info}, self.review([fact]))

    def test_scoped_reference_counts_are_not_global(self):
        self.info["description"] = "1080p: 3 videos; 720p: 0 videos"
        with self.assertRaises(ValueError):
            agent.validate_fact(self.info, {"field": "videos", "value": 3,
                                          "source": "description", "quote": "3 videos"})
        self.info["description"] = "fast: 5-10 seconds; standard: 5-15 seconds"
        with self.assertRaises(ValueError):
            agent.validate_fact(self.info, {"field": "durations", "value": [5, 15],
                                          "source": "description", "quote": "5-15 seconds"})

    def test_minimum_requirements_and_aggregate_caps_are_not_type_caps(self):
        self.info["description"] = "\u6700\u591a10\u56fe\u30015\u97f3\u9891\u30015\u89c6\u9891\uff08\u7528\u97f3\u9891\u987b\u914d\u81f3\u5c111\u56fe\u62161\u89c6\u9891\uff09"
        self.assertEqual(agent.validate_fact(self.info, {"field": "videos", "value": 5,
            "source": "description", "quote": "5\u89c6\u9891"}), ("videos", 5))
        self.info["description"] = "30\u56fe10\u97f310\u89c6\uff08720p\u5408\u8ba1\u226450\uff0c1080p/4k\u5408\u8ba1\u226430\uff09"
        self.assertEqual(agent.validate_fact(self.info, {"field": "videos", "value": 10,
            "source": "description", "quote": "10\u89c6"}), ("videos", 10))

    def test_duplicate_unknown_and_omitted_models(self):
        for response in [{"models": []}, {"models": self.review()["models"] * 2},
                         {"models": [{"id": "other", "facts": []}]}]:
            with self.assertRaises(ValueError):
                agent.validate_review({self.info["model_name"]: self.info}, response)

    def entry(self):
        return {"status": "reviewed", "fingerprint": agent.digest(agent.public_info(self.info)),
                "facts": self.facts, "review_version": agent.REVIEW_VERSION}

    def test_fingerprint_gates_normalization(self):
        with tempfile.TemporaryDirectory() as folder:
            state = Path(folder)
            agent.write_json(state / "reviews.json", {"90:example-720p": self.entry()})
            result = agent.reviewed_info(90, self.info, state)
            self.assertIn("5-15\u79d2", result["description"])
            self.assertIn("720p", result["description"])
            changed = {**self.info, "description": self.info["description"] + " changed"}
            self.assertEqual(agent.reviewed_info(90, changed, state), changed)
            self.assertEqual(agent.reviewed_info(88, self.info, state), self.info)
            self.assertNotIn("720p", self.info["description"])

    def test_only_missing_metadata_is_filled(self):
        before = {"provider": "zbcapi", "video": {"resolutions": ["720p"]},
                  "reference_limits": {"images": 9}}
        record = {"model_name": "example-720p", "upstream": "example-720p", "channel_id": 88,
                  "parameters": json.dumps(before)}
        patches, conflicts = agent.metadata_patches([record], {"88:example-720p": self.entry()},
                                                    {88: {"example-720p": self.info}})
        after = json.loads(patches[0]["after"])
        self.assertEqual(after["reference_limits"], {"images": 9, "videos": 3})
        self.assertEqual(after["video"]["durations"], list(range(5, 16)))
        self.assertEqual(conflicts, [])
        self.assertEqual(before, json.loads(record["parameters"]))

    def test_manual_limits_and_profiles_are_preserved(self):
        before = {"provider": "zenveo", "video": {"resolutions": ["1080p"], "durations": [5, 10]},
                  "reference_limits": {"videos": 0}}
        record = {"model_name": "example-720p", "upstream": "example-720p", "channel_id": 90,
                  "parameters": json.dumps(before)}
        patches, conflicts = agent.metadata_patches([record], {"90:example-720p": self.entry()},
                                                    {90: {"example-720p": self.info}})
        self.assertEqual(patches, [])
        self.assertEqual({c["field"] for c in conflicts}, {"resolutions", "durations", "videos"})

    def test_unreviewed_and_stale_cannot_publish(self):
        record = {"model_name": "example-720p", "upstream": "example-720p", "channel_id": 90,
                  "parameters": '{"provider":"zenveo","video":{}}'}
        for update in [{"status": "failed"}, {"fingerprint": "stale"}]:
            entry = {**self.entry(), **update}
            self.assertEqual(agent.metadata_patches([record], {"90:example-720p": entry},
                                                   {90: {"example-720p": self.info}})[0], [])

    def test_owned_limits_can_narrow_but_manual_override_stays(self):
        before = {"provider": "zenveo", "video": {"resolutions": ["720p"], "durations": list(range(5, 16))},
                  "reference_limits": {"videos": 5},
                  "sync_agent": {"fields": {"reference_limits.videos": 5}}}
        record = {"model_name": "example-720p", "upstream": "example-720p", "channel_id": 90,
                  "parameters": json.dumps(before)}
        args = ({"90:example-720p": self.entry()}, {90: {"example-720p": self.info}})
        patches, _ = agent.metadata_patches([record], *args)
        self.assertEqual(json.loads(patches[0]["after"])["reference_limits"]["videos"], 3)
        before["reference_limits"]["videos"] = 0
        record["parameters"] = json.dumps(before)
        patches, conflicts = agent.metadata_patches([record], *args)
        self.assertEqual(patches, [])
        self.assertEqual(conflicts[0]["field"], "videos")

    def test_zenveo_caps_do_not_widen_even_when_agent_owned(self):
        before = {"provider": "zenveo", "video": {"resolutions": ["720p"], "durations": list(range(5, 16))},
                  "reference_limits": {"videos": 1},
                  "sync_agent": {"fields": {"reference_limits.videos": 1}}}
        record = {"model_name": "example-720p", "upstream": "example-720p", "channel_id": 90,
                  "parameters": json.dumps(before)}
        patches, conflicts = agent.metadata_patches([record], {"90:example-720p": self.entry()},
                                                    {90: {"example-720p": self.info}})
        self.assertEqual(patches, [])
        self.assertEqual(conflicts[0]["field"], "videos")

    def test_duration_updates_preserve_default_order(self):
        old = [10, 5, 6, 7, 8, 9]
        before = {"provider": "zbcapi", "video": {"resolutions": ["720p"], "durations": old},
                  "reference_limits": {"videos": 3}, "sync_agent": {"fields": {"video.durations": old}}}
        record = {"model_name": "example-720p", "upstream": "example-720p", "channel_id": 88,
                  "parameters": json.dumps(before)}
        patches, _ = agent.metadata_patches([record], {"88:example-720p": self.entry()},
                                            {88: {"example-720p": self.info}})
        value = json.loads(patches[0]["after"])["video"]["durations"]
        self.assertEqual(value[0], 10)
        self.assertEqual(set(value), set(range(5, 16)))

    def test_unverified_duration_contract_is_not_expanded(self):
        before = {"provider": "zenveo", "video": {"resolutions": ["720p"]},
                  "reference_limits": {"videos": 3}}
        record = {"model_name": "example-720p", "upstream": "example-720p", "channel_id": 90,
                  "parameters": json.dumps(before)}
        patches, conflicts = agent.metadata_patches([record], {"90:example-720p": self.entry()},
                                                    {90: {"example-720p": self.info}})
        self.assertEqual(patches, [])
        self.assertEqual(conflicts[0]["field"], "durations")

    def test_channel_conflicts_do_not_publish(self):
        first = {"model_name": "example-720p", "upstream": "example-720p", "channel_id": 90,
                 "parameters": '{"provider":"zenveo","video":{}}'}
        second = {**first, "channel_id": 88, "parameters": '{"provider":"zbcapi","video":{}}'}
        other_info = {**self.info, "description": "1\u89c6 / 5\uff5e15\u79d2"}
        other_entry = copy.deepcopy(self.entry())
        other_entry["fingerprint"] = agent.digest(agent.public_info(other_info))
        other_entry["facts"] = [self.facts[0], self.facts[1],
                                {"field": "videos", "value": 1, "source": "description", "quote": "1\u89c6"}]
        patches, conflicts = agent.metadata_patches([first, second],
            {"90:example-720p": self.entry(), "88:example-720p": other_entry},
            {90: {"example-720p": self.info}, 88: {"example-720p": other_info}})
        self.assertEqual(patches, [])
        self.assertEqual(conflicts[-1]["field"], "channel_metadata")

    def test_provider_channel_identity_and_provenance(self):
        before = {"provider": "zenveo", "video": {}, "sync_agent": {"provenance": "keep me"}}
        record = {"model_name": "example-720p", "upstream": "example-720p", "channel_id": 90,
                  "parameters": json.dumps(before)}
        args = ({"90:example-720p": self.entry()}, {90: {"example-720p": self.info}})
        patches, _ = agent.metadata_patches([record], *args)
        self.assertEqual(json.loads(patches[0]["after"])["sync_agent"]["provenance"], "keep me")
        record["parameters"] = '{"provider":"gway","video":{}}'
        self.assertEqual(agent.metadata_patches([record], *args)[0], [])

    def test_rollback_persists_a_manual_hold(self):
        record = {"model_name": "example-720p", "upstream": "example-720p", "channel_id": 88,
                  "parameters": '{"provider":"zbcapi","video":{}}'}
        args = ({"88:example-720p": self.entry()}, {88: {"example-720p": self.info}})
        patches, _ = agent.metadata_patches([record], *args)
        with tempfile.TemporaryDirectory() as folder, patch.object(agent, "STATE", Path(folder)):
            journal = Path(folder) / "changes" / "test.json"
            agent.write_json(journal, {"patches": patches})
            with patch.object(agent, "apply_metadata", return_value=["example-720p"]):
                self.assertEqual(agent.rollback_metadata(journal), ["example-720p"])
            holds = agent.read_json(Path(folder) / "holds.json")
            self.assertEqual(agent.metadata_patches([record], *args, holds=holds)[0], [])

    def core(self, videos=3):
        return {"model_name": "upstream-task", "billing_mode": "card_core", "core_model": {
            "model": "upstream-task", "assetKinds": ["images", "videos"] if videos else ["images"],
            "assetLimits": {"images": 9, "videos": videos, "audios": 0},
            "parameters": [
                {"key": "resolution", "options": ["720p"], "default": "720p"},
                {"key": "duration", "options": [5, 6, 7], "default": 5}],
            "billing": {"mode": "fixed", "unit": "task"},
            "pricing": [{"price": "20", "pricingMode": "total"}],
        }}

    def core_record(self):
        return {"model_name": "renamed-public-v1", "upstream": "upstream-task", "channel_id": 123,
                "description": "Owner description", "parameters": '{"video":{"resolutions":["720p"]}}'}

    def test_structured_core_preserves_zero_and_exact_evidence(self):
        info = self.core(0)
        review = agent.core_review(info)
        self.assertEqual(review["fields"]["videos"], 0)
        self.assertEqual(review["fields"]["durations"], [5, 7])
        validated = agent.validate_review({"upstream-task": info},
            {"models": [{"id": "upstream-task", "facts": review["facts"]}]})
        self.assertEqual(validated["upstream-task"]["fields"], review["fields"])
        tampered = copy.deepcopy(review["facts"][0])
        tampered["value"] = 99
        with self.assertRaises(ValueError):
            agent.validate_fact(info, tampered)
        changed = copy.deepcopy(info)
        changed["core_model"]["assetLimits"]["videos"] = 3
        self.assertNotEqual(agent.digest(agent.public_info(changed)), agent.digest(agent.public_info(info)))

    def test_invalid_core_contracts_are_not_guessed(self):
        for change in ["identity", "limit", "kind", "duration", "duplicate", "missing"]:
            info = self.core()
            core = info["core_model"]
            if change == "identity":
                core["model"] = "other"
            elif change == "limit":
                core["assetLimits"]["videos"] = True
            elif change == "kind":
                core["assetKinds"].remove("videos")
            elif change == "duration":
                core["parameters"][1]["options"] = [5, 7]
            elif change == "duplicate":
                core["parameters"].append(core["parameters"][0])
            else:
                del core["assetLimits"]["videos"]
            with self.subTest(change=change), self.assertRaises(ValueError):
                agent.core_review(info)

    def test_catalog_uses_route_mapping_and_is_idempotent(self):
        info, record = self.core(), self.core_record()
        snapshots = {123: {"upstream-task": info}}
        patches = agent.catalog_patches([record], {}, snapshots, [])
        self.assertEqual(len(patches), 1)
        patch = patches[0]
        annotation = json.loads(patch["after_description"].split(agent.CATALOG_MARKER)[1])
        self.assertEqual(annotation["model"], "renamed-public-v1")
        self.assertEqual(annotation["reference_limits"]["videos"], 3)
        self.assertEqual(annotation["reference_pricing"], "included")
        self.assertEqual(patch["after_description"].split(agent.CATALOG_MARKER)[0], "Owner description")
        self.assertEqual(json.loads(patch["after"])["video"], json.loads(record["parameters"])["video"])
        after = {**record, "parameters": patch["after"], "description": patch["after_description"]}
        self.assertEqual(agent.catalog_patches([after], {}, snapshots, []), [])
        after["description"] = "New manual prefix: " + after["description"]
        changed = self.core(0)
        patches = agent.catalog_patches([after], {}, {123: {"upstream-task": changed}}, [])
        self.assertTrue(patches[0]["after_description"].startswith("New manual prefix: Owner description"))
        self.assertEqual(patches[0]["after_description"].count(agent.CATALOG_MARKER), 1)
        annotation = json.loads(patches[0]["after_description"].split(agent.CATALOG_MARKER)[1])
        self.assertEqual(annotation["reference_limits"]["videos"], 0)

    def test_catalog_never_invents_tariffs_or_overwrites_manual_controls(self):
        record, info = self.core_record(), self.core()
        info["core_model"]["billing"]["mode"] = "usage"
        patches = agent.catalog_patches([record], {}, {123: {"upstream-task": info}}, [])
        annotation = json.loads(patches[0]["after_description"].split(agent.CATALOG_MARKER)[1])
        self.assertEqual(annotation["reference_pricing"], "unverified")
        self.assertEqual(agent.catalog_patches([record], {}, {}, []), [])
        self.assertEqual(agent.catalog_patches([record], {}, {123: {}}, [], {record["model_name"]: {}}), [])
        second = {**record, "channel_id": 90}
        self.assertEqual(agent.catalog_patches([record, second], {}, {123: {}, 90: {}}, []), [])
        record["parameters"] = '{"provider":"zenveo"}'
        self.assertEqual(agent.catalog_patches([record], {}, {123: {}}, []), [])

    def test_catalog_propagates_manual_zero_without_name_lists(self):
        record = {**self.core_record(), "channel_id": 90,
                  "parameters": '{"provider":"zenveo","reference_limits":{"videos":0}}'}
        patches = agent.catalog_patches([record], {}, {90: {"upstream-task": {}}}, [])
        annotation = json.loads(patches[0]["after_description"].split(agent.CATALOG_MARKER)[1])
        self.assertEqual(annotation["reference_limits"]["videos"], 0)
        missing = agent.catalog_patches([record], {}, {90: {}}, [])
        annotation = json.loads(missing[0]["after_description"].split(agent.CATALOG_MARKER)[1])
        self.assertFalse(annotation["listed"])

    def test_run_discovers_core_models_and_skips_disabled_channels_without_llm(self):
        info = self.core(0)
        query = Mock(side_effect=[[
            {"id": 59, "status": 2, "base_url": "https://disabled.example"},
            {"id": 123, "status": 1, "base_url": "https://www.muyu-aigc.cc.cd"},
        ], []])
        gway = Mock(side_effect=AssertionError("disabled source must not be fetched"))
        image = self.core()
        image["model_name"] = image["core_model"]["model"] = "image-model"
        image["core_model"]["parameters"] = image["core_model"]["parameters"][:1]
        catalog = Mock(return_value={"upstream-task": info, "image-model": image})
        health = types.SimpleNamespace(CHANNELS={59: ("Gway", "https://disabled.example", None)},
                                       gway_catalog=gway, query=query)
        sync = types.SimpleNamespace(video_catalog=catalog)
        with tempfile.TemporaryDirectory() as folder, patch.object(agent, "STATE", Path(folder)), \
                patch.dict(sys.modules, {"check_video_upstream_health": health, "sync_video_metadata": sync}), \
                patch.object(agent, "call_agent") as llm, contextlib.redirect_stdout(io.StringIO()):
            agent.run({}, False, False)
            status = agent.read_json(Path(folder) / "status.json")
            self.assertEqual(status["channels"]["muyu"]["models"], 1)
            self.assertEqual(status["channels"]["muyu"]["reviewed"], 1)
            self.assertEqual(status["channels"]["Gway"]["action"], "skip_disabled_or_changed_channel")
            self.assertEqual(status["agent_calls"], 0)
            self.assertEqual(status["failed"], 0)
            gway.assert_not_called()
            llm.assert_not_called()
            catalog.assert_called_once_with("https://www.muyu-aigc.cc.cd")


if __name__ == "__main__":
    unittest.main()
