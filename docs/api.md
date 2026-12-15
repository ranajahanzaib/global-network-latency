# Local analytical API

The Go service exposes bounded, read-only views over generated local artifacts. It does not run SQL from requests, download datasets, or create RIPE Atlas measurements. The default listen address is loopback (`127.0.0.1:8787`). Use TLS at a trusted reverse proxy before exposing the service beyond a trusted local network.

Start the API and web application in separate terminals.

```sh
make api
```

```sh
make dev-api
```

Set `DATA_DIR` or `OBSERVATORY_DATA_DIR` to select the local artifact directory. `API_ADDR` changes the listen address, and `OBSERVATORY_API_URL` configures the Next.js server component to fetch through the API. When the setting is empty, the web app reads local artifacts directly. Missing reports return HTTP 503 with a structured JSON error.

## Access and delivery

`GET /api/v1/pipeline/status` requires `Authorization: Bearer <token>`. Set `OBSERVATORY_API_TOKEN` in the API process environment to enable it. If no token is configured, the endpoint returns 503. Invalid or missing credentials return 401. Operational responses and errors use `Cache-Control: no-store`. Keep the token out of URLs and logs.

Other endpoints are public read-only views. Requests are limited per remote IP address using a token bucket, by default 120 requests per minute with a burst of 60. Set `-rate-per-minute` and `-rate-burst` when starting `cmd/analytics-api` directly to change these limits. A 429 response includes `Retry-After`. Health checks are exempt. Forwarded address headers are not trusted, so clients behind a proxy share its budget.

Public successful responses use weak ETags, conditional GET, 30-second cache directives, and gzip for larger responses when accepted. See [the OpenAPI contract](openapi.yaml) for routes and structured errors.

## Pagination and ranges

List endpoints accept `limit` (1–100), `cursor`, `date_from`, `date_to` (`YYYY-MM-DD`), and `sort` (`date_asc` or `date_desc`). Ranges include both dates and may cover at most 366 calendar days. With one bound, the other is derived using 365 days. With no bounds, the latest source day anchors the window.

Use `pagination.next_cursor` with the same query to request the next page. A changed query or result set returns 400 and requires restarting pagination. Cursors are navigation tokens and do not grant access.

The latency endpoints read a normalized GeoCables daily CSV snapshot and reject snapshots above 250 MB. `/latency/options` exposes measurement point and destination choices. `/latency` requires `probe_id`, optionally filters by destination country or target label and a bounded UTC date range, and supports `median`, `p90`, `minimum`, or `hops`. Its limit defaults to 400 and is capped at 1,000 days. Pages contain the newest remaining days in chronological order, with `data.pagination.next_cursor` for older days. Values aggregate published path-level daily statistics by day and do not represent packet-level distributions.

## Endpoints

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
- `GET /api/v1/pipeline/status` (authenticated)
- `GET /api/v1/methodology`
- `GET /api/v1/research/evaluation`

The API reports summaries and precomputed evidence, not live measurements. Additional endpoints in the broader application plan remain unimplemented.
