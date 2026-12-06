# Latency methodology

## Source measurements

The GeoCables daily file aggregates individual measurements into one daily row per probe and target. `samples` records the source count; median, P90, minimum RTT, and average hops are source-provided aggregates. Missing quantiles remain unavailable rather than being reconstructed. UTC day is the observation timestamp used in the normalized contract.

## Path identity

The current baseline engine groups by stable `probe_id`, published target label, and target country. These labels follow the source contract and are not guaranteed to identify a globally unique host. Historical snapshots that lack stable probe IDs are rejected by the adapter.

## Comparison semantics

For a candidate day, the Rust engine uses prior eligible daily median RTT values only. It reports the median and MAD of that history, current source sample count, history observation count and sample total, current average hops, optional P90, and whether the target was marked for recheck. It does not calculate packet-level latency distributions from daily summaries.

DuckDB reports quantiles over published daily median values. Those describe a distribution of daily aggregates and must not be reported as the distribution of individual packet RTTs. See [`anomaly-detection.md`](anomaly-detection.md) for candidate thresholds and [`data-contracts.md`](data-contracts.md) for normalized fields.
