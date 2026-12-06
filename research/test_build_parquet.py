import json
import tempfile
import unittest
from pathlib import Path

import duckdb

from build_parquet import export_snapshot


class ParquetBuildTests(unittest.TestCase):
    def test_daily_aggregates_are_partitioned_and_typed(self):
        with tempfile.TemporaryDirectory() as directory:
            root = Path(directory)
            source = root / "daily.csv"
            source.write_text(
                "observation_date_utc,probe_id,probe_country,target,target_country,samples,median_rtt_ms,p90_rtt_ms,minimum_rtt_ms,average_hops,target_recheck\n"
                "2026-12-01T00:00:00Z,DE-01,DE,Tokyo,JP,9,120,160,110,11,false\n"
                "2026-12-02T00:00:00Z,DE-01,DE,Tokyo,JP,10,,170,,12,true\n",
                encoding="utf-8",
            )
            out = root / "parquet"
            manifest = export_snapshot("geocables-daily", source, out)
            self.assertEqual(manifest["records_written"], 2)
            self.assertEqual(manifest["parquet_file_count"], 1)
            self.assertTrue((out / "latest.json").is_file())
            snapshot = out / manifest_snapshot(out)
            files = list(snapshot.rglob("*.parquet"))
            connection = duckdb.connect()
            rows = connection.execute("SELECT median_rtt_ms FROM read_parquet(?, hive_partitioning=true) ORDER BY observation_time_utc", [str(files[0])]).fetchall()
            connection.close()
            self.assertEqual(rows, [(120.0,), (None,)])

    def test_traceroute_flattening_keeps_each_response_and_timeout(self):
        with tempfile.TemporaryDirectory() as directory:
            root = Path(directory)
            source = root / "trace.jsonl"
            record = {
                "measurement_id": 12,
                "probe_id": 34,
                "timestamp_utc": "2026-12-01T00:00:00Z",
                "address_family": 6,
                "target": "example.net",
                "destination_ip": "2001:db8::1",
                "protocol": "ICMP",
                "destination_ip_responded": True,
                "hops": [
                    {"position": 1, "responses": [
                        {"address": "2001:db8::2", "rtt_ms": 2.3, "timeout": False, "late": False, "errors": []},
                        {"address": "2001:db8::3", "rtt_ms": 3.1, "timeout": False, "late": False, "errors": []},
                    ]},
                    {"position": 2, "responses": [{"timeout": True, "errors": []}]},
                ],
            }
            source.write_text(json.dumps(record) + "\n", encoding="utf-8")
            out = root / "parquet"
            manifest = export_snapshot("ripe-traceroute", source, out)
            self.assertEqual(manifest["records_written"], 1)
            self.assertEqual(manifest["related_table_counts"]["traceroute_hop_responses"], 3)
            snapshot = out / manifest_snapshot(out)
            files = list((snapshot / "traceroute_hop_responses").rglob("*.parquet"))
            connection = duckdb.connect()
            rows = connection.execute(
                "SELECT hop_position, responding_address, response_rtt_ms, timeout FROM read_parquet(?, hive_partitioning=true) ORDER BY hop_position, responding_address NULLS LAST",
                [str(files[0])],
            ).fetchall()
            connection.close()
            self.assertEqual(rows, [(1, "2001:db8::2", 2.3, False), (1, "2001:db8::3", 3.1, False), (2, None, None, True)])


def manifest_snapshot(output: Path) -> str:
    return json.loads((output / "latest.json").read_text(encoding="utf-8"))["snapshot"]


if __name__ == "__main__":
    unittest.main()
