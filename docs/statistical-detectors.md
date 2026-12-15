# Additional statistical detectors

The daily analysis report includes `advanced_detectors` alongside the existing median/MAD findings, incident lifecycle, and retrospective CUSUM results. The section records its thresholds, individual signals, coverage findings, and non-overlapping daily clusters. Inputs are published GeoCables daily aggregates, not packet-level observations.

## Change points

The two-sided Page-Hinkley detector starts after five eligible days. It compares each new median RTT with the running mean, accumulating positive and negative deviations with a 2 ms drift allowance. A 20 ms accumulated deviation raises a prior-only signal and resets the running detector. Missing, under-sampled, and nonconsecutive days reset the series.

PELT segments each contiguous eligible series retrospectively using squared-error cost and a penalty of 100 ms² per change. Segments must contain at least five days. A signal records the adjacent segment means and the full evidence window. It can use later observations and must not be interpreted as an online alert. The implementation delays pruning until a replacement segment satisfies the minimum length.

## Tail and hop signals

The preceding 14 calendar days supply at least five eligible values per metric. Tail divergence requires a P90 increase of at least 10 ms and 1.3 times the prior median P90 while the median RTT stays within the larger of 5 ms or 10% of its prior median. Hop changes require an absolute difference of at least two hops and 20% of the prior median hop count. Missing values are never imputed. A hop-count change alone does not establish a route change.

## Coverage and grouping

Coverage findings compare source sample counts with their prior median. A count below 50% of that median is flagged separately from performance signals. Missing days after an established path are reported as ranges, up to the end of the supplied snapshot. A zero-count row is distinguished from an absent row. Paths are not assumed to exist before their first observation. An absent day may reflect collection or publication gaps and does not establish an outage.

Signals on the same UTC day are grouped when their source countries, target countries, published target labels, or probe IDs match. The report includes links showing the evidence used to connect each group. Target labels may not uniquely identify hosts. Connected groups can include indirect matches. Each path/day appears once in a cluster even when multiple detectors flag it. Clusters require at least two paths and report the distinct probe count. Country agreement is coarse evidence and does not establish a shared physical cause.

## Evidence scores

Scores are heuristic evidence-quality summaries, not probabilities. Each factor exposes its value, weight, and contribution. The score divides the sum of available contributions by the available weight. Missing factors remain null. Baseline maturity, sample count, deviation, persistence, independent probes, and data quality have weights of 0.20, 0.15, 0.20, 0.15, 0.10, and 0.05 respectively. Independent source agreement, path-change evidence, and geographic reliability each have weight 0.05 and remain unavailable in this daily-only analysis.

Maturity reaches its maximum at 14 history points, samples at 20, deviation at twice the baseline magnitude (with a denominator floor of one), persistence at three consecutive signal days, and probe agreement at three distinct probes. Data quality is zero below the minimum sample threshold, one for eligible rows, and 0.5 when an eligible row carries the source recheck flag. Cluster factors use one contribution per path/day, with averaged history, sample count, deviation and persistence. These thresholds have not been calibrated against labeled incidents.
