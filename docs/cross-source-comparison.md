# Cross-source latency comparison

`research/compare_sources.py` compares GeoCables daily aggregates with normalized
RIPE Atlas ping results for selected targets and source countries. It reports
matched cohort medians, sample counts, packet loss and day-to-day changes.
The report also contains a validation section with comparability tiers,
baseline-normalized series, correlation, event overlap and an agreement matrix.

See [cross-source validation](cross-source-validation.md) for commands,
metadata requirements and interpretation. Geographic cohort comparisons do
not establish that probes, routes or destination addresses match.
