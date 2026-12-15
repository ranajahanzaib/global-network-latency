"""Compare same-country daily latency cohorts from GeoCables and RIPE Atlas."""
from __future__ import annotations

import argparse
import csv
import json
import math
import os
import statistics
from collections import defaultdict
from datetime import datetime, timezone
from pathlib import Path
from typing import Any

from source_validation import validate_sources


def _number(value: Any) -> float | None:
    if value is None or value == "":
        return None
    try:
        number = float(value)
    except (TypeError, ValueError):
        return None
    return number if math.isfinite(number) else None


def compare_sources(
    geocables_path: Path,
    ripe_path: Path,
    geocables_target: str = "Google DNS",
    ripe_target: str = "8.8.8.8",
    metadata: dict[str, Any] | None = None,
) -> dict[str, Any]:
    geo: dict[tuple[str, str], list[dict[str, Any]]] = defaultdict(list)
    with geocables_path.open(newline="", encoding="utf-8") as source:
        for row in csv.DictReader(source):
            if row.get("target", "").strip().casefold() != geocables_target.casefold():
                continue
            country = row.get("probe_country", "").strip().upper()
            date = row.get("observation_date_utc", "")[:10]
            median = _number(row.get("median_rtt_ms"))
            if len(country) != 2 or not date or median is None:
                continue
            geo[(date, country)].append(
                {
                    "probe_id": row.get("probe_id", ""),
                    "median_rtt_ms": median,
                    "samples": int(row.get("samples") or 0),
                }
            )

    ripe_probe_days: dict[tuple[str, str, str], list[float]] = defaultdict(list)
    ripe_totals: dict[tuple[str, str], dict[str, int]] = defaultdict(
        lambda: {"sent": 0, "received": 0, "rtt_samples": 0}
    )
    measurement_ids: set[int] = set()
    measurement_ids_by_day: dict[tuple[str, str], set[int]] = defaultdict(set)
    with ripe_path.open(encoding="utf-8") as source:
        for line_number, line in enumerate(source, 1):
            if not line.strip():
                continue
            try:
                row = json.loads(line)
            except json.JSONDecodeError as error:
                raise ValueError(f"invalid RIPE JSON on line {line_number}: {error}") from error
            if row.get("target") != ripe_target:
                continue
            country = str(row.get("probe_country", "")).strip().upper()
            if len(country) != 2:
                raise ValueError(
                    "RIPE records are missing probe_country; collect with explicit probe IDs "
                    "using the current collector to add country metadata"
                )
            timestamp = row.get("timestamp_utc", "")
            try:
                parsed = datetime.fromisoformat(timestamp.replace("Z", "+00:00"))
                if parsed.tzinfo is None:
                    raise ValueError("timestamp has no timezone")
                date = parsed.astimezone(timezone.utc).date().isoformat()
            except (AttributeError, ValueError) as error:
                raise ValueError(f"invalid RIPE timestamp on line {line_number}") from error
            key = (date, country)
            probe_key = (date, country, str(row.get("probe_id", "")))
            values = [value for value in (_number(item) for item in (row.get("rtt_ms") or [])) if value is not None]
            if values:
                ripe_probe_days[probe_key].extend(values)
            ripe_totals[key]["sent"] += int(row.get("sent") or 0)
            ripe_totals[key]["received"] += int(row.get("received") or 0)
            ripe_totals[key]["rtt_samples"] += len(values)
            if row.get("measurement_id") is not None:
                measurement_ids.add(int(row["measurement_id"]))
                measurement_ids_by_day[key].add(int(row["measurement_id"]))

    ripe: dict[tuple[str, str], list[dict[str, Any]]] = defaultdict(list)
    for (date, country, probe_id), values in ripe_probe_days.items():
        ripe[(date, country)].append(
            {"probe_id": probe_id, "median_rtt_ms": statistics.median(values)}
        )

    matched_keys = sorted(set(geo) & set(ripe))
    rows: list[dict[str, Any]] = []
    for key in matched_keys:
        date, country = key
        geo_group, ripe_group = geo[key], ripe[key]
        geo_median = statistics.median(item["median_rtt_ms"] for item in geo_group)
        ripe_median = statistics.median(item["median_rtt_ms"] for item in ripe_group)
        totals = ripe_totals[key]
        rows.append(
            {
                "date_utc": date,
                "probe_country": country,
                "geocables": {
                    "target_label": geocables_target,
                    "median_of_path_daily_medians_ms": geo_median,
                    "probe_count": len({item["probe_id"] for item in geo_group}),
                    "path_count": len(geo_group),
                    "source_samples": sum(item["samples"] for item in geo_group),
                },
                "ripe_atlas": {
                    "measurement_ids": sorted(measurement_ids_by_day[key]),
                    "target": ripe_target,
                    "median_of_probe_daily_medians_ms": ripe_median,
                    "probe_count": len(ripe_group),
                    "successful_rtt_samples": totals["rtt_samples"],
                    "sent_packets": totals["sent"],
                    "received_packets": totals["received"],
                    "packet_loss_fraction": (
                        (totals["sent"] - totals["received"]) / totals["sent"]
                        if totals["sent"]
                        else None
                    ),
                },
                "ripe_minus_geocables_ms": ripe_median - geo_median,
                "relative_difference_pct": (
                    (ripe_median - geo_median) / geo_median * 100 if geo_median else None
                ),
            }
        )

    by_country: dict[str, list[dict[str, Any]]] = defaultdict(list)
    for row in rows:
        by_country[row["probe_country"]].append(row)
    direction_checks = []
    for country, country_rows in sorted(by_country.items()):
        for previous, current in zip(country_rows, country_rows[1:]):
            geo_delta = (
                current["geocables"]["median_of_path_daily_medians_ms"]
                - previous["geocables"]["median_of_path_daily_medians_ms"]
            )
            ripe_delta = (
                current["ripe_atlas"]["median_of_probe_daily_medians_ms"]
                - previous["ripe_atlas"]["median_of_probe_daily_medians_ms"]
            )
            direction_checks.append(
                {
                    "probe_country": country,
                    "from_date_utc": previous["date_utc"],
                    "to_date_utc": current["date_utc"],
                    "geocables_change_ms": geo_delta,
                    "ripe_change_ms": ripe_delta,
                    "same_direction": (geo_delta > 0) == (ripe_delta > 0) if geo_delta and ripe_delta else None,
                }
            )

    return {
        "schema_version": 1,
        "generated_at_utc": datetime.now(timezone.utc).isoformat(),
        "comparison_scope": "same-country, same-day target cohort; the GeoCables target is a source label, not a verified IP endpoint; probes and paths are not paired",
        "methods": {
            "geocables": "median of published daily path medians for the exact target label; daily aggregates, not raw packets",
            "ripe_atlas": "median of each probe-day median from individual successful ping RTTs",
            "comparison": "cohort summary differences are descriptive; they do not establish exact-route agreement or causation",
        },
        "inputs": {
            "geocables_file": geocables_path.name,
            "ripe_file": ripe_path.name,
            "geocables_target_label": geocables_target,
            "ripe_target": ripe_target,
            "ripe_measurement_ids": sorted(measurement_ids),
        },
        "summary": {
            "matched_country_days": len(rows),
            "matched_countries": sorted(by_country),
            "date_from_utc": rows[0]["date_utc"] if rows else None,
            "date_to_utc": rows[-1]["date_utc"] if rows else None,
            "same_direction_day_pairs": sum(item["same_direction"] is True for item in direction_checks),
            "opposite_direction_day_pairs": sum(item["same_direction"] is False for item in direction_checks),
        },
        "day_over_day_direction_checks": direction_checks,
        "comparisons": rows,
        "validation": validate_sources(geocables_path, ripe_path, geocables_target, ripe_target, metadata),
    }


