"""Publish typed, versioned Parquet snapshots from normalized source files."""
from __future__ import annotations

import argparse
import hashlib
import json
import os
import shutil
from datetime import datetime, timezone
from pathlib import Path

import duckdb


KINDS = {"geocables-daily", "geocables-events", "geocables-exit-networks", "ripe-ping", "ripe-traceroute"}
MAX_INPUT_BYTES = 5_000_000_000


def _quote(value: str) -> str:
    return "'" + value.replace("'", "''") + "'"


def _sha256(path: Path) -> str:
    digest = hashlib.sha256()
    with path.open("rb") as stream:
        for chunk in iter(lambda: stream.read(1024 * 1024), b""):
            digest.update(chunk)
    return digest.hexdigest()


def _partition_copy(connection: duckdb.DuckDBPyConnection, query: str, destination: Path) -> None:
    destination.parent.mkdir(parents=True, exist_ok=True)
    connection.execute(
        f"COPY ({query}) TO {_quote(str(destination))} "
        "(FORMAT PARQUET, COMPRESSION ZSTD, PARTITION_BY (source, year, month))"
    )


def export_snapshot(kind: str, source: Path, output_dir: Path) -> dict[str, object]:
    if kind not in KINDS:
        raise ValueError(f"kind must be one of: {', '.join(sorted(KINDS))}")
    if not source.is_file():
        raise FileNotFoundError(source)
    size = source.stat().st_size
    if size > MAX_INPUT_BYTES:
        raise ValueError(f"input is {size} bytes; limit is {MAX_INPUT_BYTES}")

    stamp = datetime.now(timezone.utc).strftime("%Y%m%dT%H%M%S.%fZ")
    output_dir.mkdir(parents=True, exist_ok=True)
    stage = output_dir / f".snapshot-{stamp}.tmp"
    final = output_dir / f"snapshot-{stamp}"
    stage.mkdir()
    connection = duckdb.connect(database=":memory:")
    try:
        connection.execute("SET memory_limit = '2GB'")
        connection.execute("SET threads = 4")
        connection.execute("SET TimeZone = 'UTC'")
        if kind == "geocables-daily":
            connection.read_csv(
                str(source),
                header=True,
                columns={
                    "observation_date_utc": "TIMESTAMPTZ", "probe_id": "VARCHAR",
                    "probe_country": "VARCHAR", "target": "VARCHAR", "target_country": "VARCHAR",
                    "samples": "UBIGINT", "median_rtt_ms": "DOUBLE", "p90_rtt_ms": "DOUBLE",
                    "minimum_rtt_ms": "DOUBLE", "average_hops": "DOUBLE", "target_recheck": "BOOLEAN",
                },
            ).create_view("input_data")
            query = """
                SELECT 'geocables' AS source,
                       CAST(observation_date_utc AS TIMESTAMPTZ) AS observation_time_utc,
                       probe_id AS measurement_point_id, upper(probe_country) AS source_country,
                       target AS destination_id, upper(target_country) AS destination_country,
                       CAST(samples AS UBIGINT) AS source_sample_count,
                       CAST(median_rtt_ms AS DOUBLE) AS median_rtt_ms,
                       CAST(p90_rtt_ms AS DOUBLE) AS p90_rtt_ms,
                       CAST(minimum_rtt_ms AS DOUBLE) AS minimum_rtt_ms,
                       CAST(average_hops AS DOUBLE) AS average_hops,
                       CAST(target_recheck AS BOOLEAN) AS target_recheck,
                       year(CAST(observation_date_utc AS TIMESTAMPTZ)) AS year,
                       month(CAST(observation_date_utc AS TIMESTAMPTZ)) AS month
                FROM input_data
            """
            table = "latency_observations"
            output_query = query
        elif kind == "ripe-ping":
            connection.read_json(
                str(source), format="newline_delimited", columns={
                    "measurement_id": "UBIGINT", "probe_id": "UBIGINT", "timestamp_utc": "TIMESTAMPTZ",
                    "address_family": "INTEGER", "target": "VARCHAR", "destination_ip": "VARCHAR",
                    "sent": "INTEGER", "received": "INTEGER", "timeouts": "INTEGER",
                    "rtt_ms": "DOUBLE[]", "errors": "VARCHAR[]",
                },
            ).create_view("input_data")
            query = """
                SELECT 'ripe_atlas' AS source,
                       timestamp_utc AS observation_time_utc,
                       probe_id AS measurement_point_id,
                       CAST(NULL AS VARCHAR) AS source_country,
                       coalesce(target, destination_ip) AS destination_id,
                       CAST(NULL AS VARCHAR) AS destination_country,
                       measurement_id, address_family,
                       sent AS packets_sent, received AS packets_received,
                       timeouts AS packet_timeouts, rtt_ms AS rtt_samples_ms,
                       CASE WHEN sent > 0 THEN 100.0 * (sent - received) / sent END AS packet_loss_pct,
                       year(timestamp_utc) AS year, month(timestamp_utc) AS month
                FROM input_data
            """
            table = "ripe_ping_observations"
            output_query = query
        elif kind == "ripe-traceroute":
            connection.read_json(
                str(source), format="newline_delimited", columns={
                    "measurement_id": "UBIGINT", "probe_id": "UBIGINT", "timestamp_utc": "TIMESTAMPTZ",
                    "address_family": "INTEGER", "target": "VARCHAR", "destination_ip": "VARCHAR",
                    "protocol": "VARCHAR", "destination_ip_responded": "BOOLEAN",
                    "hops": "STRUCT(position INTEGER, error VARCHAR, responses STRUCT(address VARCHAR, rtt_ms DOUBLE, timeout BOOLEAN, late BOOLEAN, errors VARCHAR[])[])[]",
                },
            ).create_view("input_data")
            query = """
                SELECT 'ripe_atlas' AS source, timestamp_utc AS observation_time_utc,
                       probe_id AS measurement_point_id, measurement_id, address_family,
                       target, destination_ip, protocol, destination_ip_responded,
                       len(hops) AS hop_count, to_json(hops) AS hops_json,
                       year(timestamp_utc) AS year, month(timestamp_utc) AS month
                FROM input_data
            """
            table = "traceroutes"
            output_query = query
            hop_query = """
                WITH trace_hops AS (
                    SELECT t.measurement_id, t.probe_id, t.timestamp_utc, t.address_family,
                           t.target, t.destination_ip, t.protocol, t.destination_ip_responded,
                           unnest(t.hops) AS hop
                    FROM input_data AS t
                ),
                responses AS (
                    SELECT measurement_id, probe_id, timestamp_utc, address_family,
                           target, destination_ip, protocol, destination_ip_responded,
                           hop.position AS hop_position, hop.error AS hop_error,
                           unnest(hop.responses) AS response
                    FROM trace_hops
                )
                SELECT 'ripe_atlas' AS source, timestamp_utc AS observation_time_utc,
                       probe_id AS measurement_point_id, measurement_id, address_family,
                       target, destination_ip, protocol, destination_ip_responded,
                       hop_position, hop_error, response.address AS responding_address,
                       response.rtt_ms AS response_rtt_ms, response.timeout,
                       response.late, to_json(response.errors) AS response_errors_json,
                       year(timestamp_utc) AS year, month(timestamp_utc) AS month
                FROM responses
            """
        elif kind == "geocables-events":
            connection.read_json(
                str(source), format="newline_delimited", columns={
                    "detected_at_utc": "TIMESTAMPTZ", "event_type": "VARCHAR", "severity": "VARCHAR",
                    "source_city": "VARCHAR", "target_city": "VARCHAR", "cable_id": "VARCHAR",
                    "cable_name": "VARCHAR", "rtt_current_ms": "DOUBLE", "rtt_baseline_ms": "DOUBLE",
                    "ratio": "DOUBLE", "description": "VARCHAR", "cable_page": "VARCHAR",
                    "probe_country": "VARCHAR", "probe_id": "VARCHAR",
                },
            ).create_view("input_data")
            query = """
                SELECT 'geocables' AS source, detected_at_utc AS observation_time_utc,
                       event_type, severity, source_city, target_city, cable_id, cable_name,
                       rtt_current_ms, rtt_baseline_ms, ratio, description, cable_page,
                       probe_country, probe_id,
                       year(detected_at_utc) AS year, month(detected_at_utc) AS month
                FROM input_data
            """
            table = "upstream_route_events"
            output_query = query
        else:
            connection.read_json(
                str(source), format="newline_delimited", columns={
                    "observation_date_utc": "TIMESTAMPTZ", "probe_country": "VARCHAR",
                    "probe_id": "VARCHAR", "exit_asn": "VARCHAR", "exit_network": "VARCHAR",
                    "traces": "UBIGINT", "share_pct": "DOUBLE",
                },
            ).create_view("input_data")
            query = """
                SELECT 'geocables' AS source, observation_date_utc AS observation_time_utc,
                       probe_country, probe_id, exit_asn, exit_network, traces, share_pct,
                       year(observation_date_utc) AS year, month(observation_date_utc) AS month
                FROM input_data
            """
            table = "exit_network_observations"
            output_query = query

        table_dir = stage / table
        _partition_copy(connection, output_query, table_dir)
        related_table_counts: dict[str, int] = {}
        if kind == "ripe-traceroute":
            hop_dir = stage / "traceroute_hop_responses"
            _partition_copy(connection, hop_query, hop_dir)
            related_table_counts["traceroute_hop_responses"] = connection.execute(
                f"SELECT count(*) FROM ({hop_query})"
            ).fetchone()[0]
        summary = connection.execute(
            f"SELECT count(*), min(CAST(observation_time_utc AS DATE)), max(CAST(observation_time_utc AS DATE)) FROM ({output_query})"
        ).fetchone()
        if summary[0] == 0:
            raise ValueError("input contains no normalized records")
        files = sorted(stage.rglob("*.parquet"))
        file_bytes = sum(file.stat().st_size for file in files)
        manifest = {
            "schema_version": 1,
            "source_kind": kind,
            "source_file": source.name,
            "source_sha256": _sha256(source),
            "source_bytes": size,
            "records_written": summary[0],
            "first_observation_utc": str(summary[1]) if summary[1] is not None else None,
            "last_observation_utc": str(summary[2]) if summary[2] is not None else None,
            "parquet_file_count": len(files),
            "parquet_bytes": file_bytes,
            "generated_at_utc": datetime.now(timezone.utc).isoformat(),
            "partitioning": ["source", "year", "month"],
            "table": table,
            "related_table_counts": related_table_counts,
        }
        (stage / "manifest.json").write_text(json.dumps(manifest, indent=2, allow_nan=False) + "\n", encoding="utf-8")
        os.replace(stage, final)
        pointer = {"snapshot": final.name, "manifest": f"{final.name}/manifest.json"}
        pointer_tmp = output_dir / ".latest.json.tmp"
        pointer_tmp.write_text(json.dumps(pointer, indent=2) + "\n", encoding="utf-8")
        os.replace(pointer_tmp, output_dir / "latest.json")
        return manifest
    except Exception:
        shutil.rmtree(stage, ignore_errors=True)
        raise
    finally:
        connection.close()


def main() -> None:
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("kind", choices=sorted(KINDS))
    parser.add_argument("input", type=Path, help="Normalized CSV or JSON Lines source file")
    parser.add_argument("--out", type=Path, default=Path("data/parquet"), help="Versioned Parquet output directory")
    args = parser.parse_args()
    manifest = export_snapshot(args.kind, args.input, args.out)
    print(f"published {manifest['records_written']} records in {manifest['parquet_file_count']} Parquet files under {args.out}")


if __name__ == "__main__":
    main()
