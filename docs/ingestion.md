# Data ingestion

## GeoCables snapshots

The Go collector retrieves current daily latency, route-event, and exit-network CSVs from `geocables.com` over HTTPS. It accepts only that source host, follows redirects only when they remain on the same HTTPS host, uses a bounded request timeout, and rejects responses that exceed the configured byte limit. The default per-snapshot limit is 200,000,000 bytes; the hard ceiling across archived raw snapshots is 5,000,000,000 bytes. The collector checks existing raw archive size before starting a request.

Historical backfills use the published Hugging Face snapshot or the versioned Zenodo record. Zenodo currently publishes daily latency and route events. The Hugging Face manifest lists daily latency, route events, and exit-network observations. The collector reads each mirror's manifest and pins the selected file to a revision before downloading. Requested dates are inclusive. If a mirror declares that the requested interval falls outside its coverage, the command stops before downloading the CSV. For files without a declared coverage interval, it filters the downloaded rows and reports the dates actually present.

The downloaded mirror file is kept under `data/raw/` and its SHA-256 is recorded. Only rows within the requested range are normalized. The manifest records the mirror URL and version, requested and observed date bounds, byte count, row counts, attribution, and license. The same per-file and cumulative archive limits apply.

Run from the repository root:

```sh
go run ./cmd/geocables-collect -out data
```

A smaller ceiling can be selected for a bounded development run:

```sh
go run ./cmd/geocables-collect -out data -max-bytes 100000000
```

The collector supports three GeoCables CSV datasets, each parsed using an independent schema:

```sh
go run ./cmd/geocables-collect -dataset daily
go run ./cmd/geocables-collect -dataset events
go run ./cmd/geocables-collect -dataset exit-networks
```

Backfill an inclusive date range from one of the mirrors:

```sh
make backfill SOURCE=zenodo DATASET=daily START=2026-06-02 STOP=2026-11-21
make backfill SOURCE=huggingface DATASET=daily START=2026-12-06 STOP=2026-12-16
make backfill SOURCE=huggingface DATASET=events START=2026-12-01 STOP=2026-12-16
```

The archive's dataset and date coverage can change between versions. Check the current manifest coverage before selecting a range. For an offline raw CSV, keep using `make backfill DATASET=daily INPUT=data/raw/snapshot.csv`.

`daily` produces normalized CSV; `events` and `exit-networks` produce normalized JSON Lines. The event records remain labeled as upstream GeoCables detections, separate from analysis produced by this project. Egress shares remain scoped to the published measurement point and must not be described as country-wide market share.

## RIPE Atlas results

The RIPE collector fetches results only for an explicitly selected existing measurement ID and a finite window of at most seven days. It does not create measurements or consume measurement credits. Requests use the official results endpoint in text JSON Lines mode and have a default 25 MB response limit. The shared raw archive limit is 5,000,000,000 bytes; capacity is checked before a request. Rate limited and transient server responses are retried up to three times, honoring a short `Retry-After` value.

Examples:

```sh
go run ./cmd/ripe-collect -kind ping -measurement-id 12345678 \
  -start 2026-12-01T00:00:00Z -stop 2026-12-02T00:00:00Z

go run ./cmd/ripe-collect -kind traceroute -measurement-id 12345678 \
  -probe-ids 1001,1002 -start 1796083200 -stop 1796169600
```

The collector preserves the downloaded response as a raw snapshot and emits normalized JSON Lines with a checksum manifest. Ping records preserve individual successful RTT samples, sent/received counts, timeouts, and errors. Traceroute records preserve hop positions and every response at each hop, including timeouts, rather than flattening a load-balanced trace into one path. Probe source addresses are not copied to normalized results. Raw RIPE results can include source-address data, so raw archives should remain access-controlled and follow RIPE Atlas data terms and local retention requirements.

Use the official [RIPE Atlas result format](https://atlas.ripe.net/docs/apis/measurement-result-format/) and [measurement results API](https://atlas.ripe.net/docs/apis/rest-api-manual/measurements/results-and-latest/) as source references. There is no repository default measurement ID: users select the public measurement and interval appropriate to their research question.

## Validation and output

Rows are streamed through source-specific parsers. The GeoCables latency adapter requires the current schema, including stable `probe_id` and `probe_country` fields; older snapshots without stable identifiers fail schema validation instead of being joined under ambiguous identities. It validates UTC observation dates, identities, country-code lengths, positive sample counts, finite non-negative values, and quantile order where quantiles are present. RIPE records are validated for measurement/probe identity, timestamp, address family, packet counts, hop positions, and finite RTTs. Missing RTT quantiles remain null. If more than one percent of rows are rejected, the snapshot is refused.

Successful runs preserve source data under `data/raw/` and write normalized CSV or JSON Lines under `data/normalized/`. Filenames include the UTC fetch time. A JSON manifest records byte count, SHA-256, rows read/rejected/written, fetch time, source, and available attribution/license information. Temporary files are renamed only after parsing and validation succeed.

The source rows are daily aggregates. They are not packet-level samples, and the adapter does not infer missing observations. GeoCables publishes this dataset under CC BY 4.0; derived publications must retain attribution: [GeoCables open dataset](https://geocables.com/dataset).
