# Candidate incident lifecycle

The Rust report groups runs of at least three consecutive daily latency anomaly candidates for the same probe, published target, and target country. Each record includes the candidate start and end dates, number of candidate days, baseline median, and peak observed daily median. These are statistical incident candidates, not confirmed network incidents.

Recovery is reported only when three subsequent, consecutive daily observations have at least five source samples and return within the larger of 10 ms or 20% of the incident's initial baseline median. The report includes the recovery evidence window and its median. Missing dates, under-sampled days, or measurements outside that range interrupt confirmation. If the snapshot ends before confirmation, the status is `no_recovery_evidence_in_snapshot`; this does not establish that an incident is still active.

The configuration and counts are serialized with the analysis report. The thresholds are initial heuristics and have not been calibrated or backtested against labeled incidents. See [`anomaly-detection.md`](anomaly-detection.md) for the detector method and [`limitations.md`](limitations.md) for the current evidence limits.
