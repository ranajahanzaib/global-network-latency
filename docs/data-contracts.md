# Data contracts

## GeoCables daily latency

The Go contract in `internal/geocables` maps the current published CSV into a normalized daily observation:

| Field                                           | Meaning                                                                                |
| ----------------------------------------------- | -------------------------------------------------------------------------------------- |
| `observation_date_utc`                          | UTC day of the aggregate, serialized at midnight UTC                                   |
| `probe_id`                                      | Stable GeoCables measurement-point identifier                                          |
| `probe_country`                                 | ISO 3166-1 alpha-2 source country                                                      |
| `target`                                        | Published target identity; not assumed to be a globally unique endpoint                |
| `target_country`                                | ISO 3166-1 alpha-2 target country                                                      |
| `samples`                                       | Number of measurements summarized in this daily row                                    |
| `median_rtt_ms`, `p90_rtt_ms`, `minimum_rtt_ms` | Published latency aggregates in milliseconds; each missing quantile remains null/empty |
| `average_hops`                                  | Published average hop count                                                            |
| `target_recheck`                                | Whether the source marked this target for recheck                                      |

The adapter refuses schemas without stable probe identifiers. Upstream event observations and exit-network shares require independent contracts because their grain and semantics differ from daily latency. In particular, exit-network shares describe the source measurement point's observed traceroutes, not a country's market share.

## Provenance

Each source snapshot manifest contains a fetch timestamp, SHA-256, row counts, and available source attribution or terms references. GeoCables manifests identify its CC BY 4.0 license. RIPE Atlas manifests link to the official result format instead of asserting a blanket license. Observation timestamps and fetch timestamps are distinct fields and both are UTC.

## Parquet snapshots

`research/build_parquet.py` converts a single normalized source snapshot to typed Zstandard-compressed Parquet. Output is versioned and the `latest.json` pointer is replaced only after the new snapshot and manifest are complete. Data is partitioned by source and UTC year/month to keep partitions bounded without creating a daily file for every source observation.

GeoCables daily aggregates are stored as one row per published path/day with nullable source quantiles and the original sample count. RIPE ping keeps each measurement result and its individual successful RTT sample list; packet loss is derived from sent and received counts. RIPE traceroutes have a trace-level table plus a separate response-level table that keeps every response, timeout, late reply, and hop error. A traceroute response row describes the returning measurement response, not a one-way link latency.

Build a local dataset with `make parquet INPUT=... PARQUET_KIND=geocables-daily`. Supported kinds are `geocables-daily`, `geocables-events`, `geocables-exit-networks`, `ripe-ping`, and `ripe-traceroute`. The input must already be normalized; this command does not download data.
