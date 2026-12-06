# Cross-source latency comparison

`research/compare_sources.py` compares GeoCables daily aggregates with normalized RIPE Atlas ping results for the same source country and UTC day. The default comparison selects the exact GeoCables target label `Google DNS` and RIPE target `8.8.8.8`. The GeoCables label does not prove the actual destination address, so this is a target cohort, not a verified endpoint match.

For GeoCables, the report takes the median of the published daily path medians. For RIPE Atlas, it takes a median of each probe's successful RTT samples for a UTC day, then the median across probes. It also reports source path/probe counts, successful RTT sample counts, packet loss from sent and received packet counts, daily differences, and day-over-day direction checks. It does not calculate a significance test or infer causation.

Country codes are fetched only for explicitly selected RIPE probe IDs and are included in normalized rows. To produce a report, collect a bounded public measurement (maximum seven-day window and a configurable response-size ceiling), then run:

```sh
make compare-sources \
  GEO_INPUT=data/normalized/geocables-latency-daily-<timestamp>.csv \
  RIPE_INPUT=data/normalized/ripe-ping-msm-<id>-<timestamp>.jsonl \
  OUTPUT=data/analysis/cross-source-comparison.json
```

The report contains only country/day pairs with observations from both sources. Cohort sizes can differ substantially, and measurements are not paired by probe, route, or destination IP. RIPE Atlas observations are ping samples; GeoCables values are published daily aggregates. Differences are descriptive and cannot establish route agreement, a fault, or a common cause.
