# Limitations

This is a local research prototype. Its current outputs and unavailable capabilities are listed below.

- The interface is not connected to a hosted API and does not show live network status.
- Source data and generated reports are local and ignored by Git. A bounded RIPE Atlas collector and a country/day comparison are implemented; the current local comparison uses one public ping measurement and a four-day window. It is a service-cohort comparison, not evidence that the same probes or routes agree. No source data is included in the repository.
- The current observation window is limited to the retrieved GeoCables daily snapshot; a full historical backfill is not configured.
- The source provides daily aggregates, not raw packet observations. Some quantiles are missing and are preserved as null.
- Probe coordinates and intermediate router addresses are not published in the GeoCables snapshot. The map shows country-level probe counts only; it does not infer precise locations or physical routes.
- The current Rust method is a heuristic candidate detector. It has not been calibrated or backtested against labeled incidents and is not causal evidence of a routing fault, outage, or cable break.
- Persistence reflects consecutive anomalous observations available within a path's source series. Runs of at least three candidate days are grouped as candidate incidents, and a snapshot-bounded recovery check is reported; incident merging across paths and externally confirmed incident states are not implemented.
- IP-level path fingerprints and adjacent traceroute comparisons are available as an offline command and report panel. ASN enrichment, confidence calibration, persistence checks for route changes, and network graph analysis are not implemented.
- GeoCables route events appear in a separate dashboard panel as upstream source evidence. They are not independently verified findings from this observatory.
- A loopback-only-by-default Go API serves existing local analytical artifacts with bounded filters and pagination. It does not run SQL queries or ingest data. The DuckDB research report, typed Parquet export, and Rust analysis remain local commands; R2 publication, D1 registry, Worker API, Queue orchestration, authentication, and production deployment are unavailable.
- The latency explorer filters a single normalized GeoCables daily snapshot by measurement point, destination country, date, and metric. It does not yet compare multiple paths in one chart, provide a latency matrix or replay, export results, or join anomaly and upstream-event annotations to the time series.
- The local archive cap protects raw source snapshots at 5 GB. It is not a guarantee about total workspace size, package caches, build outputs, or generated normalized/research artifacts.
- Accessibility and responsive behavior have had focused implementation checks, but a full WCAG 2.2 AA audit and all required manual screen-reader checks have not been completed.