def main() -> None:
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("geocables", type=Path, help="Normalized GeoCables daily-latency CSV")
    parser.add_argument("ripe", type=Path, help="Country-enriched normalized RIPE ping JSONL")
    parser.add_argument("output", type=Path, help="Output comparison report JSON")
    parser.add_argument("--geocables-target", default="Google DNS")
    parser.add_argument("--ripe-target", default="8.8.8.8")
    parser.add_argument("--metadata", type=Path, help="Optional sourced comparability metadata JSON")
    args = parser.parse_args()
    metadata = json.loads(args.metadata.read_text(encoding="utf-8")) if args.metadata else None
    if metadata is not None and not isinstance(metadata, dict):
        parser.error("metadata must be a JSON object")
    report = compare_sources(args.geocables, args.ripe, args.geocables_target, args.ripe_target, metadata)
    rendered = json.dumps(report, indent=2, allow_nan=False) + "\n"
    args.output.parent.mkdir(parents=True, exist_ok=True)
    temporary = args.output.with_suffix(args.output.suffix + ".tmp")
    temporary.write_text(rendered, encoding="utf-8")
    os.replace(temporary, args.output)
    print(f"wrote {report['summary']['matched_country_days']} country/day comparisons: {args.output}")


if __name__ == "__main__":
    main()
