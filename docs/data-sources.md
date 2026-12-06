# Data sources

## GeoCables

The current Go collector supports the daily latency, upstream route-event, and exit-network CSV files published at the [GeoCables open dataset](https://geocables.com/dataset). The dataset page documents UTC dates and CC BY 4.0 licensing. Collector manifests preserve attribution and a SHA-256 digest.

Daily latency is one row per day, measurement point, and target. It contains daily aggregates such as sample count, median/P90/minimum RTT and average hops. Missing quantiles remain null. A blank probe identifier or a source schema without stable probe IDs is rejected rather than joined ambiguously.

Route events are upstream detector outputs. They are preserved as source evidence and never labeled as findings from this repository's Rust engine. Exit-network share is specific to the observed probe's traceroutes; it does not represent country-wide market share.

The collector downloads only a selected current snapshot. It does not fetch the complete historical archive. The collector defaults to a 200 MB individual-file ceiling and enforces a 5 GB cumulative raw archive ceiling.

## RIPE Atlas

The Go collector supports public [RIPE Atlas ping and traceroute measurements](https://atlas.ripe.net/) by explicit measurement ID, optional probe IDs, and a maximum seven-day interval. Requests are streamed as JSONL, retried for rate limits and transient server errors, and bounded by a per-request byte limit and the shared 5 GB raw archive ceiling. No measurement ID is selected by default. When probe IDs are selected, the collector retrieves only their IDs and ISO country codes and records those codes on normalized results. The local comparison tool and dashboard use these country codes for country/day cohorts; they do not match probes across providers or infer exact route equivalence.

See [cross-source comparison](cross-source-comparison.md) for the aggregation rules and the non-paired, non-endpoint-matched interpretation.

RIPE result schemas can vary by probe firmware. The current parser preserves successful RTT samples, errors, timeouts, hop positions, and multiple responses per traceroute hop. It excludes probe source addresses from normalized records; the raw archive can still contain source-address fields. Probe metadata, ASN enrichment, and geographic enrichment have not been added. Refer to the [RIPE Atlas API result format](https://atlas.ripe.net/docs/apis/measurement-result-format/) and [results endpoint](https://atlas.ripe.net/docs/apis/rest-api-manual/measurements/results-and-latest/).

## Enrichment and maps

GeoCables does not publish probe coordinates or intermediate router IPs in this dataset. The app uses Natural Earth 1:110m country boundaries to display source country coverage counts; it does not infer precise probe locations. No cable-route geometry, ASN geolocation, or map-tile enrichment has been incorporated.
