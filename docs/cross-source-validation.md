# Cross-source validation

`research/compare_sources.py` compares a selected GeoCables target label
(default `Google DNS`) and RIPE Atlas target (default `8.8.8.8`). The report
retains the original matched-cohort summaries and adds a `validation` section
with all observed country/days, including unmatched and incompatible evidence.

```sh
make compare-sources \
  GEO_INPUT=data/normalized/geocables.csv \
  RIPE_INPUT=data/normalized/ripe-ping.jsonl \
  OUTPUT=data/analysis/cross-source-comparison.json
```

RIPE records must include probe countries. The collector can attach them for
explicitly selected probe IDs. Use the Python command's `--geocables-target`
and `--ripe-target` options to select other target cohorts.

## Comparability

The engine assigns one tier to each country/day.

- **Directly comparable** requires matching explicitly documented point and
  network identities, target identity, address family, protocol, method,
  aggregation, destination country, target type, anycast status and cadence.
- **Closely comparable** requires the same documented target and measurement
  characteristics and matching observed source-network sets. Points or cadence
  may differ.
- **Geographic proxy** uses a shared source country and UTC day with selected
  target cohorts. Exact endpoints and paths may be unverified.
- **Insufficient match** covers missing daily values or conflicting metadata
  within a cohort.
- **Incompatible** covers known conflicts in target identity, address family,
  protocol, method, aggregation, destination country, target type or anycast
  status.

Source geography comes from the records. The GeoCables target label does not
establish an IP address. RIPE destination IP and address family are read from
the records when available. Stronger tiers require explicit, sourced metadata
for both providers. The engine does not infer point identity or network from
country labels or native IDs.

Optionally pass `METADATA=data/comparison-metadata.json` to the Make target
or `--metadata path` to the Python command. The following illustrates the
format with synthetic point identities. Supply only facts supported by your
source documentation.

```json
{
  "geocables": {
    "provenance": "Source document and snapshot date",
    "target_identity": "8.8.8.8",
    "address_family": 4,
    "protocol": "ICMP",
    "method": "ping",
    "cadence_seconds": 60,
    "target_type": "dns",
    "anycast": true,
    "destination_country": "US",
    "aggregation": "daily_median",
    "points": {
      "G1": {"identity": "documented-point-1", "network": "AS64500"}
    }
  },
  "ripe_atlas": {
    "provenance": "Source document and snapshot date",
    "target_identity": "8.8.8.8",
    "address_family": 4,
    "protocol": "ICMP",
    "method": "ping",
    "cadence_seconds": 60,
    "target_type": "dns",
    "anycast": true,
    "destination_country": "US",
    "aggregation": "daily_median",
    "points": {
      "123": {"identity": "documented-point-1", "network": "AS64500"}
    }
  }
}
```

The identities and provenance are supplied by the operator. Check them against
the selected observations. Conflicts with observed metadata fail validation.
Without sufficient documentation, the engine retains the geographic proxy tier.

## Series and events

GeoCables contributes published daily path medians. RIPE contributes per-probe
daily medians of successful ping RTTs. The country summary is the median of
the respective values. GeoCables rows remain daily aggregates. Missing values
are never filled. Coverage includes usable and observed probe counts.

For each country and tier, the baseline is the median of prior aligned values
within seven calendar days, requiring three prior days. Baseline-normalized
change is the percentage relative to that source's baseline. Pearson
correlation requires at least three pairs and nonconstant series. Reports
include correlations by tier and a matrix of daily baseline states. The
country-wide correlation can mix tiers, so inspect the per-tier results.

An event requires two consecutive days at least 10 ms and 25% above baseline.
Two consecutive nondegraded days confirm recovery. Missing days break
confirmation and never close an event. Baselines roll during events, which can
reduce sensitivity to sustained changes. Overlapping event intervals are
matched one-to-one. Detection and recovery confirmation differences are RIPE
minus GeoCables in days. Recovery confirmations within one day agree. Open or
unmatched events remain visible.

Geographic proxies and cohort changes can explain disagreement. Even a direct
classification does not establish a physical route or causation. Daily
resolution cannot support subday detection or recovery claims. Input SHA-256
digests and supplied metadata are included in the validation output.
