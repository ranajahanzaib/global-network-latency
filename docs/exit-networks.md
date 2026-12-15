# Exit network intelligence

The offline Rust analyzer reads normalized GeoCables exit-network JSON Lines.
Each observation describes one measurement point on one UTC day. The output
ranks ASNs by observed trace count, reports daily compositions and compares
successive observed days. Country summaries pool observed traces from available
probes. They do not estimate country-wide traffic or market share.

```sh
make exit-networks INPUT=data/normalized/geocables-exit-networks-<timestamp>.jsonl \
  OUTPUT=data/analysis/exit-networks.json
```

Compare two inclusive, ordered, nonoverlapping UTC date ranges:

```sh
make exit-networks INPUT=data/normalized/geocables-exit-networks-<timestamp>.jsonl \
  OUTPUT=data/analysis/exit-networks.json \
  BEFORE=2026-12-01:2026-12-03 AFTER=2026-12-04:2026-12-06
```

The report contains per-probe and pooled country comparisons. Observed day
and probe-day counts expose differences in coverage. A missing side yields a
null comparison. Comparisons between nonconsecutive observed days are marked
as such. Emerging and disappearing refer to presence in the selected observed
counts, and can reflect changes in coverage.

## Measures and limitations

- Shares are fractions of observed trace counts. Rankings and comparisons use
  counts, which can differ from the published rounded percentages.
- The unclassified ASN is represented by a null ASN. An explicit zero-count
  entry means no unclassified traces were supplied in that group.
- Shannon entropy uses base 2 and is expressed in bits. HHI is the sum of
  squared observed shares, on a 0–1 scale.
- Jensen–Shannon divergence uses base 2 and is expressed in bits, from 0 to 1.
- Each probe-day includes the sum of published percentages and a status
  relative to 100, allowing for rounding to two decimal places. A sum outside
  that tolerance is flagged. No missing trace counts are imputed. Metrics
  describe the supplied observed counts even when published coverage is
  incomplete.
- Duplicate ASN records within a probe-day are rejected to avoid counting
  overlapping snapshots twice. Select a single nonoverlapping input snapshot.

The command records the normalized file's SHA-256 and includes its adjacent
source manifest when available. To specify a manifest explicitly, run
`analyze_exit_networks` with `--manifest path` from `analytics/`.
Source observations are from [GeoCables](https://geocables.com/dataset),
licensed under CC BY 4.0.
