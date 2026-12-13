# Evaluation

## Available experiment

`research/evaluate_detectors.py` performs a reproducible synthetic-injection experiment on a normalized GeoCables daily-latency CSV. It groups eligible rows by probe, target, and target country, sorts each path chronologically, uses the earliest observations as history, and holds out the most recent fraction (30% by default). It requires at least five history observations and two held-out days per eligible path.

For each eligible path, it injects two controlled scenarios into held-out values: a one-day positive spike and a two-day persistent step. The increase is `max(20 ms, historical median)`. It compares a fixed historical threshold, rolling median threshold, MAD threshold, and a two-consecutive-observation persistence rule. Results include synthetic-case detection counts and recall on injected cases, plus median detection delay.

Run the experiment with:

```sh
make evaluate-snapshot INPUT=data/normalized/snapshot.csv
```

The report is written to `data/analysis/detector-evaluation.json`. It records the input filename, date range, holdout design, injection definition, and limitations.

## What the scores mean

Only injected cases have labels. Unmodified real observations in the holdout have unknown labels, so the experiment does not estimate false-positive rate, precision, real-world recall, calibration, or operational alert quality. The comparison variants use simplified thresholds and are not the production Rust engine. Results depend on the selected snapshot, path history, holdout fraction, and synthetic anomaly magnitude. Treat this as a controlled code-path experiment, not evidence of detector performance on actual incidents.

No labeled incident corpus or external ground truth is currently included. Chronological evaluation with independently confirmed events, threshold calibration, and evaluation across multiple source snapshots remain future research work. Preserve the source snapshot and its provenance when sharing an evaluation artifact; do not publish only the score without its input and design context.
