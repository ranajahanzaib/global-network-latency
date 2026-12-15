# Latency anomaly method

The Rust engine is an offline candidate detector over GeoCables daily aggregates. It groups observations by stable probe ID, published target label, and target country, then compares each day with prior usable observations for that group. The current implementation does not join different probe identities or infer packet-level distributions from the published quantiles.

## Baseline and threshold

Defaults are declared in the Rust configuration and serialized with each report:

- The preceding 14 calendar days form the default reference window. Matching weekdays are used when enough history exists.
- At least 5 prior observations are required.
- A daily row must report at least 5 source samples.
- The baseline center is the median RTT; dispersion is the median absolute deviation (MAD).
- A candidate must exceed the baseline by at least 10 ms and by a relative factor of at least 1.5. When the baseline is zero, the relative factor is undefined and the absolute threshold applies.
- Where MAD is non-zero, the absolute increase must also reach 3.5 scaled MADs (`1.4826 × MAD × threshold`).

A candidate freezes the pre-candidate baseline until consecutive eligible recovery days return within tolerance. The calendar window and seasonal selection are configurable, as described in [the baseline engine guide](baseline-engine.md). Missing medians do not enter baselines. Missing P90 and minimum RTT remain null in the evidence. Source rows marked `target_recheck` are retained and exposed in each finding; the detector does not silently remove them.

## Transient and persistent labels

Findings are grouped by consecutive UTC candidate days for the same path. A run of at least three candidate observations is labeled persistent; shorter runs are labeled transient. Missing days and non-anomalous observations break a run. These labels describe the observed sequence in this snapshot and do not establish incident cause. Persistent runs are grouped into candidate incidents with a separate snapshot-bounded recovery assessment; see [`incident-lifecycle.md`](incident-lifecycle.md).

## Retrospective change points

The Rust report also runs a two-sided CUSUM over each path's daily median series. Five consecutive eligible observations set the initial median and scale (`1.4826 × MAD`, with a 2 ms floor). The drift allowance is half the scale. A signal crosses the larger of 10 ms or four scales times `sqrt(5)`. The next five consecutive eligible observations must confirm a median shift of at least 10 ms before a change point is emitted. After confirmation, those observations seed the next baseline regime.

This is retrospective detection: the report uses the five post-signal observations to confirm and size a candidate. `detection_date_utc` is the first CUSUM threshold crossing, while `confirmation_start_utc` and `confirmation_end_utc` identify the later evidence window. Missing, under-sampled, or non-consecutive daily observations split the series. The output is a level-shift candidate, not a live alert or a probability that a network incident occurred.

## Additional detectors

The report also includes [Page-Hinkley, PELT, tail, hop, coverage, and cluster evidence](statistical-detectors.md).

## Evidence and interpretation

Every output candidate includes the current aggregate, baseline median and MAD, robust score where defined, relative increase where defined, number of baseline observations, source sample counts, P90 when available, average hops, recheck state, and run classification. Thresholds are explicit configuration values in the report.

This is an initial heuristic, not a calibrated production detector. Neither the MAD candidates nor retrospective CUSUM changes have been backtested against labeled incidents, evaluated for regional/probe bias, compared to RIPE Atlas, or calibrated for multiple-testing effects. The current output can contain candidates caused by target changes, measurement artifacts, or other confounders. It must not be described as proof of a fault or a cable break.

## Reproducible synthetic evaluation

`make evaluate-snapshot INPUT=data/normalized/geocables-latency-daily-<snapshot>.csv` creates `data/analysis/detector-evaluation.json`. The research script makes a chronological per-path split and injects a deterministic one-day spike and two-day step into eligible held-out series. It compares a fixed historical threshold, rolling median, MAD threshold, and a two-consecutive-observation persistence rule. Only injected cases have labels. Real held-out values have unknown labels, so the report does not estimate false-positive rate, precision, real-world recall, or calibration. The comparison variants are research baselines and do not replace or claim to benchmark the Rust engine.
