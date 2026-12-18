# Architecture

## Implemented local profile

```text
GeoCables public CSVs
        │ bounded HTTPS collector (Go)
        ├── immutable raw snapshots + SHA-256 manifests
        └── source-specific normalized CSV / JSON Lines
                     │
                     ├── Rust rolling-baseline anomaly report (daily latency)
                     ├── DuckDB coverage and distribution report
                     └── Python country/day GeoCables–RIPE comparison
                                  │
                    optional versioned Parquet export
                                  │
                    local Go analytical API (optional)
                                  │
                    Next.js server-rendered overview
```

The browser receives summarized coverage and a bounded set of anomaly rows. It does not receive the full 778k-row normalized dataset. `data/` is local, ignored by Git, and protected by the collector's 5 GB raw archive ceiling. The overview reads generated JSON artifacts at request time and displays an explicit unavailable state when they are absent.

## Current component boundaries

- `cmd/geocables-collect` downloads one allowlisted GeoCables CSV dataset or normalizes an existing local raw snapshot.
- `internal/geocables` parses daily latency, route-event, and exit-network schemas independently.
- `analytics/` computes historical median/MAD anomaly candidates and retrospective CUSUM level-shift evidence from normalized daily aggregates.
- `research/` uses DuckDB for coverage, missing-value, and aggregate-distribution summaries, and compares GeoCables and RIPE Atlas cohorts by country and day.
- `research/evaluate_detectors.py` creates chronological synthetic-injection evaluation artifacts. These do not establish real-world detector accuracy.
- `research/build_parquet.py` publishes typed, month-partitioned Parquet snapshots with a version manifest and latest pointer.
- `cmd/analytics-api` serves bounded, read-only report endpoints from the local artifact directory; it binds to loopback by default.
- `web/` renders local reports and the latency explorer using Next.js server components. Set `OBSERVATORY_API_URL` to have the server components load data through the Go API.

## Not implemented

Bounded RIPE Atlas result collection is implemented for explicitly selected public measurement IDs. The country/day comparison is descriptive and only available where both selected source cohorts have observations. A local API serves precomputed JSON artifacts; it is not a hosted query service and does not execute DuckDB queries from requests. Local typed Parquet export and a [Docker Compose compute profile](compute-containers.md) are available. A [Cloudflare gateway](cloudflare-gateway.md) provides D1 metadata, R2 artifact access, queue orchestration, snapshot caching and authenticated run management. Its compute service must be configured separately.
