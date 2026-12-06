"""Focused tests for country/day cross-source comparison semantics."""
from __future__ import annotations

import json
import tempfile
import unittest
from pathlib import Path

from compare_sources import compare_sources


class CrossSourceComparisonTests(unittest.TestCase):
    def test_compares_cohort_summaries_and_reports_direction(self):
        with tempfile.TemporaryDirectory() as directory:
            root = Path(directory)
            geo = root / "geo.csv"
            geo.write_text(
                "observation_date_utc,probe_id,probe_country,target,target_country,samples,median_rtt_ms\n"
                "2026-12-01T00:00:00Z,G1,GE,Google DNS,XX,8,40\n"
                "2026-12-02T00:00:00Z,G1,GE,Google DNS,XX,8,60\n"
                "2026-12-01T00:00:00Z,G1,GE,Other target,XX,8,900\n",
                encoding="utf-8",
            )
            ripe = root / "ripe.jsonl"
            records = [
                {"measurement_id": 12, "probe_id": 1, "probe_country": "GE", "timestamp_utc": "2026-12-01T00:00:00Z", "target": "8.8.8.8", "sent": 2, "received": 2, "rtt_ms": [30, 40]},
                {"measurement_id": 12, "probe_id": 2, "probe_country": "GE", "timestamp_utc": "2026-12-01T01:00:00Z", "target": "8.8.8.8", "sent": 1, "received": 1, "rtt_ms": [50]},
                {"measurement_id": 12, "probe_id": 1, "probe_country": "GE", "timestamp_utc": "2026-12-02T00:00:00Z", "target": "8.8.8.8", "sent": 2, "received": 1, "rtt_ms": [60]},
            ]
            ripe.write_text("".join(json.dumps(row) + "\n" for row in records), encoding="utf-8")

            report = compare_sources(geo, ripe)

            self.assertEqual(report["summary"]["matched_country_days"], 2)
            self.assertEqual(report["summary"]["matched_countries"], ["GE"])
            first, second = report["comparisons"]
            self.assertEqual(first["geocables"]["path_count"], 1)
            self.assertEqual(first["ripe_atlas"]["probe_count"], 2)
            self.assertEqual(first["ripe_atlas"]["median_of_probe_daily_medians_ms"], 42.5)
            self.assertEqual(first["ripe_atlas"]["packet_loss_fraction"], 0)
            self.assertEqual(second["ripe_atlas"]["packet_loss_fraction"], 0.5)
            self.assertTrue(report["day_over_day_direction_checks"][0]["same_direction"])
            self.assertIn("not paired", report["comparison_scope"])

    def test_requires_country_metadata_for_selected_ripe_target(self):
        with tempfile.TemporaryDirectory() as directory:
            root = Path(directory)
            geo = root / "geo.csv"
            geo.write_text(
                "observation_date_utc,probe_id,probe_country,target,samples,median_rtt_ms\n"
                "2026-12-01T00:00:00Z,G1,GE,Google DNS,1,40\n",
                encoding="utf-8",
            )
            ripe = root / "ripe.jsonl"
            ripe.write_text(
                json.dumps({"target": "8.8.8.8", "timestamp_utc": "2026-12-01T00:00:00Z", "rtt_ms": [20]}) + "\n",
                encoding="utf-8",
            )
            with self.assertRaisesRegex(ValueError, "missing probe_country"):
                compare_sources(geo, ripe)


if __name__ == "__main__":
    unittest.main()
