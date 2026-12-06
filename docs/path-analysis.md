# Traceroute path analysis

The offline Rust path analyzer reads normalized RIPE Atlas traceroute JSON Lines and writes an evidence report. It creates deterministic IP-level fingerprints by retaining hop positions, sorting multiple responders at the same hop, and representing unanswered positions as `?`. RTT values do not affect the fingerprint. The output includes a SHA-256 digest and its canonical sequence so comparisons remain inspectable.

For each measurement, probe, address family, protocol, destination address, and target identity, traces are ordered by their UTC timestamps. The analyzer compares neighboring observations and emits a `route_change_candidate` when their fingerprints differ. Each candidate includes before/after timestamps and fingerprints plus edit distance, normalized edit similarity, longest common subsequence similarity, Jaccard similarity, and hop-count difference.

Run it on an existing normalized file:

```sh
make paths INPUT=data/normalized/ripe-traceroute-<timestamp>.jsonl OUTPUT=data/analysis/path-analysis.json
```

The command does not download observations. It loads the selected input in memory, so use an appropriately bounded snapshot. Collection is capped by the RIPE collector's request limit and the shared 5 GB raw archive limit.

These are route-change candidates, not verified network incidents. Multi-response hops are treated as a set at each position, which keeps load-balanced replies visible without inventing one deterministic route. The current analyzer fingerprints responding IP addresses only; ASN enrichment, confidence calibration, temporal persistence checks, graph analysis, and dashboard integration are not implemented. A changed path does not by itself explain a latency change or identify a physical route.
