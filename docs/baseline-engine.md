# Baseline engine

## Scope and inputs

`analytics/src/lib.rs` analyzes normalized GeoCables daily latency aggregates. A path is grouped by the stable `probe_id`, published `target` label, and `target_country`. The label is source metadata, not a guaranteed globally unique host. Rows are ordered by UTC observation date. Only finite, non-negative median RTTs with at least five source samples can enter a baseline; missing medians stay missing.

The command uses the defaults below. They are serialized into each report so a result records its configuration.

| Setting | Default | Meaning |
| --- | ---: | --- |
| Baseline window | 14 prior usable observations | Maximum recent history used for the median and MAD |
| Minimum history | 5 observations | Required before scoring a candidate |
| Minimum daily samples | 5 | Required for a current day to be scored or added to history |
| Absolute increase | 10 ms | Minimum increase over the baseline median |
| Relative increase | 1.5× | Minimum ratio to a positive baseline median |
| Robust score | 3.5 | Minimum increase divided by `1.4826 × MAD` when MAD is nonzero |
| Persistence | 3 observations | Consecutive candidate observations used for persistent classification |

## Candidate calculation

For each eligible day, the engine computes the median and median absolute deviation (MAD) of prior eligible daily medians. A candidate must meet the absolute threshold and the relative threshold when the baseline is positive. If MAD is nonzero, it must also meet the robust-score threshold. When the baseline median is zero, a ratio is undefined and the absolute threshold applies. When MAD is zero, the robust-score test is not applied. Candidate days are excluded from future baseline history to reduce contamination from a sustained increase.

These checks flag statistical candidates; they do not diagnose a cause. Source medians are daily aggregates, not packet-level observations. Reports include source sample counts, baseline point counts, optional P90 and average hops, and the target recheck flag as supporting context.

## Change points and incident candidates

The same report includes a retrospective two-sided CUSUM level-shift check. It requires five consecutive eligible observations to seed each segment, uses a robust scale of `1.4826 × MAD` with a 2 ms floor, a drift allowance of half the scale, and a threshold of the larger of 10 ms or four scales times `sqrt(5)`. A crossing is emitted only after the next five eligible observations confirm a median shift of at least 10 ms. The confirmed segment seeds the next regime. This is a retrospective detector over the supplied snapshot, not an online alert stream.

Candidate runs of at least three consecutive anomalous days are grouped by path as incident candidates. Recovery evidence requires three subsequent consecutive days with at least five source samples and a median within the larger of 10 ms or 20% of the initial baseline. Missing, under-sampled, or out-of-range days interrupt confirmation. No recovery evidence within a snapshot does not mean an incident is ongoing.

## Run and inspect a report

```sh
make analytics INPUT=data/normalized/snapshot.csv OUTPUT=data/analysis/report.json
```

The JSON report includes a schema version, UTC generation time, input filename, source kind, method, summary, configuration, anomaly evidence, change points, and incident candidates. Output is written to a temporary sibling file and renamed after serialization succeeds. See [latency methodology](latency-methodology.md), [anomaly detection](anomaly-detection.md), and [incident lifecycle](incident-lifecycle.md) for related interpretation limits.

The defaults are implementation choices, not calibrated thresholds. The engine has not been validated against labeled real incidents. Do not interpret candidates as confirmed outages, routing faults, or causes.
