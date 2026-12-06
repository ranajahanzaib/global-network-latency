"""Compute reproducible coverage and distribution summaries with DuckDB."""
from __future__ import annotations

import argparse
import json
import os
from datetime import datetime, timezone
from pathlib import Path

import duckdb


def inspect_snapshot(source: Path) -> dict[str, object]:
    if not source.is_file():
        raise FileNotFoundError(source)
    connection = duckdb.connect(database=":memory:")
    try:
        connection.execute("SET memory_limit = '1GB'")
        connection.execute("SET threads = 4")
        relation = connection.read_csv(str(source), header=True, auto_detect=True)
        relation.create_view("daily_latency")
        rows = connection.execute(
            """
            SELECT count(*) AS rows,
                   count(*) FILTER (WHERE median_rtt_ms IS NOT NULL) AS rows_with_median,
                   count(*) FILTER (WHERE p90_rtt_ms IS NOT NULL) AS rows_with_p90,
                   count(*) FILTER (WHERE minimum_rtt_ms IS NOT NULL) AS rows_with_minimum,
                   count(DISTINCT probe_id) AS measurement_points,
                   count(DISTINCT (probe_id, target, target_country)) AS paths,
                   min(CAST(observation_date_utc AS DATE)) AS first_observation,
                   max(CAST(observation_date_utc AS DATE)) AS last_observation,
                   sum(samples) AS source_samples,
                   count(*) FILTER (WHERE samples < 1) AS invalid_sample_rows,
                   count(*) FILTER (
                       WHERE minimum_rtt_ms IS NOT NULL AND median_rtt_ms IS NOT NULL
                         AND minimum_rtt_ms > median_rtt_ms
                   ) AS invalid_minimum_median_order,
                   count(*) FILTER (
                       WHERE median_rtt_ms IS NOT NULL AND p90_rtt_ms IS NOT NULL
                         AND median_rtt_ms > p90_rtt_ms
                   ) AS invalid_median_p90_order
            FROM daily_latency
            """
        ).fetchone()
        distribution = connection.execute(
            """
            SELECT quantile_cont(median_rtt_ms, 0.50),
                   quantile_cont(median_rtt_ms, 0.90),
                   quantile_cont(median_rtt_ms, 0.99)
            FROM daily_latency WHERE median_rtt_ms IS NOT NULL
            """
        ).fetchone()
        daily = connection.execute(
            """
            SELECT CAST(observation_date_utc AS DATE) AS observation_date,
                   count(*) AS rows,
                   count(*) FILTER (WHERE median_rtt_ms IS NULL) AS missing_median_rows,
                   count(DISTINCT probe_id) AS measurement_points
            FROM daily_latency
            GROUP BY 1 ORDER BY 1
            """
        ).fetchall()
        countries = connection.execute(
            """
            SELECT probe_country,
                   count(DISTINCT probe_id) AS measurement_points,
                   count(*) AS observations
            FROM daily_latency
            GROUP BY 1 ORDER BY measurement_points DESC, probe_country
            """
        ).fetchall()
        names = [
            "rows", "rows_with_median", "rows_with_p90", "rows_with_minimum",
            "measurement_points", "paths", "first_observation", "last_observation",
            "source_samples", "invalid_sample_rows", "invalid_minimum_median_order",
            "invalid_median_p90_order",
        ]
        summary = dict(zip(names, rows, strict=True))
        for key in ("first_observation", "last_observation"):
            if summary[key] is not None:
                summary[key] = str(summary[key])
        return {
            "schema_version": 1,
            "generated_at_utc": datetime.now(timezone.utc).isoformat(),
            "source_file": source.name,
            "source_kind": "GeoCables daily aggregates",
            "quantile_scope": "distribution of published daily median RTT values; not a packet-level RTT distribution",
            "summary": summary,
            "daily_coverage": [
                {
                    "observation_date": str(date),
                    "rows": count,
                    "missing_median_rows": missing,
                    "measurement_points": probes,
                }
                for date, count, missing, probes in daily
            ],
            "probe_country_coverage": [
                {"country_code": country, "measurement_points": points, "observations": count}
                for country, points, count in countries
            ],
            "daily_median_rtt_distribution_ms": {
                "p50": distribution[0], "p90": distribution[1], "p99": distribution[2]
            },
        }
    finally:
        connection.close()


def main() -> None:
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("input", type=Path, help="Normalized GeoCables daily-latency CSV")
    parser.add_argument("output", nargs="?", type=Path, help="Output JSON report path; defaults to stdout")
    args = parser.parse_args()
    report = inspect_snapshot(args.input)
    rendered = json.dumps(report, indent=2, allow_nan=False) + "\n"
    if args.output is None:
        print(rendered, end="")
    else:
        args.output.parent.mkdir(parents=True, exist_ok=True)
        temporary = args.output.with_suffix(args.output.suffix + ".tmp")
        temporary.write_text(rendered, encoding="utf-8")
        os.replace(temporary, args.output)
        print(f"wrote DuckDB coverage report: {args.output}")


if __name__ == "__main__":
    main()
