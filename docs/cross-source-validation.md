# Cross-source validation

## What is implemented

`research/compare_sources.py` produces a descriptive country/day comparison between normalized GeoCables daily latency and normalized RIPE Atlas ping results. It selects one GeoCables target label (default `Google DNS`) and one RIPE target (default `8.8.8.8`), summarizes each source's probe cohort for country and UTC day, and reports median differences, sample counts, packet loss where available, and day-to-day direction checks.

Run it with explicit local snapshots:

```sh
make compare-sources GEO_INPUT=data/normalized/geocables.csv \
  RIPE_INPUT=data/normalized/ripe-ping.jsonl \
  OUTPUT=data/analysis/cross-source-comparison.json
```

The RIPE snapshot must include probe country metadata, which the collector can attach when explicit probe IDs are supplied. The tool fails with a clear error when country metadata or timestamps are invalid. The generated JSON records its generation time, input filenames, selected targets, matched country-days, source-specific methods, and interpretation scope. It is written atomically through a temporary sibling file.

## Interpretation

The comparison uses the median of published GeoCables path daily medians and the median of RIPE probe-day medians derived from individual successful ping RTTs. It requires a matching country and day, but it does not pair probes or routes and does not verify that the GeoCables target label resolves to the RIPE destination IP. Differences and directional agreement are descriptive cohort summaries; they do not establish route-level agreement, corroboration of a particular anomaly, or causation.

GeoCables rows remain daily aggregates. RIPE packet RTTs and packet-loss counts have a different observation grain. Report those grains and sample counts together; do not treat either cohort as representative of a whole country. Missing values are not imputed.

## Planned validation work

The broader validation engine in `PLAN.md`—five-tier comparability classes, aligned baseline-normalized time series, detection/recovery overlap, and an agreement matrix—is not implemented. The current country/day comparison must not be described as completing that planned methodology.
