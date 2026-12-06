# Local analytical API

The Go service exposes bounded, read-only views over generated local artifacts. It does not run SQL from requests, download datasets, or create RIPE Atlas measurements. The default listen address is loopback (`127.0.0.1:8787`). It has no authentication and is intended for local development; do not expose it to an untrusted network.

Start the API and web application in separate terminals:

```sh
make api
```

```sh
make dev-api
```

Set `DATA_DIR` or `OBSERVATORY_DATA_DIR` to select the local artifact directory. `API_ADDR` changes the listen address, and `OBSERVATORY_API_URL` configures the Next.js server component to fetch through the API. When the setting is empty, the web app reads local artifacts directly. Missing reports return HTTP 503 with a structured JSON error, which the dashboard renders as unavailable data.

Implemented endpoints:

- `GET /health`
- `GET /api/v1/overview`
- `GET /api/v1/latency/options`
- `GET /api/v1/latency`
- `GET /api/v1/coverage`
- `GET /api/v1/map/coverage`
- `GET /api/v1/compare/sources`
- `GET /api/v1/anomalies`
- `GET /api/v1/incidents`
- `GET /api/v1/paths`
- `GET /api/v1/paths/changes`
- `GET /api/v1/route-events`
- `GET /api/v1/sources`
- `GET /api/v1/data-quality`
- `GET /api/v1/pipeline/status`
- `GET /api/v1/methodology`
- `GET /api/v1/research/evaluation`

List endpoints accept `limit` (1–100), `cursor`, `date_from`, `date_to` (`YYYY-MM-DD`), and `sort` (`date_asc` or `date_desc`). Date ranges are limited to one year. Responses include a stable JSON envelope, ETags, 30-second cache directives and gzip compression for larger responses when requested. See [`openapi.yaml`](openapi.yaml) for the implemented contract.

The latency endpoints read only a normalized GeoCables daily CSV snapshot and reject snapshots above 250 MB. `/latency/options` exposes measurement point and destination choices. `/latency` requires `probe_id`, optionally filters by destination country or target label and a bounded UTC date range, and supports `median`, `p90`, `minimum`, or `hops`. Values aggregate published path-level daily statistics by day; they are not packet-level distributions. Results are capped at 1,000 days.

The API reports summaries and precomputed evidence, not live measurements. Some endpoints return 503 when their corresponding report is absent. Additional endpoints in the broader application plan, including incident detail, multi-path latency comparison, and exports, are not implemented.
