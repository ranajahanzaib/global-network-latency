# Traceroute path analysis

The offline Rust analyzer reads normalized RIPE Atlas traceroute JSON Lines.
It compares consecutive observations with the same measurement, probe,
address family, protocol, destination and target. Reports contain IP-level
route-change candidates, edit distance, longest common subsequence, Jaccard
similarity and hop-count differences. Candidate reports also compare the ASN,
hop-position and geographic signatures when evidence is available. Each trace has canonical ASN,
hop-position and geographic signatures with SHA-256 digests.

Run on a bounded local snapshot with:

```sh
make paths INPUT=data/normalized/ripe-traceroute-<timestamp>.jsonl OUTPUT=data/analysis/path-analysis.json
```

For ASN and geographic enrichment, supply an explicitly sourced JSON snapshot:

```sh
cd analytics
cargo run --locked --bin analyze_traceroutes -- ../data/normalized/traces.jsonl \
  ../data/analysis/path-analysis.json --locations ../data/locations.json
```

The optional snapshot has this shape. Values below are synthetic examples.

```json
{
  "source": "Example research location and ASN dataset",
  "snapshot_utc": "2026-01-01T00:00:00Z",
  "addresses": {
    "192.0.2.1": { "latitude": 1.0, "longitude": 2.0 },
    "192.0.2.9": { "latitude": 3.0, "longitude": 4.0 }
  },
  "probes": { "123": { "latitude": 0.0, "longitude": 1.0 } },
  "asns": { "192.0.2.1": 64500 }
}
```

Use locations and ASN mappings with appropriate attribution and timestamps.
Probe coordinates must be explicitly supplied. Existing trace ASNs take
precedence over the supplied address mapping. Missing values remain unknown.
The report records the enrichment source and snapshot timestamp. The standard
RIPE collector does not provide hop ASNs or coordinates.

Signatures sort multiple replies at each position and preserve gaps as `?`.
Geographic coordinates are rounded to six decimal places for signatures.
ASN transitions require adjacent, unambiguous observed ASNs. A repeated ASN
after a different ASN in a continuous sequence produces a potential loop
candidate. A gap or ambiguous hop breaks continuity. Transition comparison
reports directed additions, removals and Jaccard similarity when evidence exists.

Detour estimates use great-circle distances between explicit probe, hop and
destination locations. The report gives the number of unambiguously located
hops and the direct distance when endpoints are known. A path estimate requires
all observed positions and both endpoints to be located. Multiple distinct
locations at a hop prevent a single path estimate. Stretch is unavailable when
the direct distance is zero or the path estimate is missing.

These estimates do not establish physical fiber routes or forwarding loops.
Load balancing, incomplete traces, geolocation error and different return paths
can affect interpretation. The analyzer loads the input and report into memory,
so keep snapshots bounded. Source observations are provided by
[RIPE Atlas](https://atlas.ripe.net/).
