"""Tests for daily comparability, alignment and event evidence."""
import json
import tempfile
import unittest
from datetime import date
from pathlib import Path

from source_validation import classify, episodes, event_overlap, pearson, validate_sources


def cohort(**updates):
    descriptors = {
        "target_identity": "8.8.8.8", "address_family": 4, "protocol": "ICMP",
        "method": "ping", "target_type": "dns", "anycast": True,
        "aggregation": "daily_median", "destination_country": "US", "cadence_seconds": 60,
    }
    result = {"value_ms": 20, "probe_count": 1, "point_identities": ["point-a"],
              "network_identities": ["AS1"], "all_points_identified": True,
              "all_networks_identified": True, "descriptors": descriptors,
              "metadata_provenance": "documented fixture", "ambiguous_fields": []}
    result.update(updates)
    return result


class ValidationTests(unittest.TestCase):
    def test_five_tiers_require_evidence(self):
        left = cohort()
        self.assertEqual(classify(left, cohort())[0], "directly_comparable")
        self.assertEqual(classify(left, cohort(point_identities=["point-b"]))[0], "closely_comparable")
        self.assertEqual(classify(left, cohort(metadata_provenance=None))[0], "geographic_proxy")
        self.assertEqual(classify(left, None)[0], "insufficient_match")
        self.assertEqual(classify(left, cohort(ambiguous_fields=["target_identity"]))[0], "insufficient_match")
        incompatible = cohort()
        incompatible["descriptors"]["address_family"] = 6
        self.assertEqual(classify(left, incompatible)[0], "incompatible")

    def test_events_require_contiguous_evidence_and_recovery(self):
        points = [(date(2026, 1, day), state) for day, state in [
            (1, "degraded"), (2, "degraded"), (3, "within_baseline"),
            (5, "within_baseline"), (6, "unavailable"), (7, "within_baseline"),
            (8, "within_baseline")]]
        events = episodes(points)
        self.assertEqual(len(events), 1)
        self.assertTrue(events[0]["coverage_gap"])
        self.assertEqual(events[0]["recovery_confirmed"], "2026-01-08")
        self.assertTrue(event_overlap(events, events)[0]["recovery_agreement"])
        self.assertEqual(event_overlap(events, [])[0]["status"], "geocables_only")
        self.assertEqual(episodes([(date(2026, 1, 1), "degraded"),
                                   (date(2026, 1, 3), "degraded")]), [])

    def test_correlations_require_variation_and_three_pairs(self):
        self.assertIsNone(pearson([(1, 2), (2, 3)]))
        self.assertIsNone(pearson([(1, 1), (1, 2), (1, 3)]))
        self.assertAlmostEqual(pearson([(1, 2), (2, 4), (3, 6)]), 1)

    def test_aligned_baselines_events_and_disagreement(self):
        with tempfile.TemporaryDirectory() as directory:
            root = Path(directory)
            geo, ripe = root / "geo.csv", root / "ripe.jsonl"
            geo.write_text("observation_date_utc,probe_id,probe_country,target,target_country,median_rtt_ms\n"
                           + "".join(f"2026-01-{day:02}T00:00:00Z,G,GE,Google DNS,XX,{value}\n"
                                     for day, value in enumerate([20, 20, 20, 50, 50, 20, 20], 1)))
            ripe.write_text("".join(json.dumps({
                "timestamp_utc": f"2026-01-{day:02}T00:00:00Z", "probe_id": 1,
                "probe_country": "GE", "target": "8.8.8.8", "destination_ip": "8.8.8.8",
                "rtt_ms": [value]}) + "\n"
                for day, value in enumerate([20, 20, 20, 20, 50, 50, 20], 1)))
            report = validate_sources(geo, ripe, "Google DNS", "8.8.8.8")
            self.assertEqual(report["tiers"]["geographic_proxy"], 7)
            self.assertEqual(report["agreement_matrix"]["degraded"]["within_baseline"], 1)
            self.assertEqual(report["agreement_matrix"]["within_baseline"]["degraded"], 1)
            series = report["country_series"][0]
            self.assertEqual(series["event_overlap"][0]["status"], "overlap")
            self.assertIsNone(series["event_overlap"][0]["recovery_agreement"])
            self.assertIsNotNone(series["correlation"])
            self.assertEqual(len(report["inputs"]["geocables_sha256"]), 64)

    def test_sourced_metadata_enables_direct_comparison(self):
        with tempfile.TemporaryDirectory() as directory:
            root = Path(directory)
            geo, ripe = root / "geo.csv", root / "ripe.jsonl"
            geo.write_text("observation_date_utc,probe_id,probe_country,target,target_country,median_rtt_ms\n"
                           "2026-01-01T00:00:00Z,G,GE,Google DNS,US,20\n")
            ripe.write_text(json.dumps({"timestamp_utc": "2026-01-01T00:00:00Z",
                "probe_id": 1, "probe_country": "GE", "target": "8.8.8.8",
                "destination_ip": "8.8.8.8", "address_family": 4, "rtt_ms": [25]}) + "\n")
            common = {"provenance": "fixture", "target_identity": "8.8.8.8",
                      "address_family": 4, "protocol": "ICMP", "method": "ping",
                      "cadence_seconds": 60, "target_type": "dns", "anycast": True,
                      "destination_country": "US", "aggregation": "daily_median"}
            metadata = {"geocables": {**common, "points": {"G": {"identity": "p", "network": "AS1"}}},
                        "ripe_atlas": {**common, "points": {"1": {"identity": "p", "network": "AS1"}}}}
            report = validate_sources(geo, ripe, "Google DNS", "8.8.8.8", metadata)
            self.assertEqual(report["tiers"]["directly_comparable"], 1)
            self.assertEqual(report["aligned_days"][0]["difference_ms"], 5)

    def test_invalid_metadata_and_missing_source_days(self):
        with tempfile.TemporaryDirectory() as directory:
            root = Path(directory)
            geo, ripe = root / "geo.csv", root / "ripe.jsonl"
            geo.write_text("observation_date_utc,probe_id,probe_country,target,median_rtt_ms\n"
                           "2026-01-01T00:00:00Z,G,GE,Google DNS,20\n")
            ripe.write_text("")
            report = validate_sources(geo, ripe, "Google DNS", "8.8.8.8")
            self.assertEqual(report["tiers"]["insufficient_match"], 1)
            self.assertIsNone(report["aligned_days"][0]["difference_ms"])
            with self.assertRaises(ValueError):
                validate_sources(geo, ripe, "Google DNS", "8.8.8.8",
                                 {"geocables": {"cadence_seconds": -1}})


if __name__ == "__main__":
    unittest.main()
