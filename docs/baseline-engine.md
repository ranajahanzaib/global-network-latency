# Baseline engine

## Scope and inputs

The daily analyzer consumes normalized GeoCables daily latency aggregates. A path is grouped by stable `probe_id`, published `target` label, and `target_country`. The label is source metadata, not a guaranteed globally unique host. Dates are converted to UTC days. The command rejects duplicate path/day rows and invalid dates. Only finite, non-negative median RTTs with at least five source samples enter the baseline. Missing medians stay missing.

## Configuration

The default window covers the preceding 14 calendar days, including the day exactly 14 days earlier and excluding the current day. Missing or under-sampled days do not extend the window. Set `--baseline-days` to 7, 14, 30, 60, 90, or any positive custom number of days.

| Setting | Default | Meaning |
| --- | ---: | --- |
| `--baseline-min-points` | 5 | Minimum prior usable observations |
| `--baseline-alpha` | 0.3 | Exponential weight decay parameter, greater than 0 and at most 1 |
| `--baseline-lower-quantile` / `--baseline-upper-quantile` | 0.1 / 0.9 | Interpolated quantile band probabilities |
| `--baseline-seasonal` | day-of-week | Select matching UTC weekdays when sufficient history exists; `none` disables selection |
| `--baseline-seasonal-min` | 5 | Minimum matching observations, also subject to the minimum points setting |
| `--recovery-days` | 3 | Consecutive in-tolerance days required to release a protected baseline |
| `--recovery-absolute-ms` / `--recovery-relative` | 10 / 0.2 | Recovery tolerance is the larger of the absolute value and the baseline multiplied by the relative value |

The Rust `baseline::Baseline` API also supports `HourOfDay` with explicitly hourly observations. It selects the same UTC hour only when enough matching history exists. Daily aggregates cannot supply hourly observations, and the daily command rejects `hour-of-day`. When seasonal history is insufficient the engine uses the full window and records the fallback reason. The default 14-day window will usually use the full window for this reason.

The report records the configuration and per-scored-day baseline evidence, including the selection, fallback reason, source sample count, time bounds, median, MAD, exponentially weighted mean and variance, and quantile band. Exponential weights decay once per selected observation, with the newest weighted most heavily. Variance is the normalized weighted population variance. Quantiles use linear interpolation between sorted values.

## Candidate calculation and protection

A candidate must exceed the prior median by at least 10 ms and reach a ratio of 1.5 when the median is positive. When MAD is nonzero, the increase must also reach `3.5 × 1.4826 × MAD`. A zero baseline has no defined ratio, and a zero MAD has no robust score. Candidate days are excluded from history.

The first candidate freezes the pre-candidate history and its window anchor. Seasonal selection still uses the current UTC weekday or hour against that protected history. Subsequent observations remain excluded until the configured number of consecutive eligible observations return within tolerance. Missing or under-sampled observations and calendar gaps interrupt recovery. The final recovery observation can enter history after release. If the frozen history has aged out by then, the engine rebuilds its baseline from new observations.

These checks flag statistical candidates and do not diagnose a cause. GeoCables rows are daily aggregates, not packet-level observations. The defaults are implementation choices and have not been calibrated against labeled incidents.

## Change points and incident candidates

The same report includes a retrospective two-sided CUSUM level-shift check. It requires five consecutive eligible observations to seed each segment, uses a robust scale of `1.4826 × MAD` with a 2 ms floor, a drift allowance of half the scale, and a threshold of the larger of 10 ms or four scales times `sqrt(5)`. A crossing is emitted only after the next five eligible observations confirm a median shift of at least 10 ms. The confirmed segment seeds the next regime. This is a retrospective detector over the supplied snapshot.

Candidate runs of at least three consecutive anomalous days are grouped by path as incident candidates. Recovery evidence requires consecutive eligible days within the configured tolerance of the initial baseline. Missing, under-sampled, or out-of-range days interrupt confirmation. No recovery evidence within a snapshot does not mean an incident is ongoing.

## Run and inspect a report

```sh
make analytics INPUT=data/normalized/snapshot.csv OUTPUT=data/analysis/report.json \
  INCIDENT_ARGS="--baseline-days 60 --baseline-seasonal day-of-week --baseline-seasonal-min 5"
```

The JSON report includes a schema version, UTC generation time, input filename, source attribution, method, summary, configuration, baseline evidence, anomalies, change points, and incident candidates. Output is written to a temporary sibling file and renamed after serialization succeeds. See [latency methodology](latency-methodology.md), [anomaly detection](anomaly-detection.md), and [incident lifecycle](incident-lifecycle.md) for interpretation limits.
