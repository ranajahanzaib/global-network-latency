# Limitations

This is a local research prototype. Its current outputs and unavailable capabilities are listed below.

- The interface is not connected to a hosted API and does not show live network status.
- Source data and generated reports are local and ignored by Git. A bounded RIPE Atlas collector and a country/day comparison are implemented; the current local comparison uses one public ping measurement and a four-day window. It is a service-cohort comparison, not evidence that the same probes or routes agree. No source data is included in the repository.
- Historical GeoCables backfills are bounded by the currently published mirror versions and their declared date coverage; they do not reconstruct dates absent from those source files.
- The source provides daily aggregates, not raw packet observations. Some quantiles are missing and are preserved as null.
- Probe coordinates and intermediate router addresses are not published in the GeoCables snapshot. The map shows country-level probe counts only; it does not infer precise locations or physical routes.
- The current Rust method is a heuristic candidate detector. It has not been calibrated or backtested against labeled incidents and is not causal evidence of a routing fault, outage, or cable break.
- Incident lifecycle states and cross-path groups are heuristic, based on overlapping candidate days within the same observed source country and target. Recovery requires consecutive evidence. Externally confirmed incident states are unavailable.
- Offline path analysis supports optional explicitly sourced ASN and location enrichment. Confidence calibration, persistence checks for route changes, and network graph analysis remain unavailable.
- GeoCables route events appear in a separate dashboard panel as upstream source evidence. They are not independently verified findings from this observatory.
- A loopback-only-by-default Go API serves existing local analytical artifacts with bounded filters and pagination. It does not run SQL queries or ingest data. The DuckDB research report, typed Parquet export, and Rust analysis remain local commands; The [Cloudflare gateway](cloudflare-gateway.md) supports R2 publication, D1 metadata, queues and authenticated run management locally. Hosted compute and Cloudflare resources require separate configuration.
- The latency explorer filters a single normalized GeoCables daily snapshot by measurement point, destination country, date, and metric. It does not yet compare multiple paths in one chart, provide a latency matrix or replay, export results, or join anomaly and upstream-event annotations to the time series.
- The local archive cap protects raw source snapshots at 5 GB. It is not a guarantee about total workspace size, package caches, build outputs, or generated normalized/research artifacts.
- Accessibility and responsive behavior have had focused implementation checks, but a full WCAG 2.2 AA audit and all required manual screen-reader checks have not been completed.
