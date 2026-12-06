"""Tests for chronological synthetic detector evaluation."""
from __future__ import annotations

import csv
import tempfile
import unittest
from pathlib import Path

from evaluate_detectors import evaluate


class EvaluateDetectorsTests(unittest.TestCase):
    def test_chronological_holdout_and_injections_are_reported_as_synthetic(self) -> None:
        with tempfile.TemporaryDirectory() as directory:
            source = Path(directory) / "daily.csv"
            fields = ["observation_date_utc", "probe_id", "probe_country", "target",
                      "target_country", "samples", "median_rtt_ms"]
            with source.open("w", newline="", encoding="utf-8") as stream:
                writer = csv.DictWriter(stream, fieldnames=fields)
                writer.writeheader()
                for index in range(10):
                    writer.writerow({"observation_date_utc": f"2026-01-{index + 1:02}",
                                     "probe_id": "p-1", "probe_country": "GE", "target": "x",
                                     "target_country": "DE", "samples": 10, "median_rtt_ms": 20})
            report = evaluate(source, minimum_history=5, holdout_fraction=0.3)
        self.assertEqual(report["evaluation_design"]["eligible_path_series"], 1)
        self.assertIn("Synthetic-case recall", " ".join(report["evaluation_design"]["limits"]))
        spike = report["results"]["single_spike"]["static_threshold"]
        step = report["results"]["persistent_step"]["persistence"]
        self.assertEqual(spike["synthetic_cases"], 1)
        self.assertEqual(spike["detected_cases"], 1)
        self.assertEqual(step["detected_cases"], 1)

    def test_rejects_insufficient_eligible_series(self) -> None:
        with tempfile.TemporaryDirectory() as directory:
            source = Path(directory) / "daily.csv"
            source.write_text("observation_date_utc,probe_id,target,target_country,samples,median_rtt_ms\n"
                              "2026-01-01,p,x,DE,10,20\n", encoding="utf-8")
            with self.assertRaisesRegex(ValueError, "need 2"):
                evaluate(source, minimum_history=2, minimum_series=2)


if __name__ == "__main__":
    unittest.main()
