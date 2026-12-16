# Global Internet Path Health Observatory

An open-source workspace for examining Internet latency, routing changes, and measurement coverage across geography and time.

> **Development status:** This repository is an early research prototype. It includes a responsive overview and filtered daily latency explorer, bounded source collectors, a Rust candidate-anomaly engine, DuckDB coverage reports, a cohort comparison, and an optional read-only local API. It is not a hosted or production Internet health service.

![Global Internet Path Health Observatory overview](docs/screenshots/overview.png)

## Screenshots

| Overview & Geographic Coverage                                                                                      | Daily Latency Explorer                                                                                                                                |
| ------------------------------------------------------------------------------------------------------------------- | ----------------------------------------------------------------------------------------------------------------------------------------------------- |
| ![Overview dashboard](docs/screenshots/overview.png)                                                                | ![Latency Explorer](docs/screenshots/latency-explorer.png)                                                                                            |
| Country-level probe coverage map, observation KPIs, anomaly candidates, CUSUM shifts, and cross-source comparisons. | Interactive filtering by measurement point, destination country, UTC date range, and metric (`Median RTT`, `P90 RTT`, `Minimum RTT`, `Average hops`). |

## Current contents

- Responsive Next.js, React, TypeScript, and Tailwind CSS overview in [`web/`](web/) with a country-level coverage map, upstream route-event evidence, and explicit unavailable-data states.
- Daily latency explorer with real GeoCables snapshot filters for measurement point, destination country, UTC dates, and available daily metrics.
- Go adapters for GeoCables daily latency, upstream route events, and point-scoped egress networks.
- A bounded RIPE Atlas result collector for explicitly selected ping and traceroute measurements; it does not create measurements.
- Rust rolling-baseline/MAD anomaly candidates, retrospective CUSUM change points, persistent incident candidates, and recovery evidence for GeoCables daily aggregates, plus RIPE traceroute signatures, adjacent path comparisons, and optional explicit ASN and location enrichment.
- DuckDB-based offline coverage and distribution reports using uv-managed Python dependencies.
- Typed, monthly partitioned Parquet exports with versioned manifests for normalized latency, route events, exit networks, and RIPE results.
- A Go read-only API for local analysis artifacts with cursor pagination, date filters, ETags, gzip, and structured errors; the Next.js server can use it through `OBSERVATORY_API_URL`.
- Current architecture, data source, method, and known limits in [`docs/`](docs/).
- The optional GeoCables collector defaults to a 200 MB per-snapshot limit and enforces a 5 GB cumulative raw archive ceiling.

## Prerequisites

- Node.js 22 or later.
- pnpm 10 or later.
- Go 1.27 or later.
- Rust stable toolchain.
- uv and Python 3.12 or later for DuckDB research reports.

For a complete local bootstrap, run `make setup` followed by `make dev`.
See [local development](docs/local-development.md) for configuration and limits.

For the containerized Go, Rust, and DuckDB compute profile, see [compute containers](docs/compute-containers.md).

For observed exit-network rankings, diversity, concentration and date-range comparisons, see [exit network intelligence](docs/exit-networks.md).

## Run the web application

```sh
cd packages/contracts
pnpm install --frozen-lockfile
cd ../../web
pnpm install --frozen-lockfile
pnpm dev
```

Open <http://localhost:3000>. If local analysis artifacts are present under `data/analysis`, the overview reads the latest snapshot. Otherwise it displays an unavailable-data state.

To route server-side dashboard data through the Go API, start `make api` in one terminal and `make dev-api` in another. The default web workflow reads local files directly. See [`docs/api.md`](docs/api.md) and [`docs/openapi.yaml`](docs/openapi.yaml) for the local API contract.

Useful commands from `web/`:

```sh
pnpm lint
pnpm build
pnpm start
```

## Collect and analyze GeoCables observations

The collectors support the three public GeoCables CSV datasets:

```sh
go run ./cmd/geocables-collect -dataset daily
go run ./cmd/geocables-collect -dataset events
go run ./cmd/geocables-collect -dataset exit-networks
```

Each download defaults to a 200 MB ceiling; the raw archive is capped at 5 GB in total. To normalize an existing raw snapshot without downloading it again, pass `-input path/to/snapshot.csv` and select its dataset. Artifacts are written under ignored `data/`.

For historical GeoCables data, use `make backfill SOURCE=zenodo DATASET=daily START=2026-06-02 STOP=2026-11-21` or choose the Hugging Face mirror. The command checks source coverage and archive limits before downloading, then writes a source manifest with checksums and the observed date range. See [ingestion](docs/ingestion.md) for examples and mirror coverage.

Fetch an existing RIPE Atlas measurement over a finite interval:

```sh
go run ./cmd/ripe-collect -kind ping -measurement-id 12345678 \
  -start 2026-12-01T00:00:00Z -stop 2026-12-02T00:00:00Z
```

Use `-kind traceroute` for traces and optionally pass `-probe-ids 1001,1002`. Requests are limited to seven days and 25 MB by default. A selected RIPE ping snapshot can be compared with GeoCables country/day cohorts as described below. RIPE traceroutes remain an offline path-analysis input.

Run the Rust offline analysis on a normalized daily-latency snapshot:

