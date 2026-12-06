import tempfile
import unittest
from pathlib import Path

from inspect_snapshot import inspect_snapshot


class SnapshotInspectionTests(unittest.TestCase):
    def test_reports_observation_scope_and_missing_values(self):
        with tempfile.TemporaryDirectory() as directory:
            path = Path(directory) / "tiny.csv"
            path.write_text(
                "observation_date_utc,probe_id,probe_country,target,target_country,samples,median_rtt_ms,p90_rtt_ms,minimum_rtt_ms,average_hops,target_recheck\n"
                "2026-12-01T00:00:00Z,KZ-01,KZ,Frankfurt,DE,4,80,100,70,8,false\n"
                "2026-12-02T00:00:00Z,KZ-01,KZ,Frankfurt,DE,5,,110,,9,false\n",
                encoding="utf-8",
            )
            report = inspect_snapshot(path)
            self.assertEqual(report["summary"]["rows"], 2)
            self.assertEqual(report["summary"]["rows_with_median"], 1)
            self.assertEqual(report["summary"]["paths"], 1)
            self.assertEqual(report["daily_coverage"][1]["missing_median_rows"], 1)
            self.assertEqual(report["probe_country_coverage"][0]["country_code"], "KZ")
            self.assertEqual(report["probe_country_coverage"][0]["measurement_points"], 1)
            self.assertIn("not a packet-level", report["quantile_scope"])


if __name__ == "__main__":
    unittest.main()
