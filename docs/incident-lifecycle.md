# Candidate incident lifecycle

The Rust analysis assesses daily GeoCables latency candidates per observed
path. It records state transitions and the underlying candidate days, baseline,
peak and recovery evidence. These are statistical candidates, not confirmed
network incidents.

## States

- `suspected` starts with the first candidate day. Short runs remain in
  `suspected_incidents` in the report.
- `detected` requires consecutive candidate days, three by default.
- `ongoing` records continued elevated evidence after detection.
- `improving` records a return toward the initial baseline or a reduction of
  at least half the observed peak excess by default.
- `recovered` requires three consecutive adequately sampled days at or below
  the initial baseline plus the greater of 10 ms or 20% of that baseline.
- `insufficient_data` records missing dates, duplicate path/day records,
  missing medians or under-sampled days. Missing evidence interrupts
  confirmation and cannot close an incident.

Recovery is bounded by the snapshot. An unresolved state describes the
available evidence and does not establish that a network fault is active.
The default minimum is five source samples per day.

## Cross-path grouping

Confirmed path candidates are grouped when they share an actual candidate
day, source country, target label and target country. Connected groups are
merged deterministically. Each incident retains its individual path
histories, candidate observations and affected probe IDs. The top-level path
and probe identify the earliest representative path. The top-level baseline
is the median of path baselines, and the peak is the largest path peak.
The group recovery median is the median of the individual path recovery medians.
Candidate days count distinct dates. A group recovers only after every
included path has confirmed recovery. Grouping does not establish a shared
physical cause.

## Configuration

The Rust `IncidentConfig` controls the thresholds. The analysis command also
accepts overrides after the output path:

```sh
make analytics INPUT=data/normalized/daily.csv OUTPUT=data/analysis/20260112.json \
  INCIDENT_ARGS="--incident-min-days 3 --recovery-days 4 --recovery-absolute-ms 10 --recovery-relative 0.2 --improvement-fraction 0.5 --incident-min-samples 5"
```

The initial anomaly detector has its own sample and baseline thresholds.
Incident settings cannot create candidate days that the detector did not
flag. Thresholds are heuristics and have not been calibrated against labeled
incidents. See [anomaly detection](anomaly-detection.md) and
[limitations](limitations.md).