```sh
cd analytics
cargo run --release --bin analyze -- ../data/normalized/geocables-latency-daily-<timestamp>.csv ../data/analysis/report.json
```

The engine compares each daily aggregate with prior observations for the same measurement point and target. It uses a rolling median and MAD-scaled threshold, excludes candidate anomalies from future baselines, and labels a run persistent after the configured consecutive-observation threshold. Persistent runs receive a snapshot-bounded recovery assessment. These are statistical flags from GeoCables aggregates; they do not establish a cause. Missing quantiles stay null, and daily aggregates are not raw packet measurements. See [`docs/architecture.md`](docs/architecture.md), [`docs/data-sources.md`](docs/data-sources.md), [`docs/ingestion.md`](docs/ingestion.md), [`docs/data-contracts.md`](docs/data-contracts.md), [`docs/latency-methodology.md`](docs/latency-methodology.md), [`docs/baseline-engine.md`](docs/baseline-engine.md), [`docs/anomaly-detection.md`](docs/anomaly-detection.md), [`docs/incident-lifecycle.md`](docs/incident-lifecycle.md), [`docs/cross-source-validation.md`](docs/cross-source-validation.md), [`docs/evaluation.md`](docs/evaluation.md), [`docs/deployment.md`](docs/deployment.md), [`docs/cloudflare-costs.md`](docs/cloudflare-costs.md), [`docs/accessibility.md`](docs/accessibility.md), [`docs/troubleshooting.md`](docs/troubleshooting.md), and [`docs/limitations.md`](docs/limitations.md).

An independent DuckDB report summarizes source coverage and the distribution of published daily medians:

```sh
uv sync --project research
uv run --project research python research/inspect_snapshot.py data/normalized/geocables-latency-daily-<timestamp>.csv data/analysis/coverage.json
```

Run the chronological synthetic-injection detector comparison:

```sh
make evaluate-snapshot INPUT=data/normalized/geocables-latency-daily-<timestamp>.csv
```

The report is served by the optional API at `/api/v1/research/evaluation`. Injected cases are controlled experiments, not real incident labels.

Compare same-country, same-day service cohorts from a selected GeoCables target and a bounded RIPE Atlas ping snapshot:

```sh
make compare-sources \
  GEO_INPUT=data/normalized/geocables-latency-daily-<timestamp>.csv \
  RIPE_INPUT=data/normalized/ripe-ping-msm-<id>-<timestamp>.jsonl \
  OUTPUT=data/analysis/cross-source-comparison.json
```

The comparison requires a RIPE snapshot collected with explicit probe IDs so country metadata can be attached. It reports cohort medians, sample sizes, packet loss, comparability tiers, aligned baseline changes, correlations, event overlap, and an agreement matrix. It does not pair probes or routes, and differences do not establish a fault or causal relationship. The dashboard reads the generated report when present. The local API serves precomputed artifacts; remote artifact publication and live data flow remain unimplemented. RIPE collection always requires an existing measurement ID, a finite interval, and an explicit data-size ceiling. No source dataset is included in the repository. See [`docs/cross-source-comparison.md`](docs/cross-source-comparison.md), [`docs/api.md`](docs/api.md), and [`docs/limitations.md`](docs/limitations.md) for the method and current scope.

Build a partitioned Parquet snapshot without downloading data:

```sh
make parquet INPUT=data/normalized/geocables-latency-daily-<timestamp>.csv PARQUET_KIND=geocables-daily
```

The command also accepts normalized GeoCables event/exit-network JSONL and RIPE ping/traceroute JSONL; see [`docs/data-contracts.md`](docs/data-contracts.md).

Analyze an existing normalized RIPE traceroute file with `make paths INPUT=... OUTPUT=...`. This creates inspectable path signatures and route-change candidates; it does not fetch data. See [`docs/path-analysis.md`](docs/path-analysis.md) for the method and its limits.

For the complete local workflow, run `make setup`, then use `make ingest`, `make analytics INPUT=...`, and `make inspect INPUT=...`. See the [`Makefile`](Makefile) for all available commands.

## Contributing

Contributions are welcome. See [`CONTRIBUTING.md`](CONTRIBUTING.md) and follow the [`Code of Conduct`](CODE_OF_CONDUCT.md). Please include the context, expected behavior, and relevant source references with proposed changes.

## License & Custom Work

[![Hire me](https://img.shields.io/badge/Open%20to%20work-work%40withrana.com-brightgreen)](mailto:work@withrana.com) [![LinkedIn](https://img.shields.io/badge/LinkedIn-workwithrana-0A66C2?style=flat&logo=linkedin&logoColor=white)](https://www.linkedin.com/in/workwithrana)
[![Upwork](https://img.shields.io/badge/Upwork-Hire%20Me-14A800?style=flat&logo=upwork&logoColor=white)](https://www.upwork.com/freelancers/~01bbcf6edb91a8df5f)
[![Contra](https://img.shields.io/badge/Contra-Hire%20Me-000000?style=flat)](https://contra.com/ranajahanzaib/)

**License:** MIT, see [LICENSE](LICENSE). Free for personal, academic, and commercial use.

**Author:** Rana Jahanzaib

**Need this built for your stack?** Email me what you're working on: work@withrana.com
